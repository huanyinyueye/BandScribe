package infer

import (
	"context"
	"fmt"
	"math"
	"sort"

	"bandscribe/internal/transcription"
)

const (
	DettatoSampleRate = 16000
	dettatoHopSeconds = 0.02
	dettatoWindow     = 128000
	dettatoFrames     = 400
	dettatoKeys       = 88
	dettatoFirstPitch = 21
	dettatoChannels   = 6
	dettatoVoice1On   = 0.25
	dettatoVoice2On   = 0.30
	dettatoOffThresh  = 0.30
	dettatoFrThresh   = 0.40
	dettatoOnNMS      = 3
	dettatoMinDur     = 0.02
	dettatoOffMin     = 2
)

func (session *Session) Dettato(ctx context.Context, samples []float32, family string, hopFrac float64) ([]transcription.Note, error) {
	if family == "drums" || len(samples) == 0 {
		return nil, fmt.Errorf("invalid Dettato input for %s", family)
	}
	if hopFrac <= 0 || hopFrac > 1 {
		hopFrac = 0.25
	}
	lowPitch, highPitch := transcription.FamilyRange(family)
	if _, known := dettatoFamilies[family]; !known {
		family = "other"
		lowPitch, highPitch = transcription.FamilyRange(family)
	}
	sampleCount := len(samples)
	totalFrames := int(math.Ceil(float64(sampleCount) / DettatoSampleRate / dettatoHopSeconds))
	if totalFrames < 1 {
		return []transcription.Note{}, nil
	}
	step := max(1, int(math.Round(float64(dettatoWindow)*hopFrac)))
	pad := dettatoWindow / 2
	padFrames := int(math.Round(float64(pad) / DettatoSampleRate / dettatoHopSeconds))
	padded := make([]float32, pad+sampleCount+pad+dettatoWindow)
	copy(padded[pad:], samples)

	hann := make([]float32, dettatoFrames)
	for index := range hann {
		angle := 2 * math.Pi * float64(index+1) / float64(dettatoFrames+1)
		hann[index] = float32(0.5 * (1 - math.Cos(angle)))
	}

	planeSize := totalFrames * dettatoKeys
	accum := make([]float32, dettatoChannels*planeSize)
	weightSum := make([]float32, totalFrames)
	windowPlane := dettatoFrames * dettatoKeys
	expectedLen := dettatoChannels * windowPlane

	for start := 0; start < sampleCount+pad; start += step {
		output, err := session.Run(ctx, "audio", padded[start:start+dettatoWindow],
			[]int64{1, dettatoWindow}, "maps")
		if err != nil {
			return nil, err
		}
		maps := output[0]
		if len(maps) != expectedLen {
			return nil, fmt.Errorf("unexpected Dettato output dimensions: got %d, want %d", len(maps), expectedLen)
		}
		globalStart := int(math.Round(float64(start)/DettatoSampleRate/dettatoHopSeconds)) - padFrames
		begin := max(0, globalStart)
		end := min(totalFrames, globalStart+dettatoFrames)
		if end <= begin {
			continue
		}
		for frame := begin; frame < end; frame++ {
			localFrame := frame - globalStart
			weight := hann[localFrame]
			weightSum[frame] += weight
			for channel := range dettatoChannels {
				dstOffset := channel*planeSize + frame*dettatoKeys
				srcOffset := channel*windowPlane + localFrame*dettatoKeys
				dstRow := accum[dstOffset : dstOffset+dettatoKeys]
				srcRow := maps[srcOffset : srcOffset+dettatoKeys]
				for key := range dettatoKeys {
					dstRow[key] += srcRow[key] * weight
				}
			}
		}
	}

	for frame := range totalFrames {
		denom := weightSum[frame]
		if denom < 1e-6 {
			denom = 1e-6
		}
		inv := 1 / denom
		for channel := range dettatoChannels {
			rowOffset := channel*planeSize + frame*dettatoKeys
			row := accum[rowOffset : rowOffset+dettatoKeys]
			for key := range dettatoKeys {
				row[key] *= inv
			}
		}
	}

	notes := decodeDettatoVoice(ctx,
		accum[0*planeSize:1*planeSize], accum[1*planeSize:2*planeSize], accum[2*planeSize:3*planeSize],
		totalFrames, dettatoVoice1On, family, lowPitch, highPitch)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	notes = append(notes, decodeDettatoVoice(ctx,
		accum[3*planeSize:4*planeSize], accum[4*planeSize:5*planeSize], accum[5*planeSize:6*planeSize],
		totalFrames, dettatoVoice2On, family, lowPitch, highPitch)...)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	transcription.Sort(notes)
	return notes, nil
}

var dettatoFamilies = map[string]struct{}{
	"guitar": {}, "bass": {}, "piano": {}, "vocals": {}, "other": {},
}

