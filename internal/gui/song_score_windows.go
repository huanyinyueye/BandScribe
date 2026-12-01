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
