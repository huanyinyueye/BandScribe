package analysis

import (
	"encoding/json"
	"os"
	"testing"
)

// Regression: Beat This! followed "Trust in you" at half, double and dotted
// levels in places, and the tempo map wrote ♩=272 and ♩=353 marks next to
// ♩=97. The second half is slowed by 10% here so the single-pulse fit is
// rejected and the tempo-map path runs; only that real change may remain.
func TestTempoMapKeepsOneBeatLevel(t *testing.T) {
	data, err := os.ReadFile("testdata/trust_in_you_beats.json")
	if err != nil {
		t.Fatal(err)
	}
	var input struct{ Beats, Downbeats []float64 }
	if err := json.Unmarshal(data, &input); err != nil {
		t.Fatal(err)
	}
	warp := func(times []float64) {
		for index, time := range times {
			if time > 120 {
				times[index] = 120 + (time-120)*1.1
			}
		}
	}
	warp(input.Beats)
	warp(input.Downbeats)
	tempo, meter, err := AnalyzeTiming(input.Beats, input.Downbeats)
	if err != nil {
		t.Fatal(err)
	}
	if len(tempo.Segments) != 2 {
		t.Errorf("tempo segments = %+v, want the one real change", tempo.Segments)
	}
	for _, segment := range tempo.Segments {
		if segment.BPM < 160 || segment.BPM > 200 {
			t.Errorf("tempo mark ♩=%.1f at %.1fs is off the song's beat level", segment.BPM, segment.StartTime)
		}
	}
	for _, bar := range meter.Bars {
		if bar.Numerator != 4 {
			t.Errorf("bar %d is %d/4, want 4/4 throughout", bar.Index, bar.Numerator)
			break
		}
	}
}
