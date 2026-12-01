package scoreops

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"slices"
	"sort"

	"bandscribe/internal/score"
)

// Diff is a field-level description of what an edit changes, small enough for
// an agent to read before applying it. Notes are paired by onset and voice, so
// a transpose shows as pitch changes rather than removals and additions.
type Diff struct {
	Summary  string        `json:"summary"`
	Metadata []FieldChange `json:"metadata,omitempty"`
	Bars     []BarDiff     `json:"bars,omitempty"`
	Tracks   []TrackDiff   `json:"tracks,omitempty"`
}

type FieldChange struct {
	Field  string `json:"field"`
	Before any    `json:"before"`
	After  any    `json:"after"`
}

type BarDiff struct {
	Bar    int           `json:"bar"`
	Status string        `json:"status"` // changed | added | removed
	Fields []FieldChange `json:"fields,omitempty"`
}

type TrackDiff struct {
	TrackID     string        `json:"track_id"`
	Status      string        `json:"status"` // changed | added | removed
	Fields      []FieldChange `json:"fields,omitempty"`
	NotesBefore int           `json:"notes_before"`
	NotesAfter  int           `json:"notes_after"`
	Added       int           `json:"notes_added"`
	Removed     int           `json:"notes_removed"`
	Changed     int           `json:"notes_changed"`
	Notes       []NoteDiff    `json:"notes,omitempty"`
	Truncated   int           `json:"notes_truncated,omitempty"`
}

// NoteDiff names a note by its index in the track after the edit (or before
// it, for a removed note), which is the index set_techniques expects.
type NoteDiff struct {
	Status string        `json:"status"` // changed | added | removed
	Index  int           `json:"note_index"`
	Bar    int           `json:"bar"`
	PosQ   string        `json:"pos_q"`
	Pitch  int           `json:"pitch"`
	Fields []FieldChange `json:"fields,omitempty"`
}

// DiffNoteLimit caps the note samples per track in a Diff.
const DiffNoteLimit = 25

