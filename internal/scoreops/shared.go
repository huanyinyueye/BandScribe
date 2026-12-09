package scoreops

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"

	"bandscribe/internal/layout"
	"bandscribe/internal/rat"
	"bandscribe/internal/score"
)

// BarNotes replaces every note of one track in one bar, as when applying a
// correction someone else shared (internal/shared). Refinger redoes strings
// and frets with this track's tuning and capo, keeping the pitches.
type BarNotes struct {
	Track    string            `json:"track"`
	Bar      int               `json:"bar"`
	Refinger bool              `json:"refinger"`
	Notes    []ReplacementNote `json:"notes"`
}

type ReplacementNote struct {
	PosQ       string              `json:"pos_q"`
	DurQ       string              `json:"dur_q"`
	Pitch      int                 `json:"pitch"`
	String     *int                `json:"string,omitempty"`
	Fret       *int                `json:"fret,omitempty"`
	Voice      int                 `json:"voice"`
	Techniques []score.Technique   `json:"techniques,omitempty"`
	Marks      score.Articulations `json:"marks"`
}

// BarReplacements is the options of the replace_bar_notes operation.
type BarReplacements struct {
	Bars []BarNotes `json:"bars"`
}

func init() {
	register("replace_bar_notes", replaceBarNotes)
}

func replaceBarNotes(sheet *score.Score, raw json.RawMessage) error {
	var request BarReplacements
	if err := decodeOptions(raw, &request); err != nil {
		return err
	}
	if len(request.Bars) == 0 {
		return fmt.Errorf("no bars to replace")
	}
	touched := map[*score.Track]bool{}
	for _, replacement := range request.Bars {
		track, err := songTrack(sheet, replacement.Track)
		if err != nil {
			return err
		}
		if replacement.Bar < 0 || replacement.Bar >= len(sheet.Bars) {
			return fmt.Errorf("bar %d is outside the score", replacement.Bar+1)
		}
		spec := sheet.Bars[replacement.Bar]
		notes := make([]score.Note, 0, len(replacement.Notes))
		for _, item := range replacement.Notes {
			pos, errPos := rat.Parse(item.PosQ)
			dur, errDur := rat.Parse(item.DurQ)
			if errPos != nil || errDur != nil || pos.Sign() < 0 || dur.Sign() <= 0 || item.Pitch < 0 || item.Pitch > 127 {
				return fmt.Errorf("bar %d has an invalid note", replacement.Bar+1)
			}
			onset := spec.StartTime + pos.Float()*60/spec.BPM
			note := score.Note{Bar: replacement.Bar, PosQ: pos, DurQ: dur, Pitch: item.Pitch, Voice: item.Voice,
				Sources: []string{"human", "shared"}, Velocity: 80, Conf: 1, Onset: onset, Offset: onset + dur.Float()*60/spec.BPM}
			if track.Kind == "tab" && !replacement.Refinger && item.String != nil && item.Fret != nil &&
				*item.String >= 1 && *item.String <= len(track.Tuning) {
				note.String, note.Fret = new(*item.String), new(*item.Fret)
			}
			for _, technique := range item.Techniques {
				if technique.Kind.SupportsTrack(track) {
					note.Techniques = append(note.Techniques, technique)
				}
			}
			note.SetArticulations(item.Marks)
			notes = append(notes, note)
		}
		if track.Kind == "tab" && slices.ContainsFunc(notes, func(note score.Note) bool { return note.String == nil }) {
			scratch := *track
			scratch.Notes = notes
			if err := refinger(&scratch, sheet.Bars); err != nil {
				return err
			}
			notes = scratch.Notes
		}
		track.Notes = slices.DeleteFunc(track.Notes, func(note score.Note) bool { return note.Bar == replacement.Bar })
		track.Notes = append(track.Notes, notes...)
		touched[track] = true
	}
	for track := range touched {
		slices.SortStableFunc(track.Notes, func(left, right score.Note) int {
			var leftString, rightString int
			if left.String != nil {
				leftString = *left.String
			}
			if right.String != nil {
				rightString = *right.String
			}
			return cmp.Or(cmp.Compare(left.Bar, right.Bar), left.PosQ.Cmp(right.PosQ),
				cmp.Compare(left.Pitch, right.Pitch), cmp.Compare(leftString, rightString))
		})
		if err := layout.CheckEditedTiming(track, sheet.Bars, layout.TrackVoices(track, sheet.Bars)); err != nil {
			return err
		}
	}
	return nil
}
