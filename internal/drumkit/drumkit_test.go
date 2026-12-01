package drumkit

import (
	"testing"

	"bandscribe/internal/layout"
	"bandscribe/internal/rat"
	"bandscribe/internal/score"
)

// Regression: bar 191 of a transcribed 5/4 song had a kick and snare snapped forward from a
// triplet beat onto a straight beat with a 1/3 length; the hands voice came out 3/8 long and
// the GP5 export refused the overfull bar.
func TestVoicedFillsBarsAfterTripletSnap(t *testing.T) {
	bars := []score.Bar{{Index: 0, Numerator: 5, Denominator: 4, StartQ: rat.Int(0)}}
	hit := func(pitch int, pos, dur rat.Q) score.Note {
		return score.Note{Bar: 0, PosQ: pos, DurQ: dur, Pitch: pitch, Velocity: 90, Conf: 1}
	}
	track := &score.Track{ID: "drums", Kind: "drums", Grid: map[[2]int]int{{0, 1}: 3, {0, 2}: 4}, Notes: []score.Note{
		hit(38, rat.New(4, 3), rat.New(1, 3)),
		hit(36, rat.Int(2), rat.New(1, 3)),
		hit(38, rat.Int(2), rat.New(1, 3)),
		hit(38, rat.New(5, 2), rat.New(1, 4)),
		hit(36, rat.New(11, 4), rat.New(1, 4)),
	}}
	voiced := Voiced(track, bars)
	if voiced.Notes[1].Voice != 2 || voiced.Notes[2].Voice != 1 {
		t.Fatalf("kick should be voice 2 and snare voice 1, got %d and %d", voiced.Notes[1].Voice, voiced.Notes[2].Voice)
	}
	for voice, beats := range layout.TrackVoices(voiced, bars)[0] {
		length := rat.Int(0)
		for _, beat := range beats {
			length = length.Add(beat.LengthQ)
		}
		if len(beats) > 0 && !length.Equal(bars[0].LengthQ()) {
			t.Errorf("voice %d lasts %v quarters, want %v", voice+1, length, bars[0].LengthQ())
		}
	}
	if err := layout.CheckEditedTiming(voiced, bars, layout.TrackVoices(voiced, bars)); err != nil {
		t.Error(err)
	}
}
