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
	drumSecondaryOnly = 1.0
)

type ConsensusStats struct {
	Matched       int `json:"matched"`
	PrimaryOnly   int `json:"primary_only"`
	SecondaryOnly int `json:"secondary_only"`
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
	if secondary == nil {
		return singleOpinion(primary)
	}
	return combine(primary, secondary, MatchNotes(primary, secondary, tolerance, true), dropUnconfirmed, false)
}

func singleOpinion(notes []Note) ([]Note, ConsensusStats) {
	out := make([]Note, 0, len(notes))
	for _, note := range notes {
		out = append(out, note.WithConfidence(note.Confidence*singleBackend).Flagged("no-second-opinion"))
	}
	Sort(out)
	return out, ConsensusStats{PrimaryOnly: len(notes)}
}

func combine(primary, secondary []Note, pairs []Pair, dropUnconfirmed, drums bool) ([]Note, ConsensusStats) {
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
	Sort(out)
	return out, ConsensusStats{
		Matched: len(pairs), PrimaryOnly: len(primary) - len(pairs), SecondaryOnly: len(secondary) - len(pairs),
	}
}

func appendUnmatched(out, notes []Note, used []bool, scale float64) []Note {
	for index, note := range notes {
		if !used[index] {
			out = append(out, note.WithConfidence(note.Confidence*scale).Flagged("single-source"))
		}
	}
	return out
}
