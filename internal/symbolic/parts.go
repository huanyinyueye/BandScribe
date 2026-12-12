package symbolic

import (
	"cmp"
	"maps"
	"math"
	"slices"

	"bandscribe/internal/score"
	"bandscribe/internal/transcription"
)

// consensusByPart votes the two backends part by part when the guitar was
// transcribed as separate left and right parts, so a note of one part never
// confirms a note of the other.
func consensusByPart(primary, secondary []transcription.Note, tolerance float64,
	options transcription.ConsensusOptions) ([]transcription.Note, transcription.ConsensusStats) {
	hasPart := func(note transcription.Note) bool { return note.Part > 0 }
	if !slices.ContainsFunc(primary, hasPart) && !slices.ContainsFunc(secondary, hasPart) {
		return transcription.ConsensusWithOptions(primary, secondary, tolerance, false, options)
	}
	primaryParts, secondaryParts, rejectedParts := byPart(primary), byPart(secondary), byPart(options.Rejected)
	var notes []transcription.Note
	var total transcription.ConsensusStats
	keys := slices.Sorted(maps.Keys(primaryParts))
	for key := range secondaryParts {
		if !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	for _, part := range keys {
		partOptions := options
		partOptions.Rejected = rejectedParts[part]
		voted, stats := transcription.ConsensusWithOptions(primaryParts[part], secondaryParts[part], tolerance, false, partOptions)
		for _, note := range voted {
			note.Part = part
			notes = append(notes, note)
		}
		total.Matched += stats.Matched
		total.PrimaryOnly += stats.PrimaryOnly
		total.SecondaryOnly += stats.SecondaryOnly
		total.Rescued += stats.Rescued
		total.SecondaryAdded += stats.SecondaryAdded
	}
	sortNotes(notes)
	return notes, total
}

// byPart groups notes by Part. Notes without a part (promoted from the other
// stem) join the part whose average pitch is nearest when there are parts.
func byPart(notes []transcription.Note) map[int][]transcription.Note {
	groups := map[int][]transcription.Note{}
	for _, note := range notes {
		groups[note.Part] = append(groups[note.Part], note)
	}
	loose := groups[0]
	if len(groups) == 1 || len(loose) == 0 {
		return groups
	}
	delete(groups, 0)
	centres := map[int]float64{}
	for part, members := range groups {
		centres[part] = meanPitch(members)
	}
	for _, note := range loose {
		best, distance := 0, math.Inf(1)
		for _, part := range slices.Sorted(maps.Keys(centres)) {
			if d := math.Abs(float64(note.Pitch) - centres[part]); d < distance {
				best, distance = part, d
			}
		}
		note.Part = best
		groups[best] = append(groups[best], note)
	}
	for part := range groups {
		sortNotes(groups[part])
	}
	return groups
}

func sortNotes(notes []transcription.Note) {
	slices.SortStableFunc(notes, func(a, b transcription.Note) int {
		return cmp.Or(cmp.Compare(a.Onset, b.Onset), cmp.Compare(a.Pitch, b.Pitch))
	})
}

// DropPowerChordOctaves uses the same onset window for voted and single-backend notes.
func DropPowerChordOctaves(notes []transcription.Note) (kept, dropped []transcription.Note) {
	return transcription.DropRootOctaves(notes, 0.035)
}

// FilterSingleBackendOctaves applies the power-chord octave and tuning-floor rules to guitar notes
// from a single non-MuScriptor backend (MuScriptor notes get the octave rule before the vote).
func FilterSingleBackendOctaves(notes []transcription.Note, cfg Config, log *transcription.Attribution) ([]transcription.Note, error) {
	// TAB resolves auto tuning from the surviving notes. Only an explicit
	// tuning provides a lower bound before we decide what can be a root.
	if cfg.GuitarTuning != "auto" {
		tuning, err := configuredTuning(cfg, "guitar", cfg.GuitarTuning)
		if err != nil {
			return nil, err
		}
		minimum := tuning.Lowest() + max(0, cfg.Capo["guitar"])
		notes = slices.DeleteFunc(notes, func(note transcription.Note) bool {
			if note.Pitch >= minimum {
				return false
			}
			log.Remove(note, "below the lowest sounding guitar string")
			return true
		})
	}
	filtered := make([]transcription.Note, 0, len(notes))
	for _, part := range byPart(notes) {
		kept, octaves := DropPowerChordOctaves(part)
		filtered = append(filtered, kept...)
		for _, note := range octaves {
			if note.Confidence >= cfg.LowConfidence {
				filtered = append(filtered, note)
			} else {
				log.Remove(note, "power chord: low-confidence root octave")
			}
		}
	}
	transcription.Sort(filtered)
	return filtered, nil
}

func meanPitch(notes []transcription.Note) float64 {
	if len(notes) == 0 {
		return 0
	}
	sum := 0.0
	for _, note := range notes {
		sum += float64(note.Pitch)
	}
	return sum / float64(len(notes))
}

// chordShare is the share of notes that start within 30 ms of another note.
func chordShare(notes []transcription.Note) float64 {
	if len(notes) == 0 {
		return 0
	}
	inChord := 0
	for index, note := range notes {
		if index > 0 && note.Onset-notes[index-1].Onset < 0.03 || index+1 < len(notes) && notes[index+1].Onset-note.Onset < 0.03 {
			inChord++
		}
	}
	return float64(inChord) / float64(len(notes))
}

// nameGuitarParts names the tracks of the left (part 1) and right (part 2)
// guitar. The part that plays more chords lower down is the rhythm guitar and
// comes first; when the two do not differ clearly they keep their sides as
// names.
func nameGuitarParts(left, right score.Track, leftNotes, rightNotes []transcription.Note) []score.Track {
	rhythmness := func(notes []transcription.Note) float64 { return 24*chordShare(notes) - meanPitch(notes) }
	tracks := []score.Track{left, right}
	sides := []string{"left", "right"}
	difference := rhythmness(leftNotes) - rhythmness(rightNotes)
	if difference < 0 {
		tracks[0], tracks[1] = right, left
		sides[0], sides[1] = "right", "left"
	}
	roles := []string{"rhythm", "lead"}
	if math.Abs(difference) < 6 {
		roles = nil
	}
	for index := range tracks {
		track := &tracks[index]
		track.Info = maps.Clone(track.Info)
		track.Info["stereo_layout"] = "split"
		track.Info["stereo_side"] = sides[index]
		track.Info["split_from_name"] = track.Name
		track.Grid = maps.Clone(track.Grid)
		label := sides[index]
		if roles != nil {
			label = roles[index]
			track.Info["guitar_role"] = roles[index]
		}
		if index == 0 {
			track.Name = "Guitar 1 (" + label + ")"
		} else {
			track.ID, track.Name = "guitar-2", "Guitar 2 ("+label+")"
		}
	}
	return tracks
}
