package scoreops

import (
	"cmp"
	"reflect"
	"slices"

	"bandscribe/internal/score"
)

// NoteTarget is one note of a bar as the song editors pick it: its index in the whole track
// (the note_index of set_techniques and set-lyric) and what is marked on it.
type NoteTarget struct {
	NoteIndex  int                        `json:"note_index"`
	PosQ       string                     `json:"pos_q"`
	DurQ       string                     `json:"dur_q"`
	Voice      int                        `json:"voice"`
	Pitch      int                        `json:"pitch"`
	String     *int                       `json:"string,omitempty"`
	Fret       *int                       `json:"fret,omitempty"`
	LowConf    bool                       `json:"low_conf,omitempty"`
	Lyric      *score.Lyric               `json:"lyric,omitempty"`
	Techniques []score.Technique          `json:"techniques"`
	Candidates []score.TechniqueCandidate `json:"technique_candidates,omitempty"`
}

func barNotes(track *score.Track, bar int) []NoteTarget {
	notes := []NoteTarget{}
	for index, note := range track.Notes {
		if note.Bar != bar {
			continue
		}
		target := toNoteTarget(index, note)
		target.Candidates = note.TechniqueCandidates
		notes = append(notes, target)
	}
	slices.SortStableFunc(notes, func(left, right NoteTarget) int {
		first, second := track.Notes[left.NoteIndex], track.Notes[right.NoteIndex]
		return cmp.Or(first.PosQ.Cmp(second.PosQ), cmp.Compare(left.Voice, right.Voice), cmp.Compare(right.Pitch, left.Pitch))
	})
	return notes
}

// SongPreview is a dry run with the note-level detail a person checks before applying a song edit.
type SongPreview struct {
	EditResult
	TrackChanges []TrackPreview `json:"track_changes"`
}

type TrackPreview struct {
	TrackID           string        `json:"track_id"`
	Name              string        `json:"name"`
	PitchChanged      int           `json:"pitch_changed"`
	FingeringChanged  int           `json:"fingering_changed"`
	NewLowConfidence  int           `json:"new_low_confidence"`
	Shortened         int           `json:"shortened"`
	TechniquesChanged int           `json:"techniques_changed"`
	LyricsChanged     int           `json:"lyrics_changed"`
	ChordsAdded       []score.Chord `json:"chords_added,omitempty"`
	ChordsRemoved     []score.Chord `json:"chords_removed,omitempty"`
	ChordsChanged     []ChordChange `json:"chords_changed,omitempty"`
	Tuning            *TuningChange `json:"tuning,omitempty"`
	Samples           []NoteSample  `json:"samples,omitempty"`
}

type ChordChange struct {
	Before score.Chord `json:"before"`
	After  score.Chord `json:"after"`
}

type TuningChange struct {
	Before     []int `json:"before"`
	After      []int `json:"after"`
	CapoBefore int   `json:"capo_before"`
	CapoAfter  int   `json:"capo_after"`
}

type NoteSample struct {
	NoteIndex int        `json:"note_index"`
	Bar       int        `json:"bar"`
	Before    NoteTarget `json:"before"`
	After     NoteTarget `json:"after"`
}

const previewSamples = 4

// PreviewEdit validates an edit without saving it (the same dry run as Edit) and lists what it
// changes on each track.
func PreviewEdit(project string, request EditRequest) (SongPreview, error) {
	request.DryRun = true
	result, err := Edit(project, request)
	if err != nil {
		return SongPreview{}, err
	}
	current, err := readVersion(project, request.Version)
	if err != nil {
		return SongPreview{}, err
	}
	draft, err := cloneScore(current.Score)
	if err != nil {
		return SongPreview{}, err
	}
	if err := operations[request.Operation](draft, request.Options); err != nil {
		return SongPreview{}, err
	}
	preview := SongPreview{EditResult: result, TrackChanges: []TrackPreview{}}
	for _, id := range result.Changes.Tracks {
		before, after := findTrack(current.Score, id), findTrack(draft, id)
		if before == nil || after == nil {
			continue
		}
		preview.TrackChanges = append(preview.TrackChanges, compareTrack(before, after))
	}
	return preview, nil
}

func findTrack(sheet *score.Score, id string) *score.Track {
	for index := range sheet.Tracks {
		if sheet.Tracks[index].ID == id {
			return &sheet.Tracks[index]
		}
	}
	return nil
}

func compareTrack(before, after *score.Track) TrackPreview {
	change := TrackPreview{TrackID: after.ID, Name: after.Name}
	if before.Capo != after.Capo || !slices.Equal(before.Tuning, after.Tuning) {
		change.Tuning = &TuningChange{nonNil(before.Tuning), nonNil(after.Tuning), before.Capo, after.Capo}
	}
	if len(before.Notes) == len(after.Notes) {
		for index := range after.Notes {
			first, second := before.Notes[index], after.Notes[index]
			changed := false
			if first.Pitch != second.Pitch {
				change.PitchChanged++
				changed = true
			}
			if !reflect.DeepEqual(first.String, second.String) || !reflect.DeepEqual(first.Fret, second.Fret) {
				change.FingeringChanged++
				changed = true
			}
			if second.LowConf && !first.LowConf {
				change.NewLowConfidence++
			}
			if second.DurQ.Less(first.DurQ) {
				change.Shortened++
			}
			if !slices.Equal(first.Techniques, second.Techniques) {
				change.TechniquesChanged++
				changed = true
			}
			if !reflect.DeepEqual(first.Lyric, second.Lyric) {
				change.LyricsChanged++
				changed = true
			}
			if changed && len(change.Samples) < previewSamples {
				change.Samples = append(change.Samples, NoteSample{
					NoteIndex: index, Bar: second.Bar,
					Before: toNoteTarget(index, first), After: toNoteTarget(index, second),
				})
			}
		}
	}
	type chordKey struct {
		bar int
		pos string
	}
	previous := map[chordKey]score.Chord{}
	for _, chord := range before.Chords {
		previous[chordKey{chord.Bar, chord.Position().String()}] = chord
	}
	for _, chord := range after.Chords {
		key := chordKey{chord.Bar, chord.Position().String()}
		old, existed := previous[key]
		delete(previous, key)
		switch {
		case !existed:
			change.ChordsAdded = append(change.ChordsAdded, chord)
		case !reflect.DeepEqual(old, chord):
			change.ChordsChanged = append(change.ChordsChanged, ChordChange{old, chord})
		}
	}
	for _, chord := range before.Chords {
		if _, removed := previous[chordKey{chord.Bar, chord.Position().String()}]; removed {
			change.ChordsRemoved = append(change.ChordsRemoved, chord)
		}
	}
	return change
}

func toNoteTarget(index int, note score.Note) NoteTarget {
	return NoteTarget{
		NoteIndex: index, PosQ: note.PosQ.String(), DurQ: note.DurQ.String(), Voice: note.VoiceNumber(),
		Pitch: note.Pitch, String: note.String, Fret: note.Fret, LowConf: note.LowConf, Lyric: note.Lyric,
		Techniques: nonNil(note.Techniques),
	}
}
