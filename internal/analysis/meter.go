package analysis

import (
	"math"
	"sort"
)

type MeterBar struct {
	Index       int     `json:"index"`
	StartTime   float64 `json:"start_time"`
	EndTime     float64 `json:"end_time"`
	StartBeat   int     `json:"start_beat"`
	Numerator   int     `json:"numerator"`
	Denominator int     `json:"denominator"`
	Confident   bool    `json:"confident"`
}

type MeterChange struct {
	BarIndex    int `json:"bar_index"`
	Numerator   int `json:"numerator"`
	Denominator int `json:"denominator"`
}

type Meter struct {
	Bars        []MeterBar    `json:"bars"`
	Changes     []MeterChange `json:"changes"`
	PickupBeats int           `json:"pickup_beats"`
}

func (meter Meter) Dominant() (int, int) {
	type signature struct{ numerator, denominator int }
	counts := make(map[signature]int)
	best := signature{4, 4}
	for _, bar := range meter.Bars {
		counts[signature{bar.Numerator, bar.Denominator}]++
	}
	for current, count := range counts {
		if count > counts[best] ||
			(count == counts[best] && (current.numerator < best.numerator ||
				(current.numerator == best.numerator && current.denominator < best.denominator))) {
			best = current
		}
	}
	return best.numerator, best.denominator
}

func AnalyzeMeter(beats, downbeats []float64, tolerance float64) Meter {
	result := Meter{Bars: []MeterBar{}, Changes: []MeterChange{}, PickupBeats: len(beats)}
	if len(beats) == 0 {
		return result
	}
	var indices []int
	for _, downbeat := range downbeats {
		index := sort.SearchFloat64s(beats, downbeat)
		if index == len(beats) ||
			(index > 0 && downbeat-beats[index-1] <= beats[index]-downbeat) {
			index--
		}
		if math.Abs(beats[index]-downbeat) <= tolerance &&
			(len(indices) == 0 || index > indices[len(indices)-1]) {
			indices = append(indices, index)
		}
	}
	if len(indices) == 0 {
		return result
	}
	result.PickupBeats = indices[0]
	lastBeat := beats[len(beats)-1]
	lastInterval := 0.5
	if len(beats) > 1 {
		lastInterval = lastBeat - beats[len(beats)-2]
	}
	for index, start := range indices {
		end, endTime := len(beats), lastBeat+lastInterval
		if index+1 < len(indices) {
			end = indices[index+1]
			endTime = beats[end]
		}
		denominator := 4
		window := beats[max(0, start-6):min(len(beats), end+7)]
		if len(window) > 1 && 60/median(intervals(window)) >= 200 {
			denominator = 8
		}
		result.Bars = append(result.Bars, MeterBar{index, beats[start], endTime, start, end - start,
			denominator, true})
		bar := result.Bars[index]
		if count := len(result.Changes); count == 0 ||
			result.Changes[count-1].Numerator != bar.Numerator ||
			result.Changes[count-1].Denominator != bar.Denominator {
			result.Changes = append(result.Changes, MeterChange{index, bar.Numerator, bar.Denominator})
		}
	}
	for index := 1; index+1 < len(result.Bars); index++ {
		left, middle, right := result.Bars[index-1], &result.Bars[index], result.Bars[index+1]
		middle.Confident = left.Numerator != right.Numerator || left.Numerator == middle.Numerator
	}
	return result
}