func dettatoRefine(plane []float32, totalFrames, frame, key int) float64 {
	center := float64(plane[frame*dettatoKeys+key])
	left := center
	if frame > 0 {
		left = float64(plane[(frame-1)*dettatoKeys+key])
	}
	right := center
	if frame+1 < totalFrames {
		right = float64(plane[(frame+1)*dettatoKeys+key])
	}
	denom := 2 * (center - min(left, right))
	if denom <= 1e-6 {
		return 0
	}
	return min(0.5, max(-0.5, (right-left)/denom))
}

func dettatoIsPeak(plane []float32, totalFrames, frame, key int, threshold float32) bool {
	value := plane[frame*dettatoKeys+key]
	if value < threshold {
		return false
	}
	left := float32(-1)
	if frame > 0 {
		left = plane[(frame-1)*dettatoKeys+key]
	}
	right := float32(-1)
	if frame+1 < totalFrames {
		right = plane[(frame+1)*dettatoKeys+key]
	}
	return value > left && value >= right
}

func decodeDettatoVoice(ctx context.Context, onPlane, framePlane, offPlane []float32,
	totalFrames int, onsetThreshold float32, family string, lowPitch, highPitch int) []transcription.Note {
	notes := []transcription.Note{}
	for key := range dettatoKeys {
		if ctx.Err() != nil {
			return nil
		}
		midi := dettatoFirstPitch + key
		if midi < lowPitch || midi > highPitch {
			continue
		}
		var onsets []int
		for frame := range totalFrames {
			if dettatoIsPeak(onPlane, totalFrames, frame, key, onsetThreshold) {
				onsets = append(onsets, frame)
			}
		}
		if len(onsets) == 0 {
			continue
		}
		if dettatoOnNMS > 0 && len(onsets) > 1 {
			order := make([]int, len(onsets))
			for idx := range order {
				order[idx] = idx
			}
			sort.SliceStable(order, func(first, second int) bool {
				return onPlane[onsets[order[first]]*dettatoKeys+key] > onPlane[onsets[order[second]]*dettatoKeys+key]
			})
			keep := make([]bool, len(onsets))
			for idx := range keep {
				keep[idx] = true
			}
			for _, candidate := range order {
				if !keep[candidate] {
					continue
				}
				anchor := onsets[candidate]
				for other := range onsets {
					if other != candidate && absInt(onsets[other]-anchor) <= dettatoOnNMS {
						keep[other] = false
					}
				}
			}
			filtered := onsets[:0]
			for idx, frame := range onsets {
				if keep[idx] {
					filtered = append(filtered, frame)
				}
			}
			onsets = filtered
		}
		var offsets []int
		var lowRuns []int
		for frame := range totalFrames {
			if dettatoIsPeak(offPlane, totalFrames, frame, key, dettatoOffThresh) {
				offsets = append(offsets, frame)
			}
			if framePlane[frame*dettatoKeys+key] < dettatoFrThresh &&
				(frame+1 >= totalFrames || framePlane[(frame+1)*dettatoKeys+key] < dettatoFrThresh) {
				lowRuns = append(lowRuns, frame)
			}
		}
		for idx, startFrame := range onsets {
			startPos := float64(startFrame) + dettatoRefine(onPlane, totalFrames, startFrame, key)
			nextOnset := totalFrames
			if idx+1 < len(onsets) {
				nextOnset = onsets[idx+1]
			}
			lowIdx := sort.SearchInts(lowRuns, startFrame+1)
			endFrame := totalFrames
			if lowIdx < len(lowRuns) {
				endFrame = lowRuns[lowIdx]
			}
			offIdx := sort.SearchInts(offsets, startFrame+dettatoOffMin)
			endOff := totalFrames
			if offIdx < len(offsets) {
				endOff = offsets[offIdx]
			}
			var endPos float64
			if endOff < totalFrames && endOff <= min(endFrame, nextOnset) {
				endPos = float64(endOff) + dettatoRefine(offPlane, totalFrames, endOff, key)
			} else if endFrame <= nextOnset {
				endPos = float64(endFrame) - 0.5
			} else {
				endPos = float64(nextOnset)
				if nextOnset < totalFrames {
					endPos += dettatoRefine(onPlane, totalFrames, nextOnset, key)
				}
			}
			onsetSeconds := max(0, startPos*dettatoHopSeconds)
			offsetSeconds := max(endPos*dettatoHopSeconds, onsetSeconds+dettatoMinDur)
			peakFrame := min(totalFrames-1, max(0, int(math.Round(startPos))))
			conf := float64(min(1, max(0, onPlane[peakFrame*dettatoKeys+key])))
			notes = append(notes, transcription.Note{
				Onset:      onsetSeconds,
				Offset:     offsetSeconds,
				Pitch:      midi,
				Velocity:   min(127, max(1, int(math.RoundToEven(conf*127)))),
				Confidence: conf,
				Sources:    []string{"dettato"},
				Instrument: family,
				Flags:      []string{},
			})
		}
	}
	return notes
}

func absInt(value int) int {
	if value < 0 {
		return -value
	}
	return value
}
