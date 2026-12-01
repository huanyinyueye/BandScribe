package gp5

import (
	"slices"
	"strings"

	"bandscribe/internal/layout"
	"bandscribe/internal/score"
)

// GP5 keeps dynamics as note velocity, fingering and grace notes on the note, text on the beat and
// navigation marks in the file header. It has no hairpins, tenuto, fermatas or accel./rit.

// markedVelocities gives every note after a written dynamic the velocity of that dynamic, until the
// next one; tracks without dynamic marks keep their transcribed velocities.
func markedVelocities(track *score.Track) map[*score.Note]int {
	order := make([]*score.Note, 0, len(track.Notes))
	marked := false
	for index := range track.Notes {
		note := &track.Notes[index]
		order = append(order, note)
		marked = marked || note.Marks != nil && note.Marks.Dynamic != ""
	}
	if !marked {
		return nil
	}
	slices.SortStableFunc(order, func(first, second *score.Note) int {
		if first.Bar != second.Bar {
			return first.Bar - second.Bar
		}
		return first.PosQ.Cmp(second.PosQ)
	})
	velocities := map[*score.Note]int{}
	level := -1
	for _, note := range order {
		if note.Marks != nil && note.Marks.Dynamic != "" {
			level = note.Marks.Dynamic.Level()
		}
		if level >= 0 {
			velocities[note] = 15 + 16*level + 8 // GP5 stores (velocity-15)/16+1: 1 = ppp … 8 = fff
		}
	}
	return velocities
}

func (tr track) velocity(note *score.Note) int {
	if velocity, ok := tr.velocities[note]; ok {
		return velocity
	}
	return min(127, max(15, note.Velocity))
}

// beatText joins the low-confidence mark and the text written on the beat's notes.
func beatText(beat *layout.Beat) string {
	var fresh []*score.Note
	for _, note := range beat.Notes {
		if !beat.IsTied(note) {
			fresh = append(fresh, note)
		}
	}
	return strings.TrimSpace(beat.Text + " " + score.BeatMarks(fresh).Text)
}

func gp5Finger(finger score.Finger) int {
	return slices.Index(score.Fingers, finger) // -1 = none, 0 = thumb … 4 = little
}

func hasFingering(beat *layout.Beat, note *score.Note) bool {
	return note.Marks != nil && !beat.IsTied(note) && (note.Marks.LeftFinger != "" || note.Marks.RightFinger != "")
}

func (w *writer) fingering(note *score.Note) {
	w.raw([]byte{byte(int8(gp5Finger(note.Marks.LeftFinger))), byte(int8(gp5Finger(note.Marks.RightFinger)))})
}

// graceEffect is the GP5 grace-note record (fret, dynamic, transition, duration, flags), or nil
// when the note has no grace note that fits on its string.
func graceEffect(tr track, beat *layout.Beat, p position) []byte {
	note := p.note
	if note.Marks == nil || note.Marks.Grace == nil || beat.IsTied(note) {
		return nil
	}
	grace := note.Marks.Grace
	if grace.Playable(tr.src, *note) != nil {
		return nil
	}
	fret := grace.Pitch(*note)
	if !tr.drums {
		fret -= note.Pitch - p.value // GP5 keeps the grace note on the main note's string
	}
	if fret < 0 || fret > 127 || !tr.drums && fret > 24 {
		return nil
	}
	flags := byte(0)
	if grace.OnBeat {
		flags |= 2
	}
	dynamic := byte((tr.velocity(note)-15)/16 + 1)
	return []byte{byte(fret), dynamic, 0, 1, flags} // transition none, duration 1 = 1/32
}

// directions is the header's table of the bar (1-based) of each navigation mark, or -1.
func (w *writer) directions(bars []score.Bar) {
	for _, direction := range score.Directions {
		bar := -1
		for index, candidate := range bars {
			if candidate.Marks != nil && slices.Contains(candidate.Marks.Directions, direction) {
				bar = index + 1
				break
			}
		}
		w.raw([]byte{byte(bar), byte(bar >> 8)})
	}
}
