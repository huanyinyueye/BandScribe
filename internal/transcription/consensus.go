package transcription

import (
	"cmp"
	"math"
	"slices"
)

const (
	pitchedMatchedBase = 0.55
	drumMatchedBase    = 0.6
	// Dettato-confirmed MuScriptor notes are much more reliable than
	// unconfirmed ones (guitar 0.64 vs 0.32, Ringing Bloom bass 0.91 vs 0.28).
	// Scaling unconfirmed pitched notes by 0.42 puts them below the 0.5
	// low-confidence threshold while keeping confirmed notes at or above 0.55.
	// Both branches multiply by note.Confidence so a future MuScriptor-native
	// probability feeds into the same score without changing the API.
	primaryOnly     = 0.42
	drumPrimaryOnly = 0.45
	singleBackend   = 0.8
	// ADTOF is the second drum opinion and its peak activation is already a calibrated
	// probability: on a synthetic Sonivox render of a 1816-hit song, ADTOF-only hits with
	// activation >= 0.5 were 92% correct, yet 0.35x pushed every one of them under the 0.5
	// low-confidence line (docs/e2e/2026-12-02-drums/result.md). Keep the activation as is.
	drumSecondaryOnly  = 1.0
	secondaryOnlyScale = 0.48
	secondaryOnlyCap   = 0.49
)

type ConsensusStats struct {
	Matched        int `json:"matched"`
	PrimaryOnly    int `json:"primary_only"`
	SecondaryOnly  int `json:"secondary_only"`
	Rescued        int `json:"rescued,omitempty"`
	SecondaryAdded int `json:"secondary_added,omitempty"`
}

type ConsensusOptions struct {
	Family                  string
	Rejected                []Note
	PowerChordOctaveFilter  bool
	SecondaryOnlyThreshold  float64
	SecondaryOnlyMinDur     float64
	SecondaryOnlyMonophonic bool
}

func (stats ConsensusStats) Agreement() float64 {
	total := stats.Matched + stats.PrimaryOnly + stats.SecondaryOnly
	if total == 0 {
		return 1
	}
	return float64(stats.Matched) / float64(total)
}

type Pair struct {
	Primary   int
	Secondary int
}

type matchCandidate struct {
	Pair
	distance float64
}

func MatchNotes(primary, secondary []Note, tolerance float64, samePitch bool) []Pair {
	pairs := match(primary, secondary, tolerance, func(first, second Note) bool {
		return !samePitch || first.Pitch == second.Pitch
	}, false)
	slices.SortFunc(pairs, func(first, second Pair) int {
		return cmp.Or(cmp.Compare(first.Primary, second.Primary),
			cmp.Compare(first.Secondary, second.Secondary))
	})
	return pairs
}

func onsetOrder(notes []Note) []int {
	order := make([]int, len(notes))
	for index := range order {
		order[index] = index
	}
	slices.SortStableFunc(order, func(first, second int) int {
		return compareOnset(notes[first], notes[second])
	})
	return order
}

func match(primary, secondary []Note, tolerance float64, compatible func(Note, Note) bool,
	distanceBoundary bool) []Pair {
	order := onsetOrder(secondary)
	start := 0
	candidates := make([]matchCandidate, 0)
	for _, index := range onsetOrder(primary) {
		note := primary[index]
		for start < len(order) && outsideWindow(note.Onset, secondary[order[start]].Onset,
			tolerance, distanceBoundary, true) {
			start++
		}
		for _, otherIndex := range order[start:] {
			other := secondary[otherIndex]
			if outsideWindow(note.Onset, other.Onset, tolerance, distanceBoundary, false) {
				break
			}
			if compatible(note, other) {
				candidates = append(candidates, matchCandidate{Pair{index, otherIndex},
					math.Abs(note.Onset - other.Onset)})
			}
		}
	}
	slices.SortFunc(candidates, func(first, second matchCandidate) int {
		return cmp.Or(cmp.Compare(first.distance, second.distance),
			cmp.Compare(first.Primary, second.Primary), cmp.Compare(first.Secondary, second.Secondary))
	})
	usedPrimary := make([]bool, len(primary))
	usedSecondary := make([]bool, len(secondary))
	pairs := make([]Pair, 0, min(len(primary), len(secondary)))
	for _, candidate := range candidates {
		if !usedPrimary[candidate.Primary] && !usedSecondary[candidate.Secondary] {
			pairs = append(pairs, candidate.Pair)
			usedPrimary[candidate.Primary] = true
			usedSecondary[candidate.Secondary] = true
		}
	}
	return pairs
}

