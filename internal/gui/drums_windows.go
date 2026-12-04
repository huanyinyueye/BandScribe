package gui

import (
	"net/http"

	"bandscribe/internal/drumkit"
	"bandscribe/internal/i18n"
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
	lang := i18n.FromRequest(r)
	summary.Kit = drumPiecesIn(lang, summary.Kit)
	for index := range summary.Tracks {
		pieces := summary.Tracks[index].Pieces
		for at := range pieces {
			pieces[at].Piece = drumPiecesIn(lang, []drumkit.Piece{pieces[at].Piece})[0]
		}
	}
	return summary, scoreOperationError(err)
}
