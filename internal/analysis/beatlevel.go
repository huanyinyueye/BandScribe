package analysis

import "math"

// Bounds of a beat period that is still the song's beat level, as a ratio
// to the reference period. Outside them the tracker followed another metric
// level (half time, double time, dotted) for a while.
const (
	levelLow      = 0.8
	levelHigh     = 1.25
	levelWindow   = 4  // gaps on each side of the local median
	anchorReach   = 16 // gaps on each side that give the neighbouring period
	singleMissing = 1.7
	slipTolerance = 0.15
	dottedSeconds = 12.0
)

// NormalizeBeatLevel keeps the beats on one metric level. Beat trackers
// switch to half or double time (or a dotted pulse) in intros, breakdowns
// and fills, which the score showed as tempo marks such as ♩=272 or ♩=750
// next to ♩=96. A stretch whose local period leaves [0.8, 1.25] of the
// song's period is re-spaced evenly between the beats around it at the
// neighbouring period; a single gap of about two beats gets its missing
// beat back and a beat that splits one gap in two is dropped. Gradual and
// moderate tempo changes stay as they are.
func NormalizeBeatLevel(beats []float64) []float64 {
	if len(beats) < 2*levelWindow+4 {
		return beats
	}
	beats = repairSingles(beats)
	gaps := intervals(beats)
	reference := median(gaps)
	local := make([]float64, len(gaps))
	window := make([]float64, 0, 2*levelWindow+1)
	for index := range gaps {
		window = window[:0]
		for offset := -levelWindow; offset <= levelWindow; offset++ {
			window = append(window, gaps[min(max(index+offset, 0), len(gaps)-1)])
		}
		local[index] = median(window)
	}
	normal := make([]bool, len(gaps))
	for index, value := range local {
		ratio := value / reference
		normal[index] = ratio >= levelLow && ratio <= levelHigh
	}
	out := []float64{beats[0]}
	for index := 0; index < len(gaps); {
		if normal[index] {
			out = append(out, beats[index+1])
			index++
			continue
		}
		end := index
		for end < len(gaps) && !normal[end] {
			end++
		}
		// Gaps index..end-1 are off level: beats index..end bound them.
		period := neighbourPeriod(gaps, normal, index, end, reference)
		span := beats[end] - beats[index]
		if !levelSlip(median(gaps[index:end])/period, span) {
			// Not a known metric-level slip: a real tempo change, keep it.
			out = append(out, beats[index+1:end+1]...)
			index = end
			continue
		}
		count := max(1, int(math.Round(span/period)))
		for step := 1; step <= count; step++ {
			out = append(out, beats[index]+span*float64(step)/float64(count))
		}
		index = end
	}
	return out
}

// levelSlip reports whether a stretch whose beat period is ratio times its
// neighbours' is the tracker on another metric level: half or double time
// anywhere, a dotted pulse (3:2) only for a short stretch such as an intro
// or a fill, where a real tempo change of that size is unlikely.
func levelSlip(ratio, seconds float64) bool {
	near := func(target float64) bool { return math.Abs(ratio/target-1) <= slipTolerance }
	if near(2) || near(0.5) {
		return true
	}
	return seconds <= dottedSeconds && (near(1.5) || near(2.0/3))
}

func neighbourPeriod(gaps []float64, normal []bool, start, end int, reference float64) float64 {
	var around []float64
	for index := max(0, start-anchorReach); index < start; index++ {
		if normal[index] {
			around = append(around, gaps[index])
		}
	}
	for index := end; index < min(len(gaps), end+anchorReach); index++ {
		if normal[index] {
			around = append(around, gaps[index])
		}
	}
	if len(around) == 0 {
		return reference
	}
	return median(around)
}

// repairSingles fills one missed beat (a gap of about two periods between
// normal gaps) and drops one spurious beat (two short gaps that add up to
// one period).
func repairSingles(beats []float64) []float64 {
	gaps := intervals(beats)
	out := []float64{beats[0]}
	for index := 0; index < len(gaps); index++ {
		local := localMedian(gaps, index)
		ratio := gaps[index] / local
		switch {
		case ratio >= singleMissing && ratio <= 2.3:
			out = append(out, beats[index]+gaps[index]/2, beats[index+1])
		case index+1 < len(gaps) && ratio < 0.7 && gaps[index+1]/local < 0.7 &&
			math.Abs((gaps[index]+gaps[index+1])/local-1) < 0.2:
			out = append(out, beats[index+2])
			index++
		default:
			out = append(out, beats[index+1])
		}
	}
	return out
}

func localMedian(gaps []float64, index int) float64 {
	window := make([]float64, 0, 2*levelWindow+1)
	for offset := -levelWindow; offset <= levelWindow; offset++ {
		window = append(window, gaps[min(max(index+offset, 0), len(gaps)-1)])
	}
	return median(window)
}
