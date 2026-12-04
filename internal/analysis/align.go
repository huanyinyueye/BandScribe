package analysis

import "math"

// Onset is one note start used to place the beat grid, weighted by how much
// it should count (drum hits and confident notes count more).
type Onset struct {
	Time, Weight float64
}

// maxGridShift bounds AlignToOnsets: a beat tracker's systematic lag is a
// few tens of milliseconds, never a large fraction of a beat.
const maxGridShift = 0.09

// AlignToOnsets moves the whole beat grid by the constant lag that best
// lines it up with the notes. Beat trackers report beats late or early by a
// fixed amount (Beat This! lands about 36 ms after the attacks of
// Neo-Aspect), which makes on-beat notes look early and pushes them onto
// triplet or sixteenth positions when quantised. The lag is the shift that
// maximises the agreement of all onsets with the beat, eighth and sixteenth
// pulses; it is kept within a fifth of a beat and maxGridShift.
func AlignToOnsets(tempo TempoMap, onsets []Onset) (TempoMap, float64) {
	if len(tempo.Beats) < 8 || len(onsets) < 32 {
		return tempo, 0
	}
	period := median(intervals(tempo.Beats))
	limit := min(maxGridShift, period/5)
	score := func(shift float64) float64 {
		var total float64
		for _, onset := range onsets {
			phase := 2 * math.Pi * tempo.TimeToBeat(onset.Time-shift)
			total += onset.Weight * (math.Cos(phase) + 0.6*math.Cos(2*phase) + 0.3*math.Cos(4*phase))
		}
		return total
	}
	best, bestScore := 0.0, score(0)
	for shift := -limit; shift <= limit+1e-9; shift += 0.002 {
		if value := score(shift); value > bestScore {
			best, bestScore = shift, value
		}
	}
	// Ignore a shift the onsets barely prefer: a grid that is already right
	// should not wander by a few milliseconds.
	var weight float64
	for _, onset := range onsets {
		weight += onset.Weight
	}
	if math.Abs(best) < 0.006 || bestScore-score(0) < 0.02*weight {
		return tempo, 0
	}
	shifted := tempo
	shifted.Beats = make([]float64, len(tempo.Beats))
	for index, beat := range tempo.Beats {
		shifted.Beats[index] = beat + best
	}
	shifted.Segments = make([]TempoSegment, len(tempo.Segments))
	for index, segment := range tempo.Segments {
		segment.StartTime += best
		shifted.Segments[index] = segment
	}
	return shifted, best
}
