package infer

import (
	"context"
	"fmt"
	"math"
	"slices"
	"sort"
)

const (
	beatMelBins   = 128
	beatChunkSize = 1500
	beatBorder    = 6
	beatChunkHop  = beatChunkSize - 2*beatBorder
)

func (session *Session) BeatThis(ctx context.Context, spectrogram []float32) ([]float64, []float64, error) {
	frames := len(spectrogram) / beatMelBins
	if frames == 0 || len(spectrogram)%beatMelBins != 0 {
		return nil, nil, fmt.Errorf("invalid Beat This! spectrogram")
	}
	starts := make([]int, 0, 1+frames/beatChunkHop)
	for start := -beatBorder; start < frames-beatBorder; start += beatChunkHop {
		starts = append(starts, start)
	}
	if len(starts) > 1 {
		starts[len(starts)-1] = frames - (beatChunkSize - beatBorder)
	}
	beat, downbeat := make([]float32, frames), make([]float32, frames)
	for index := len(starts) - 1; index >= 0; index-- {
		start := starts[index]
		from, to := max(0, start), min(frames, start+beatChunkSize)
		left := from - start
		right := max(0, min(beatBorder, start+beatChunkSize-frames))
		width := to - from + left + right
		chunk := make([]float32, width*beatMelBins)
		copy(chunk[left*beatMelBins:], spectrogram[from*beatMelBins:to*beatMelBins])
		output, err := session.Run(ctx, "spect", chunk, []int64{1, int64(width), beatMelBins}, "beat", "downbeat")
		if err != nil {
			return nil, nil, err
		}
		if len(output[0]) != width || len(output[1]) != width {
			return nil, nil, fmt.Errorf("unexpected Beat This! output dimensions")
		}
		copy(beat[start+beatBorder:], output[0][beatBorder:width-beatBorder])
		copy(downbeat[start+beatBorder:], output[1][beatBorder:width-beatBorder])
	}
	beats, downbeats := beatPeaks(beat), beatPeaks(downbeat)
	if len(beats) != 0 {
		for index, downbeat := range downbeats {
			pick := sort.SearchFloat64s(beats, downbeat)
			if pick == len(beats) || (pick > 0 && math.Abs(beats[pick-1]-downbeat) <= math.Abs(beats[pick]-downbeat)) {
				pick--
			}
			downbeats[index] = beats[pick]
		}
		downbeats = slices.Compact(downbeats)
	}
	return beats, downbeats, nil
}

func beatPeaks(logits []float32) []float64 {
	const fps = 50
	times := []float64{}
	mean, count := 0.0, 0
	for frame, value := range logits {
		if value <= 0 || slices.Max(logits[max(0, frame-3):min(len(logits), frame+4)]) != value {
			continue
		}
		if count != 0 && float64(frame)-mean <= 1 {
			count++
			mean += (float64(frame) - mean) / float64(count)
		} else {
			if count != 0 {
				times = append(times, mean/fps)
			}
			mean, count = float64(frame), 1
		}
	}
	if count != 0 {
		times = append(times, mean/fps)
	}
	return times
}
