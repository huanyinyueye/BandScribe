package gui

import (
	"errors"
	"net/http"
	"strconv"

	"bandscribe/internal/scoreops"
)

func scoreOperationError(err error) error {
	switch {
	case errors.Is(err, scoreops.ErrNoScore):
		return apiError(http.StatusNotFound, err.Error())
	case errors.Is(err, scoreops.ErrInvalid):
		return apiError(http.StatusBadRequest, err.Error())
	case errors.Is(err, scoreops.ErrConflict), errors.Is(err, scoreops.ErrNoUndo), errors.Is(err, scoreops.ErrNoRedo), errors.Is(err, scoreops.ErrNoChanges):
		return apiError(http.StatusConflict, err.Error())
	default:
		return err
	}
}

func (server *Server) editScore(r *http.Request) (any, error) {
	id := r.PathValue("project")
	dir, err := server.projectDir(id)
	if err != nil {
		return nil, err
	}
	request := scoreops.EditRequest{Version: scoreops.Version{Revision: -1}}
	if err := decode(r, &request); err != nil {
		return nil, err
	}
	server.edits.Lock()
	defer server.edits.Unlock()
	if server.jobs.active(id) != nil {
		return nil, apiError(http.StatusConflict, "wait for transcription to finish")
	}
	result, err := scoreops.Edit(dir, request)
	return result, scoreOperationError(err)
}

func (server *Server) undoScore(r *http.Request) (any, error) {
	return server.stepScore(r, scoreops.Undo)
}

func (server *Server) redoScore(r *http.Request) (any, error) {
	return server.stepScore(r, scoreops.Redo)
}

func (server *Server) stepScore(r *http.Request, step func(string, scoreops.Version) (scoreops.EditResult, error)) (any, error) {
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
	result, err := step(dir, request)
	return result, scoreOperationError(err)
}

func (server *Server) scoreHistory(r *http.Request) (any, error) {
	dir, err := server.projectDir(r.PathValue("project"))
	if err != nil {
		return nil, err
	}
	entries, version, err := scoreops.History(dir)
	return object{"score_hash": version.Hash, "revision": version.Revision, "history": entries}, scoreOperationError(err)
}

func (server *Server) scoreSections(r *http.Request) (any, error) {
	dir, err := server.projectDir(r.PathValue("project"))
	if err != nil {
		return nil, err
	}
	suggestions, err := scoreops.SectionSuggestions(dir)
	return object{"suggestions": suggestions}, scoreOperationError(err)
}

func (server *Server) exportScoreRevision(r *http.Request) (any, error) {
	id := r.PathValue("project")
	dir, err := server.projectDir(id)
	if err != nil {
		return nil, err
	}
	var request struct {
		scoreops.Version
		Format string `json:"format"`
	}
	request.Revision = -1
	if err := decode(r, &request); err != nil {
		return nil, err
	}
	server.edits.Lock()
	defer server.edits.Unlock()
	if server.jobs.active(id) != nil {
		return nil, apiError(http.StatusConflict, "wait for transcription to finish")
	}
	path, err := scoreops.WriteReviewExport(dir, request.Version, request.Format)
	return object{"path": path}, scoreOperationError(err)
}

func (server *Server) queryScore(r *http.Request) (any, error) {
	dir, err := server.projectDir(r.PathValue("project"))
	if err != nil {
		return nil, err
	}
	values := r.URL.Query()
	request := scoreops.Query{TrackID: values.Get("track_id"), LowConfidence: values.Get("low_confidence") == "true"}
	for name, target := range map[string]**int{"first": &request.First, "last": &request.Last} {
		if text := values.Get(name); text != "" {
			value, err := strconv.Atoi(text)
			if err != nil {
				return nil, apiError(http.StatusBadRequest, "invalid "+name+" bar index")
			}
			*target = &value
		}
	}
	record, version, err := scoreops.Inspect(dir, request)
	return object{"score_hash": version.Hash, "revision": version.Revision, "score": record.Score}, scoreOperationError(err)
}
