package scoreops

import (
	"encoding/json"
	"fmt"
	"slices"

	"bandscribe/internal/score"
)

// Notation marks: dynamics, hairpins, articulations (tenuto), fingering, grace notes and note text
// belong to notes; fermatas, navigation directions and tempo changes belong to bars.
func init() {
	register("set-dynamic", setDynamic)
	register("set-hairpin", setHairpin)
	register("set-articulations", setArticulations)
	register("set-fingering", setFingering)
	register("set-grace", setGrace)
	register("set-note-text", setNoteText)
	register("set-fermata", setFermata)
	register("set-directions", setDirections)
	register("set-tempo-change", setTempoChange)
}

// noteTarget picks notes by note_index (zero-based in the track), or by the notes that start at
// bar + pos_q (optionally only one pitch), or by an inclusive bar range.
type noteTarget struct {
	TrackID   string `json:"track_id"`
	NoteIndex *int   `json:"note_index"`
	Bar       *int   `json:"bar"`
	PosQ      string `json:"pos_q"`
	Pitch     *int   `json:"pitch"`
	FirstBar  *int   `json:"first_bar"`
	LastBar   *int   `json:"last_bar"`
}

func (target noteTarget) notes(sheet *score.Score) (*score.Track, []*score.Note, error) {
	track, err := songTrack(sheet, target.TrackID)
	if err != nil {
		return nil, nil, err
	}
	var picked []*score.Note
	switch {
	case target.NoteIndex != nil:
		if target.Bar != nil || target.FirstBar != nil || *target.NoteIndex < 0 || *target.NoteIndex >= len(track.Notes) {
			return nil, nil, fmt.Errorf("note_index needs one valid zero-based note and no bar")
		}
		picked = append(picked, &track.Notes[*target.NoteIndex])
	case target.Bar != nil:
		if target.FirstBar != nil || *target.Bar < 0 || *target.Bar >= len(sheet.Bars) {
			return nil, nil, fmt.Errorf("bar %d is out of range", *target.Bar)
		}
		position := "0/1"
		if target.PosQ != "" {
			position = target.PosQ
		}
		start, err := score.ParseChordPosition(position)
		if err != nil {
			return nil, nil, err
		}
		for index := range track.Notes {
			note := &track.Notes[index]
			if note.Bar == *target.Bar && note.PosQ.Equal(start) && (target.Pitch == nil || note.Pitch == *target.Pitch) {
				picked = append(picked, note)
			}
		}
		if len(picked) == 0 {
			return nil, nil, fmt.Errorf("no note starts at bar %d position %s", *target.Bar, position)
		}
	case target.FirstBar != nil && target.LastBar != nil:
		first, last, err := trackRange{FirstBar: target.FirstBar, LastBar: target.LastBar}.bars(len(sheet.Bars))
		if err != nil {
			return nil, nil, err
		}
		for index := range track.Notes {
			note := &track.Notes[index]
			if note.Bar >= first && note.Bar <= last && (target.Pitch == nil || note.Pitch == *target.Pitch) {
				picked = append(picked, note)
			}
		}
		if len(picked) == 0 {
			return nil, nil, fmt.Errorf("no notes in bars %d–%d", first, last)
		}
	default:
		return nil, nil, fmt.Errorf("choose notes with note_index, bar (+pos_q), or first_bar and last_bar")
	}
	return track, picked, nil
}

// editMarks changes the marks of the picked notes and drops marks that end up empty.
func editMarks(sheet *score.Score, target noteTarget, edit func(*score.Track, *score.Note, *score.NoteMarks) error) error {
	track, notes, err := target.notes(sheet)
	if err != nil {
		return err
	}
	for _, note := range notes {
		marks := score.NoteMarks{}
		if note.Marks != nil {
			marks = *note.Marks
		}
		if err := edit(track, note, &marks); err != nil {
			return err
		}
		note.Marks = nil
		if !marks.Empty() {
			note.Marks = &marks
		}
		if err := note.Marks.Validate(track, *note); err != nil {
			return err
		}
	}
	return nil
}

