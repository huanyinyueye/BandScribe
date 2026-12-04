package notation

import (
	"cmp"
	"maps"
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

var quarterGrids = []subdivision{{2, 0}, {4, 0}, {3, 0}, {6, 0}, {8, 0}}
var eighthGrids = []subdivision{{2, 0}, {3, 0}, {4, 0}}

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

// earlyMargin is how far before a beat (in beats) a note still counts as
// that beat's: a note played slightly ahead of the beat belongs to it, not
// to the end of the previous one, where it would ask for a fine grid.
const earlyMargin = 0.1

func locate(bars []score.Bar, beat float64) location {
	last := bars[len(bars)-1]
	beat = min(max(beat, float64(bars[0].StartBeat)), float64(last.StartBeat+last.Numerator)-1e-9)
	anchor := min(beat+earlyMargin, float64(last.StartBeat+last.Numerator)-1e-9)
	barIndex := max(0, sort.Search(len(bars), func(index int) bool {
		return float64(bars[index].StartBeat) > anchor
	})-1)
	bar := bars[barIndex]
	cell := min(bar.Numerator-1, int(math.Floor(anchor-float64(bar.StartBeat))))
	return location{barIndex, cell, beat - float64(bar.StartBeat) - float64(cell)}
}

func snap(bars []score.Bar, position location, grid map[[2]int]int) rat.Q {
	bar := bars[position.bar]
	steps, exists := grid[position.cell()]
	if !exists {
		steps = DefaultGrid(bar.Denominator)
	}
	// A note played just ahead of its beat (negative fraction) is that beat.
	ticks := max(0, pyfmt.RoundInt(position.fraction*float64(steps)))
	return bar.StartQ.Add(rat.Int(int64(position.beat)).Add(rat.New(ticks, int64(steps))).Mul(bar.BeatQ()))
}

// Timing noise bounds, in beats, and the cost model of a grid choice.
const (
	minJitterBeats   = 0.05
	maxJitterBeats   = 0.15
	outlierCost      = 3.0 // a note more than 2.5 sigma off costs no more
	gridPriorRounds  = 5
	onBeatTolerance  = 0.06
	chordSpread      = 0.03
	offGridBeats     = 0.15
	offGridScale     = 0.6
	neighbourBonus   = 1.2
	penaltyPriorGain = 20.0
)

// binaryPrior is the pseudo-count of each beat subdivision before a song is
// heard: pop and rock beats split in two and four far more often than in
// three, so a few noisy onsets near a third of a beat do not make triplets.
var binaryPrior = map[int]float64{2: 8, 4: 6, 8: 1, 3: 1.5, 6: 0.5}

// GridPriors is the learned share of each beat subdivision (steps per beat),
// per time-signature denominator.
type GridPriors map[int]map[int]float64

// GridSample is one track's notes for LearnGridPriors with how much they
// count: drums and guitar mark the subdivision far more reliably than a
// vocal line.
type GridSample struct {
	Notes  []transcription.Note
	Weight float64
}

type gridCell struct {
	fractions []float64
	sigma     float64
	weight    float64
	offBeat   bool
}

func cellsOf(bars []score.Bar, locations []location, weight float64) ([][2]int, map[[2]int]*gridCell) {
	sigma := jitter(locations)
	cells := make(map[[2]int]*gridCell)
	var order [][2]int
	for _, position := range locations {
		key := position.cell()
		current, exists := cells[key]
		if !exists {
			current = &gridCell{sigma: sigma, weight: weight}
			cells[key] = current
			order = append(order, key)
		}
		// The notes of a chord are one rhythmic event: count it once.
		if !slices.ContainsFunc(current.fractions, func(other float64) bool {
			return math.Abs(other-position.fraction) < chordSpread
		}) {
			current.fractions = append(current.fractions, position.fraction)
		}
		if math.Abs(position.fraction) > onBeatTolerance && math.Abs(position.fraction-1) > onBeatTolerance {
			current.offBeat = true
		}
	}
	slices.SortFunc(order, func(first, second [2]int) int {
		return cmp.Or(cmp.Compare(first[0], second[0]), cmp.Compare(first[1], second[1]))
	})
	return order, cells
}

// jitter is a track's onset timing noise in beats: the robust spread of the
// notes that sit near a beat.
func jitter(locations []location) float64 {
	var near []float64
	for _, position := range locations {
		if math.Abs(position.fraction) < 0.2 {
			near = append(near, math.Abs(position.fraction))
		}
	}
	if len(near) < 16 {
		return 0.08
	}
	slices.Sort(near)
	return min(maxJitterBeats, max(minJitterBeats, 1.4826*near[len(near)/2]))
}

func (cell *gridCell) logLikelihood(steps int) float64 {
	var total float64
	for _, fraction := range cell.fractions {
		distance := (fraction - math.RoundToEven(fraction*float64(steps))/float64(steps)) / cell.sigma
		total -= min(outlierCost, distance*distance/2) + math.Log(float64(steps))
	}
	return total
}

// scores of every option for one beat: Gaussian timing noise around the
// nearest grid line, log(steps) because a finer grid can explain more
// positions (Occam), and the learned prior of that subdivision.
func (cell *gridCell) scores(options []subdivision, prior map[int]float64) map[int]float64 {
	scores := make(map[int]float64, len(options))
	for _, option := range options {
		share := prior[option.steps]
		if share <= 0 {
			share = 1e-3
		}
		scores[option.steps] = cell.logLikelihood(option.steps) + math.Log(share) - penaltyPriorGain*option.penalty
	}
	return scores
}

func bestOf(options []subdivision, scores map[int]float64) int {
	choice, top := 0, math.Inf(-1)
	for _, option := range options {
		if score := scores[option.steps]; score > top+1e-12 {
			choice, top = option.steps, score
		}
	}
	return choice
}

// LearnGridPriors learns, for the whole song, how often beats split in two,
// three, four, six or eight, by a few EM rounds over the beats that hold an
// off-beat note. A straight-eighths song then stops writing sextuplets for
// early notes, while a shuffle learns to prefer triplets.
func LearnGridPriors(samples []GridSample, bars []score.Bar, tempo analysis.TempoMap) GridPriors {
	priors := GridPriors{}
	type weighted struct {
		cell        *gridCell
		denominator int
	}
	var all []weighted
	for _, sample := range samples {
		if len(sample.Notes) == 0 || sample.Weight <= 0 {
			continue
		}
		locations := make([]location, len(sample.Notes))
		for index, note := range sample.Notes {
			locations[index] = locate(bars, tempo.TimeToBeat(note.Onset))
		}
		order, cells := cellsOf(bars, locations, sample.Weight)
		for _, key := range order {
			if cells[key].offBeat {
				all = append(all, weighted{cells[key], bars[key[0]].Denominator})
			}
		}
	}
	for _, bar := range bars {
		if _, exists := priors[bar.Denominator]; !exists {
			priors[bar.Denominator] = startingPrior(gridsFor(bar.Denominator))
		}
	}
	for range gridPriorRounds {
		counts := map[int]map[int]float64{}
		for _, item := range all {
			options := gridsFor(item.denominator)
			scores := item.cell.scores(options, priors[item.denominator])
			top := math.Inf(-1)
			for _, option := range options {
				top = max(top, scores[option.steps])
			}
			var total float64
			for _, option := range options {
				total += math.Exp(scores[option.steps] - top)
			}
			if counts[item.denominator] == nil {
				counts[item.denominator] = map[int]float64{}
			}
			for _, option := range options {
				counts[item.denominator][option.steps] += item.cell.weight * math.Exp(scores[option.steps]-top) / total
			}
		}
		for denominator := range priors {
			options := gridsFor(denominator)
			var sum float64
			for _, option := range options {
				sum += counts[denominator][option.steps] + binaryPrior[option.steps]
			}
			for _, option := range options {
				priors[denominator][option.steps] = (counts[denominator][option.steps] + binaryPrior[option.steps]) / sum
			}
		}
	}
	return priors
}

func startingPrior(options []subdivision) map[int]float64 {
	prior := map[int]float64{}
	var sum float64
	for _, option := range options {
		sum += binaryPrior[option.steps]
	}
	for _, option := range options {
		prior[option.steps] = binaryPrior[option.steps] / sum
	}
	return prior
}

// chooseGrids picks one subdivision per beat from the options a track
// allows, under the song's learned priors.
func chooseGrids(bars []score.Bar, locations []location, gridsFor func(int) []subdivision, priors GridPriors) map[[2]int]int {
	order, cells := cellsOf(bars, locations, 1)
	scores := make([]map[int]float64, len(order))
	choice := make([]int, len(order))
	optionsAt := make([][]subdivision, len(order))
	for index, key := range order {
		denominator := bars[key[0]].Denominator
		prior := priors[denominator]
		if prior == nil {
			prior = startingPrior(gridsFor(denominator))
		}
		optionsAt[index] = gridsFor(denominator)
		scores[index] = cells[key].scores(optionsAt[index], prior)
		choice[index] = bestOf(optionsAt[index], scores[index])
	}
	// Triplets and sixteenths come in runs: a beat whose neighbours use a
	// subdivision gets a bonus for it, so one noisy beat inside a run is not
	// flattened to eighths (and one odd beat in a straight run stays odd
	// only when its own notes insist).
	grid := make(map[[2]int]int, len(cells))
	for index, key := range order {
		adjusted := maps.Clone(scores[index])
		for _, neighbour := range []int{index - 1, index + 1} {
			if neighbour < 0 || neighbour >= len(order) || !adjacent(order[neighbour], key, bars) {
				continue
			}
			if steps := choice[neighbour]; steps != 2 {
				if _, allowed := adjusted[steps]; allowed {
					adjusted[steps] += neighbourBonus
				}
			}
		}
		grid[key] = bestOf(optionsAt[index], adjusted)
	}
	return grid
}

// adjacent reports whether two beat cells follow each other.
func adjacent(first, second [2]int, bars []score.Bar) bool {
	a := bars[first[0]].StartBeat + first[1]
	b := bars[second[0]].StartBeat + second[1]
	return a-b == 1 || b-a == 1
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
	return QuantizeWith(notes, bars, tempo, drums, lowConfidence, Preference{}, nil)
}

// QuantizeWith is Quantize restricted to the grids a per-instrument
// preference allows.
func QuantizeWith(notes []transcription.Note, bars []score.Bar, tempo analysis.TempoMap,
	drums bool, lowConfidence float64, preference Preference, priors GridPriors) ([]score.Note, map[[2]int]int, QuantizeStats) {
	locations := make([]location, len(notes))
	for index, note := range notes {
		locations[index] = locate(bars, tempo.TimeToBeat(note.Onset))
	}
	grid := chooseGrids(bars, locations, preference.grids, priors)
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
		confidence, flags := input.Confidence, input.Flags
		written := float64(gridBar.StartBeat) + start.Sub(gridBar.StartQ).Div(gridBar.BeatQ()).Float()
		if math.Abs(written-tempo.TimeToBeat(input.Onset)) > offGridBeats {
			// Between the lines of the chosen grid: the rhythm is a guess.
			// Such notes were right 6-43% of the time on the reference songs.
			confidence *= offGridScale
			flags = append(slices.Clone(flags), "off-grid")
		}
		note := score.Note{
			Bar: bar, PosQ: start.Sub(bars[bar].StartQ), DurQ: duration,
			Pitch: input.Pitch, Velocity: input.Velocity, Conf: confidence,
			LowConf: confidence < lowConfidence, Sources: input.Sources, String: input.String,
			Fret: input.Fret, Flags: flags, Onset: input.Onset, Offset: input.Offset,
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
		gridTime := tempo.BeatToTime(written)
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
