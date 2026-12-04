package gui

import (
	"net/http"
	"path/filepath"

	"bandscribe/internal/i18n"
	"bandscribe/internal/scoreops"
)

// The review page works like a document: every edit is stored at once as a revision (so nothing
// is lost and Ctrl+Z works), and 儲存 marks one revision as the saved one and writes it out as
// corrected.gp. The page shows "unsaved" while the current revision differs from the saved one.

type savedReview struct {
	ScoreHash string `json:"score_hash"`
	Revision  int    `json:"revision"`
}

func (server *Server) registerReviewSaveRoutes(router *http.ServeMux) {
	router.HandleFunc("POST /api/projects/{project}/review/save", jsonHandler(server.saveReview))
}

// The marker sits in the project folder, not under corrections/, where a folder means "edited".
func savedPath(dir string) string {
	return filepath.Join(dir, "review-saved.json")
}

// savedRevision is the revision last saved with 儲存. The first time a score is opened (an older
// project, or a new transcription) the marker starts at the current revision: before this marker
// existed, edits were saved bar by bar.
func savedRevision(dir, hash string, current int) int {
	var saved savedReview
	found, err := readJSON(savedPath(dir), &saved)
	if err != nil {
		return current
	}
	if !found || saved.ScoreHash != hash {
		_ = saveJSON(savedPath(dir), savedReview{hash, current})
		return current
	}
	return saved.Revision
}

func (server *Server) saveReview(r *http.Request) (any, error) {
	id := r.PathValue("project")
	dir, err := server.projectDir(id)
	if err != nil {
		return nil, err
	}
	request := scoreops.Version{Revision: -1}
	if err := decode(r, &request); err != nil {
		return nil, err
	}
	server.edits.Lock()
	defer server.edits.Unlock()
	if server.jobs.active(id) != nil {
		return nil, apiError(http.StatusConflict, "wait for transcription to finish")
	}
	record, hash, err := corrections(dir)
	if err != nil {
		return nil, err
	}
	if hash != request.Hash || record.Revision != request.Revision {
		return nil, scoreOperationError(scoreops.ErrConflict)
	}
	if record.Revision > 0 {
		if _, err := scoreops.WriteReviewExport(dir, request, "gp"); err != nil {
			return nil, scoreOperationError(err)
		}
	}
	if err := saveJSON(savedPath(dir), savedReview{hash, record.Revision}); err != nil {
		return nil, err
	}
	return reviewView(i18n.FromRequest(r), dir, record, hash), nil
}
