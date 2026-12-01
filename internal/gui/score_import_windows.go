package gui

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"bandscribe/internal/export/gp"
	"bandscribe/internal/export/musicxml"
	"bandscribe/internal/layout"
	"bandscribe/internal/rat"
	"bandscribe/internal/score"
)

const maxImportedScoreBytes = 20 << 20

func (server *Server) createScoreProject(w http.ResponseWriter, r *http.Request) {
	const maxFile = 64 << 20
	r.Body = http.MaxBytesReader(w, r.Body, 2*maxFile+maxImportedScoreBytes+(1<<20))
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		writeError(w, apiError(http.StatusBadRequest, "無法讀取匯入的樂譜檔案。"))
		return
	}
	defer r.MultipartForm.RemoveAll()
	result, err := server.saveImportedScore(r, maxFile)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (server *Server) saveImportedScore(r *http.Request, maxFile int64) (object, error) {
	source, header, err := r.FormFile("file")
	if err != nil {
		return nil, apiError(http.StatusBadRequest, "缺少原始樂譜。")
	}
	defer source.Close()
	filename := header.Filename
	ext := strings.ToLower(filepath.Ext(filename))
	formats := []string{".pdf", ".gp", ".gpx", ".gp3", ".gp4", ".gp5", ".xml", ".musicxml", ".mxl", ".alphatex", ".atex", ".tex"}
	if filepath.Base(filename) != filename || !filepath.IsLocal(filename) || strings.ContainsAny(filename, "/\\:") ||
		!slices.Contains(formats, ext) || header.Size == 0 || header.Size > maxFile {
		return nil, apiError(http.StatusBadRequest, "檔名、樂譜格式或大小不符。原始檔上限為 64 MiB。")
	}
	scoreFile, scoreHeader, err := r.FormFile("score")
	if err != nil {
		return nil, apiError(http.StatusBadRequest, "缺少可編輯樂譜。")
	}
	defer scoreFile.Close()
	if scoreHeader.Size > maxImportedScoreBytes {
		return nil, apiError(http.StatusBadRequest, "可編輯樂譜資料超過 20 MiB。")
	}
	sheet, err := readImportedScore(scoreFile)
	if err != nil {
		return nil, err
	}
	pending, err := os.MkdirTemp(server.projects.Name(), ".score-import-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(pending)
	run := filepath.Join(pending, "run")
	if err := os.MkdirAll(run, 0o755); err != nil {
		return nil, err
	}
	if err := sheet.Save(filepath.Join(run, "score.json")); err != nil {
		return nil, err
	}
	report, err := gp.Write(sheet, filepath.Join(run, "exports", "Imported.gp"))
	if err != nil {
		return nil, apiError(http.StatusUnprocessableEntity, fmt.Sprintf("無法產生可編輯譜面（%v）。", err))
	}
	if !report.Verified {
		return nil, apiError(http.StatusUnprocessableEntity, "可編輯譜面回讀有差異。"+strings.Join(report.Mismatches, "；"))
	}
	if err := os.Mkdir(filepath.Join(pending, "original"), 0o755); err != nil {
		return nil, err
	}
	original := "original/" + filename
	if err := copyImportedFile(source, filepath.Join(pending, original)); err != nil {
		return nil, err
	}
	if ext == ".pdf" {
		recognized, header, err := r.FormFile("recognized")
		if err != nil {
			return nil, apiError(http.StatusBadRequest, "缺少 PDF 辨識結果。")
		}
		defer recognized.Close()
		ext := strings.ToLower(filepath.Ext(header.Filename))
		if (ext != ".mxl" && ext != ".musicxml") || header.Size == 0 || header.Size > maxFile {
			return nil, apiError(http.StatusBadRequest, "PDF 辨識結果的格式或大小不符。")
		}
		if err := copyImportedFile(recognized, filepath.Join(pending, "recognized"+ext)); err != nil {
			return nil, err
		}
	}
	var random [16]byte
	rand.Read(random[:])
	id := hex.EncodeToString(random[:])
	meta := object{"id": id, "name": sheet.Title, "filename": filename, "original": original,
		"kind": "score", "created": timestamp(time.Now())}
	if err := saveJSON(filepath.Join(pending, "project.json"), meta); err != nil {
		return nil, err
	}
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	return meta, os.Rename(pending, filepath.Join(server.projects.Name(), id))
}

func (server *Server) convertScoreMusicXML(w http.ResponseWriter, r *http.Request) {
	sheet, err := readImportedScore(http.MaxBytesReader(w, r.Body, maxImportedScoreBytes))
	if err != nil {
		writeError(w, err)
		return
	}
	data, err := musicxml.Bytes(sheet)
	if err != nil {
		writeError(w, apiError(http.StatusUnprocessableEntity, fmt.Sprintf("無法產生 MusicXML（%v）。", err)))
		return
	}
	w.Header().Set("Content-Type", "application/vnd.recordare.musicxml+xml")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func readImportedScore(reader io.Reader) (*score.Score, error) {
	data, err := io.ReadAll(reader)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return nil, apiError(http.StatusRequestEntityTooLarge, "可編輯樂譜資料超過 20 MiB。")
		}
		return nil, err
	}
	sheet, err := score.Parse(data)
	if err != nil {
		return nil, apiError(http.StatusBadRequest, "無法讀取可編輯樂譜。")
	}
	if err := validateImportedScore(sheet); err != nil {
		return nil, apiError(http.StatusUnprocessableEntity, err.Error())
	}
	bars, err := score.NormalizeSinglePassRepeat(sheet.Bars)
	if err != nil {
		return nil, apiError(http.StatusUnprocessableEntity, fmt.Sprintf("無法安全轉入反覆記號（%v）。", err))
	}
	sheet.Bars = bars
	return sheet, nil
}

