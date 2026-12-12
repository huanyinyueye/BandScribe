package transcription

import (
	"cmp"
	"fmt"
	"slices"
)

type PitchRun struct {
	Shift int
	Notes []Note
}

func Unshift(notes []Note, semitones int) []Note {
	out := make([]Note, 0, len(notes))
	for _, note := range notes {
		note.Pitch -= semitones
		if note.Pitch >= 0 && note.Pitch <= 127 {
			out = append(out, note)
		}
	}
	return out
}

func VotePitchRuns(runs []PitchRun, minVotes int, tolerance float64) []Note {
	kept, _ := VotePitchRunsWithRejected(runs, minVotes, tolerance)
	return kept
}

func VotePitchRunsWithRejected(runs []PitchRun, minVotes int, tolerance float64) (kept, rejected []Note) {
	type shiftedNote struct {
		Note
		shift int
	}
	var pool []shiftedNote
	for _, run := range runs {
		for _, note := range run.Notes {
			pool = append(pool, shiftedNote{note, run.Shift})
		}
	}
	slices.SortStableFunc(pool, func(first, second shiftedNote) int {
		return cmp.Or(compareOnset(first.Note, second.Note), cmp.Compare(first.Pitch, second.Pitch))
	})
	used := make([]bool, len(pool))
	out := make([]Note, 0)
	rejected = make([]Note, 0)
	for index, anchor := range pool {
		if used[index] {
			continue
		}
		members := []shiftedNote{anchor}
		shifts := map[int]bool{anchor.shift: true}
		used[index] = true
		for otherIndex := index + 1; otherIndex < len(pool); otherIndex++ {
			other := pool[otherIndex]
			if other.Onset-anchor.Onset > tolerance {
				break
			}
			if !used[otherIndex] && other.Pitch == anchor.Pitch && !shifts[other.shift] {
				members = append(members, other)
				used[otherIndex] = true
				shifts[other.shift] = true
			}
		}
		if len(members) < minVotes {
			if len(members) == 1 {
				single := anchor.Note
				single.Flags = append(slices.Clone(single.Flags), "pitch-votes:1")
				single.Confidence *= 1.0 / float64(len(runs))
				rejected = append(rejected, single)
			}
			continue
		}
		base := anchor.Note
		if shifts[0] {
			for _, member := range members {
				if member.shift == 0 {
					base = member.Note
					break
				}
			}
		} else {
			onsets := make([]float64, 0, len(members))
			offsets := make([]float64, 0, len(members))
			for _, member := range members {
				onsets = append(onsets, member.Onset)
				offsets = append(offsets, member.Offset)
			}
			base.Onset = median(onsets)
			base.Offset = max(base.Onset, median(offsets))
		}
		base.Flags = append(slices.Clone(base.Flags), fmt.Sprintf("pitch-votes:%d", len(members)))
		// A pitch that only some of the shifted runs agree on is right less
		// often (0.47 vs 0.69 for 2 of 3 on the reference songs).
		base.Confidence *= float64(len(members)) / float64(len(runs))
		out = append(out, base)
	}
	Sort(out)
	Sort(rejected)
	return out, rejected
}

func median(values []float64) float64 {
	slices.Sort(values)
	middle := len(values) / 2
	if len(values)%2 == 1 {
		return values[middle]
	}
	return (values[middle-1] + values[middle]) / 2
}

func DropRootOctaves(notes []Note, tolerance float64) (kept, dropped []Note) {
	notes = slices.Clone(notes)
	slices.SortStableFunc(notes, compareOnset)
	kept, dropped = make([]Note, 0, len(notes)), make([]Note, 0)
	for start, end := 0, 0; start < len(notes); start = end {
		end = start + 1
		for end < len(notes) && notes[end].Onset-notes[start].Onset <= tolerance {
			end++
		}
		chord := notes[start:end]
		root := slices.MinFunc(chord, func(first, second Note) int {
			return cmp.Compare(first.Pitch, second.Pitch)
		}).Pitch
		hasFifth := slices.ContainsFunc(chord, func(note Note) bool { return note.Pitch == root+7 })
		for _, note := range chord {
			if hasFifth && note.Pitch == root+12 {
				dropped = append(dropped, note)
			} else {
				kept = append(kept, note)
			}
		}
	}
	Sort(kept)
	Sort(dropped)
	return kept, dropped
}

func KeepLowestSimultaneous(notes []Note, tolerance float64) (kept, dropped []Note) {
	notes = slices.Clone(notes)
	slices.SortStableFunc(notes, compareOnset)
	kept, dropped = make([]Note, 0, len(notes)), make([]Note, 0)
	for start, end := 0, 0; start < len(notes); start = end {
		end = start + 1
		for end < len(notes) && notes[end].Onset-notes[start].Onset <= tolerance {
			end++
		}
		cluster := notes[start:end]
		best := 0
		for index := 1; index < len(cluster); index++ {
			if cluster[index].Pitch < cluster[best].Pitch ||
				(cluster[index].Pitch == cluster[best].Pitch && cluster[index].Confidence > cluster[best].Confidence) {
				best = index
			}
		}
		for index, note := range cluster {
			if index == best {
				kept = append(kept, note)
			} else {
				dropped = append(dropped, note)
			}
		}
	}
	Sort(kept)
	Sort(dropped)
	return kept, dropped
}
