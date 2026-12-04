package layout

import (
	"testing"

	"bandscribe/internal/rat"
	"bandscribe/internal/score"
)

// Neo-Aspect bar 139 (drums): beat 3 is on a triplet grid but starts with a sixteenth.
// Each chunk's length was truncated to whole triplet units on its own, so the note and
// the rest after it both became nothing, the bar came out a triplet eighth short and the
// GP5 export failed with "beats do not fill the measure".
func TestOffGridNoteKeepsBeatFull(t *testing.T) {
	bar := score.Bar{Numerator: 4, Denominator: 4, StartQ: rat.Int(0)}
	note := func(pos, dur rat.Q, pitch int) score.Note {
		return score.Note{PosQ: pos, DurQ: dur, Pitch: pitch}
	}
	track := score.Track{Kind: "drums", Grid: map[[2]int]int{{0, 2}: 3, {0, 3}: 3}, Notes: []score.Note{
		note(rat.Int(0), rat.New(1, 4), 36),
		note(rat.Int(2), rat.New(1, 4), 38),
		note(rat.New(7, 3), rat.New(1, 3), 38),
		note(rat.New(8, 3), rat.New(1, 3), 38),
		note(rat.Int(3), rat.New(1, 3), 47),
	}}
	for _, voices := range [][]Beat{Track(&track, []score.Bar{bar})[0], TrackVoices(&track, []score.Bar{bar})[0][0]} {
		total := rat.Int(0)
		sounding := 0
		for _, beat := range voices {
			total = total.Add(beat.LengthQ)
			if !beat.Rest && !beat.Tied {
				sounding += len(beat.Notes)
			}
		}
		if !total.Equal(bar.LengthQ()) {
			t.Fatalf("beats fill %v of a %v bar", total, bar.LengthQ())
		}
		if sounding != len(track.Notes) {
			t.Fatalf("%d of %d notes written", sounding, len(track.Notes))
		}
	}
}
