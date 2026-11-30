package gui

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"bandscribe/internal/export/gp"
	"bandscribe/internal/rat"
	"bandscribe/internal/score"
)

type trackSummary struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Family    string         `json:"family"`
	Kind      string         `json:"kind"`
	TuningKey *string        `json:"tuning_key"`
	Info      map[string]any `json:"info"`
	Notes     int            `json:"notes"`
	Low       int            `json:"low_conf"`
}

func scoreSummary(path string) (object, error) {
	var raw struct {
		Title  string          `json:"title"`
		Key    json.RawMessage `json:"key"`
		Bars   json.RawMessage `json:"bars"`
		Meta   json.RawMessage `json:"meta"`
		Tracks []struct {
			trackSummary
			Notes []struct {
				Low bool `json:"low_conf"`
			} `json:"notes"`
		} `json:"tracks"`
	}
	exists, err := readJSON(path, &raw)
	if err != nil || !exists {
		return nil, err
	}
	tracks := make([]trackSummary, len(raw.Tracks))
	for index, track := range raw.Tracks {
		summary := track.trackSummary
		summary.Notes = len(track.Notes)
		for _, note := range track.Notes {
			if note.Low {
				summary.Low++
			}
		}
		tracks[index] = summary
	}
	return object{"title": raw.Title, "key": raw.Key, "bars": raw.Bars, "meta": raw.Meta, "tracks": tracks}, nil
}

