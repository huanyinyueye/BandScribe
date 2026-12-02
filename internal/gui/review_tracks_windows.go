package gui

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"bandscribe/internal/score"
	"bandscribe/internal/scoreops"
	"bandscribe/internal/tab"
)

type reviewInstrument struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Family  string `json:"family"`
	Kind    string `json:"kind"`
	Program int    `json:"-"`
}

var reviewInstruments = []reviewInstrument{
	{"clean-guitar", "清音吉他", "guitar", "tab", 27},
	{"electric-guitar", "破音吉他", "guitar", "tab", 30},
	{"acoustic-guitar", "民謠吉他", "guitar", "tab", 25},
	{"bass", "電貝斯", "bass", "tab", 33},
	{"piano", "鋼琴", "piano", "staff", 0},
	{"electric-piano", "電鋼琴", "piano", "staff", 4},
	{"organ", "風琴", "other", "staff", 19},
	{"strings", "弦樂合奏", "other", "staff", 48},
	{"violin", "小提琴", "other", "staff", 40},
	{"cello", "大提琴", "other", "staff", 42},
	{"trumpet", "小號", "other", "staff", 56},
	{"saxophone", "中音薩克斯風", "other", "staff", 65},
	{"flute", "長笛", "other", "staff", 73},
	{"synth", "合成器", "other", "staff", 81},
	{"voice", "人聲", "vocals", "staff", 53},
	{"drums", "鼓組", "drums", "drums", 0},
}

func reviewView(dir string, record editedScore, hash string) object {
	tracks := make([]trackSummary, 0, len(record.Score.Tracks))
	for _, track := range record.Score.Tracks {
		summary := trackSummary{ID: track.ID, Name: track.Name, Family: track.Family, Kind: track.Kind,
			TuningKey: track.TuningKey, Info: track.Info, Notes: len(track.Notes)}
		for _, note := range track.Notes {
			if note.LowConf {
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
		"instruments": reviewInstruments, "tunings": tab.Tunings(), "export_current": exportCurrent}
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
	return reviewView(dir, record, hash), nil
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
		return nil, apiError(http.StatusBadRequest, "軌道名稱最多 60 個字。")
	}
	var instrument reviewInstrument
	for _, candidate := range reviewInstruments {
		if candidate.ID == request.Instrument {
			instrument = candidate
			break
		}
	}
	if instrument.ID == "" {
		return nil, apiError(http.StatusBadRequest, "請選擇樂器。")
	}
	if name == "" {
		name = instrument.Name
	}
	identifier := make([]byte, 8)
	if _, err := rand.Read(identifier); err != nil {
		return nil, err
	}
	track := score.Track{ID: "track-" + hex.EncodeToString(identifier), Name: name, Family: instrument.Family,
		Kind: instrument.Kind, MidiProgram: instrument.Program, Info: map[string]any{}}
	if track.Kind == "tab" {
		if request.Tuning == "" {
			request.Tuning = track.Family + "_standard"
		}
		tuning, err := tab.Lookup(request.Tuning, track.Family)
		if err != nil {
			return nil, apiError(http.StatusBadRequest, "請選擇這個樂器的調弦。")
		}
		track.TuningKey, track.Tuning = &tuning.Key, tuning.Strings
		track.Info["tuning_name"] = tuning.Name
	}

	server.edits.Lock()
	defer server.edits.Unlock()
	if server.jobs.active(id) != nil {
		return nil, apiError(http.StatusConflict, "請等轉譜完成後再新增軌道。")
	}
	record, hash, err := corrections(dir)
	if err != nil {
		return nil, err
	}
	if request.Revision == nil || request.Hash != hash || *request.Revision != record.Revision {
		return nil, apiError(http.StatusConflict, "譜面有更新，請重新載入再新增軌道。")
	}
	melodic := 0
	for _, existing := range record.Score.Tracks {
		if strings.EqualFold(existing.Name, name) {
			return nil, apiError(http.StatusConflict, "請為新軌道使用不同的名稱。")
		}
		if existing.Kind != "drums" {
			melodic++
		}
	}
	if len(record.Score.Tracks) >= 16 || (melodic >= 15 && track.Kind != "drums") {
		return nil, apiError(http.StatusBadRequest, "這份譜的樂器軌已達上限。")
	}
	record.Score.Tracks = append(record.Score.Tracks, track)
	saved, err := scoreops.Save(dir, scoreops.Version{Hash: hash, Revision: record.Revision}, record.Score, "add-track")
	if err != nil {
		return nil, scoreOperationError(err)
	}
	record.Revision = saved.Revision
	record.UndoRevision, record.RedoRevision = saved.Revision, 0
	result := reviewView(dir, record, hash)
	result["track_id"] = track.ID
	return result, nil
}
