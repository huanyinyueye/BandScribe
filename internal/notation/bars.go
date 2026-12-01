package notation

import (
	"math"
	"slices"

	"bandscribe/internal/analysis"
	"bandscribe/internal/pyfmt"
	"bandscribe/internal/rat"
	"bandscribe/internal/score"
)

type span struct {
	start       int
	count       int
	denominator int
	confident   bool
	confidence  float64
}

func BuildBars(tempo analysis.TempoMap, meter analysis.Meter, first, last float64, sections []analysis.Section) []score.Bar {
	numerator, denominator := meter.Dominant()
	beginBeat, endBeat := 0, numerator
	if len(tempo.Beats) > 0 {
		beginBeat = min(0, int(math.Floor(tempo.TimeToBeat(first))))
		endBeat = max(1, int(math.Ceil(tempo.TimeToBeat(last)+1e-6)))
	}
	firstDownbeat, firstDenominator := 0, denominator
	if len(meter.Bars) > 0 {
		firstDownbeat, firstDenominator = meter.Bars[0].StartBeat, meter.Bars[0].Denominator
	}
	var spans []span
	for end := firstDownbeat; end > beginBeat; {
		count := min(numerator, end-beginBeat)
		spans = append(spans, span{end - count, count, firstDenominator, true, 0.5})
		end -= count
	}
	slices.Reverse(spans)
	for _, bar := range meter.Bars {
		spans = append(spans, span{bar.StartBeat, bar.Numerator, bar.Denominator, bar.Confident, bar.Confidence})
	}
	if len(spans) == 0 {
		spans = append(spans, span{0, numerator, denominator, false, 0.25})
	}
	lastSpan := spans[len(spans)-1]
	for lastSpan.start+lastSpan.count < endBeat {
		lastSpan.start += lastSpan.count
		lastSpan.confident, lastSpan.confidence = false, 0.25
		spans = append(spans, lastSpan)
	}
	bars := make([]score.Bar, 0, len(spans))
	quarter := rat.Int(0)
	for index, current := range spans {
		start := tempo.BeatToTime(float64(current.start))
		end := tempo.BeatToTime(float64(current.start + current.count))
		length := rat.New(int64(current.count*4), int64(current.denominator))
		bpm := tempo.BPMAt((start+end)/2) * 4 / float64(current.denominator)
		if bpm <= 0 {
			bpm = 120
		}
		bpm = pyfmt.Round(bpm, 2)
		beatTimes := make([]float64, current.count+1)
		for offset := range beatTimes {
			beatTimes[offset] = pyfmt.Round(tempo.BeatToTime(float64(current.start+offset)), 4)
		}
		bars = append(bars, score.Bar{
			Index: index, Numerator: current.count, Denominator: current.denominator, StartBeat: current.start,
			StartQ: quarter, BPM: bpm, StartTime: start, EndTime: end, Confident: current.confident,
			Confidence: new(current.confidence), BeatTimes: beatTimes, WrittenTempo: true,
		})
		quarter = quarter.Add(length)
	}
	for _, section := range sections {
		best := 0
		for index := 1; index < len(bars); index++ {
			if math.Abs(bars[index].StartTime-section.StartTime) < math.Abs(bars[best].StartTime-section.StartTime) {
				best = index
			}
		}
		bars[best].Section = new(section.Name)
	}
	return bars
}