func outsideWindow(onset, other, tolerance float64, distanceBoundary, before bool) bool {
	if distanceBoundary {
		if before {
			return onset-other > tolerance
		}
		return other-onset > tolerance
	}
	if before {
		return other < onset-tolerance
	}
	return other > onset+tolerance
}

func Consensus(primary, secondary []Note, tolerance float64, dropUnconfirmed bool) ([]Note, ConsensusStats) {
	return ConsensusWithOptions(primary, secondary, tolerance, dropUnconfirmed, ConsensusOptions{})
}

func ConsensusWithOptions(primary, secondary []Note, tolerance float64, dropUnconfirmed bool,
	options ConsensusOptions) ([]Note, ConsensusStats) {
	if secondary == nil {
		return singleOpinion(primary)
	}
	return combine(primary, secondary, MatchNotes(primary, secondary, tolerance, true), tolerance, dropUnconfirmed, false, options)
}

func singleOpinion(notes []Note) ([]Note, ConsensusStats) {
	out := make([]Note, 0, len(notes))
	for _, note := range notes {
		out = append(out, note.WithConfidence(note.Confidence*singleBackend).Flagged("no-second-opinion"))
	}
	Sort(out)
	return out, ConsensusStats{PrimaryOnly: len(notes)}
}

func combine(primary, secondary []Note, pairs []Pair, tolerance float64, dropUnconfirmed, drums bool,
	options ConsensusOptions) ([]Note, ConsensusStats) {
	out := make([]Note, 0, len(primary)+len(secondary)-len(pairs))
	usedPrimary := make([]bool, len(primary))
	usedSecondary := make([]bool, len(secondary))
	for _, pair := range pairs {
		note, other := primary[pair.Primary], secondary[pair.Secondary]
		if drums {
			note = note.WithConfidence(drumMatchedBase + (1-drumMatchedBase)*(note.Confidence+other.Confidence)/2)
		} else {
			note = note.WithConfidence(pitchedMatchedBase + (1-pitchedMatchedBase)*note.Confidence*(0.5+0.5*other.Confidence))
		}
		note.Sources = appendUnique(note.Sources, other.Sources)
		if drums {
			note.Velocity = other.Velocity
		} else if note.Velocity == 80 {
			note.Velocity = max(note.Velocity, other.Velocity)
		}
		out = append(out, note)
		usedPrimary[pair.Primary] = true
		usedSecondary[pair.Secondary] = true
	}
	if !dropUnconfirmed {
		first := primaryOnly
		if drums {
			first = drumPrimaryOnly
		}
		out = appendUnmatched(out, primary, usedPrimary, first)
		if drums {
			out = appendUnmatched(out, secondary, usedSecondary, drumSecondaryOnly)
		}
	}
	var rescued []Note
	if !drums && len(options.Rejected) > 0 {
		rescued = rescueRejected(primary, secondary, usedSecondary, options.Rejected, tolerance, options.PowerChordOctaveFilter)
		out = append(out, rescued...)
	}
	var added []Note
	if !drums && !dropUnconfirmed && options.SecondaryOnlyThreshold > 0 {
		added = addConflictFreeSecondary(primary, rescued, secondary, usedSecondary, tolerance, options)
		out = append(out, added...)
	}
	Sort(out)
	return out, ConsensusStats{
		Matched:        len(pairs),
		PrimaryOnly:    len(primary) - len(pairs),
		SecondaryOnly:  len(secondary) - len(pairs),
		Rescued:        len(rescued),
		SecondaryAdded: len(added),
	}
}

