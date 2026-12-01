package analysis

import (
	"fmt"
	"math"
	"slices"
	"sort"

	"bandscribe/internal/pyfmt"
)

type TempoSegment struct {
	StartTime float64 `json:"start_time"`
	StartBeat int     `json:"start_beat"`
	BPM       float64 `json:"bpm"`
}

type TempoMap struct {
	Beats     []float64
	Segments  []TempoSegment
	GlobalBPM float64
}

func (tempo TempoMap) BPMAt(seconds float64) float64 {
	if len(tempo.Segments) == 0 {
		return tempo.GlobalBPM
	}
	index := sort.Search(len(tempo.Segments), func(index int) bool {
		return tempo.Segments[index].StartTime > seconds
	})
	return tempo.Segments[max(0, index-1)].BPM
}

func (tempo TempoMap) fallback() (origin, period float64) {
	period = 0.5
	if tempo.GlobalBPM > 0 {
		period = 60 / tempo.GlobalBPM
	}
	if len(tempo.Beats) > 0 {
		origin = tempo.Beats[0]
	}
	return origin, period
}

func (tempo TempoMap) TimeToBeat(seconds float64) float64 {
	beats := tempo.Beats
	if len(beats) < 2 {
		origin, period := tempo.fallback()
		return (seconds - origin) / period
	}
	last := len(beats) - 1
	if seconds > beats[last] {
		return float64(last) + (seconds-beats[last])/(beats[last]-beats[last-1])
	}
	index := sort.SearchFloat64s(beats, seconds)
	if beats[index] == seconds {
		return float64(index)
	}
	left := max(index-1, 0)
	delta := beats[left+1] - beats[left]
	if index == 0 {
		return (seconds - beats[0]) / delta
	}
	return float64(left) + (1/delta)*(seconds-beats[left])
}

func (tempo TempoMap) BeatToTime(beat float64) float64 {
	beats := tempo.Beats
	if len(beats) < 2 {
		origin, period := tempo.fallback()
		return origin + beat*period
	}
	last := len(beats) - 1
	if beat < 0 {
		return beats[0] + beat*(beats[1]-beats[0])
	}
	if beat > float64(last) {
		return beats[last] + (beat-float64(last))*(beats[last]-beats[last-1])
	}
	index := int(beat)
	if beat == float64(index) {
		return beats[index]
	}
	return beats[index] + (beat-float64(index))*(beats[index+1]-beats[index])
}

func median(values []float64) float64 {
	ordered := slices.Clone(values)
	slices.Sort(ordered)
	middle := len(ordered) / 2
	if len(ordered)%2 == 0 {
		return (ordered[middle-1] + ordered[middle]) / 2
	}
	return ordered[middle]
}

func intervals(beats []float64) []float64 {
	out := make([]float64, len(beats)-1)
	for index := range out {
		out[index] = beats[index+1] - beats[index]
	}
	return out
}

func BuildTempoMap(beats []float64) (TempoMap, error) {
	tempo := TempoMap{Beats: beats, Segments: []TempoSegment{}}
	if len(beats) < 2 {
		return tempo, nil
	}
	gaps := intervals(beats)
	for _, gap := range gaps {
		if gap <= 0 {
			return TempoMap{}, fmt.Errorf("beats must be strictly increasing")
		}
	}
	tempo.GlobalBPM = pyfmt.Round(60/median(gaps), 2)
	half := (min(13, len(gaps)) - 1) / 2
	window := make([]float64, half*2+1)
	local := make([]float64, len(gaps))
	for index := range gaps {
		for offset := -half; offset <= half; offset++ {
			window[offset+half] = gaps[min(max(index+offset, 0), len(gaps)-1)]
		}
		local[index] = 60 / median(window)
	}
	bounds := []int{0}
	segmentStart, run, direction := 0, 0, 0
	const changeRatio = 0.06
	for index, bpm := range local {
		reference := median(local[segmentStart:max(segmentStart+1, index-run)])
		deviation := (bpm - reference) / reference
		current := 0
		if math.Abs(deviation) > changeRatio {
			current = int(math.Copysign(1, deviation))
		}
		if current == 0 || current != direction {
			run, direction = 0, current
		}
		if current != 0 {
			run++
		}
		if run >= 12 {
			segmentStart = index - run + 1
			if segmentStart >= 12 {
				bounds = append(bounds, segmentStart)
			}
			run, direction = 0, 0
		}
	}
	bounds = append(bounds, len(gaps))
	for index, start := range bounds[:len(bounds)-1] {
		bpm := 60 / median(gaps[start:bounds[index+1]])
		if count := len(tempo.Segments); count > 0 {
			previous := tempo.Segments[count-1].BPM
			if math.Abs(bpm-previous)/previous <= changeRatio {
				continue
			}
		}
		tempo.Segments = append(tempo.Segments, TempoSegment{beats[start], start, pyfmt.Round(bpm, 2)})
	}
	return tempo, nil
}
