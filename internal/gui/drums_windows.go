package gui

import (
	"net/http"

	"bandscribe/internal/scoreops"
)

// registerDrumRoutes serves the drum kit and per-piece hit counts. Drum edits go through the
// shared POST …/review/score/edit with operation "set-drum-note".
func (server *Server) registerDrumRoutes(router *http.ServeMux) {
	router.HandleFunc("GET /api/projects/{project}/review/score/drums", jsonHandler(server.scoreDrums))
}

func (server *Server) scoreDrums(r *http.Request) (any, error) {
	dir, err := server.projectDir(r.PathValue("project"))
	if err != nil {
		return nil, err
	}
	summary, err := scoreops.Drums(dir, r.URL.Query().Get("track_id"))
	return summary, scoreOperationError(err)
}
