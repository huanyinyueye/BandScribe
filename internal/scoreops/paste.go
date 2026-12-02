package scoreops

import (
	"encoding/json"
	"fmt"
	"slices"

	"bandscribe/internal/score"
)

// paste-track-bars copies the notes of a bar range in one track over the bars
// starting at `first` in a track of the same kind (Guitar Pro's copy and paste
// of a selection). The bars themselves (meter, tempo) stay as they are: notes
// that no longer fit a shorter bar are cut at its end or left out.
type trackPaste struct {
	TrackID       string `json:"track_id"`
	SourceTrackID string `json:"source_track_id"`
	SourceFirst   int    `json:"source_first"`
	SourceLast    int    `json:"source_last"`
	First         int    `json:"first"`
}

func init() {
	register("paste-track-bars", func(sheet *score.Score, raw json.RawMessage) error {
		var options trackPaste
		if err := decodeOptions(raw, &options); err != nil {
			return err
		}
		return pasteTrackBars(sheet, options)
	})
}

func pasteTrackBars(sheet *score.Score, options trackPaste) error {
	source, target := findTrack(sheet, options.SourceTrackID), findTrack(sheet, options.TrackID)
	if source == nil || target == nil {
		return fmt.Errorf("unknown track")
	}
	if source.Kind != target.Kind {
		return fmt.Errorf("cannot paste %s bars into a %s track", source.Kind, target.Kind)
	}
	count := options.SourceLast - options.SourceFirst + 1
	if options.SourceFirst < 0 || count < 1 || options.SourceLast >= len(sheet.Bars) ||
		options.First < 0 || options.First+count > len(sheet.Bars) {
		return fmt.Errorf("source or destination range is outside the score")
	}
	shift := options.First - options.SourceFirst
	var pasted []score.Note
	for _, note := range source.Notes {
		if note.Bar < options.SourceFirst || note.Bar > options.SourceLast {
			continue
		}
		note.Bar += shift
		bar := sheet.Bars[note.Bar]
		length := bar.LengthQ()
		if note.PosQ.Cmp(length) >= 0 {
			continue
		}
		if end := note.PosQ.Add(note.DurQ); end.Cmp(length) > 0 {
			note.DurQ = length.Sub(note.PosQ)
		}
		note.Sources = []string{"human"}
		note.LowConf, note.Conf = false, 1
		note.Techniques = slices.Clone(note.Techniques)
		note.TechniqueCandidates = nil
		if note.Marks != nil {
			marks := *note.Marks
			note.Marks = &marks
		}
		alignNote(&note, bar)
		pasted = append(pasted, note)
	}
	if target.Kind == "tab" && (target.Capo != source.Capo || !slices.Equal(target.Tuning, source.Tuning)) {
		// Same pitches, fingered for the target's strings.
		fingered := score.Track{Name: target.Name, Tuning: target.Tuning, Capo: target.Capo, Notes: pasted}
		for index := range fingered.Notes {
			fingered.Notes[index].String, fingered.Notes[index].Fret = nil, nil
		}
		if len(pasted) > 0 {
			if err := refinger(&fingered, sheet.Bars); err != nil {
				return err
			}
		}
		pasted = fingered.Notes
	}
	end := options.First + count
	kept := target.Notes[:0:0]
	for _, note := range target.Notes {
		if note.Bar < options.First || note.Bar >= end {
			kept = append(kept, note)
		}
	}
	target.Notes = append(kept, pasted...)
	slices.SortStableFunc(target.Notes, func(left, right score.Note) int {
		if left.Bar != right.Bar {
			return left.Bar - right.Bar
		}
		return left.PosQ.Cmp(right.PosQ)
	})
	if target.Grid != nil || source.Grid != nil {
		if target.Grid == nil {
			target.Grid = map[[2]int]int{}
		}
		for cell := range target.Grid {
			if options.First <= cell[0] && cell[0] < end {
				delete(target.Grid, cell)
			}
		}
		for cell, subdivisions := range source.Grid {
			if options.SourceFirst <= cell[0] && cell[0] <= options.SourceLast {
				target.Grid[[2]int{cell[0] + shift, cell[1]}] = subdivisions
			}
		}
	}
	if source != target {
		target.Chords = slices.DeleteFunc(target.Chords, func(chord score.Chord) bool { return chord.Bar >= options.First && chord.Bar < end })
		for _, chord := range source.Chords {
			if chord.Bar >= options.SourceFirst && chord.Bar <= options.SourceLast {
				chord.Bar += shift
				target.Chords = append(target.Chords, chord)
			}
		}
		sortChords(target)
	}
	return nil
}
