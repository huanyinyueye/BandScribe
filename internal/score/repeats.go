package score

import (
	"fmt"
	"slices"
)

func NormalizeSinglePassRepeat(bars []Bar) ([]Bar, error) {
	closing := slices.IndexFunc(bars, func(bar Bar) bool { return bar.RepeatCount == 1 })
	if closing < 0 {
		return bars, nil
	}
	hasOpening := false
	for index, bar := range bars {
		if bar.Endings != 0 {
			return nil, fmt.Errorf("bar %d: cannot export a single-pass repeat with alternate endings (ending at bar %d)", closing+1, index+1)
		}
		if index != closing && bar.RepeatCount != 0 || bar.RepeatStart && (hasOpening || index > closing) {
			return nil, fmt.Errorf("bar %d: cannot export a single-pass repeat combined with other repeat markers (bar %d)", closing+1, index+1)
		}
		hasOpening = hasOpening || bar.RepeatStart
	}

	normalized := slices.Clone(bars)
	for index := range normalized {
		normalized[index].RepeatStart = false
	}
	normalized[closing].RepeatCount = 0
	return normalized, nil
}