func copyImportedFile(source io.Reader, path string) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	_, err = io.Copy(file, source)
	return errors.Join(err, file.Close())
}

func validateImportedScore(sheet *score.Score) error {
	if len(sheet.Bars) == 0 || len(sheet.Bars) > 2000 || len(sheet.Tracks) == 0 || len(sheet.Tracks) > 24 {
		return fmt.Errorf("每個匯入專案須有 1–2000 小節和 1–24 軌")
	}
	boundary := rat.Int(0)
	for index, bar := range sheet.Bars {
		if bar.Index != index || !bar.StartQ.Equal(boundary) || bar.Numerator > 32 ||
			!slices.Contains([]int{1, 2, 4, 8, 16, 32}, bar.Denominator) || bar.BPM <= 0 ||
			bar.StartTime < 0 || bar.EndTime <= bar.StartTime {
			return fmt.Errorf("第 %d 小節的拍號或時間無法轉入", index+1)
		}
		boundary = bar.EndQ()
	}
	names, ids := map[string]bool{}, map[string]bool{}
	for index := range sheet.Tracks {
		track := &sheet.Tracks[index]
		if track.ID == "" || ids[track.ID] || track.Name == "" || names[track.Name] ||
			track.MidiProgram < 0 || track.MidiProgram > 127 || len(track.Notes) == 0 ||
			(track.Kind != "staff" && track.Kind != "tab" && track.Kind != "drums") || len(track.Tuning) > 12 ||
			(track.Kind == "drums" && len(track.Tuning) != 0) ||
			(track.Kind == "tab" && len(track.Tuning) == 0) {
			return fmt.Errorf("第 %d 軌「%s」的樂器或音符資料無法轉入", index+1, track.Name)
		}
		ids[track.ID], names[track.Name] = true, true
		for _, note := range track.Notes {
			bar := sheet.Bars[note.Bar]
			if note.Pitch < 0 || note.Pitch > 127 || note.PosQ.Sign() < 0 || !note.PosQ.Less(bar.LengthQ()) ||
				note.DurQ.Sign() <= 0 || boundary.Less(bar.StartQ.Add(note.PosQ).Add(note.DurQ)) {
				return fmt.Errorf("「%s」第 %d 小節有無法轉入的音高或時值", track.Name, note.Bar+1)
			}
			if track.Kind == "tab" && (note.String == nil || *note.String < 1 || *note.String > len(track.Tuning) ||
				note.Fret == nil || *note.Fret < 0 || *note.Fret > 36 || track.Tuning[*note.String-1]+*note.Fret != note.Pitch) {
				return fmt.Errorf("「%s」第 %d 小節有無法轉入的指法", track.Name, note.Bar+1)
			}
			if track.Kind == "drums" && (!gp.CanImportDrumPitch(note.Pitch) || note.String != nil || note.Fret != nil) {
				return fmt.Errorf("「%s」第 %d 小節有無法保留原音色的鼓件（MIDI %d）。可以取消勾選此軌，並保留原檔",
					track.Name, note.Bar+1, note.Pitch)
			}
		}
		if track.Kind == "drums" {
			if track.Info == nil {
				track.Info = make(map[string]any)
			}
			track.Info["imported_drums"] = true
		}
		if err := checkImportedTiming(track, sheet.Bars); err != nil {
			return err
		}
	}
	return nil
}

func checkImportedTiming(track *score.Track, bars []score.Bar) error {
	ends := make(map[*score.Note]rat.Q, len(track.Notes))
	timingError := func(note *score.Note) error {
		return fmt.Errorf("「%s」第 %d 小節的第 %d 聲部有無法完整轉入的拍位或時值（MIDI %d）",
			track.Name, note.Bar+1, note.VoiceNumber(), note.Pitch)
	}
	for bar, voices := range layout.TrackVoices(track, bars) {
		for voice, beats := range voices {
			position := bars[bar].StartQ
			for _, beat := range beats {
				end := position.Add(beat.LengthQ)
				for _, note := range beat.Notes {
					expected, continued := ends[note]
					if !continued {
						expected = bars[note.Bar].StartQ.Add(note.PosQ)
					}
					if note.VoiceNumber() != voice+1 || !position.Equal(expected) || beat.IsTied(note) != continued {
						return timingError(note)
					}
					ends[note] = end
				}
				position = end
			}
		}
	}
	for index := range track.Notes {
		note := &track.Notes[index]
		if !ends[note].Equal(bars[note.Bar].StartQ.Add(note.PosQ).Add(note.DurQ)) {
			return timingError(note)
		}
	}
	return nil
}
