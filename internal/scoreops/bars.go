package scoreops

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"bandscribe/internal/rat"
	"bandscribe/internal/score"
)

type barOptions struct {
	First         int              `json:"first"`
	Last          int              `json:"last"`
	BPM           float64          `json:"bpm"`
	Numerator     int              `json:"numerator"`
	Denominator   int              `json:"denominator"`
	AtBeat        int              `json:"at_beat"`
	Count         int              `json:"count"`
	Name          string           `json:"name"`
	RepeatStart   bool             `json:"repeat_start"`
	RepeatCount   int              `json:"repeat_count"`
	Endings       score.EndingMask `json:"alternate_endings"`
	SourceFirst   int              `json:"source_first"`
	SourceLast    int              `json:"source_last"`
	TrackID       string           `json:"track_id"`
	Subdivisions  int              `json:"subdivisions"`
}

func init() {
	for _, operation := range []string{
		"set-tempo", "set-meter", "split-bar", "merge-bars", "insert-bars", "delete-bars",
		"set-section", "set-repeat", "clear-bars", "paste-bars", "set-tuplet",
	} {
		register(operation, func(sheet *score.Score, raw json.RawMessage) error {
			var options barOptions
			if err := decodeOptions(raw, &options); err != nil {
				return err
			}
			return editBars(sheet, operation, options)
		})
	}
}

func validMeter(numerator, denominator int) bool {
	return numerator >= 1 && numerator <= 32 && denominator >= 1 && denominator <= 32 &&
		denominator&(denominator-1) == 0
}

func editBars(sheet *score.Score, operation string, options barOptions) error {
	first, last := options.First, options.Last
	if operation == "insert-bars" {
		return insertBars(sheet, options)
	}
	if first < 0 || last < first || last >= len(sheet.Bars) {
		return fmt.Errorf("bar range %d to %d is outside the score", first, last)
	}
	switch operation {
	case "split-bar":
		return splitBar(sheet, options)
	case "merge-bars":
		return mergeBars(sheet, options)
	case "delete-bars":
		if last-first+1 == len(sheet.Bars) {
			return fmt.Errorf("at least one bar must remain")
		}
		replaceBars(sheet, first, last+1, nil)
	case "paste-bars":
		return pasteBars(sheet, options)
	case "set-tuplet":
		return setTuplet(sheet, options)
	case "set-tempo":
		if options.BPM < 20 || options.BPM > 400 {
			return fmt.Errorf("tempo must be between 20 and 400 BPM")
		}
		for index := first; index <= last; index++ {
			bar := &sheet.Bars[index]
			bar.BPM, bar.WrittenTempo = options.BPM, true
		}
	case "set-meter":
		if !validMeter(options.Numerator, options.Denominator) {
			return fmt.Errorf("invalid time signature")
		}
		for index := first; index <= last; index++ {
			bar := &sheet.Bars[index]
			if bar.Numerator == options.Numerator && bar.Denominator == options.Denominator {
				continue
			}
			before := *bar
			bar.Numerator, bar.Denominator = options.Numerator, options.Denominator
			bar.BeatTimes = nil
			bar.WrittenTempo = true
			resizeBarNotes(sheet, index, before, *bar)
		}
		indexBars(sheet)
	case "set-section":
		name := strings.TrimSpace(options.Name)
		for index := first; index <= last; index++ {
			sheet.Bars[index].Section = nil
		}
		if name != "" {
			sheet.Bars[first].Section = &name
		}
	case "set-repeat":
		count := options.RepeatCount
		if count < 0 || count == 1 || count > 127 {
			return fmt.Errorf("repeat count must be zero or between 2 and 127")
		}
		for index := first; index <= last; index++ {
			bar := &sheet.Bars[index]
			bar.RepeatStart = index == first && options.RepeatStart
			bar.RepeatCount = 0
			bar.Endings = options.Endings
		}
		sheet.Bars[last].RepeatCount = count
	case "clear-bars":
		for index := range sheet.Tracks {
			track := &sheet.Tracks[index]
			track.Notes = slices.DeleteFunc(track.Notes, func(note score.Note) bool {
				return first <= note.Bar && note.Bar <= last
			})
			for cell := range track.Grid {
				if first <= cell[0] && cell[0] <= last {
					delete(track.Grid, cell)
				}
			}
		}
	}
	return nil
}

func indexBars(sheet *score.Score) {
	position, beat := rat.Int(0), 0
	for index := range sheet.Bars {
		bar := &sheet.Bars[index]
		bar.Index, bar.StartQ, bar.StartBeat = index, position, beat
		position, beat = bar.EndQ(), beat+bar.Numerator
	}
}

