package gui

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"bandscribe/internal/arrange"
	"bandscribe/internal/i18n"
	"bandscribe/internal/score"
	"bandscribe/internal/scoreops"
	"bandscribe/internal/tab"
)

// reviewInstruments are the instruments a new track (and 換成…) can use: the arrange
// catalog with its ranges, clefs and transpositions, plus a drum kit.
func reviewInstruments() []arrange.Instrument {
	return append(arrange.Instruments(), arrange.Instrument{ID: "drums", Name: "鼓組", Group: "drums", Family: "drums", Kind: "drums"})
}

// instrumentsIn names instruments in lang (api.instrument<ID>); 繁體中文 keeps the catalog's names.
func instrumentsIn(lang string, instruments []arrange.Instrument) []arrange.Instrument {
	for index := range instruments {
		instruments[index].Name = localLabel(lang, labelKey("instrument", instruments[index].ID), instruments[index].Name)
	}
	return instruments
}

func tuningInstrument(key string) string {
	for _, tuning := range tab.Tunings() {
		if tuning.Key == key {
			return tuning.Instrument
		}
	}
	return ""
}

func reviewView(lang, dir string, record editedScore, hash string) object {
	tracks := make([]trackSummary, 0, len(record.Score.Tracks))
	for _, track := range record.Score.Tracks {
		summary := trackSummary{ID: track.ID, Name: track.Name, Family: track.Family, Kind: track.Kind,
			TuningKey: track.TuningKey, Info: track.Info, Notes: len(track.Notes)}
		for _, note := range track.Notes {
			if note.NeedsReview() {
				summary.Low++
			}
		}
		tracks = append(tracks, summary)
	}
	correctionDir := filepath.Join(dir, "corrections", hash)
	scoreInfo, scoreErr := os.Stat(filepath.Join(correctionDir, "score.json"))
	exportInfo, exportErr := os.Stat(filepath.Join(correctionDir, "corrected.gp"))
	exportCurrent := scoreErr == nil && exportErr == nil && !exportInfo.ModTime().Before(scoreInfo.ModTime())
	return object{"score_hash": hash, "revision": record.Revision, "tracks": tracks,
		"bars": record.Score.Bars, "can_undo": record.UndoRevision > 0, "can_redo": record.RedoRevision > 0,
		"instruments": instrumentsIn(lang, reviewInstruments()), "tunings": tab.Tunings(), "export_current": exportCurrent,
		"saved_revision": savedRevision(dir, hash, record.Revision)}
}

func (server *Server) getReview(r *http.Request) (any, error) {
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
	return reviewView(i18n.FromRequest(r), dir, record, hash), nil
}

func (server *Server) addReviewTrack(r *http.Request) (any, error) {
	id := r.PathValue("project")
	dir, err := server.projectDir(id)
	if err != nil {
		return nil, err
	}
	var request struct {
		Hash       string `json:"score_hash"`
		Revision   *int   `json:"revision"`
		Instrument string `json:"instrument"`
		Name       string `json:"name"`
		Tuning     string `json:"tuning"`
	}
	if err := decode(r, &request); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(request.Name)
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) > 60 {
		return nil, apiError(http.StatusBadRequest, "api.trackNameTooLong")
	}
	var instrument arrange.Instrument
	for _, candidate := range reviewInstruments() {
		if candidate.ID == request.Instrument {
			instrument = candidate
			break
		}
	}
	if instrument.ID == "" {
		return nil, apiError(http.StatusBadRequest, "api.chooseInstrument")
	}
	if name == "" {
		name = instrumentsIn(i18n.FromRequest(r), []arrange.Instrument{instrument})[0].Name
	}
	identifier := make([]byte, 8)
	if _, err := rand.Read(identifier); err != nil {
		return nil, err
	}
	track := score.Track{ID: "track-" + hex.EncodeToString(identifier), Family: "drums", Kind: "drums", Info: map[string]any{}}
	if instrument.Kind != "drums" {
		instrument.Apply(&track, 0)
	}
	track.Name = name
	if track.Kind == "tab" && request.Tuning != "" && request.Tuning != *track.TuningKey {
		// Another tuning of the same instrument (a guitar tuning for a guitar, never for a ukulele).
		var tuning tab.Tuning
		for _, candidate := range tab.Tunings() {
			if candidate.Key == request.Tuning {
				tuning = candidate
			}
		}
		if tuning.Key == "" || tuning.Instrument != tuningInstrument(*track.TuningKey) {
			return nil, apiError(http.StatusBadRequest, "api.chooseTuning")
		}
		track.TuningKey, track.Tuning = &tuning.Key, tuning.Strings
		track.Info["tuning_name"] = tuning.Name
	}

	server.edits.Lock()
	defer server.edits.Unlock()
	if server.jobs.active(id) != nil {
		return nil, apiError(http.StatusConflict, "api.addTrackWaitJob")
	}
	record, hash, err := corrections(dir)
	if err != nil {
		return nil, err
	}
	if request.Revision == nil || request.Hash != hash || *request.Revision != record.Revision {
		return nil, apiError(http.StatusConflict, "api.addTrackScoreChanged")
	}
	melodic := 0
	for _, existing := range record.Score.Tracks {
		if strings.EqualFold(existing.Name, name) {
			return nil, apiError(http.StatusConflict, "api.trackNameTaken")
		}
		if existing.Kind != "drums" {
			melodic++
		}
	}
	if len(record.Score.Tracks) >= 16 || (melodic >= 15 && track.Kind != "drums") {
		return nil, apiError(http.StatusBadRequest, "api.trackLimit")
	}
	record.Score.Tracks = append(record.Score.Tracks, track)
	saved, err := scoreops.Save(dir, scoreops.Version{Hash: hash, Revision: record.Revision}, record.Score, "add-track")
	if err != nil {
		return nil, scoreOperationError(err)
	}
	record.Revision = saved.Revision
	record.UndoRevision, record.RedoRevision = saved.Revision, 0
	result := reviewView(i18n.FromRequest(r), dir, record, hash)
	result["track_id"] = track.ID
	return result, nil
}
