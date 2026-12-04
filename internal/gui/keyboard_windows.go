package gui

import (
	"net/http"

	"bandscribe/internal/scoreops"
)

// registerKeyboardRoutes serves the keyboard panel. Changes use POST review/score/edit with
// set-hand-split, set-sustain-pedal or set-transposition, like `bandscribe-cli score edit`.
func (server *Server) registerKeyboardRoutes(router *http.ServeMux) {
	router.HandleFunc("GET /api/projects/{project}/review/keyboard", jsonHandler(server.keyboard))
}

func (server *Server) keyboard(r *http.Request) (any, error) {
	dir, err := server.projectDir(r.PathValue("project"))
	if err != nil {
		return nil, err
	}
	track := r.URL.Query().Get("track_id")
	if track == "" {
		return nil, apiError(http.StatusBadRequest, "api.chooseTrack")
	}
	report, err := scoreops.Keyboard(dir, track)
	return report, scoreOperationError(err)
}
