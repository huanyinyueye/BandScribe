package gui

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"

	"bandscribe/internal/pipeline"
	"bandscribe/internal/practice"
)

// registerPracticeRoutes wires backing-track export and the playback SoundFont.
func (server *Server) registerPracticeRoutes(router *http.ServeMux) {
	router.HandleFunc("GET /api/projects/{project}/practice/stems", jsonHandler(server.practiceStems))
	router.HandleFunc("POST /api/projects/{project}/practice/backing-track", jsonHandler(server.exportBackingTrack))
	router.HandleFunc("GET /api/soundfont", jsonHandler(soundFontStatus))
	router.HandleFunc("POST /api/soundfont/download", jsonHandler(startSoundFontDownload))
	router.HandleFunc("GET /api/soundfont/file", serveSoundFont)
}

func (server *Server) practiceStems(r *http.Request) (any, error) {
	dir, err := server.projectDir(r.PathValue("project"))
	if err != nil {
		return nil, err
	}
	stems, err := practice.Stems(dir)
	if errors.Is(err, practice.ErrNoStems) {
		return object{"stems": []string{}}, nil
	}
	return object{"stems": stems}, err
}

func (server *Server) exportBackingTrack(r *http.Request) (any, error) {
	id := r.PathValue("project")
	dir, err := server.projectDir(id)
	if err != nil {
		return nil, err
	}
	var options practice.Options
	if err := decode(r, &options); err != nil {
		return nil, err
	}
	if server.jobs.active(id) != nil {
		return nil, apiError(http.StatusConflict, "請等轉譜完成後再匯出伴奏")
	}
	relative := filepath.Join("exports", "practice", practice.FileName(options))
	target := filepath.Join(dir, relative)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return nil, err
	}
	result, err := practice.Export(r.Context(), dir, target, pipeline.AppRoot(), options)
	switch {
	case errors.Is(err, practice.ErrNoStems):
		return nil, apiError(http.StatusConflict, "這個專案還沒有分軌音訊，請先完成轉譜")
	case errors.Is(err, practice.ErrOptions):
		return nil, apiError(http.StatusBadRequest, "伴奏設定無效："+err.Error())
	case err != nil:
		return nil, err
	}
	return object{"path": filepath.ToSlash(relative), "stems": result.Stems, "speed": result.Speed,
		"semitones": result.Semitones, "format": result.Format}, nil
}

func soundFontStatus(*http.Request) (any, error) {
	return practice.SoundFontState()
}

func startSoundFontDownload(*http.Request) (any, error) {
	return practice.StartSoundFontDownload()
}

func serveSoundFont(w http.ResponseWriter, r *http.Request) {
	path, err := practice.SoundFontFile()
	if err != nil {
		writeError(w, err)
		return
	}
	if path == "" {
		writeError(w, apiError(http.StatusNotFound, "SoundFont has not been downloaded"))
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, path)
}
