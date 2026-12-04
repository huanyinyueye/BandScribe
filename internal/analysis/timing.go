package analysis

import (
	"math"
	"sort"
)

// AnalyzeTiming resolves missing model pulses before inferring bar boundaries.
func AnalyzeTiming(beats, downbeats []float64) (TempoMap, Meter, error) {
	tempo, err := BuildTempoMap(beats)
	if err != nil {
		return TempoMap{}, Meter{}, err
	}
	if pulse, start, count, fitted := stablePulse(tempo, downbeats); fitted {
		tempo.Beats = make([]float64, count)
		for index := range tempo.Beats {
			tempo.Beats[index] = start + float64(index)*pulse.period
		}
		tempo.GlobalBPM = 60 / pulse.period
		tempo.Segments = []TempoSegment{{StartTime: start, BPM: tempo.GlobalBPM}}
		return tempo, regularMeter(tempo.Beats, downbeats, pulse), nil
	}
	beats = NormalizeBeatLevel(beats)
	if tempo, err = BuildTempoMap(beats); err != nil {
		return TempoMap{}, Meter{}, err
	}
	return tempo, AnalyzeMeter(beats, downbeats, 0.08), nil
}

type fittedPulse struct {
	period, phase, support float64
	numerator, downPhase   int
}

func stablePulse(tempo TempoMap, downbeats []float64) (fittedPulse, float64, int, bool) {
	beats := tempo.Beats
	if len(beats) < 24 || len(downbeats) < 8 {
		return fittedPulse{}, 0, 0, false
	}
	span := beats[len(beats)-1] - beats[0]
	if span < 8 {
		return fittedPulse{}, 0, 0, false
	}
	var best fittedPulse
	for _, octave := range []float64{1, 2, 0.5} {
		base := tempo.GlobalBPM * octave / 60
		if base < 0.75 || base > 4.25 {
			continue
		}
		step := max(0.15/span, base*0.16/4096)
		var frequency float64
		var candidate fittedPulse
		for trial := base * 0.92; trial <= base*1.08; trial += step {
			phase, support := pulseAgreement(beats, trial)
			if support > candidate.support {
				candidate = fittedPulse{period: 1 / trial, phase: phase, support: support}
				frequency = trial
			}
		}
		if candidate.support < 0.82 {
			continue
		}
		for trial := frequency - step; trial <= frequency+step; trial += step / 20 {
			phase, support := pulseAgreement(beats, trial)
			if support > candidate.support {
				candidate = fittedPulse{period: 1 / trial, phase: phase, support: support}
			}
		}
		inferPulseMeter(&candidate, downbeats)
		if candidate.numerator > 0 && candidate.support > best.support+0.01 {
			best = candidate
		}
	}
	if best.numerator == 0 {
		return fittedPulse{}, 0, 0, false
	}
	first := int(math.Round((beats[0] - best.phase) / best.period))
	last := int(math.Round((beats[len(beats)-1] - best.phase) / best.period))
	best.downPhase = positiveMod(best.downPhase-first, best.numerator)
	return best, best.phase + float64(first)*best.period, last - first + 1, true
}

func pulseAgreement(beats []float64, frequency float64) (phase, support float64) {
	var sine, cosine float64
	count := min(384, len(beats))
	for index := range count {
		time := beats[index*(len(beats)-1)/(count-1)]
		sin, cos := math.Sincos(2 * math.Pi * time * frequency)
		sine += sin
		cosine += cos
	}
	return math.Atan2(sine, cosine) / (2 * math.Pi * frequency), math.Hypot(sine, cosine) / float64(count)
}

func positiveMod(index, length int) int {
	return (index%length + length) % length
}

func inferPulseMeter(pulse *fittedPulse, downbeats []float64) {
	best := 0.72
	var indices []int
	for _, time := range downbeats {
		beat := (time - pulse.phase) / pulse.period
		nearest := math.Round(beat)
		if math.Abs(beat-nearest) <= 0.19 {
			indices = append(indices, int(nearest))
		}
	}
	for _, numerator := range []int{4, 3, 5, 7, 6, 2} {
		counts := make([]int, numerator)
		for _, index := range indices {
			counts[positiveMod(index, numerator)]++
		}
		for phase, count := range counts {
			support := float64(count) / float64(len(downbeats))
			if support >= best+0.04 {
				pulse.numerator, pulse.downPhase = numerator, phase
				best = support
			}
		}
	}
	if pulse.numerator > 0 {
		pulse.support = min(pulse.support, best)
	}
}

func regularMeter(beats, downbeats []float64, pulse fittedPulse) Meter {
	numerator := pulse.numerator
	meter := Meter{
		PickupBeats: pulse.downPhase,
		Changes:     []MeterChange{{Numerator: numerator, Denominator: 4}},
	}
	for start := pulse.downPhase; start < len(beats); start += numerator {
		time := beats[start]
		end := time + float64(numerator)*pulse.period
		near := sort.SearchFloat64s(downbeats, time-0.065)
		confidence := pulse.support * 0.7
		if near < len(downbeats) && math.Abs(downbeats[near]-time) <= 0.065 {
			confidence = pulse.support
		}
		meter.Bars = append(meter.Bars, MeterBar{
			Index: len(meter.Bars), StartTime: time, EndTime: end, StartBeat: start, Numerator: numerator,
			Denominator: 4, Confident: confidence >= 0.8, Confidence: confidence,
		})
	}
	return meter
}
