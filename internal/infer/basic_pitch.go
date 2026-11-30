package infer

import (
	"context"
	"fmt"
	"math"
	"sort"

	"bandscribe/internal/transcription"
)

const (
	basicRate       = 22050
	basicHop        = 256
	basicWindow     = basicRate*2 - basicHop
	basicTrim       = 15
	basicWindowHop  = basicWindow - 2*basicTrim*basicHop
	basicFrames     = 2 * (basicRate / basicHop)
	basicFirstPitch = 21
	basicBins       = 88
	basicGap        = 11
)

var basicRanges = map[string][2]int{
	"guitar": {26, 88}, "bass": {19, 72}, "piano": {21, 108},
	"vocals": {36, 96}, "other": {12, 120},
}

func (session *Session) BasicPitch(ctx context.Context, samples []float32, length int, family string) ([]transcription.Note, error) {
	if family == "drums" || len(samples) > length || length < 1 {
		return nil, fmt.Errorf("invalid Basic Pitch input for %s", family)
	}
	pitchRange, ok := basicRanges[family]
	if !ok {
		family = "other"
		pitchRange = basicRanges[family]
	}
	lead := basicTrim * basicHop
	padded := make([]float32, lead+length+basicWindow)
	copy(padded[lead:], samples)
	framesPerWindow := basicFrames - 2*basicTrim
	totalFrames := length * (basicRate / basicHop) / basicRate
	frames := make([]float32, 0, totalFrames*basicBins)
	onsets := make([]float32, 0, totalFrames*basicBins)
	for start := 0; start < lead+length && len(frames) < cap(frames); start += basicWindowHop {
		output, err := session.Run(ctx, "serving_default_input_2:0", padded[start:start+basicWindow],
			[]int64{1, basicWindow, 1}, "StatefulPartitionedCall:1", "StatefulPartitionedCall:2")
		if err != nil {
			return nil, err
		}
		if len(output[0]) != basicFrames*basicBins || len(output[1]) != basicFrames*basicBins {
			return nil, fmt.Errorf("unexpected Basic Pitch output dimensions")
		}
		begin := basicTrim * basicBins
		end := begin + min(framesPerWindow*basicBins, cap(frames)-len(frames))
		frames = append(frames, output[0][begin:end]...)
		onsets = append(onsets, output[1][begin:end]...)
	}
	return decodeBasicPitch(ctx, frames, onsets, family, pitchRange)
}

func basicFrameTime(frame int) float64 {
	const correction = float64(basicHop) / basicRate * (basicFrames - float64(basicWindow)/basicHop)
	return float64(frame*basicHop)/basicRate - float64(frame/basicFrames)*(correction+0.0018)
}

func decodeBasicPitch(ctx context.Context, frames, onsets []float32, family string, pitches [2]int) ([]transcription.Note, error) {
	notes := []transcription.Note{}
	count := len(frames) / basicBins
	if count < 3 {
		return notes, nil
	}
	const onsetThreshold = 0.5
	const frameThreshold = 0.3
	const minFrames = 5
	cutoff := min(basicBins, int(math.RoundToEven(float64(pitches[1]-basicFirstPitch)+0.5)))
	var peakRise, peakOnset float64
	rise := func(index int) float64 {
		amp := float64(frames[index])
		return max(0, min(amp-float64(frames[index-basicBins]), amp-float64(frames[index-2*basicBins])))
	}
	for frame := range count {
		for pitch := range cutoff {
			index := frame*basicBins + pitch
			peakOnset = max(peakOnset, float64(onsets[index]))
			if frame >= 2 {
				peakRise = max(peakRise, rise(index))
			}
		}
	}
	onset := func(index int) float64 {
		value := float64(onsets[index])
		if peakRise > 0 && index >= 2*basicBins {
			return max(value, peakOnset*rise(index)/peakRise)
		}
		return value
	}
	energy := append([]float32(nil), frames...)
	clearNeighbours := func(frame, pitch int) {
		base := frame * basicBins
		clear(energy[base+max(0, pitch-1) : base+min(basicBins, pitch+2)])
	}
	emit := func(start, end, pitch int) {
		midi := pitch + basicFirstPitch
		if midi < pitches[0] || midi > pitches[1] {
			return
		}
		var sum float32
		for frame := start; frame < end; frame++ {
			sum += frames[frame*basicBins+pitch]
		}
		conf := float64(min(1, max(0, sum/float32(end-start))))
		notes = append(notes, transcription.Note{
			Onset: basicFrameTime(start), Offset: basicFrameTime(end), Pitch: midi,
			Velocity: min(127, max(1, int(math.RoundToEven(conf*127)))), Confidence: conf,
			Sources: []string{"basic_pitch"}, Instrument: family, Flags: []string{},
		})
	}
	for start := count - 2; start > 0; start-- {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for pitch := cutoff - 1; pitch >= 0; pitch-- {
			index := start*basicBins + pitch
			value := onset(index)
			if value < onsetThreshold || value <= onset(index-basicBins) || value <= onset(index+basicBins) {
				continue
			}
			end, gap := start+1, 0
			for end < count-1 && gap < basicGap {
				if float64(energy[end*basicBins+pitch]) < frameThreshold {
					gap++
				} else {
					gap = 0
				}
				end++
			}
			end -= gap
			if end-start > minFrames {
				for frame := start; frame < end; frame++ {
					clearNeighbours(frame, pitch)
				}
				emit(start, end, pitch)
			}
		}
	}
	candidates := make([]int, 0)
	for index, value := range energy {
		if index%basicBins < cutoff && float64(value) > frameThreshold {
			candidates = append(candidates, index)
		}
	}
	sort.SliceStable(candidates, func(first, second int) bool {
		return energy[candidates[first]] > energy[candidates[second]]
	})
	for _, index := range candidates {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if float64(energy[index]) <= frameThreshold {
			continue
		}
		centre, pitch := index/basicBins, index%basicBins
		energy[index] = 0
		ends := [2]int{}
		for side, direction := range [2]int{1, -1} {
			cursor, gap := centre+direction, 0
			for cursor > 0 && cursor < count-1 && gap < basicGap {
				if float64(energy[cursor*basicBins+pitch]) < frameThreshold {
					gap++
				} else {
					gap = 0
				}
				clearNeighbours(cursor, pitch)
				cursor += direction
			}
			ends[side] = cursor - direction*(1+gap)
		}
		if end, start := ends[0], ends[1]; end-start > minFrames {
			emit(start, end, pitch)
		}
	}
	transcription.Sort(notes)
	return notes, nil
}
