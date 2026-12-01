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
	Confidence  float64 `json:"confidence"`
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
	counts := map[int]int{}
	for index := 1; index < len(indices); index++ {
		gap := indices[index] - indices[index-1]
		if gap >= 2 && gap <= 7 {
			counts[gap]++
		}
	}
	dominant := 4
	for _, candidate := range []int{3, 2, 5, 6, 7} {
		if counts[candidate] > counts[dominant] {
			dominant = candidate
		}
	}
	numerator := dominant
	for start := indices[0]; start < len(beats); {
		index := sort.SearchInts(indices, start)
		hasDownbeat := index < len(indices) && indices[index] == start
		if hasDownbeat && index+3 < len(indices) {
			gap := indices[index+1] - start
			if gap >= 2 && gap <= 7 && (gap%numerator != 0 || gap == dominant) &&
				indices[index+2]-indices[index+1] == gap && indices[index+3]-indices[index+2] == gap {
				numerator = gap
			}
		}
		if count := len(result.Changes); count == 0 || result.Changes[count-1].Numerator != numerator {
			result.Changes = append(result.Changes, MeterChange{len(result.Bars), numerator, 4})
		}
		end := start + numerator
		endTime := lastBeat + float64(end-len(beats)+1)*lastInterval
		if end < len(beats) {
			endTime = beats[end]
		}
		confidence := 0.45
		if hasDownbeat {
			confidence = 0.8
		}
		result.Bars = append(result.Bars, MeterBar{
			Index: len(result.Bars), StartTime: beats[start], EndTime: endTime, StartBeat: start,
			Numerator: numerator, Denominator: 4, Confident: hasDownbeat, Confidence: confidence,
		})
		start = end
	}
	return result
}
