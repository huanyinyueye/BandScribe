package gui

import (
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"

	"bandscribe/internal/audio"
	"bandscribe/internal/pyfmt"
)

// envelopeRate is the default columns per second: enough to see drum transients at the piano
// roll's closest zoom without sending the samples. ?rate= asks for a coarser or finer one.
const envelopeRate = 200

var stemName = regexp.MustCompile(`^[a-z0-9_]+$`)

// registerEnvelopeRoutes serves a fine min/max envelope of the original or one stem, for drawing
// the recording under the piano roll.
func (server *Server) registerEnvelopeRoutes(router *http.ServeMux) {
	router.HandleFunc("GET /api/projects/{project}/envelope", jsonHandler(server.envelope))
	router.HandleFunc("GET /api/projects/{project}/spectrum", server.spectrum)
}

// sourcePath is the original recording ("" or "input") or one separated stem.
func sourcePath(dir, source string) (string, error) {
	switch {
	case source == "" || source == "input":
		return inputFile(dir)
	case stemName.MatchString(source):
		path := filepath.Join(dir, "run", "stems", source+".wav")
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
			return "", apiError(http.StatusNotFound, "no such stem")
		}
		return path, nil
	}
	return "", apiError(http.StatusBadRequest, "bad source")
}

func (server *Server) envelope(r *http.Request) (any, error) {
	dir, err := server.projectDir(r.PathValue("project"))
	if err != nil {
		return nil, err
	}
	path, err := sourcePath(dir, r.URL.Query().Get("source"))
	if err != nil {
		return nil, err
	}
	rate := float64(envelopeRate)
	if value := r.URL.Query().Get("rate"); value != "" {
		if rate, err = strconv.ParseFloat(value, 64); err != nil || rate <= 0 || rate > 1000 {
			return nil, apiError(http.StatusBadRequest, "bad rate")
		}
	}
	return server.signals.get(r.Context(), path, "envelope:"+strconv.FormatFloat(rate, 'g', -1, 64), server.decodeSignal,
		func(signal audio.Input) object { return envelopeOf(signal, rate) })
}

func envelopeOf(signal audio.Input, rate float64) object {
	mono := signal.Mono()
	hop := max(1, int(float64(signal.Rate)/rate))
	count := (len(mono) + hop - 1) / hop
	low, high := make([]float64, count), make([]float64, count)
	peak := 0.0
	for frame := range count {
		lo, hi := math.Inf(1), math.Inf(-1)
		for _, sample := range mono[frame*hop : min(len(mono), (frame+1)*hop)] {
			value := float64(sample)
			lo, hi = min(lo, value), max(hi, value)
		}
		low[frame], high[frame] = pyfmt.Round(lo, 3), pyfmt.Round(hi, 3)
		peak = max(peak, -lo, hi)
	}
	return object{"rate": float64(signal.Rate) / float64(hop), "min": low, "max": high,
		"peak": pyfmt.Round(peak, 4), "duration": pyfmt.Round(signal.Duration(), 3)}
}
