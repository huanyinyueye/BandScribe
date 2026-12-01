package gui

import (
	"net/http"

	"bandscribe/internal/scoreops"
)

func (server *Server) querySongScore(r *http.Request) (any, error) {
	dir, err := server.projectDir(r.PathValue("project"))
	if err != nil {
		return nil, err
	}
	var request scoreops.SongQuery
	if err := decode(r, &request); err != nil {
		return nil, err
	}
	result, err := scoreops.QuerySong(dir, request)
	return result, scoreOperationError(err)
}

// registerSongRoutes adds the song editors' queries: the bar details they pick from and the
// note-level dry run they show before an edit is applied through /review/score/edit.
func (server *Server) registerSongRoutes(router *http.ServeMux) {
	router.HandleFunc("POST /api/projects/{project}/review/score/song", jsonHandler(server.querySongScore))
	router.HandleFunc("POST /api/projects/{project}/review/score/song/preview", jsonHandler(server.previewSongEdit))
}

func (server *Server) previewSongEdit(r *http.Request) (any, error) {
	dir, err := server.projectDir(r.PathValue("project"))
	if err != nil {
		return nil, err
	}
	request := scoreops.EditRequest{Version: scoreops.Version{Revision: -1}}
	if err := decode(r, &request); err != nil {
		return nil, err
	}
	result, err := scoreops.PreviewEdit(dir, request)
	return result, scoreOperationError(err)
}
