package scoreops

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"time"

	"bandscribe/internal/score"
)

var (
	ErrNoScore   = errors.New("project has no score")
	ErrConflict  = errors.New("score or revision changed")
	ErrInvalid   = errors.New("invalid score operation")
	ErrNoUndo    = errors.New("no revision to undo")
	ErrNoRedo    = errors.New("no revision to redo")
	ErrNoChanges = errors.New("operation produced no changes")
)

type Version struct {
	Hash     string `json:"score_hash"`
	Revision int    `json:"revision"`
}

type Record struct {
	Revision     int          `json:"revision"`
	Score        *score.Score `json:"score"`
	UndoRevision int          `json:"undo_revision,omitempty"`
	RedoRevision int          `json:"redo_revision,omitempty"`
}

type EditRequest struct {
	Version
	Operation string          `json:"operation"`
	Options   json.RawMessage `json:"options"`
	DryRun    bool            `json:"dry_run,omitempty"`
}

type Changes struct {
	Bars       []int       `json:"bars,omitempty"`
	BarChanges []BarChange `json:"bar_changes,omitempty"`
	Tracks     []string    `json:"tracks,omitempty"`
	BarCount   int         `json:"bar_count"`
	NoteChange int         `json:"note_count_change"`
	Metadata   bool        `json:"metadata,omitempty"`
}

type BarChange struct {
	Index  int        `json:"index"`
	Before *score.Bar `json:"before,omitempty"`
	After  *score.Bar `json:"after,omitempty"`
}

type EditResult struct {
	Version
	Operation string  `json:"operation"`
	Changes   Changes `json:"changes"`
	CanUndo   bool    `json:"can_undo"`
	CanRedo   bool    `json:"can_redo"`
}

type Entry struct {
	Revision  int       `json:"revision"`
	Operation string    `json:"operation"`
	Time      time.Time `json:"time"`
	Changes   Changes   `json:"changes"`
}

type snapshot struct {
	Entry
	Before json.RawMessage `json:"before"`
	Undo   int             `json:"undo_revision,omitempty"`
	Redo   int             `json:"redo_revision,omitempty"`
}

var operations = make(map[string]func(*score.Score, json.RawMessage) error)

func register(name string, apply func(*score.Score, json.RawMessage) error) {
	if operations[name] != nil {
		panic("duplicate score operation: " + name)
	}
	operations[name] = apply
}

func decodeOptions(data json.RawMessage, options any) error {
	if len(data) == 0 || string(data) == "null" {
		return fmt.Errorf("%w: options are required", ErrInvalid)
	}
	if err := json.Unmarshal(data, options); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	return nil
}