func replaceBars(sheet *score.Score, first, end int, bars []score.Bar) {
	delta := len(bars) - (end - first)
	for index := range sheet.Tracks {
		track := &sheet.Tracks[index]
		track.Notes = slices.DeleteFunc(track.Notes, func(note score.Note) bool {
			return first <= note.Bar && note.Bar < end
		})
		for index := range track.Notes {
			if track.Notes[index].Bar >= end {
				track.Notes[index].Bar += delta
			}
		}
		grid := make(map[[2]int]int, len(track.Grid))
		for cell, subdivisions := range track.Grid {
			if first <= cell[0] && cell[0] < end {
				continue
			}
			if cell[0] >= end {
				cell[0] += delta
			}
			grid[cell] = subdivisions
		}
		track.Grid = grid
	}
	sheet.Bars = slices.Replace(sheet.Bars, first, end, bars...)
	indexBars(sheet)
}

func insertBars(sheet *score.Score, options barOptions) error {
	first, count := options.First, options.Count
	if count == 0 {
		count = 1
	}
	if len(sheet.Bars) == 0 || first < 0 || first > len(sheet.Bars) || count < 1 || count > 128 {
		return fmt.Errorf("invalid insertion position or count")
	}
	neighbor := sheet.Bars[min(first, len(sheet.Bars)-1)]
	numerator, denominator := options.Numerator, options.Denominator
	if numerator == 0 && denominator == 0 {
		numerator, denominator = neighbor.Numerator, neighbor.Denominator
	}
	if !validMeter(numerator, denominator) {
		return fmt.Errorf("invalid time signature")
	}
	anchor := neighbor.StartTime
	if first == len(sheet.Bars) {
		anchor = neighbor.EndTime
	}
	bars := make([]score.Bar, count)
	for index := range bars {
		bars[index] = score.Bar{
			Numerator: numerator, Denominator: denominator, BPM: neighbor.BPM,
			StartTime: anchor, EndTime: anchor, WrittenTempo: true, Confident: true,
		}
	}
	replaceBars(sheet, first, first, bars)
	return nil
}

type barContents struct {
	notes []score.Note
	grid  map[[2]int]int
}

func copyContents(sheet *score.Score, first, end int) []barContents {
	copied := make([]barContents, len(sheet.Tracks))
	for index, track := range sheet.Tracks {
		contents := &copied[index]
		contents.grid = map[[2]int]int{}
		for _, note := range track.Notes {
			if first <= note.Bar && note.Bar < end {
				contents.notes = append(contents.notes, note)
			}
		}
		for cell, subdivisions := range track.Grid {
			if first <= cell[0] && cell[0] < end {
				contents.grid[cell] = subdivisions
			}
		}
	}
	return copied
}

func restoreContents(sheet *score.Score, copied []barContents) {
	for index, contents := range copied {
		track := &sheet.Tracks[index]
		track.Notes = append(track.Notes, contents.notes...)
		slices.SortStableFunc(track.Notes, func(left, right score.Note) int {
			if left.Bar != right.Bar {
				return left.Bar - right.Bar
			}
			return left.PosQ.Cmp(right.PosQ)
		})
		for cell, subdivisions := range contents.grid {
			track.Grid[cell] = subdivisions
		}
	}
}

func splitBar(sheet *score.Score, options barOptions) error {
	first, split := options.First, options.AtBeat
	source := sheet.Bars[first]
	if first != options.Last || split < 1 || split >= source.Numerator {
		return fmt.Errorf("split requires one bar and an interior beat")
	}
	left, right := source, source
	left.Numerator, right.Numerator = split, source.Numerator-split
	left.RepeatCount, right.RepeatStart, right.Section = 0, false, nil
	boundary := source.StartTime + (source.EndTime-source.StartTime)*float64(split)/float64(source.Numerator)
	if len(source.BeatTimes) == source.Numerator+1 {
		boundary = source.BeatTimes[split]
		left.BeatTimes, right.BeatTimes = source.BeatTimes[:split+1], source.BeatTimes[split:]
	}
	left.EndTime, right.StartTime = boundary, boundary
	copied := copyContents(sheet, first, first+1)
	splitQ := left.LengthQ()
	for index := range copied {
		contents := &copied[index]
		for noteIndex := range contents.notes {
			note := &contents.notes[noteIndex]
			if !note.PosQ.Less(splitQ) {
				note.Bar++
				note.PosQ = note.PosQ.Sub(splitQ)
			}
		}
		grid := make(map[[2]int]int, len(contents.grid))
		for cell, subdivisions := range contents.grid {
			if cell[1] >= split {
				cell = [2]int{first + 1, cell[1] - split}
			}
			grid[cell] = subdivisions
		}
		contents.grid = grid
	}
	replaceBars(sheet, first, first+1, []score.Bar{left, right})
	restoreContents(sheet, copied)
	return nil
}

