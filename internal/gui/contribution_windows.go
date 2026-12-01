package gui

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"bandscribe/internal/export/gp"
)

const contributionConsentScope = "audio_score_model_improvement"

type contributionFile struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}

type contributionManifest struct {
	SchemaVersion      int              `json:"schema_version"`
	ConsentScope       string           `json:"consent_scope"`
	Audio              contributionFile `json:"audio"`
	CorrectedScore     contributionFile `json:"corrected_score"`
	BaseScoreSHA256    string           `json:"base_score_sha256"`
	CorrectionRevision int              `json:"correction_revision"`
	Alignment          *alignment       `json:"alignment,omitempty"`
	runAudioSHA256     string
}

func (server *Server) exportContribution(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Consent            bool   `json:"consent"`
		ConsentScope       string `json:"consent_scope"`
		BaseScoreSHA256    string `json:"base_score_sha256"`
		CorrectionRevision int    `json:"correction_revision"`
	}
	if err := decode(r, &request); err != nil {
		writeError(w, err)
		return
	}
	if !request.Consent || request.ConsentScope != contributionConsentScope {
		writeError(w, apiError(http.StatusBadRequest, "請先確認你有權分享，並同意貢獻資料的用途。"))
		return
	}

	id := r.PathValue("project")
	dir, err := server.projectDir(id)
	if err != nil {
		writeError(w, err)
		return
	}
	archive, err := os.CreateTemp("", "bandscribe-contribution-*.zip")
	if err != nil {
		writeError(w, err)
		return
	}
	defer os.Remove(archive.Name())
	defer archive.Close()

	if err := server.writeContribution(r, id, dir, request.BaseScoreSHA256, request.CorrectionRevision, archive); err != nil {
		if r.Context().Err() == nil {
			writeError(w, err)
		}
		return
	}

	filename := "bandscribe-contribution-" + id + ".zip"
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filename}))
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, filename, time.Time{}, archive)
}

func (server *Server) contributionSnapshot(id, dir string) (editedScore, contributionManifest, error) {
	server.edits.Lock()
	defer server.edits.Unlock()

	if server.jobs.active(id) != nil {
		return editedScore{}, contributionManifest{}, apiError(http.StatusConflict, "請等轉譜完成後再打包。")
	}
	record, hash, err := corrections(dir)
	if err != nil {
		return editedScore{}, contributionManifest{}, err
	}
	if record.Revision <= 0 {
		return editedScore{}, contributionManifest{}, apiError(http.StatusConflict, "請先在審譜頁儲存改音。")
	}
	saved, err := readAlignment(dir, hash)
	if err != nil {
		return editedScore{}, contributionManifest{}, err
	}
	var run struct {
		Audio struct {
			SHA256 string `json:"sha256"`
		} `json:"audio"`
	}
	if _, err := readJSON(filepath.Join(dir, "run", "manifest.json"), &run); err != nil {
		return editedScore{}, contributionManifest{}, err
	}
	manifest := contributionManifest{
		SchemaVersion:      1,
		ConsentScope:       contributionConsentScope,
		BaseScoreSHA256:    hash,
		CorrectionRevision: record.Revision,
		runAudioSHA256:     run.Audio.SHA256,
	}
	if saved.Revision > 0 && !saved.Stale {
		manifest.Alignment = &saved
	}
	return record, manifest, nil
}

func (server *Server) writeContribution(r *http.Request, id, dir, baseHash string, revision int, destination io.Writer) error {
	record, manifest, err := server.contributionSnapshot(id, dir)
	if err != nil {
		return err
	}
	if baseHash != manifest.BaseScoreSHA256 || revision != record.Revision {
		return apiError(http.StatusConflict, "修訂譜已更新。請重新開啟審譜後確認要貢獻的版本。")
	}
	source, err := inputFile(dir)
	if err != nil {
		return err
	}
	project, err := server.projects.OpenRoot(id)
	if err != nil {
		return err
	}
	defer project.Close()
	audio, err := project.Open(filepath.Base(source))
	if err != nil {
		return err
	}
	defer audio.Close()
	stop := context.AfterFunc(r.Context(), func() { _ = audio.Close() })
	defer stop()
	info, err := audio.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return apiError(http.StatusConflict, "找不到可打包的原始錄音。")
	}

	scoreFile, err := os.CreateTemp("", "bandscribe-contribution-*.gp")
	if err != nil {
		return err
	}
	defer os.Remove(scoreFile.Name())
	if err := scoreFile.Close(); err != nil {
		return err
	}
	report, err := gp.Write(record.Score, scoreFile.Name())
	if err != nil {
		return err
	}
	if !report.Verified {
		return apiError(http.StatusInternalServerError, "無法驗證修訂譜，請重新檢查已儲存的改音。")
	}
	corrected, err := os.Open(scoreFile.Name())
	if err != nil {
		return err
	}
	defer corrected.Close()

	archive := zip.NewWriter(destination)
	manifest.Audio, err = writeContributionFile(archive, "audio/original"+filepath.Ext(source), audio)
	if err != nil {
		return err
	}
	if manifest.Audio.Bytes != info.Size() ||
		(manifest.runAudioSHA256 != "" && manifest.Audio.SHA256 != manifest.runAudioSHA256) {
		return apiError(http.StatusConflict, "原始錄音與這次轉譜使用的檔案不一致。")
	}
	manifest.CorrectedScore, err = writeContributionFile(archive, "score/corrected.gp", corrected)
	if err != nil {
		return err
	}
	entry, err := archive.Create("manifest.json")
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(entry)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(manifest); err != nil {
		return err
	}
	return archive.Close()
}

func writeContributionFile(archive *zip.Writer, path string, source io.Reader) (contributionFile, error) {
	entry, err := archive.CreateHeader(&zip.FileHeader{Name: path, Method: zip.Store})
	if err != nil {
		return contributionFile{}, err
	}
	digest := sha256.New()
	size, err := io.Copy(io.MultiWriter(entry, digest), source)
	return contributionFile{Path: path, SHA256: hex.EncodeToString(digest.Sum(nil)), Bytes: size}, err
}
