package gui

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"bandscribe/internal/spectrum"
)

// spectrumLocks keeps two requests for the same picture from computing it twice.
var spectrumLocks sync.Map

// spectrum serves the log-frequency picture of the original or a stem, one channel of it, as
// raw bytes (frame-major, spectrum.Rows per frame) with the layout in X-Spectrum-* headers. It is
// computed once and kept in the project's run/cache folder, keyed by the audio file's size and
// time, so a rerun's new stems get a new picture.
func (server *Server) spectrum(w http.ResponseWriter, r *http.Request) {
	data, err := server.spectrumBytes(r)
	if err != nil {
		writeError(w, err)
		return
	}
	header := w.Header()
	header.Set("Content-Type", "application/octet-stream")
	header.Set("Cache-Control", "no-cache")
	header.Set("X-Spectrum-Fps", strconv.Itoa(spectrum.FPS))
	header.Set("X-Spectrum-Rows", strconv.Itoa(spectrum.Rows))
	header.Set("X-Spectrum-Low", strconv.Itoa(spectrum.LowMIDI))
	header.Set("X-Spectrum-Per-Semitone", strconv.Itoa(spectrum.PerSemitone))
	header.Set("Access-Control-Expose-Headers", "X-Spectrum-Fps, X-Spectrum-Rows, X-Spectrum-Low, X-Spectrum-Per-Semitone")
	_, _ = w.Write(data)
}

func (server *Server) spectrumBytes(r *http.Request) ([]byte, error) {
	dir, err := server.projectDir(r.PathValue("project"))
	if err != nil {
		return nil, err
	}
	source := r.URL.Query().Get("source")
	path, err := sourcePath(dir, source)
	if err != nil {
		return nil, err
	}
	channel := spectrum.Channel(r.URL.Query().Get("channel"))
	switch channel {
	case "":
		channel = spectrum.Mix
	case spectrum.Mix, spectrum.Left, spectrum.Right, spectrum.Side:
	default:
		return nil, apiError(http.StatusBadRequest, "bad channel")
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if source == "" {
		source = "input"
	}
	folder := filepath.Join(dir, "run", "cache", "spectrum")
	prefix := fmt.Sprintf("%s.%s.", source, channel)
	cached := filepath.Join(folder, fmt.Sprintf("%s%d-%d.v2.bin", prefix, info.Size(), info.ModTime().UnixNano()))
	lock, _ := spectrumLocks.LoadOrStore(cached, &sync.Mutex{})
	lock.(*sync.Mutex).Lock()
	defer lock.(*sync.Mutex).Unlock()
	if data, err := os.ReadFile(cached); err == nil && len(data)%spectrum.Rows == 0 {
		return data, nil
	}
	select {
	case server.signals.decodes <- struct{}{}:
		defer func() { <-server.signals.decodes }()
	case <-r.Context().Done():
		return nil, r.Context().Err()
	}
	signal, err := server.decodeSignal(r.Context(), path)
	if err != nil {
		return nil, err
	}
	result := spectrum.Compute(spectrum.Pick(signal.Data, signal.Channels, channel), signal.Rate)
	if err := os.MkdirAll(folder, 0o755); err == nil {
		// Drop pictures of earlier versions of this file, then keep this one.
		if old, err := filepath.Glob(filepath.Join(folder, prefix+"*")); err == nil {
			for _, name := range old {
				if name != cached && strings.HasPrefix(filepath.Base(name), prefix) {
					_ = os.Remove(name)
				}
			}
		}
		tmp := cached + ".tmp"
		if os.WriteFile(tmp, result.Data, 0o644) == nil {
			_ = os.Rename(tmp, cached)
		}
	}
	return result.Data, nil
}
