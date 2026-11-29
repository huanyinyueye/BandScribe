package analysis

import (
	"cmp"
	"math"
	"slices"

	"bandscribe/internal/pyfmt"
	"bandscribe/internal/transcription"
)

var (
	majorProfile = [12]float64{6.35, 2.23, 3.48, 2.33, 4.38, 4.09, 2.52, 5.19, 2.39, 3.66, 2.29, 2.88}
	minorProfile = [12]float64{6.33, 2.68, 3.52, 5.38, 2.60, 3.53, 2.54, 4.75, 3.98, 2.69, 3.34, 3.17}
	pitchClasses = [12]string{"C", "C#", "D", "Eb", "E", "F", "F#", "G", "Ab", "A", "Bb", "B"}
	fifths       = [12]int{0, -5, 2, -3, 4, -1, 6, 1, -4, 3, -2, 5}
)

func correlation(histogram, profile [12]float64, tonic int, histogramMean float64) float64 {
	var profileMean float64
	for _, value := range profile {
		profileMean += value / 12
	}
	var cross, histPower, profilePower float64
	for index, value := range histogram {
		left := value - histogramMean
		right := profile[(index-tonic+12)%12] - profileMean
		cross += left * right
		histPower += left * left
		profilePower += right * right
	}
	if histPower == 0 {
		return 0
	}
	return max(-1, min(1, cross/math.Sqrt(histPower)/math.Sqrt(profilePower)))
}

func EstimateKey(notes []transcription.Note) map[string]any {
	var histogram [12]float64
	for _, note := range notes {
		if note.Instrument != "drums" {
			histogram[(note.Pitch%12+12)%12] += max(note.Duration(), 0.05) * note.Confidence
		}
	}
	return EstimateChromaKey(histogram)
}

func EstimateChromaKey(histogram [12]float64) map[string]any {
	var sum float64
	for _, value := range histogram {
		sum += value
	}
	if sum <= 0 {
		return nil
	}
	type candidate struct {
		correlation float64
		tonic       int
		mode        string
	}
	profiles := []struct {
		mode string
		data [12]float64
	}{{"major", majorProfile}, {"minor", minorProfile}}
	candidates := make([]candidate, 0, 24)
	for tonic := range histogram {
		for _, profile := range profiles {
			candidates = append(candidates, candidate{
				correlation(histogram, profile.data, tonic, sum/12), tonic, profile.mode,
			})
		}
	}
	slices.SortFunc(candidates, func(first, second candidate) int {
		return cmp.Or(cmp.Compare(second.correlation, first.correlation),
			cmp.Compare(second.tonic, first.tonic), cmp.Compare(second.mode, first.mode))
	})
	best := candidates[0]
	majorTonic := best.tonic
	if best.mode == "minor" {
		majorTonic = (majorTonic + 3) % 12
	}
	return map[string]any{
		"name": pitchClasses[best.tonic] + " " + best.mode, "tonic": best.tonic,
		"mode": best.mode, "fifths": float64(fifths[majorTonic]),
		"correlation": pyfmt.Round(best.correlation, 3),
		"margin":      pyfmt.Round(best.correlation-candidates[1].correlation, 3),
	}
}
