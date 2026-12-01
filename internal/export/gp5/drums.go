package gp5

import (
	"bandscribe/internal/drumkit"
	"bandscribe/internal/layout"
	"bandscribe/internal/score"
)

// drumTrack writes drum hands and feet as two voices.
func drumTrack(track *score.Track, bars []score.Bar) *score.Track {
	return drumkit.Voiced(track, bars)
}

// drumEffects adds the drum articulations GP5 can hold: a flam is a grace note of the same
// drum, and a choked cymbal is written staccato (Guitar Pro 7 draws its choke the same way).
// Ghost and accent already come from the shared technique and articulation marks.
func drumEffects(tr track, beat *layout.Beat, note *score.Note, effects *noteEffects) {
	if !tr.drums || beat.IsTied(note) {
		return
	}
	marks := drumkit.MarksOf(note)
	if marks.Choke {
		effects.secondary |= 1
	}
	if marks.Flam {
		effects.primary |= 0x10
		// fret (the drum key), dynamic p, no transition, 1/32, before the beat
		effects.grace = []byte{byte(int8(note.Pitch)), 3, 0, 1, 0}
	}
}