// Preview applies an operation to a copy of the requested revision and
// returns the same result a dry run gives plus a readable diff. It never
// writes to the project.
func Preview(project string, request EditRequest) (EditResult, Diff, error) {
	apply, ok := operations[request.Operation]
	if !ok {
		return EditResult{}, Diff{}, fmt.Errorf("%w: unknown operation %q", ErrInvalid, request.Operation)
	}
	current, err := readVersion(project, request.Version)
	if err != nil {
		return EditResult{}, Diff{}, err
	}
	draft, err := cloneScore(current.Score)
	if err != nil {
		return EditResult{}, Diff{}, err
	}
	if err := apply(draft, request.Options); err != nil {
		return EditResult{}, Diff{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	result := EditResult{Version: request.Version, Operation: request.Operation,
		Changes: difference(current.Score, draft), CanUndo: current.UndoRevision > 0}
	return result, Describe(current.Score, draft), nil
}

// Operations lists the registered edit operation names.
func Operations() []string {
	names := make([]string, 0, len(operations))
	for name := range operations {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func Describe(before, after *score.Score) Diff {
	var diff Diff
	diff.Metadata = append(diff.Metadata, fieldChanges(
		map[string]any{"title": before.Title, "key": before.Key, "meta": before.Meta},
		map[string]any{"title": after.Title, "key": after.Key, "meta": after.Meta})...)
	for index := 0; index < max(len(before.Bars), len(after.Bars)); index++ {
		switch {
		case index >= len(before.Bars):
			diff.Bars = append(diff.Bars, BarDiff{Bar: index, Status: "added", Fields: fieldChanges(nil, asMap(after.Bars[index]))})
		case index >= len(after.Bars):
			diff.Bars = append(diff.Bars, BarDiff{Bar: index, Status: "removed"})
		default:
			if fields := fieldChanges(asMap(before.Bars[index]), asMap(after.Bars[index])); len(fields) > 0 {
				diff.Bars = append(diff.Bars, BarDiff{Bar: index, Status: "changed", Fields: fields})
			}
		}
	}
	previous := map[string]*score.Track{}
	for index := range before.Tracks {
		previous[before.Tracks[index].ID] = &before.Tracks[index]
	}
	for index := range after.Tracks {
		track := &after.Tracks[index]
		old := previous[track.ID]
		delete(previous, track.ID)
		if old == nil {
			diff.Tracks = append(diff.Tracks, TrackDiff{TrackID: track.ID, Status: "added", NotesAfter: len(track.Notes), Added: len(track.Notes)})
			continue
		}
		if entry, changed := describeTrack(old, track); changed {
			diff.Tracks = append(diff.Tracks, entry)
		}
	}
	for _, track := range before.Tracks {
		if previous[track.ID] != nil {
			diff.Tracks = append(diff.Tracks, TrackDiff{TrackID: track.ID, Status: "removed", NotesBefore: len(track.Notes), Removed: len(track.Notes)})
		}
	}
	notes := 0
	for _, track := range diff.Tracks {
		notes += track.Added + track.Removed + track.Changed
	}
	diff.Summary = fmt.Sprintf("%d bars, %d tracks, %d notes changed", len(diff.Bars), len(diff.Tracks), notes)
	if len(diff.Metadata) > 0 {
		diff.Summary += ", metadata changed"
	}
	return diff
}

func describeTrack(before, after *score.Track) (TrackDiff, bool) {
	entry := TrackDiff{TrackID: after.ID, Status: "changed", NotesBefore: len(before.Notes), NotesAfter: len(after.Notes)}
	header := func(track *score.Track) map[string]any {
		values := trackMap(*track)
		delete(values, "notes")
		delete(values, "grid")
		return values
	}
	entry.Fields = fieldChanges(header(before), header(after))
	if !reflect.DeepEqual(before.Grid, after.Grid) {
		entry.Fields = append(entry.Fields, FieldChange{Field: "grid", Before: len(before.Grid), After: len(after.Grid)})
	}
	// Pair notes that share an onset (to the millisecond) and voice, in order.
	type key struct {
		onset int64
		voice int
	}
	keyOf := func(note score.Note) key { return key{int64(math.Round(note.Onset * 1000)), note.VoiceNumber()} }
	pending := map[key][]int{}
	for index, note := range before.Notes {
		pending[keyOf(note)] = append(pending[keyOf(note)], index)
	}
	add := func(note NoteDiff) {
		if len(entry.Notes) < DiffNoteLimit {
			entry.Notes = append(entry.Notes, note)
		} else {
			entry.Truncated++
		}
	}
	for index, note := range after.Notes {
		k := keyOf(note)
		if len(pending[k]) == 0 {
			entry.Added++
			add(NoteDiff{Status: "added", Index: index, Bar: note.Bar, PosQ: note.PosQ.String(), Pitch: note.Pitch})
			continue
		}
		old := before.Notes[pending[k][0]]
		pending[k] = pending[k][1:]
		if fields := fieldChanges(noteMap(old), noteMap(note)); len(fields) > 0 {
			entry.Changed++
			add(NoteDiff{Status: "changed", Index: index, Bar: note.Bar, PosQ: note.PosQ.String(), Pitch: note.Pitch, Fields: fields})
		}
	}
	var removed []int
	for _, indices := range pending {
		removed = append(removed, indices...)
	}
	sort.Ints(removed)
	for _, index := range removed {
		note := before.Notes[index]
		entry.Removed++
		add(NoteDiff{Status: "removed", Index: index, Bar: note.Bar, PosQ: note.PosQ.String(), Pitch: note.Pitch})
	}
	changed := len(entry.Fields) > 0 || entry.Added+entry.Removed+entry.Changed > 0
	return entry, changed
}

// trackMap goes through Score.MarshalJSON because Track and Note only have
// their score.json field names there.
func trackMap(track score.Track) map[string]any {
	values := asMap(score.Score{Tracks: []score.Track{track}})
	if tracks, ok := values["tracks"].([]any); ok && len(tracks) == 1 {
		if result, ok := tracks[0].(map[string]any); ok {
			return result
		}
	}
	return map[string]any{}
}

func noteMap(note score.Note) map[string]any {
	values := trackMap(score.Track{Notes: []score.Note{note}})
	if notes, ok := values["notes"].([]any); ok && len(notes) == 1 {
		if result, ok := notes[0].(map[string]any); ok {
			return result
		}
	}
	return map[string]any{}
}

// asMap renders a score value through its JSON form so field names match the
// score.json and API shapes agents already read.
func asMap(value any) map[string]any {
	var result map[string]any
	if data, err := json.Marshal(value); err == nil {
		_ = json.Unmarshal(data, &result)
	}
	return result
}

func fieldChanges(before, after map[string]any) []FieldChange {
	names := map[string]bool{}
	for name := range before {
		names[name] = true
	}
	for name := range after {
		names[name] = true
	}
	var result []FieldChange
	for _, name := range slices.Sorted(func(yield func(string) bool) {
		for name := range names {
			if !yield(name) {
				return
			}
		}
	}) {
		if !reflect.DeepEqual(before[name], after[name]) {
			result = append(result, FieldChange{Field: name, Before: before[name], After: after[name]})
		}
	}
	return result
}
