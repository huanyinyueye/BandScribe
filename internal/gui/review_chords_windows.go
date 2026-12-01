package gui

import (
	"cmp"
	"fmt"
	"math/bits"
	"slices"
	"strings"

	"bandscribe/internal/rat"
	"bandscribe/internal/score"
)

type reviewVoicing struct {
	notes []*score.Note
	shape string
	bass  int
}

func supportsChordReview(track *score.Track) bool {
	return track.Kind == "staff" || (track.Kind == "tab" && track.Family == "guitar")
}

func chordIntervals(notes []*score.Note, root int) uint16 {
	var mask uint16
	for _, note := range notes {
		mask |= 1 << ((note.Pitch - root + 132) % 12)
	}
	return mask
}

func isTriad(mask uint16) bool {
	return mask == 1|1<<3|1<<7 || mask == 1|1<<4|1<<7
}

func hasKnownChord(notes []*score.Note) bool {
	for _, root := range notes {
		mask := chordIntervals(notes, root.Pitch)
		if isTriad(mask) {
			return true
		}
		switch mask {
		case 1 | 1<<3 | 1<<6, 1 | 1<<4 | 1<<8, 1 | 1<<2 | 1<<7, 1 | 1<<5 | 1<<7,
			1 | 1<<3 | 1<<9, 1 | 1<<4 | 1<<9,
			1 | 1<<3 | 1<<10, 1 | 1<<4 | 1<<10, 1 | 1<<3 | 1<<11, 1 | 1<<4 | 1<<11:
			return true
		}
	}
	return false
}

func collectReviewVoicings(notes []*score.Note, tab bool) ([]reviewVoicing, map[string]int) {
	slices.SortStableFunc(notes, func(left, right *score.Note) int { return left.PosQ.Cmp(right.PosQ) })
	voicings := []reviewVoicing{}
	counts := map[string]int{}
	soundingUntil := rat.Int(0)
	for first := 0; first < len(notes); {
		pos := notes[first].PosQ
		last := first + 1
		for last < len(notes) && notes[last].PosQ.Equal(pos) {
			last++
		}
		voicing := reviewVoicing{notes: notes[first:last], bass: 128}
		slots := map[int]bool{}
		valid := soundingUntil.Cmp(pos) <= 0 && len(voicing.notes) >= 3
		for _, note := range voicing.notes {
			end := pos.Add(note.DurQ)
			if soundingUntil.Cmp(end) < 0 {
				soundingUntil = end
			}
			slot := note.Pitch
			if tab {
				if note.String == nil || *note.String < 1 || note.Fret == nil {
					valid = false
					continue
				}
				slot = *note.String
			}
			if slots[slot] {
				valid = false
			}
			slots[slot] = true
			voicing.bass = min(voicing.bass, note.Pitch)
		}
		if valid {
			slices.SortFunc(voicing.notes, func(left, right *score.Note) int {
				if tab {
					return cmp.Compare(*left.String, *right.String)
				}
				return cmp.Compare(left.Pitch, right.Pitch)
			})
			var shape strings.Builder
			for _, note := range voicing.notes {
				if tab {
					fmt.Fprintf(&shape, "%d/%d,", *note.String, *note.Fret)
				} else {
					fmt.Fprintf(&shape, "%d,", note.Pitch)
				}
			}
			voicing.shape = shape.String()
			counts[voicing.shape]++
		}
		voicings = append(voicings, voicing)
		first = last
	}
	return voicings, counts
}

func chordReviewChange(before, current, after reviewVoicing, counts map[string]int, tab bool) (*score.Note, *score.Note) {
	if before.shape == "" || current.shape == "" || before.shape != after.shape ||
		before.bass != current.bass || len(before.notes) != len(current.notes) || counts[current.shape] != 1 {
		return nil, nil
	}
	pos := current.notes[0].PosQ
	if pos.Sub(before.notes[0].PosQ).Cmp(rat.Int(2)) > 0 || after.notes[0].PosQ.Sub(pos).Cmp(rat.Int(2)) > 0 ||
		!isTriad(chordIntervals(before.notes, before.bass)) ||
		bits.OnesCount16(chordIntervals(current.notes, current.bass)) != 3 || hasKnownChord(current.notes) {
		return nil, nil
	}
	var from, to *score.Note
	for index, note := range current.notes {
		expected := before.notes[index]
		if slices.Contains(note.Sources, "human") {
			return nil, nil
		}
		distance := note.Pitch - expected.Pitch
		if tab {
			if *note.String != *expected.String {
				return nil, nil
			}
			distance = *note.Fret - *expected.Fret
		}
		if distance == 0 {
			continue
		}
		if from != nil || (distance != -1 && distance != 1) || min(note.Pitch, expected.Pitch) <= current.bass {
			return nil, nil
		}
		from, to = note, expected
	}
	return from, to
}

func correctRegionChords(track *score.Track, first, last int) int {
	if !supportsChordReview(track) {
		return 0
	}
	tab := track.Kind == "tab"
	byBar := map[int][]*score.Note{}
	for index := range track.Notes {
		note := &track.Notes[index]
		if first <= note.Bar && note.Bar <= last {
			byBar[note.Bar] = append(byBar[note.Bar], note)
		}
	}
	changed := 0
	for _, notes := range byBar {
		voicings, counts := collectReviewVoicings(notes, tab)
		var changes [][2]*score.Note
		for index := 1; index+1 < len(voicings); index++ {
			from, to := chordReviewChange(voicings[index-1], voicings[index], voicings[index+1], counts, tab)
			if from != nil {
				changes = append(changes, [2]*score.Note{from, to})
			}
		}
		for _, change := range changes {
			from, to := change[0], change[1]
			from.Pitch, from.LowConf = to.Pitch, false
			if tab {
				fret := *to.Fret
				from.Fret = &fret
			}
			sources := slices.Clone(from.Sources)
			if !slices.Contains(sources, "chord-review") {
				sources = append(sources, "chord-review")
			}
			from.Sources = markHuman(sources)
			changed++
		}
	}
	return changed
}