func Original(project string) ([]byte, string, error) {
	data, err := os.ReadFile(filepath.Join(project, "run", "score.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, "", ErrNoScore
	}
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(data)
	return data, hex.EncodeToString(sum[:]), nil
}

func Load(project string) (Record, string, error) {
	data, hash, err := Original(project)
	if err != nil {
		return Record{}, "", err
	}
	var stored struct {
		Revision     int             `json:"revision"`
		Score        json.RawMessage `json:"score"`
		UndoRevision int             `json:"undo_revision"`
		RedoRevision int             `json:"redo_revision"`
	}
	edited, err := os.ReadFile(filepath.Join(correctionDir(project, hash), "score.json"))
	if err == nil {
		if err := json.Unmarshal(edited, &stored); err != nil {
			return Record{}, "", err
		}
		data = stored.Score
	} else if !errors.Is(err, os.ErrNotExist) {
		return Record{}, "", err
	}
	sheet, err := score.Parse(data)
	return Record{Revision: stored.Revision, Score: sheet, UndoRevision: stored.UndoRevision, RedoRevision: stored.RedoRevision}, hash, err
}

func readVersion(project string, expected Version) (Record, error) {
	if expected.Hash == "" || expected.Revision < 0 {
		return Record{}, fmt.Errorf("%w: score_hash and revision are required", ErrInvalid)
	}
	current, hash, err := Load(project)
	if err == nil && (current.Revision != expected.Revision || hash != expected.Hash) {
		err = ErrConflict
	}
	return current, err
}

func Edit(project string, request EditRequest) (EditResult, error) {
	apply, ok := operations[request.Operation]
	if !ok {
		return EditResult{}, fmt.Errorf("%w: unknown operation %q", ErrInvalid, request.Operation)
	}
	current, err := readVersion(project, request.Version)
	if err != nil {
		return EditResult{}, err
	}
	draft, err := cloneScore(current.Score)
	if err != nil {
		return EditResult{}, err
	}
	if err := apply(draft, request.Options); err != nil {
		return EditResult{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	result := EditResult{Version: request.Version, Operation: request.Operation,
		Changes: difference(current.Score, draft), CanUndo: current.UndoRevision > 0, CanRedo: current.RedoRevision > 0}
	if request.DryRun {
		return result, nil
	}
	return Save(project, request.Version, draft, request.Operation)
}

// Save writes a new revision. A new edit drops what could be redone, as in any editor.
func Save(project string, expected Version, draft *score.Score, operation string) (EditResult, error) {
	return change(project, expected, operation, func(current Record) (*score.Score, int, int, error) {
		return draft, current.Revision + 1, 0, nil
	})
}

// Undo and redo are revisions too, so history only grows. Each revision's
// snapshot holds the score before it and the undo and redo pointers of that
// moment: undo restores the snapshot of the revision it points at and leaves
// a redo pointer to itself; redo restores the snapshot of that undo (the
// score just before it) and points undo back at itself.
func Undo(project string, expected Version) (EditResult, error) {
	return change(project, expected, "undo", func(current Record) (*score.Score, int, int, error) {
		if current.UndoRevision == 0 {
			return nil, 0, 0, ErrNoUndo
		}
		entry, err := readSnapshot(correctionDir(project, expected.Hash), current.UndoRevision)
		if err != nil {
			return nil, 0, 0, err
		}
		before, err := score.Parse(entry.Before)
		return before, entry.Undo, current.Revision + 1, err
	})
}

func Redo(project string, expected Version) (EditResult, error) {
	return change(project, expected, "redo", func(current Record) (*score.Score, int, int, error) {
		if current.RedoRevision == 0 {
			return nil, 0, 0, ErrNoRedo
		}
		entry, err := readSnapshot(correctionDir(project, expected.Hash), current.RedoRevision)
		if err != nil {
			return nil, 0, 0, err
		}
		before, err := score.Parse(entry.Before)
		return before, current.Revision + 1, entry.Redo, err
	})
}

func History(project string) ([]Entry, Version, error) {
	current, hash, err := Load(project)
	version := Version{hash, current.Revision}
	if err != nil {
		return nil, version, err
	}
	dir := correctionDir(project, hash)
	files, err := os.ReadDir(filepath.Join(dir, "history"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, version, err
	}
	history := []Entry{}
	for _, file := range files {
		revision, err := strconv.Atoi(file.Name())
		if err != nil || file.IsDir() || revision > current.Revision {
			continue
		}
		entry, err := readSnapshot(dir, revision)
		if err != nil {
			return nil, version, err
		}
		history = append(history, entry.Entry)
	}
	slices.SortFunc(history, func(first, second Entry) int { return second.Revision - first.Revision })
	return history, version, nil
}

func change(project string, expected Version, operation string, edit func(Record) (*score.Score, int, int, error)) (EditResult, error) {
	var result EditResult
	lock, err := revisionLock(project)
	if err != nil {
		return result, err
	}
	defer lock.Close()
	current, err := readVersion(project, expected)
	if err != nil {
		return result, err
	}
	draft, undo, redo, err := edit(current)
	if err != nil {
		return result, err
	}
	changes := difference(current.Score, draft)
	if len(changes.Bars) == 0 && len(changes.Tracks) == 0 && !changes.Metadata {
		return result, ErrNoChanges
	}
	before, err := json.Marshal(current.Score)
	if err != nil {
		return result, err
	}
	revision := current.Revision + 1
	corrected := correctionDir(project, expected.Hash)
	if err := os.MkdirAll(filepath.Join(corrected, "history"), 0o755); err != nil {
		return result, err
	}
	entry := Entry{Revision: revision, Operation: operation, Time: time.Now().UTC(), Changes: changes}
	if err := writeJSON(historyPath(corrected, revision), snapshot{Entry: entry, Before: before, Undo: current.UndoRevision, Redo: current.RedoRevision}); err != nil {
		return result, err
	}
	if err := writeJSON(filepath.Join(corrected, "score.json"), Record{Revision: revision, Score: draft, UndoRevision: undo, RedoRevision: redo}); err != nil {
		return result, err
	}
	return EditResult{Version: Version{expected.Hash, revision}, Operation: operation, Changes: changes, CanUndo: undo > 0, CanRedo: redo > 0}, nil
}

func revisionLock(project string) (*os.File, error) {
	dir := filepath.Join(project, "corrections")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(dir, ".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lockRevisions(lock); err != nil {
		lock.Close()
		return nil, err
	}
	return lock, nil
}

func correctionDir(project, hash string) string {
	return filepath.Join(project, "corrections", hash)
}

func historyPath(dir string, revision int) string {
	return filepath.Join(dir, "history", strconv.Itoa(revision))
}

func readSnapshot(dir string, revision int) (snapshot, error) {
	var entry snapshot
	data, err := os.ReadFile(historyPath(dir, revision))
	if err == nil {
		err = json.Unmarshal(data, &entry)
	}
	return entry, err
}

func cloneScore(sheet *score.Score) (*score.Score, error) {
	data, err := json.Marshal(sheet)
	if err != nil {
		return nil, err
	}
	return score.Parse(data)
}

func writeJSON(target string, data any) error {
	file, err := os.CreateTemp(filepath.Dir(target), ".revision-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := errors.Join(json.NewEncoder(file).Encode(data), file.Close()); err != nil {
		return err
	}
	return replaceRevision(file.Name(), target)
}

func difference(before, after *score.Score) Changes {
	changes := Changes{BarCount: len(after.Bars)}
	for index := 0; index < max(len(before.Bars), len(after.Bars)); index++ {
		if index >= len(before.Bars) || index >= len(after.Bars) || !reflect.DeepEqual(before.Bars[index], after.Bars[index]) {
			changes.Bars = append(changes.Bars, index)
			change := BarChange{Index: index}
			if index < len(before.Bars) {
				change.Before = &before.Bars[index]
			}
			if index < len(after.Bars) {
				change.After = &after.Bars[index]
			}
			changes.BarChanges = append(changes.BarChanges, change)
		}
	}
	previous := make(map[string]*score.Track, len(before.Tracks))
	for index := range before.Tracks {
		track := &before.Tracks[index]
		previous[track.ID] = track
		changes.NoteChange -= len(track.Notes)
	}
	for index := range after.Tracks {
		track := &after.Tracks[index]
		if !reflect.DeepEqual(previous[track.ID], track) || index >= len(before.Tracks) || before.Tracks[index].ID != track.ID {
			changes.Tracks = append(changes.Tracks, track.ID)
		}
		changes.NoteChange += len(track.Notes)
		delete(previous, track.ID)
	}
	for id := range previous {
		changes.Tracks = append(changes.Tracks, id)
	}
	slices.Sort(changes.Tracks)
	changes.Metadata = before.Title != after.Title || !reflect.DeepEqual(before.Key, after.Key) || !reflect.DeepEqual(before.Meta, after.Meta)
	return changes
}

func DecodeEdit(reader io.Reader) (EditRequest, error) {
	var request EditRequest
	err := json.NewDecoder(reader).Decode(&request)
	return request, err
}
