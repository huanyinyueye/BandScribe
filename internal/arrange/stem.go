package arrange

import (
	"slices"

	"bandscribe/internal/rat"
	"bandscribe/internal/score"
)

// FitStems gives the transcribed parts whose instrument the separator cannot name (the
// "other" stem) and the vocal part the staff their register asks for. Separation knows only
// vocals, drums, bass, guitar, piano and other, so this does not guess a timbre: it labels
// what the part is (chords, a low line, a melody) and picks clef and staves to fit, which
// is what a reader needs. Parts the user set a notation for are left alone.
func FitStems(sheet *score.Score) {
	for index := range sheet.Tracks {
		fitStem(&sheet.Tracks[index])
	}
}

func fitStem(track *score.Track) {
	if track.Kind != "staff" || (track.Family != "other" && track.Family != "vocals") || len(track.Notes) < 8 {
		return
	}
	if track.Info == nil {
		track.Info = map[string]any{}
	}
	if preference, _ := track.Info["notation_preference"].(string); preference != "" && preference != "staff" {
		return
	}
	if _, set := track.Info["staff_clef"]; set {
		return
	}
	if _, set := track.Info["grand_staff"]; set {
		return
	}
	pitches := make([]int, len(track.Notes))
	onsets := map[[2]int64]int{}
	for index, note := range track.Notes {
		pitches[index] = note.Pitch
		onsets[[2]int64{int64(note.Bar), note.PosQ.Mul(rat.Int(48)).Trunc()}]++
	}
	slices.Sort(pitches)
	low, middle, high := pitches[len(pitches)/10], pitches[len(pitches)/2], pitches[len(pitches)*9/10]
	chords := 0
	for _, count := range onsets {
		if count > 1 {
			chords++
		}
	}
	chordShare := float64(chords) / float64(len(onsets))
	track.Info["register"] = map[string]any{"low": low, "middle": middle, "high": high, "chord_share": round2(chordShare)}
	if track.Family == "vocals" {
		if middle < 60 { // a low (usually male) voice reads in the octave treble clef
			track.Info["staff_clef"] = "G2_8"
		}
		return
	}
	switch {
	case chordShare >= 0.3 && high-low >= 19:
		track.Info["grand_staff"] = true
		track.Name = "Other (chords)"
		track.MidiProgram = 48 // string ensemble: a neutral pad for review playback
	case middle < 55:
		track.Info["grand_staff"], track.Info["staff_clef"] = false, "F4"
		track.Name = "Other (low line)"
	default:
		track.Info["grand_staff"], track.Info["staff_clef"] = false, "G2"
		track.Name = "Other (melody)"
		if chordShare >= 0.3 {
			track.Name = "Other (chords)"
		}
	}
}

func round2(value float64) float64 { return float64(int(value*100+0.5)) / 100 }
