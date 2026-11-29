package infer

import (
	"context"
	"fmt"
	"math"

	"bandscribe/internal/transcription"
)

func (session *Session) ADTOF(ctx context.Context, mono []float32) ([]transcription.Note, error) {
	samples := make([]float32, len(mono))
	for index, sample := range mono {
		samples[index] = min(1, max(-1, sample))
	}
	output, err := session.Run(ctx, "waveform", samples, []int64{1, int64(len(samples))}, "activations")
	if err != nil {
		return nil, err
	}
	classes := [...]struct {
		pitch     int
		threshold float64
	}{{36, 0.22}, {38, 0.24}, {47, 0.32}, {42, 0.22}, {49, 0.30}}
	activations := output[0]
	if len(activations)%len(classes) != 0 {
		return nil, fmt.Errorf("unexpected ADTOF output dimensions")
	}
	count := len(activations) / len(classes)
	notes := []transcription.Note{}
	for column, class := range classes {
		first := len(notes)
		for frame := range count {
			sample := func(index int) float32 { return activations[index*len(classes)+column] }
			act := sample(frame)
			peak := act
			for index := max(0, frame-2); index < min(count, frame+2); index++ {
				peak = max(peak, sample(index))
			}
			start, end := max(0, frame-10), min(count, frame+2)
			var sum float32
			for index := start; index < end; index++ {
				sum += sample(index)
			}
			if act != peak || float64(act) < float64(sum/float32(end-start))+class.threshold {
				continue
			}
			onset := float64(frame) / 100
			conf := float64(min(1, max(0, act)))
			note := transcription.Note{
				Onset: onset, Offset: onset + 0.05, Pitch: class.pitch, Confidence: conf,
				Velocity: min(127, max(30, int(math.RoundToEven(40+87*conf)))),
				Sources:  []string{"adtof"}, Instrument: "drums", Flags: []string{},
			}
			if len(notes) > first && onset-notes[len(notes)-1].Onset <= 0.02 {
				if act > float32(notes[len(notes)-1].Confidence) {
					notes[len(notes)-1] = note
				}
				continue
			}
			notes = append(notes, note)
		}
	}
	transcription.Sort(notes)
	return notes, nil
}
