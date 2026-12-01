package notation

import (
	"cmp"
	"math"
	"slices"
	"sort"

	"bandscribe/internal/analysis"
	"bandscribe/internal/pyfmt"
	"bandscribe/internal/rat"
	"bandscribe/internal/score"
	"bandscribe/internal/transcription"
)

type subdivision struct {
	steps   int
	penalty float64
}

var quarterGrids = []subdivision{{4, 0}, {3, 0.015}, {6, 0.03}, {8, 0.035}}
var eighthGrids = []subdivision{{2, 0}, {3, 0.02}, {4, 0.03}}

func DefaultGrid(denominator int) int {
	if denominator >= 8 {
		return 2
	}
	return 4
}

func gridsFor(denominator int) []subdivision {
	switch denominator {
	case 4:
		return quarterGrids
	case 8:
		return eighthGrids
	default:
		return []subdivision{{DefaultGrid(denominator), 0}}
	}
}

type QuantizeStats struct {
	NotesIn           int     `json:"notes_in"`
	NotesOut          int     `json:"notes_out"`
	DuplicatesRemoved int     `json:"duplicates_removed"`
	MeanShiftMS       float64 `json:"mean_shift_ms"`
	MaxShiftMS        float64 `json:"max_shift_ms"`
}

type location struct {
	bar, beat int
	fraction  float64
}

func (position location) cell() [2]int {
	return [2]int{position.bar, position.beat}
}

func locate(bars []score.Bar, beat float64) location {
	last := bars[len(bars)-1]
	beat = min(max(beat, float64(bars[0].StartBeat)), float64(last.StartBeat+last.Numerator)-1e-9)
	barIndex := max(0, sort.Search(len(bars), func(index int) bool {
		return float64(bars[index].StartBeat) > beat
	})-1)
	bar := bars[barIndex]
	relative := beat - float64(bar.StartBeat)
	cell := min(bar.Numerator-1, int(math.Floor(relative)))
	return location{barIndex, cell, relative - float64(cell)}
}

func snap(bars []score.Bar, position location, grid map[[2]int]int) rat.Q {
	bar := bars[position.bar]
	steps, exists := grid[position.cell()]
	if !exists {
		steps = DefaultGrid(bar.Denominator)
	}
	ticks := pyfmt.RoundInt(position.fraction * float64(steps))
	return bar.StartQ.Add(rat.Int(int64(position.beat)).Add(rat.New(ticks, int64(steps))).Mul(bar.BeatQ()))
}

func chooseGrids(bars []score.Bar, locations []location, gridsFor func(int) []subdivision) map[[2]int]int {
	cells := make(map[[2]int][]float64)
	for _, position := range locations {
		cell := position.cell()
		cells[cell] = append(cells[cell], position.fraction)
	}
	grid := make(map[[2]int]int, len(cells))
	for cell, fractions := range cells {
		best := math.Inf(1)
		for _, option := range gridsFor(bars[cell[0]].Denominator) {
			steps := float64(option.steps)
			var cost float64
			for _, fraction := range fractions {
				cost += math.Abs(fraction - math.RoundToEven(fraction*steps)/steps)
			}
			cost += option.penalty * float64(len(fractions))
			if cost < best-1e-12 {
				grid[cell], best = option.steps, cost
			}
		}
	}
	return grid
}

func sumShifts(shifts []float64) float64 {
	if len(shifts) < 8 {
		var sum float64
		for _, shift := range shifts {
			sum += shift
		}
		return sum
	}
	aligned := len(shifts) &^ 7
	if len(shifts) > 128 {
		middle := (len(shifts) / 2) &^ 7
		return sumShifts(shifts[:middle]) + sumShifts(shifts[middle:])
	}
	var partial [8]float64
	copy(partial[:], shifts[:8])
	for index, shift := range shifts[8:aligned] {
		partial[index%8] += shift
	}
	sum := ((partial[0] + partial[1]) + (partial[2] + partial[3])) +
		((partial[4] + partial[5]) + (partial[6] + partial[7]))
	for _, shift := range shifts[aligned:] {
		sum += shift
	}
	return sum
}

func Quantize(notes []transcription.Note, bars []score.Bar, tempo analysis.TempoMap,
	drums bool, lowConfidence float64) ([]score.Note, map[[2]int]int, QuantizeStats) {
	return QuantizeWith(notes, bars, tempo, drums, lowConfidence, Preference{})
}

// QuantizeWith is Quantize restricted to the grids a per-instrument
// preference allows.
func QuantizeWith(notes []transcription.Note, bars []score.Bar, tempo analysis.TempoMap,
	drums bool, lowConfidence float64, preference Preference) ([]score.Note, map[[2]int]int, QuantizeStats) {
	locations := make([]location, len(notes))
	for index, note := range notes {
		locations[index] = locate(bars, tempo.TimeToBeat(note.Onset))
	}
	grid := chooseGrids(bars, locations, preference.grids)
	out := make([]score.Note, 0, len(notes))
	stats := QuantizeStats{NotesIn: len(notes)}
	if len(notes) == 0 {
		return out, grid, stats
	}
	type noteKey struct {
		bar       int
		pos       rat.Q
		pitchSlot int
	}
	slots := make(map[noteKey]int)
	shifts := make([]float64, 0, len(notes))
	end := bars[len(bars)-1].EndQ()
	for index, input := range notes {
		position := locations[index]
		gridBar := bars[position.bar]
		start := snap(bars, position, grid)
		unit := gridBar.BeatQ().Div(rat.Int(int64(grid[position.cell()])))
		if start.Cmp(end) >= 0 {
			start = end.Sub(unit)
		}
		duration := unit
		if !drums {
			stop := snap(bars, locate(bars, tempo.TimeToBeat(input.Offset)), grid)
			duration = rat.Max(stop.Sub(start), unit)
		}
		duration = rat.Min(duration, end.Sub(start))
		bar := max(0, sort.Search(len(bars), func(index int) bool {
			return bars[index].StartQ.Cmp(start) > 0
		})-1)
		note := score.Note{
			Bar: bar, PosQ: start.Sub(bars[bar].StartQ), DurQ: duration,
			Pitch: input.Pitch, Velocity: input.Velocity, Conf: input.Confidence,
			LowConf: input.Confidence < lowConfidence, Sources: input.Sources, String: input.String,
			Fret: input.Fret, Flags: input.Flags, Onset: input.Onset, Offset: input.Offset,
		}
		key := noteKey{bar, note.PosQ, note.Pitch}
		if note.String != nil {
			key.pitchSlot = *note.String
		}
		if slot, found := slots[key]; found {
			stats.DuplicatesRemoved++
			if out[slot].Conf >= note.Conf {
				continue
			}
			out[slot] = note
		} else {
			slots[key] = len(out)
			out = append(out, note)
		}
		gridTime := tempo.BeatToTime(float64(gridBar.StartBeat) + start.Sub(gridBar.StartQ).Div(gridBar.BeatQ()).Float())
		shifts = append(shifts, math.Abs(gridTime-input.Onset)*1000)
	}
	slices.SortStableFunc(out, func(first, second score.Note) int {
		return cmp.Or(cmp.Compare(first.Bar, second.Bar), first.PosQ.Cmp(second.PosQ),
			cmp.Compare(first.Pitch, second.Pitch))
	})
	stats.NotesOut = len(out)
	if len(shifts) > 0 {
		stats.MaxShiftMS = slices.Max(shifts)
		stats.MeanShiftMS = sumShifts(shifts) / float64(len(shifts))
	}
	return out, grid, stats
}