func originalScore(dir string) ([]byte, string, error) {
	data, err := os.ReadFile(filepath.Join(dir, "run", "score.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, "", apiError(http.StatusNotFound, "project has no score")
	}
	if err != nil {
		return nil, "", err
	}
	hash := sha256.Sum256(data)
	return data, hex.EncodeToString(hash[:]), nil
}

type anchor struct {
	Beat    float64 `json:"beat"`
	Seconds float64 `json:"seconds"`
}

type alignment struct {
	Hash     string   `json:"score_hash"`
	Offset   float64  `json:"offset"`
	Anchors  []anchor `json:"anchors"`
	Revision int      `json:"revision"`
	Stale    bool     `json:"stale"`
}

func readAlignment(dir, hash string) (alignment, error) {
	for _, path := range []string{filepath.Join(dir, "alignments", hash+".json"), filepath.Join(dir, "alignment.json")} {
		var saved alignment
		present, err := readJSON(path, &saved)
		if err != nil {
			return alignment{}, err
		}
		if present && saved.Hash == hash {
			saved.Stale = false
			if saved.Anchors == nil {
				saved.Anchors = []anchor{}
			}
			return saved, nil
		}
	}
	_, legacy := os.Stat(filepath.Join(dir, "alignment.json"))
	files, _ := filepath.Glob(filepath.Join(dir, "alignments", "*.json"))
	return alignment{Hash: hash, Anchors: []anchor{}, Stale: legacy == nil || len(files) > 0}, nil
}

func (server *Server) getAlignment(r *http.Request) (any, error) {
	dir, err := server.projectDir(r.PathValue("project"))
	if err != nil {
		return nil, err
	}
	_, hash, err := originalScore(dir)
	if err != nil {
		return nil, err
	}
	return readAlignment(dir, hash)
}

func (server *Server) putAlignment(r *http.Request) (any, error) {
	id := r.PathValue("project")
	dir, err := server.projectDir(id)
	if err != nil {
		return nil, err
	}
	request := alignment{Anchors: []anchor{}}
	if err := decode(r, &request); err != nil {
		return nil, err
	}
	if math.Abs(request.Offset) > 3600 {
		return nil, apiError(http.StatusBadRequest, "invalid alignment offset")
	}
	slices.SortFunc(request.Anchors, func(left, right anchor) int { return cmp.Compare(left.Beat, right.Beat) })
	for index, point := range request.Anchors {
		if point.Beat < 0 || point.Seconds < 0 {
			return nil, apiError(http.StatusBadRequest, "invalid alignment anchor")
		}
		if index > 0 && (point.Beat <= request.Anchors[index-1].Beat || point.Seconds <= request.Anchors[index-1].Seconds) {
			return nil, apiError(http.StatusBadRequest, "alignment beats and times must increase")
		}
	}
	server.edits.Lock()
	defer server.edits.Unlock()
	_, hash, err := originalScore(dir)
	if err != nil {
		return nil, err
	}
	if request.Hash != hash || server.jobs.active(id) != nil {
		return nil, apiError(http.StatusConflict, "score changed or transcription is running; reload before saving alignment")
	}
	saved, err := readAlignment(dir, hash)
	if err != nil {
		return nil, err
	}
	if saved.Revision != request.Revision {
		return nil, apiError(http.StatusConflict, "alignment changed in another window; reload before saving")
	}
	path := filepath.Join(dir, "alignments", hash+".json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	request.Revision++
	request.Stale = false
	return request, saveJSON(path, request)
}

type editedScore struct {
	Revision int          `json:"revision"`
	Score    *score.Score `json:"score"`
}

func corrections(dir string) (editedScore, string, error) {
	data, hash, err := originalScore(dir)
	if err != nil {
		return editedScore{}, "", err
	}
	var stored struct {
		Revision int             `json:"revision"`
		Score    json.RawMessage `json:"score"`
	}
	saved, err := readJSON(filepath.Join(dir, "corrections", hash, "score.json"), &stored)
	if err != nil {
		return editedScore{}, "", err
	}
	if saved {
		data = stored.Score
	}
	sheet, err := score.Parse(data)
	return editedScore{stored.Revision, sheet}, hash, err
}

func correctionTrack(sheet *score.Score, r *http.Request) (*score.Track, int, error) {
	bar, err := strconv.Atoi(r.PathValue("bar"))
	if err == nil && bar >= 0 && bar < len(sheet.Bars) {
		for index := range sheet.Tracks {
			track := &sheet.Tracks[index]
			if track.ID == r.PathValue("track") && track.Family == "guitar" && track.Kind == "tab" {
				return track, bar, nil
			}
		}
	}
	return nil, 0, apiError(http.StatusNotFound, "guitar track or bar not found")
}

func correctionView(track *score.Track, bar int, hash string, rev int) object {
	notes := []object{}
	for index, note := range track.Notes {
		if note.Bar == bar {
			notes = append(notes, object{"index": index, "pitch": note.Pitch, "string": note.String,
				"fret": note.Fret, "pos_q": note.PosQ.Float(), "dur_q": note.DurQ.Float()})
		}
	}
	return object{"score_hash": hash, "revision": rev, "track_id": track.ID, "bar": bar,
		"tuning": track.Tuning, "notes": notes}
}

func (server *Server) getCorrections(r *http.Request) (any, error) {
	dir, err := server.projectDir(r.PathValue("project"))
	if err != nil {
		return nil, err
	}
	server.edits.Lock()
	defer server.edits.Unlock()
	record, hash, err := corrections(dir)
	if err != nil {
		return nil, err
	}
	track, bar, err := correctionTrack(record.Score, r)
	if err != nil {
		return nil, err
	}
	return correctionView(track, bar, hash, record.Revision), nil
}

type noteEdit struct {
	Index  *int    `json:"index"`
	String *int    `json:"string"`
	Fret   *int    `json:"fret"`
	Pos    *string `json:"pos_q"`
	Dur    *string `json:"dur_q"`
}

func (server *Server) putCorrections(r *http.Request) (any, error) {
	id := r.PathValue("project")
	dir, err := server.projectDir(id)
	if err != nil {
		return nil, err
	}
	var request struct {
		Hash     string     `json:"score_hash"`
		Revision int        `json:"revision"`
		Notes    []noteEdit `json:"notes"`
		Delete   []int      `json:"delete"`
		Add      []noteEdit `json:"add"`
	}
	if err := decode(r, &request); err != nil {
		return nil, err
	}
	server.edits.Lock()
	defer server.edits.Unlock()
	record, hash, err := corrections(dir)
	if err != nil {
		return nil, err
	}
	if request.Hash != hash || request.Revision != record.Revision || server.jobs.active(id) != nil {
		return nil, apiError(http.StatusConflict, "score or corrections changed; reload before saving")
	}
	track, bar, err := correctionTrack(record.Score, r)
	if err != nil {
		return nil, err
	}
	spec := record.Score.Bars[bar]
	valid := func(index int) bool {
		return index >= 0 && index < len(track.Notes) && track.Notes[index].Bar == bar
	}
	seen := map[int]bool{}
	deleted := map[int]bool{}
	for _, index := range request.Delete {
		if !valid(index) || deleted[index] {
			return nil, apiError(http.StatusBadRequest, "invalid or duplicate deleted note")
		}
		deleted[index] = true
	}
	for _, change := range request.Notes {
		if change.Index == nil {
			return nil, apiError(http.StatusBadRequest, "note index is required")
		}
		index := *change.Index
		if !valid(index) || seen[index] || deleted[index] {
			return nil, apiError(http.StatusBadRequest, "invalid or duplicate note index")
		}
		seen[index] = true
		note := &track.Notes[index]
		if change.String == nil && change.Fret == nil && note.String == nil && note.Fret == nil {
			continue
		}
		pitch, err := editedPitch(track.Tuning, change.String, change.Fret)
		if err != nil {
			return nil, err
		}
		position, duration := note.PosQ.String(), note.DurQ.String()
		if change.Pos != nil {
			position = *change.Pos
		}
		if change.Dur != nil {
			duration = *change.Dur
		}
		pos, dur, err := noteTiming(position, duration, spec.LengthQ())
		if err != nil {
			return nil, err
		}
		if note.String == nil || note.Fret == nil || *note.String != *change.String || *note.Fret != *change.Fret ||
			!note.PosQ.Equal(pos) || !note.DurQ.Equal(dur) {
			note.String, note.Fret, note.Pitch, note.PosQ, note.DurQ, note.LowConf = change.String, change.Fret, pitch, pos, dur, false
		}
	}
	index := 0
	track.Notes = slices.DeleteFunc(track.Notes, func(score.Note) bool {
		remove := deleted[index]
		index++
		return remove
	})
	for _, addition := range request.Add {
		pitch, err := editedPitch(track.Tuning, addition.String, addition.Fret)
		if err != nil {
			return nil, err
		}
		if addition.Pos == nil || addition.Dur == nil {
			return nil, apiError(http.StatusBadRequest, "invalid note position or duration")
		}
		pos, dur, err := noteTiming(*addition.Pos, *addition.Dur, spec.LengthQ())
		if err != nil {
			return nil, err
		}
		onset := spec.StartTime + pos.Float()*60/spec.BPM
		track.Notes = append(track.Notes, score.Note{Bar: bar, PosQ: pos, DurQ: dur, Pitch: pitch,
			String: addition.String, Fret: addition.Fret, Sources: []string{"human"}, Velocity: 80, Conf: 1,
			Onset: onset, Offset: onset + dur.Float()*60/spec.BPM})
	}
	if len(deleted)+len(request.Add) != 0 {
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
	}
	path := filepath.Join(dir, "corrections", hash, "score.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	record.Revision++
	return correctionView(track, bar, hash, record.Revision), saveJSON(path, record)
}

func editedPitch(tuning []int, str, fret *int) (int, error) {
	if str == nil || fret == nil || *str < 1 || *str > len(tuning) || *fret < 0 || *fret > 36 {
		return 0, apiError(http.StatusBadRequest, "invalid string or fret")
	}
	pitch := tuning[*str-1] + *fret
	if pitch > 127 {
		return 0, apiError(http.StatusBadRequest, "pitch exceeds MIDI range")
	}
	return pitch, nil
}

var timing = regexp.MustCompile(`^[0-9]+(?:[/\.][0-9]+)?$`)

func noteTiming(position, duration string, length rat.Q) (rat.Q, rat.Q, error) {
	parse := func(text string) (*big.Rat, bool) {
		if len(text) > 32 || !timing.MatchString(text) {
			return nil, false
		}
		if top, bottom, fraction := strings.Cut(text, "/"); fraction {
			num, _ := new(big.Int).SetString(top, 10)
			den, _ := new(big.Int).SetString(bottom, 10)
			if den.Sign() == 0 {
				return nil, false
			}
			return new(big.Rat).SetFrac(num, den), true
		}
		return new(big.Rat).SetString(text)
	}
	pos, posOK := parse(position)
	dur, durOK := parse(duration)
	if !posOK || !durOK {
		return rat.Q{}, rat.Q{}, apiError(http.StatusBadRequest, "invalid note position or duration")
	}
	maxDenominator := big.NewInt(960)
	limit := big.NewRat(length.N, length.D)
	if dur.Sign() <= 0 || pos.Denom().Cmp(maxDenominator) > 0 || dur.Denom().Cmp(maxDenominator) > 0 ||
		new(big.Rat).Add(pos, dur).Cmp(limit) > 0 || !pos.Num().IsInt64() || !dur.Num().IsInt64() {
		return rat.Q{}, rat.Q{}, apiError(http.StatusBadRequest, "note position or duration is outside the bar")
	}
	return rat.New(pos.Num().Int64(), pos.Denom().Int64()), rat.New(dur.Num().Int64(), dur.Denom().Int64()), nil
}

func (server *Server) exportCorrections(r *http.Request) (any, error) {
	id := r.PathValue("project")
	dir, err := server.projectDir(id)
	if err != nil {
		return nil, err
	}
	server.edits.Lock()
	defer server.edits.Unlock()
	record, hash, err := corrections(dir)
	if err != nil {
		return nil, err
	}
	if record.Revision == 0 || server.jobs.active(id) != nil {
		return nil, apiError(http.StatusConflict, "save corrections before exporting")
	}
	relative := "corrections/" + hash + "/corrected.gp"
	target := filepath.Join(dir, relative)
	temp, err := os.CreateTemp(filepath.Dir(target), ".corrected-*.gp")
	if err != nil {
		return nil, err
	}
	defer os.Remove(temp.Name())
	if err := temp.Close(); err != nil {
		return nil, err
	}
	report, err := gp.Write(record.Score, temp.Name())
	if err != nil {
		return nil, err
	}
	if !report.Verified {
		return nil, apiError(http.StatusInternalServerError, "corrected score failed read-back verification")
	}
	return object{"path": relative}, os.Rename(temp.Name(), target)
}