func mergeBars(sheet *score.Score, options barOptions) error {
	first, last := options.First, options.Last
	if first == last {
		return fmt.Errorf("merge requires at least two bars")
	}
	merged := sheet.Bars[first]
	merged.BeatTimes = nil
	merged.WrittenTempo = true
	merged.EndTime = sheet.Bars[last].EndTime
	merged.RepeatCount = sheet.Bars[last].RepeatCount
	for index := first + 1; index <= last; index++ {
		bar := sheet.Bars[index]
		if bar.Denominator != merged.Denominator || bar.RepeatStart || bar.Section != nil ||
			bar.Endings != merged.Endings || (index < last && bar.RepeatCount > 0) ||
			(index == first+1 && sheet.Bars[first].RepeatCount > 0) {
			return fmt.Errorf("merge crosses a meter, section or repeat boundary at bar %d", index+1)
		}
		merged.Numerator += bar.Numerator
	}
	if !validMeter(merged.Numerator, merged.Denominator) {
		return fmt.Errorf("merged time signature exceeds 32 beats")
	}
	copied := copyContents(sheet, first, last+1)
	for index := range copied {
		contents := &copied[index]
		for noteIndex := range contents.notes {
			note := &contents.notes[noteIndex]
			note.PosQ = note.PosQ.Add(sheet.Bars[note.Bar].StartQ.Sub(merged.StartQ))
			note.Bar = first
		}
		grid := make(map[[2]int]int, len(contents.grid))
		for cell, subdivisions := range contents.grid {
			grid[[2]int{first, cell[1] + sheet.Bars[cell[0]].StartBeat - merged.StartBeat}] = subdivisions
		}
		contents.grid = grid
	}
	replaceBars(sheet, first, last+1, []score.Bar{merged})
	restoreContents(sheet, copied)
	return nil
}

func pasteBars(sheet *score.Score, options barOptions) error {
	first, src, last := options.First, options.SourceFirst, options.SourceLast
	if src < 0 || last < src || last >= len(sheet.Bars) || last-src >= len(sheet.Bars)-first {
		return fmt.Errorf("source or destination range is outside the score")
	}
	copied := copyContents(sheet, src, last+1)
	bars := slices.Clone(sheet.Bars[src : last+1])
	for index := range bars {
		target := sheet.Bars[first+index]
		bars[index].StartTime, bars[index].EndTime = target.StartTime, target.EndTime
		bars[index].BeatTimes, bars[index].WrittenTempo = nil, true
	}
	for index := range copied {
		contents := &copied[index]
		for noteIndex := range contents.notes {
			note := &contents.notes[noteIndex]
			note.Bar += first - src
			bar := bars[note.Bar-first]
			alignNote(note, bar)
		}
		grid := make(map[[2]int]int, len(contents.grid))
		for cell, subdivisions := range contents.grid {
			grid[[2]int{cell[0] + first - src, cell[1]}] = subdivisions
		}
		contents.grid = grid
	}
	replaceBars(sheet, first, first+len(bars), bars)
	restoreContents(sheet, copied)
	return nil
}

func resizeBarNotes(sheet *score.Score, index int, before, after score.Bar) {
	ratio := after.LengthQ().Div(before.LengthQ())
	for trackIndex := range sheet.Tracks {
		track := &sheet.Tracks[trackIndex]
		for noteIndex := range track.Notes {
			note := &track.Notes[noteIndex]
			if note.Bar == index {
				note.PosQ, note.DurQ = note.PosQ.Mul(ratio), note.DurQ.Mul(ratio)
			}
		}
		for cell := range track.Grid {
			if cell[0] == index {
				delete(track.Grid, cell)
			}
		}
	}
}

func alignNote(note *score.Note, bar score.Bar) {
	secondsPerQuarter := (bar.EndTime - bar.StartTime) / bar.LengthQ().Float()
	note.Onset = bar.StartTime + note.PosQ.Float()*secondsPerQuarter
	note.Offset = note.Onset + note.DurQ.Float()*secondsPerQuarter
}

func setTuplet(sheet *score.Score, options barOptions) error {
	subdivisions := options.Subdivisions
	if subdivisions != 0 && subdivisions != 3 && subdivisions != 6 {
		return fmt.Errorf("subdivisions must be 0, 3 or 6")
	}
	index := slices.IndexFunc(sheet.Tracks, func(track score.Track) bool { return track.ID == options.TrackID })
	if index < 0 {
		return fmt.Errorf("unknown track %q", options.TrackID)
	}
	track := &sheet.Tracks[index]
	for barIndex := options.First; barIndex <= options.Last; barIndex++ {
		bar := sheet.Bars[barIndex]
		for beat := range bar.Numerator {
			cell := [2]int{barIndex, beat}
			if subdivisions == 0 {
				delete(track.Grid, cell)
			} else {
				track.Grid[cell] = subdivisions
			}
		}
		step := bar.BeatQ().Div(rat.Int(int64(max(2, subdivisions))))
		snap := func(value rat.Q) rat.Q {
			return rat.Int(value.Div(step).RoundHalfEven()).Mul(step)
		}
		for noteIndex := range track.Notes {
			note := &track.Notes[noteIndex]
			if note.Bar != barIndex {
				continue
			}
			end := snap(note.PosQ.Add(note.DurQ))
			note.PosQ = rat.Min(snap(note.PosQ), bar.LengthQ().Sub(step))
			note.DurQ = rat.Min(rat.Max(end.Sub(note.PosQ), step), bar.LengthQ().Sub(note.PosQ))
		}
	}
	return nil
}
