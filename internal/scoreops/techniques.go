package scoreops

import (
	"encoding/json"
	"fmt"
	"slices"

	"bandscribe/internal/score"
)

type techniqueEdit struct {
	Track      string             `json:"track"`
	NoteIndex  *int               `json:"note_index"`
	FirstBar   *int               `json:"first_bar"`
	LastBar    *int               `json:"last_bar"`
	Techniques *[]score.Technique `json:"techniques"`
}

func init() {
	register("set_techniques", editTechniques)
}

func editTechniques(sheet *score.Score, raw json.RawMessage) error {
	var edit techniqueEdit
	if err := decodeOptions(raw, &edit); err != nil {
		return err
	}
	if edit.Techniques == nil {
		return fmt.Errorf("techniques array is required, use [] to clear the marked techniques")
	}
	if err := score.ValidateTechniques(*edit.Techniques); err != nil {
		return err
	}
	trackIndex := slices.IndexFunc(sheet.Tracks, func(track score.Track) bool {
		return track.ID == edit.Track
	})
	if trackIndex < 0 {
		return fmt.Errorf("unknown track %q", edit.Track)
	}
	track := &sheet.Tracks[trackIndex]
	for _, tech := range *edit.Techniques {
		if !tech.Kind.SupportsTrack(track) {
			return fmt.Errorf("technique %q is not supported on %s tracks", tech.Kind, track.Kind)
		}
	}
	set := func(note *score.Note) {
		note.Techniques = nil
		if len(*edit.Techniques) != 0 {
			note.Techniques = slices.Clone(*edit.Techniques)
		}
	}
	if edit.NoteIndex != nil {
		if edit.FirstBar != nil || edit.LastBar != nil || *edit.NoteIndex < 0 || *edit.NoteIndex >= len(track.Notes) {
			return fmt.Errorf("note_index requires one valid zero-based note and no bar range")
		}
		set(&track.Notes[*edit.NoteIndex])
		return nil
	}
	if edit.FirstBar == nil || edit.LastBar == nil || *edit.FirstBar < 0 ||
		*edit.LastBar >= len(sheet.Bars) || *edit.FirstBar > *edit.LastBar {
		return fmt.Errorf("first_bar and last_bar require a valid inclusive zero-based range")
	}
	for index := range track.Notes {
		note := &track.Notes[index]
		if note.Bar >= *edit.FirstBar && note.Bar <= *edit.LastBar {
			set(note)
		}
	}
	return nil
}
