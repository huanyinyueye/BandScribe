package scoreops

import (
	"encoding/json"
	"fmt"
	"slices"

	"bandscribe/internal/drumkit"
	"bandscribe/internal/rat"
	"bandscribe/internal/score"
)

// drumNoteEdit changes the kit piece and drum articulations of drum hits. It selects one hit
// (note_index), several (note_indexes), or every hit in an inclusive bar range, optionally only
// those of one piece (from_piece). Fields left out keep their current value.
type drumNoteEdit struct {
	Track       string        `json:"track"`
	NoteIndex   *int          `json:"note_index"`
	NoteIndexes []int         `json:"note_indexes"`
	FirstBar    *int          `json:"first_bar"`
	LastBar     *int          `json:"last_bar"`
	FromPiece   string        `json:"from_piece"`
	Piece       string        `json:"piece"`
	Ghost       *bool         `json:"ghost"`
	Accent      *score.Accent `json:"accent"`
	Flam        *bool         `json:"flam"`
	Choke       *bool         `json:"choke"`
}

func init() {
	register("set-drum-note", editDrumNotes)
}

func editDrumNotes(sheet *score.Score, raw json.RawMessage) error {
	var edit drumNoteEdit
	if err := decodeOptions(raw, &edit); err != nil {
		return err
	}
	index := slices.IndexFunc(sheet.Tracks, func(track score.Track) bool { return track.ID == edit.Track })
	if index < 0 {
		return fmt.Errorf("unknown track %q", edit.Track)
	}
	track := &sheet.Tracks[index]
	if track.Kind != "drums" {
		return fmt.Errorf("track %q is not a drum track", edit.Track)
	}
	if edit.Piece == "" && edit.Ghost == nil && edit.Accent == nil && edit.Flam == nil && edit.Choke == nil {
		return fmt.Errorf("set at least one of piece, ghost, accent, flam or choke")
	}
	var piece drumkit.Piece
	if edit.Piece != "" {
		var ok bool
		if piece, ok = drumkit.ByID(edit.Piece); !ok {
			return fmt.Errorf("unknown drum piece %q", edit.Piece)
		}
	}
	if edit.Accent != nil && *edit.Accent != score.NoAccent && *edit.Accent != score.AccentNormal && *edit.Accent != score.AccentMarcato {
		return fmt.Errorf("accent must be \"\", \"accent\" or \"marcato\"")
	}
	selected, err := selectDrumNotes(sheet, track, edit)
	if err != nil {
		return err
	}
	for _, at := range selected {
		note := &track.Notes[at]
		marks := drumkit.MarksOf(note)
		if edit.Piece != "" {
			note.Pitch = piece.Pitch
			note.LowConf = false
		}
		current, known := drumkit.ByPitch(note.Pitch)
		if edit.Ghost != nil {
			marks.Ghost = *edit.Ghost
		}
		if edit.Accent != nil {
			marks.Accent = *edit.Accent
		}
		if edit.Flam != nil {
			marks.Flam = *edit.Flam
		}
		if edit.Choke != nil {
			if *edit.Choke && (!known || current.ChokeID == 0) {
				return fmt.Errorf("only crash, ride, china and splash cymbals can be choked")
			}
			marks.Choke = *edit.Choke
		} else if marks.Choke && (!known || current.ChokeID == 0) {
			marks.Choke = false // the new piece cannot be choked
		}
		if marks.Ghost && marks.Accent != score.NoAccent {
			return fmt.Errorf("a drum hit cannot be both a ghost note and accented")
		}
		drumkit.SetMarks(note, marks)
	}
	type slot struct {
		bar   int
		pos   rat.Q
		pitch int
	}
	seen := make(map[slot]bool, len(track.Notes))
	for _, note := range track.Notes {
		key := slot{note.Bar, note.PosQ, note.Pitch}
		if seen[key] {
			return fmt.Errorf("bar %d already has that drum piece at the same position", note.Bar+1)
		}
		seen[key] = true
	}
	return nil
}

func selectDrumNotes(sheet *score.Score, track *score.Track, edit drumNoteEdit) ([]int, error) {
	byIndex := edit.NoteIndex != nil || len(edit.NoteIndexes) != 0
	byRange := edit.FirstBar != nil || edit.LastBar != nil || edit.FromPiece != ""
	if byIndex == byRange {
		return nil, fmt.Errorf("choose notes by note_index / note_indexes or by first_bar and last_bar")
	}
	if byIndex {
		indexes := slices.Clone(edit.NoteIndexes)
		if edit.NoteIndex != nil {
			indexes = append(indexes, *edit.NoteIndex)
		}
		slices.Sort(indexes)
		indexes = slices.Compact(indexes)
		for _, at := range indexes {
			if at < 0 || at >= len(track.Notes) {
				return nil, fmt.Errorf("note index %d is outside the track", at)
			}
		}
		return indexes, nil
	}
	if edit.FirstBar == nil || edit.LastBar == nil || *edit.FirstBar < 0 ||
		*edit.LastBar >= len(sheet.Bars) || *edit.FirstBar > *edit.LastBar {
		return nil, fmt.Errorf("first_bar and last_bar require a valid inclusive zero-based range")
	}
	var from drumkit.Piece
	if edit.FromPiece != "" {
		var ok bool
		if from, ok = drumkit.ByID(edit.FromPiece); !ok {
			return nil, fmt.Errorf("unknown drum piece %q", edit.FromPiece)
		}
	}
	var indexes []int
	for at, note := range track.Notes {
		if note.Bar < *edit.FirstBar || note.Bar > *edit.LastBar {
			continue
		}
		if piece, ok := drumkit.ByPitch(note.Pitch); edit.FromPiece != "" && (!ok || piece.ID != from.ID) {
			continue
		}
		indexes = append(indexes, at)
	}
	if len(indexes) == 0 {
		return nil, fmt.Errorf("no drum hits in that range")
	}
	return indexes, nil
}

// DrumTrack is one drum track's hits per kit piece and articulation.
type DrumTrack struct {
	ID     string          `json:"track_id"`
	Name   string          `json:"name"`
	Pieces []drumkit.Count `json:"pieces"`
}

// DrumSummary is the default kit and the current drum tracks of a project.
type DrumSummary struct {
	Version
	Kit    []drumkit.Piece `json:"kit"`
	Tracks []DrumTrack     `json:"tracks"`
}

// Drums lists the kit pieces and how often each is played on the project's drum tracks.
func Drums(project, trackID string) (DrumSummary, error) {
	record, hash, err := Load(project)
	summary := DrumSummary{Version: Version{hash, record.Revision}, Kit: drumkit.Kit, Tracks: []DrumTrack{}}
	if err != nil {
		return summary, err
	}
	for index := range record.Score.Tracks {
		track := &record.Score.Tracks[index]
		if track.Kind != "drums" || trackID != "" && track.ID != trackID {
			continue
		}
		summary.Tracks = append(summary.Tracks, DrumTrack{ID: track.ID, Name: track.Name, Pieces: drumkit.Counts(track)})
	}
	if trackID != "" && len(summary.Tracks) == 0 {
		return summary, fmt.Errorf("%w: no drum track %q", ErrInvalid, trackID)
	}
	return summary, nil
}
