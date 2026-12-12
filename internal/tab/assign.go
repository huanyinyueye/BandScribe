package tab

import (
	"cmp"
	"math"
	"slices"

	"bandscribe/internal/transcription"
)

const maxCandidates = 24

type Options struct {
	MaxSpan          int
	MaxFret          int
	OpenBonus        float64
	HighFretWeight   float64
	SpanWeight       float64
	MoveWeight       float64
	StringJumpWeight float64
	PauseReset       float64
	ExactOnsets      bool
}

func DefaultOptions() Options {
	return Options{MaxSpan: 5, MaxFret: MaxFret, OpenBonus: 0.5, HighFretWeight: 0.05,
		SpanWeight: 0.6, MoveWeight: 1, StringJumpWeight: 0.15, PauseReset: 1}
}

type Result struct {
	Notes    []transcription.Note
	Unplaced []transcription.Note
}

const ChordOverflow = "chord-overflow"

type position struct {
	stringIndex int
	fret        int
}

type fingering struct {
	positions []position
	hand      int
	center    float64
	cost      float64
}

func positions(pitch int, tuning Tuning, maxFret int) []position {
	var out []position
	for index, open := range tuning.Strings {
		fret := pitch - open
		if fret >= 0 && fret <= maxFret {
			out = append(out, position{index, fret})
		}
	}
	return out
}

func chordFingerings(notes []transcription.Note, tuning Tuning, options Options) []fingering {
	if len(notes) > len(tuning.Strings) {
		return nil
	}
	choices := make([][]position, len(notes))
	for index, note := range notes {
		choices[index] = positions(note.Pitch, tuning, options.MaxFret)
		if len(choices[index]) == 0 {
			return nil
		}
	}
	var out []fingering
	current := make([]position, len(notes))
	used := make([]bool, len(tuning.Strings))
	var enumerate func(index, low, high, sum, open, strings int)
	enumerate = func(index, low, high, sum, open, strings int) {
		if index == len(notes) {
			span := 0
			if low != 0 {
				span = high - low
			}
			cost := options.SpanWeight*float64(span) + options.HighFretWeight*float64(sum)
			cost -= options.OpenBonus * float64(open)
			out = append(out, fingering{slices.Clone(current), low, float64(strings) / float64(index), cost})
			return
		}
		for _, pos := range choices[index] {
			if used[pos.stringIndex] {
				continue
			}
			nextLow, nextHigh, nextOpen := low, high, open
			if pos.fret == 0 {
				nextOpen++
			} else {
				nextHigh = max(high, pos.fret)
				nextLow = pos.fret
				if low > 0 {
					nextLow = min(low, pos.fret)
				}
				if nextHigh-nextLow > options.MaxSpan {
					continue
				}
			}
			used[pos.stringIndex] = true
			current[index] = pos
			enumerate(index+1, nextLow, nextHigh, sum+pos.fret, nextOpen, strings+pos.stringIndex)
			used[pos.stringIndex] = false
		}
	}
	enumerate(0, 0, 0, 0, 0, 0)
	slices.SortStableFunc(out, func(first, second fingering) int { return cmp.Compare(first.cost, second.cost) })
	return out[:min(len(out), maxCandidates)]
}

func reduceChord(notes []transcription.Note, tuning Tuning, options Options) ([]transcription.Note, []fingering, []transcription.Note) {
	byPitch := slices.Clone(notes)
	slices.SortStableFunc(byPitch, func(first, second transcription.Note) int { return cmp.Compare(first.Pitch, second.Pitch) })
	kept := make([]transcription.Note, 0, len(notes))
	var dropped []transcription.Note
	for _, note := range byPitch {
		if options.ExactOnsets || len(kept) == 0 || kept[len(kept)-1].Pitch != note.Pitch {
			kept = append(kept, note)
		} else if previous := &kept[len(kept)-1]; note.Confidence > previous.Confidence {
			dropped = append(dropped, previous.Flagged("duplicate-pitch"))
			*previous = note
		} else {
			dropped = append(dropped, note.Flagged("duplicate-pitch"))
		}
	}
	for len(kept) > 0 {
		if choices := chordFingerings(kept, tuning, options); len(choices) > 0 {
			return kept, choices, dropped
		}
		victim := 0
		reason := ChordOverflow
		for index, note := range kept {
			if len(positions(note.Pitch, tuning, options.MaxFret)) == 0 {
				victim = index
				reason = "outside-tuning-range"
				break
			}
			if other := kept[victim]; note.Confidence <= other.Confidence {
				victim = index
			}
		}
		dropped = append(dropped, kept[victim].Flagged(reason))
		kept = slices.Delete(kept, victim, victim+1)
	}
	return nil, nil, dropped
}

func transition(previous, current fingering, gap float64, options Options) float64 {
	cost := 0.0
	if previous.hand != 0 && current.hand != 0 && gap < options.PauseReset {
		cost += options.MoveWeight * math.Abs(float64(previous.hand-current.hand))
	}
	return cost + options.StringJumpWeight*math.Abs(previous.center-current.center)
}

func Assign(notes []transcription.Note, tuning Tuning, options Options) Result {
	type chord struct {
		notes   []transcription.Note
		choices []fingering
	}
	ordered := slices.Clone(notes)
	transcription.Sort(ordered)
	result := Result{Notes: make([]transcription.Note, 0, len(notes)), Unplaced: []transcription.Note{}}
	var chords []chord
	onsetTolerance := 0.03
	if options.ExactOnsets {
		onsetTolerance = 0
	}
	for start, end := 0, 0; start < len(ordered); start = end {
		end = start + 1
		for end < len(ordered) && ordered[end].Onset-ordered[start].Onset <= onsetTolerance {
			end++
		}
		kept, fingerings, dropped := reduceChord(ordered[start:end], tuning, options)
		for _, note := range dropped {
			result.Unplaced = append(result.Unplaced, note.Flagged("unplayable"))
		}
		if len(kept) > 0 {
			chords = append(chords, chord{kept, fingerings})
		}
	}
	transcription.Sort(result.Unplaced)
	if len(chords) == 0 {
		return result
	}
	cost := make([]float64, len(chords[0].choices))
	for index, choice := range chords[0].choices {
		cost[index] = choice.cost
	}
	back := make([][]int, len(chords))
	for index, current := range chords[1:] {
		previous := chords[index]
		lastOffset := previous.notes[0].Offset
		for _, note := range previous.notes[1:] {
			lastOffset = max(lastOffset, note.Offset)
		}
		gap := current.notes[0].Onset - lastOffset
		next := make([]float64, len(current.choices))
		pointers := make([]int, len(current.choices))
		for choiceIndex, choice := range current.choices {
			best := math.Inf(1)
			for previousIndex, from := range previous.choices {
				candidate := cost[previousIndex] + transition(from, choice, gap, options)
				if candidate < best {
					pointers[choiceIndex], best = previousIndex, candidate
				}
			}
			next[choiceIndex] = best + choice.cost
		}
		cost, back[index+1] = next, pointers
	}
	best := slices.Index(cost, slices.Min(cost))
	for index := len(chords) - 1; index >= 0; index-- {
		chord := &chords[index]
		for noteIndex, pos := range chord.choices[best].positions {
			chord.notes[noteIndex].String = new(pos.stringIndex + 1)
			chord.notes[noteIndex].Fret = new(pos.fret)
		}
		if index > 0 {
			best = back[index][best]
		}
	}
	for _, chord := range chords {
		result.Notes = append(result.Notes, chord.notes...)
	}
	transcription.Sort(result.Notes)
	return result
}
