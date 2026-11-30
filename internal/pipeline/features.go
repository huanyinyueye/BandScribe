package pipeline

import (
	"math"

	"bandscribe/internal/analysis"
	"bandscribe/internal/audio"
	"bandscribe/internal/transcription"
)

func sectionFeatures(chroma, mel []float32, rate, hop int, bars []analysis.MeterBar) [][]float64 {
	const chromaBins, melBins = 12, 8
	frames := len(chroma) / chromaBins
	result := make([][]float64, len(bars))
	for index, bar := range bars {
		first := min(frames, max(0, int(bar.StartTime*float64(rate)/float64(hop))))
		last := min(frames, max(first+1, int(bar.EndTime*float64(rate)/float64(hop))))
		features := make([]float64, chromaBins+melBins)
		for bin := range features {
			var sum float32
			for frame := first; frame < last; frame++ {
				if bin < chromaBins {
					sum += chroma[bin*frames+frame]
				} else {
					sum += float32(math.Log1p(float64(mel[(bin-chromaBins)*frames+frame] * 100)))
				}
			}
			if last > first {
				features[bin] = float64(sum / float32(last-first))
			}
		}
		result[index] = features
	}
	for bin := range chromaBins + melBins {
		mean, variance := 0.0, 0.0
		for _, features := range result {
			mean += features[bin]
		}
		mean /= float64(len(result))
		for _, features := range result {
			delta := features[bin] - mean
			variance += delta * delta
		}
		scale := math.Sqrt(variance/float64(len(result))) + 1e-8
		for _, features := range result {
			features[bin] = (features[bin] - mean) / scale
		}
	}
	return result
}

func averagePower(samples []float32) float64 {
	var power float64
	for _, sample := range samples {
		value := float64(sample)
		power += value * value
	}
	return power / float64(max(1, len(samples)))
}

func decibels(power float64) float64 {
	return 10 * math.Log10(max(power, 1e-20))
}

func analyzeStems(stems map[string]audio.Samples, mix audio.Samples) map[string]transcription.Activity {
	mixDB := decibels(averagePower(mix.Data))
	activity := make(map[string]transcription.Activity, len(stems))
	for name, stem := range stems {
		size := max(1, int(transcription.ActivityWindow*float64(stem.Rate))) * stem.Channels
		status := transcription.Activity{Name: name, RMSDB: decibels(averagePower(stem.Data))}
		status.RelativeDB = status.RMSDB - mixDB
		for start := 0; start < len(stem.Data); start += size {
			active := averagePower(stem.Data[start:min(start+size, len(stem.Data))]) > 1e-5
			status.Active = append(status.Active, active)
			if active {
				status.ActiveSeconds += transcription.ActivityWindow
			}
		}
		if len(status.Active) > 0 {
			status.ActiveFraction = status.ActiveSeconds / transcription.ActivityWindow / float64(len(status.Active))
		}
		status.Present = status.ActiveSeconds >= 2 && status.RelativeDB >= -40
		activity[name] = status
	}
	return activity
}
