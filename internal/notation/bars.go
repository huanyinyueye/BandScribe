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
		spans = append(spans, span{end - count, count, firstDenominator, true})
		end -= count
	}
	slices.Reverse(spans)
	for index, bar := range meter.Bars {
		start, count := bar.StartBeat, bar.Numerator
		if index == len(meter.Bars)-1 {
			previous := numerator
			if index > 0 {
				previous = meter.Bars[index-1].Numerator
			}
			if count > max(previous, numerator) {
				for count > previous {
					spans = append(spans, span{start, previous, bar.Denominator, bar.Confident})
					start += previous
					count -= previous
				}
				count = previous
			}
			count = max(count, previous)
		}
		spans = append(spans, span{start, count, bar.Denominator, bar.Confident})
	}
	if len(spans) == 0 {
		spans = append(spans, span{0, numerator, denominator, true})
	}
	lastSpan := spans[len(spans)-1]
	for lastSpan.start+lastSpan.count < endBeat {
		lastSpan.start += lastSpan.count
		lastSpan.confident = true
		spans = append(spans, lastSpan)
	}
	bars := make([]score.Bar, 0, len(spans))
	quarter := rat.Int(0)
	writtenTime := tempo.BeatToTime(float64(spans[0].start))
	for index, current := range spans {
		start := tempo.BeatToTime(float64(current.start))
		end := tempo.BeatToTime(float64(current.start + current.count))
		length := rat.New(int64(current.count*4), int64(current.denominator))
		duration := max(end-writtenTime, 1e-6)
		bpm := 60 * length.Float() / duration
		segmentBPM := tempo.BPMAt((start+end)/2) * 4 / float64(current.denominator)
		if segmentBPM > 0 && math.Abs(writtenTime+60*length.Float()/segmentBPM-end) <= 0.02 {
			bpm = segmentBPM
		}
		bpm = pyfmt.Round(bpm, 2)
		beatTimes := make([]float64, current.count+1)
		for offset := range beatTimes {
			beatTimes[offset] = pyfmt.Round(tempo.BeatToTime(float64(current.start+offset)), 4)
		}
		bars = append(bars, score.Bar{
			Index: index, Numerator: current.count, Denominator: current.denominator, StartBeat: current.start,
			StartQ: quarter, BPM: bpm, StartTime: start, EndTime: end, Confident: current.confident, BeatTimes: beatTimes,
		})
		quarter = quarter.Add(length)
		writtenTime += 60 * length.Float() / bpm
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