func setDynamic(sheet *score.Score, data json.RawMessage) error {
	var options struct {
		noteTarget
		Dynamic score.Dynamic `json:"dynamic"`
	}
	if err := decodeOptions(data, &options); err != nil {
		return err
	}
	return editMarks(sheet, options.noteTarget, func(_ *score.Track, _ *score.Note, marks *score.NoteMarks) error {
		marks.Dynamic = options.Dynamic
		return nil
	})
}

func setHairpin(sheet *score.Score, data json.RawMessage) error {
	var options struct {
		noteTarget
		Hairpin score.Hairpin `json:"hairpin"`
	}
	if err := decodeOptions(data, &options); err != nil {
		return err
	}
	return editMarks(sheet, options.noteTarget, func(_ *score.Track, _ *score.Note, marks *score.NoteMarks) error {
		marks.Hairpin = options.Hairpin
		return nil
	})
}

func setNoteText(sheet *score.Score, data json.RawMessage) error {
	var options struct {
		noteTarget
		Text string `json:"text"`
	}
	if err := decodeOptions(data, &options); err != nil {
		return err
	}
	return editMarks(sheet, options.noteTarget, func(_ *score.Track, _ *score.Note, marks *score.NoteMarks) error {
		marks.Text = options.Text
		return nil
	})
}

func setFingering(sheet *score.Score, data json.RawMessage) error {
	var options struct {
		noteTarget
		LeftFinger  *score.Finger `json:"left_finger"`
		RightFinger *score.Finger `json:"right_finger"`
	}
	if err := decodeOptions(data, &options); err != nil {
		return err
	}
	if options.LeftFinger == nil && options.RightFinger == nil {
		return fmt.Errorf("give left_finger and/or right_finger (\"\" clears)")
	}
	return editMarks(sheet, options.noteTarget, func(_ *score.Track, _ *score.Note, marks *score.NoteMarks) error {
		if options.LeftFinger != nil {
			marks.LeftFinger = *options.LeftFinger
		}
		if options.RightFinger != nil {
			marks.RightFinger = *options.RightFinger
		}
		return nil
	})
}

// setGrace adds a grace note before one note, given as `interval` (semitones from the main
// note), `pitch`, or on a tab track `fret` on the main note's string. "grace": null removes it.
func setGrace(sheet *score.Score, data json.RawMessage) error {
	var options struct {
		noteTarget
		Grace *struct {
			Interval *int `json:"interval"`
			Pitch    *int `json:"pitch"`
			Fret     *int `json:"fret"`
			OnBeat   bool `json:"on_beat"`
		} `json:"grace"`
	}
	if err := decodeOptions(data, &options); err != nil {
		return err
	}
	return editMarks(sheet, options.noteTarget, func(track *score.Track, note *score.Note, marks *score.NoteMarks) error {
		request := options.Grace
		if request == nil {
			marks.Grace = nil
			return nil
		}
		var pitch int
		switch {
		case request.Interval != nil:
			pitch = note.Pitch + *request.Interval
		case request.Pitch != nil:
			pitch = *request.Pitch
		case request.Fret != nil && track.Kind == "tab" && note.String != nil && *note.String <= len(track.Tuning):
			pitch = track.SoundingTuning()[*note.String-1] + *request.Fret
		default:
			return fmt.Errorf("grace needs interval, pitch, or (on a tab note) fret")
		}
		grace := score.GraceNote{Interval: pitch - note.Pitch, OnBeat: request.OnBeat}
		if err := grace.Playable(track, *note); err != nil {
			return err
		}
		marks.Grace = &grace
		return nil
	})
}

