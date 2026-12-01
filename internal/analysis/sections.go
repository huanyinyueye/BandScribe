package analysis

import (
	"cmp"
	"fmt"
	"math"
	"slices"
)

type Section struct {
	Name       string   `json:"name"`
	StartBar   int      `json:"start_bar"`
	StartTime  float64  `json:"start_time"`
	Confidence *float64 `json:"confidence,omitempty"`
}

func cosineFeatures(features [][]float64) [][]float64 {
	normalized := make([][]float64, len(features))
	for index, row := range features {
		var squared float64
		for _, value := range row {
			squared += value * value
		}
		divisor := math.Sqrt(squared) + 1e-8
		normalized[index] = make([]float64, len(row))
		for column, value := range row {
			normalized[index][column] = value / divisor
		}
	}
	return normalized
}

func meanSimilarity(before, after [][]float64) float64 {
	var sum float64
	for _, first := range before {
		for _, second := range after {
			var dot float64
			for index, value := range first {
				dot += value * second[index]
			}
			sum += dot
		}
	}
	return sum / float64(len(before)*len(after))
}

func FindSections(features [][]float64, bars []MeterBar) []Section {
	sections := make([]Section, 0)
	if len(bars) == 0 {
		return sections
	}
	starts := []int{0}
	normalized := cosineFeatures(features)
	novelty := make([]float64, len(normalized))
	for index := range novelty {
		before := normalized[max(0, index-4):index]
		after := normalized[index:min(len(normalized), index+4)]
		if len(before) >= 2 && len(after) >= 2 {
			novelty[index] = (meanSimilarity(before, before)+meanSimilarity(after, after))/2 -
				meanSimilarity(before, after)
		}
	}
	if len(novelty) > 0 {
		var sum float64
		for _, value := range novelty {
			sum += value
		}
		mean := sum / float64(len(novelty))
		var variance float64
		order := make([]int, len(novelty))
		for index, value := range novelty {
			order[index] = index
			variance += (value - mean) * (value - mean)
		}
		threshold := max(0, mean+math.Sqrt(variance/float64(len(novelty))))
		slices.SortFunc(order, func(first, second int) int {
			return cmp.Or(cmp.Compare(novelty[second], novelty[first]), cmp.Compare(second, first))
		})
		for _, index := range order {
			if novelty[index] <= threshold {
				break
			}
			nearStart := slices.ContainsFunc(starts, func(start int) bool {
				return index-start < 4 && start-index < 4
			})
			if !nearStart && len(bars)-index >= 4 {
				starts = append(starts, index)
			}
		}
	}
	slices.Sort(starts)
	for index, start := range starts {
		section := Section{Name: fmt.Sprintf("Section %d", index+1), StartBar: start, StartTime: bars[start].StartTime}
		if index > 0 {
			section.Confidence = new(math.Min(1, novelty[start]/2))
		}
		sections = append(sections, section)
	}
	return sections
}