func rescueRejected(primary, secondary []Note, usedSecondary []bool, rejected []Note,
	tolerance float64, powerChordOctaveFilter bool) []Note {
	remIndices := make([]int, 0, len(secondary))
	remSecondary := make([]Note, 0, len(secondary))
	for index, note := range secondary {
		if !usedSecondary[index] {
			remIndices = append(remIndices, index)
			remSecondary = append(remSecondary, note)
		}
	}
	if len(remSecondary) == 0 {
		return nil
	}
	sortedPrimary := slices.Clone(primary)
	Sort(sortedPrimary)
	candidates := make([]Note, 0, len(rejected))
	for _, note := range rejected {
		if !hasSamePitchNear(note, sortedPrimary, tolerance) {
			candidates = append(candidates, note)
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	rescuePairs := MatchNotes(candidates, remSecondary, tolerance, true)
	rescued := make([]Note, 0, len(rescuePairs))
	for _, pair := range rescuePairs {
		note, other := candidates[pair.Primary], remSecondary[pair.Secondary]
		note = note.WithConfidence(other.Confidence).Flagged("dettato-rescued")
		note.Sources = appendUnique(note.Sources, other.Sources)
		if note.Velocity == 80 {
			note.Velocity = max(note.Velocity, other.Velocity)
		}
		rescued = append(rescued, note)
		usedSecondary[remIndices[pair.Secondary]] = true
	}
	rescued = dedupSamePitch(rescued, tolerance)
	if powerChordOctaveFilter && len(rescued) > 0 {
		combined := make([]Note, 0, len(primary)+len(rescued))
		combined = append(combined, primary...)
		combined = append(combined, rescued...)
		_, dropped := DropRootOctaves(combined, 0.035)
		if len(dropped) > 0 {
			type noteKey struct {
				onset float64
				pitch int
			}
			dropKeys := make(map[noteKey]bool, len(dropped))
			for _, note := range dropped {
				if slices.Contains(note.Flags, "dettato-rescued") {
					dropKeys[noteKey{note.Onset, note.Pitch}] = true
				}
			}
			if len(dropKeys) > 0 {
				filtered := rescued[:0]
				for _, note := range rescued {
					if !dropKeys[noteKey{note.Onset, note.Pitch}] {
						filtered = append(filtered, note)
					}
				}
				rescued = filtered
			}
		}
	}
	return rescued
}

func addConflictFreeSecondary(primary, rescued, secondary []Note, usedSecondary []bool,
	tolerance float64, options ConsensusOptions) []Note {
	reference := make([]Note, 0, len(primary)+len(rescued))
	reference = append(reference, primary...)
	reference = append(reference, rescued...)
	Sort(reference)
	lowPitch, highPitch := 0, 127
	if options.Family != "" {
		lowPitch, highPitch = FamilyRange(options.Family)
	}
	added := make([]Note, 0)
	for index, note := range secondary {
		if usedSecondary[index] {
			continue
		}
		if note.Duration() < options.SecondaryOnlyMinDur {
			continue
		}
		if note.Pitch < lowPitch || note.Pitch > highPitch {
			continue
		}
		if note.Confidence < options.SecondaryOnlyThreshold {
			continue
		}
		if hasConflict(note, reference, tolerance, options.SecondaryOnlyMonophonic) {
			continue
		}
		scaled := min(secondaryOnlyCap, note.Confidence*secondaryOnlyScale)
		added = append(added, note.WithConfidence(scaled).Flagged("single-source", "dettato-only"))
	}
	return dedupSamePitch(added, tolerance)
}

func lowerOnsetBound(sorted []Note, threshold float64) int {
	low, high := 0, len(sorted)
	for low < high {
		mid := low + (high-low)/2
		if sorted[mid].Onset < threshold {
			low = mid + 1
		} else {
			high = mid
		}
	}
	return low
}

func hasSamePitchNear(note Note, sorted []Note, tolerance float64) bool {
	start := lowerOnsetBound(sorted, note.Onset-tolerance)
	for index := start; index < len(sorted); index++ {
		if sorted[index].Onset > note.Onset+tolerance {
			break
		}
		if sorted[index].Pitch == note.Pitch {
			return true
		}
	}
	return false
}

func hasConflict(note Note, sorted []Note, tolerance float64, monophonic bool) bool {
	start := lowerOnsetBound(sorted, note.Onset-tolerance)
	for index := start; index < len(sorted); index++ {
		if sorted[index].Onset > note.Onset+tolerance {
			break
		}
		if monophonic {
			return true
		}
		diff := note.Pitch - sorted[index].Pitch
		if diff < 0 {
			diff = -diff
		}
		if diff == 0 || diff == 1 || diff == 12 {
			return true
		}
	}
	return false
}

func dedupSamePitch(notes []Note, tolerance float64) []Note {
	if len(notes) <= 1 {
		return notes
	}
	ordered := slices.Clone(notes)
	slices.SortStableFunc(ordered, func(first, second Note) int {
		return cmp.Or(cmp.Compare(second.Confidence, first.Confidence),
			compareOnset(first, second), cmp.Compare(first.Pitch, second.Pitch))
	})
	kept := make([]Note, 0, len(ordered))
	for _, candidate := range ordered {
		duplicate := false
		for _, existing := range kept {
			if existing.Pitch == candidate.Pitch && math.Abs(existing.Onset-candidate.Onset) <= tolerance {
				duplicate = true
				break
			}
		}
		if !duplicate {
			kept = append(kept, candidate)
		}
	}
	Sort(kept)
	return kept
}

func appendUnmatched(out, notes []Note, used []bool, scale float64) []Note {
	for index, note := range notes {
		if !used[index] {
			out = append(out, note.WithConfidence(note.Confidence*scale).Flagged("single-source"))
		}
	}
	return out
}