func setArticulations(sheet *score.Score, data json.RawMessage) error {
	var options struct {
		noteTarget
		Staccato *bool         `json:"staccato"`
		Accent   *score.Accent `json:"accent"`
		Tenuto   *bool         `json:"tenuto"`
	}
	if err := decodeOptions(data, &options); err != nil {
		return err
	}
	if options.Accent != nil && *options.Accent != score.NoAccent && *options.Accent != score.AccentNormal && *options.Accent != score.AccentMarcato {
		return fmt.Errorf("accent must be \"\", \"accent\" or \"marcato\"")
	}
	_, notes, err := options.notes(sheet)
	if err != nil {
		return err
	}
	for _, note := range notes {
		marks := note.Articulations()
		if options.Staccato != nil {
			marks.Staccato = *options.Staccato
		}
		if options.Accent != nil {
			marks.Accent = *options.Accent
		}
		if options.Tenuto != nil {
			marks.Tenuto = *options.Tenuto
		}
		note.SetArticulations(marks)
	}
	return nil
}

type barTarget struct {
	Bar int `json:"bar"`
}

func editBarMarks(sheet *score.Score, index int, edit func(*score.BarMarks) error) error {
	if index < 0 || index >= len(sheet.Bars) {
		return fmt.Errorf("bar %d is out of range", index)
	}
	bar := &sheet.Bars[index]
	marks := score.BarMarks{}
	if bar.Marks != nil {
		marks = *bar.Marks
		marks.Directions = slices.Clone(marks.Directions)
		marks.Fermatas = slices.Clone(marks.Fermatas)
	}
	if err := edit(&marks); err != nil {
		return err
	}
	bar.Marks = nil
	if !marks.Empty() {
		bar.Marks = &marks
	}
	return bar.Marks.Validate(*bar)
}

// setFermata places (or with kind "" removes) a fermata at pos_q of a bar, on every track.
func setFermata(sheet *score.Score, data json.RawMessage) error {
	var options struct {
		barTarget
		PosQ   string            `json:"pos_q"`
		Kind   score.FermataKind `json:"kind"`
		Remove bool              `json:"remove"`
	}
	if err := decodeOptions(data, &options); err != nil {
		return err
	}
	if options.PosQ == "" {
		options.PosQ = "0/1"
	}
	position, err := score.ParseChordPosition(options.PosQ)
	if err != nil {
		return err
	}
	return editBarMarks(sheet, options.Bar, func(marks *score.BarMarks) error {
		if !options.Remove && !(score.Fermata{PosQ: position.String()}).Inside(sheet.Bars[options.Bar]) {
			return fmt.Errorf("fermata position %s is outside bar %d", position, options.Bar)
		}
		marks.Fermatas = slices.DeleteFunc(marks.Fermatas, func(fermata score.Fermata) bool {
			return fermata.Position().Equal(position)
		})
		if !options.Remove {
			marks.Fermatas = append(marks.Fermatas, score.Fermata{PosQ: position.String(), Kind: options.Kind})
			slices.SortFunc(marks.Fermatas, func(first, second score.Fermata) int {
				return first.Position().Cmp(second.Position())
			})
		}
		return nil
	})
}

// setDirections replaces the navigation marks of one bar; [] clears them.
func setDirections(sheet *score.Score, data json.RawMessage) error {
	var options struct {
		barTarget
		Directions *[]score.Direction `json:"directions"`
	}
	if err := decodeOptions(data, &options); err != nil {
		return err
	}
	if options.Directions == nil {
		return fmt.Errorf("directions array is required, use [] to clear")
	}
	for _, direction := range *options.Directions {
		if !slices.Contains(score.Directions, direction) {
			return fmt.Errorf("unknown direction %q", direction)
		}
		for index, bar := range sheet.Bars {
			if index != options.Bar && bar.Marks != nil && !direction.IsJump() && slices.Contains(bar.Marks.Directions, direction) {
				return fmt.Errorf("%s is already in bar %d", direction, index)
			}
		}
	}
	return editBarMarks(sheet, options.Bar, func(marks *score.BarMarks) error {
		marks.Directions = slices.Clone(*options.Directions)
		return nil
	})
}

func setTempoChange(sheet *score.Score, data json.RawMessage) error {
	var options struct {
		barTarget
		Change score.TempoChange `json:"change"`
	}
	if err := decodeOptions(data, &options); err != nil {
		return err
	}
	return editBarMarks(sheet, options.Bar, func(marks *score.BarMarks) error {
		marks.TempoChange = options.Change
		return nil
	})
}
