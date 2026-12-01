package techdetect

import (
	"context"
	"fmt"
	"sort"
)

const (
	SampleRate   = 22050
	hopSamples   = 256
	windowSize   = 2*SampleRate - hopSamples
	windowFrames = 172
	trimFrames   = 15
	contourBins  = 264
	pitchBins    = 88
	firstPitch   = 21
	binsPerNote  = 3
	Source       = "basic_pitch_0.4.0_contour"
)

type Session interface {
	Run(context.Context, string, []float32, []int64, ...string) ([][]float32, error)
}

type Evidence struct {
	positions []int
	contour   []float32
	onsets    []float32
}

func Predict(ctx context.Context, session Session, mono []float32) (*Evidence, error) {
	if session == nil || len(mono) == 0 {
		return nil, fmt.Errorf("technique detection requires a Basic Pitch session and 22050 Hz mono audio")
	}
	const windowAdvance = windowSize - 2*trimFrames*hopSamples
	const retainedFrames = windowFrames - 2*trimFrames
	capacity := (len(mono) + windowAdvance - 1) / windowAdvance * retainedFrames
	result := &Evidence{
		positions: make([]int, 0, capacity),
		contour:   make([]float32, 0, capacity*contourBins),
		onsets:    make([]float32, 0, capacity*pitchBins),
	}
	window := make([]float32, windowSize)
	for start := 0; start < len(mono); start += windowAdvance {
		clear(window)
		audioStart := start - trimFrames*hopSamples
		copy(window[max(0, -audioStart):], mono[max(0, audioStart):])
		output, err := session.Run(ctx, "serving_default_input_2:0", window,
			[]int64{1, windowSize, 1}, "StatefulPartitionedCall:0", "StatefulPartitionedCall:2")
		if err != nil {
			return nil, fmt.Errorf("read Basic Pitch contour at %.2fs: %w", float64(start)/SampleRate, err)
		}
		if len(output) != 2 || len(output[0]) != windowFrames*contourBins || len(output[1]) != windowFrames*pitchBins {
			return nil, fmt.Errorf("unexpected Basic Pitch contour or onset dimensions")
		}
		for frame := trimFrames; frame < windowFrames-trimFrames; frame++ {
			position := audioStart + frame*hopSamples
			if position >= len(mono) {
				break
			}
			result.positions = append(result.positions, position)
			result.contour = append(result.contour, output[0][frame*contourBins:(frame+1)*contourBins]...)
			result.onsets = append(result.onsets, output[1][frame*pitchBins:(frame+1)*pitchBins]...)
		}
	}
	return result, nil
}

func (evidence *Evidence) frame(at float64) int {
	return sort.Search(len(evidence.positions), func(index int) bool {
		return float64(evidence.positions[index]) >= at*SampleRate
	})
}

func (evidence *Evidence) onset(pitch int, at float64) float64 {
	if pitch < firstPitch || pitch >= firstPitch+pitchBins {
		return 0
	}
	var peak float32
	for frame, end := evidence.frame(at-.025), evidence.frame(at+.045); frame < end; frame++ {
		peak = max(peak, evidence.onsets[frame*pitchBins+pitch-firstPitch])
	}
	return float64(peak)
}
