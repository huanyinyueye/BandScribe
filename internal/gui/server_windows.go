package gui

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"bandscribe/internal/pipeline"
	"bandscribe/internal/tab"
	"golang.org/x/sys/windows"
)

type object = map[string]any

type Server struct {
	runtime  *pipeline.Runtime
	projects *os.Root
	jobs     jobQueue
	edits    sync.Mutex
	handler  http.Handler
}

func Open(rt *pipeline.Runtime, projects, dist, host string) (*Server, error) {
	if projects == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		projects = filepath.Join(home, ".cache", "bandscribe", "projects")
	}
	projects, err := filepath.Abs(projects)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(projects, 0o755); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(projects)
	if err != nil {
		return nil, err
	}
	server := &Server{runtime: rt, projects: root}
	server.jobs.start(rt)
	router := http.NewServeMux()
	router.HandleFunc("GET /api/info", jsonHandler(server.info))
	router.HandleFunc("GET /api/doctor", jsonHandler(server.doctor))
	router.HandleFunc("GET /api/projects", jsonHandler(server.list))
	router.HandleFunc("POST /api/projects", jsonHandler(server.upload))
	router.HandleFunc("GET /api/projects/{project}", jsonHandler(server.project))
	router.HandleFunc("POST /api/projects/{project}/reference", jsonHandler(server.uploadReference))
	router.HandleFunc("DELETE /api/projects/{project}/reference", jsonHandler(server.clearReference))
	router.HandleFunc("POST /api/projects/{project}/analyze", jsonHandler(server.analyze))
	router.HandleFunc("GET /api/projects/{project}/alignment", jsonHandler(server.getAlignment))
	router.HandleFunc("PUT /api/projects/{project}/alignment", jsonHandler(server.putAlignment))
	router.HandleFunc("GET /api/projects/{project}/corrections/{track}/{bar}", jsonHandler(server.getCorrections))
	router.HandleFunc("PUT /api/projects/{project}/corrections/{track}/{bar}", jsonHandler(server.putCorrections))
	router.HandleFunc("POST /api/projects/{project}/corrections/export", jsonHandler(server.exportCorrections))
	router.HandleFunc("POST /api/projects/{project}/run", jsonHandler(server.submit))
	router.HandleFunc("POST /api/projects/{project}/stems/{stem}/override", jsonHandler(server.override))
	router.HandleFunc("GET /api/projects/{project}/files/{path...}", server.serveProjectFile)
	router.HandleFunc("POST /api/projects/{project}/open-folder", jsonHandler(server.openFolder))
	router.HandleFunc("GET /api/jobs/{job}", jsonHandler(server.job))
	router.HandleFunc("POST /api/jobs/{job}/cancel", jsonHandler(server.cancel))
	router.HandleFunc("GET /api/ws/jobs/{job}", server.watch)
	router.HandleFunc("POST /api/shutdown", jsonHandler(func(*http.Request) (any, error) {
		return nil, apiError(http.StatusForbidden, "shutdown is unavailable")
	}))
	router.Handle("GET /", http.FileServer(http.Dir(dist)))
	guard := http.NewCrossOriginProtection().Handler(router)
	server.handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host {
			writeError(w, apiError(http.StatusForbidden, "invalid host"))
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		guard.ServeHTTP(w, r)
	})
	return server, nil
}

func (server *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	server.handler.ServeHTTP(w, r)
}

func (server *Server) Close() error {
	server.jobs.close()
	return server.projects.Close()
}

type requestError struct {
	status int
	detail string
}

func (err *requestError) Error() string { return err.detail }

func apiError(status int, message string) error {
	return &requestError{status, message}
}

func writeError(w http.ResponseWriter, err error) {
	var expected *requestError
	if errors.As(err, &expected) {
		writeJSON(w, expected.status, object{"detail": expected.detail})
		return
	}
	log.Print(err)
	writeJSON(w, http.StatusInternalServerError, object{"detail": "BandScribe could not complete the request"})
}

func jsonHandler(handler func(*http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		result, err := handler(r)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, result)
	}
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(data); err != nil {
		log.Print(err)
	}
}

func decode(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, 2<<20))
	if err := decoder.Decode(target); err != nil {
		return apiError(http.StatusBadRequest, "invalid JSON: "+err.Error())
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
		return apiError(http.StatusBadRequest, "expected a single JSON value")
	}
	return nil
}

func readJSON(path string, value any) (bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal(data, value)
}

func saveJSON(path string, data any) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".json-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := errors.Join(json.NewEncoder(file).Encode(data), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func (server *Server) info(*http.Request) (any, error) {
	defaults := map[string]pipeline.Config{}
	for _, profile := range []string{"quality", "balanced"} {
		config, err := server.runtime.Config(profile)
		if err != nil {
			return nil, err
		}
		defaults[profile] = config
	}
	raw, err := server.runtime.RawDefaults()
	if err != nil {
		return nil, err
	}
	entries := server.runtime.ModelEntries()
	ids := make([]string, 0, len(entries))
	for id := range entries {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	models := make([]object, 0, len(entries))
	for _, id := range ids {
		entry := entries[id]
		noncommercial := entry.License.Weights != nil && strings.Contains(strings.ToUpper(*entry.License.Weights), "-NC")
		models = append(models, object{"id": id, "name": entry.Name, "task": entry.Task, "status": entry.Status,
			"version": entry.Version, "license_code": entry.License.Code, "license_weights": entry.License.Weights,
			"license_note": entry.License.Note, "non_commercial": noncommercial, "gated": entry.Gated,
			"source_urls": entry.SourceURLs, "vram_note": entry.VRAM.Note})
	}
	return object{"version": pipeline.Version, "defaults": defaults, "raw_defaults": raw,
		"tunings": tab.Tunings(), "models": models,
		"notice": "Personal, non-commercial use only: the default pipeline uses weights under CC BY-NC 4.0 (MuScriptor) and CC BY-NC-SA 4.0 (ADTOF). Output must not be used commercially."}, nil
}

func (server *Server) doctor(*http.Request) (any, error) {
	checks := []object{{"name": "Go + C++ runtime", "status": "ok", "summary": pipeline.Version}}
	for _, device := range server.runtime.Devices() {
		checks = append(checks, object{"name": fmt.Sprintf("audio.cpp (%s)", device.Backend),
			"status": "ok", "summary": device.Name})
	}
	overall := "ok"
	path := server.projects.Name()
	pathPtr, err := windows.UTF16PtrFromString(path)
	var available uint64
	if err == nil {
		err = windows.GetDiskFreeSpaceEx(pathPtr, &available, nil, nil)
	}
	disk := object{"name": "disk", "status": "ok", "details": object{"path": path}}
	if err != nil {
		disk["status"], disk["summary"] = "warn", fmt.Sprintf("cannot read free space at %s: %v", path, err)
	} else {
		free := float64(available) / (1 << 30)
		disk["summary"] = fmt.Sprintf("%.1f GB free at %s", free, path)
		disk["details"].(object)["free_gb"] = free
		if available < 20<<30 {
			disk["status"] = "warn"
			disk["hint"] = "model weights and stem caches need roughly 20 GB"
		}
	}
	if disk["status"] == "warn" {
		overall = "warn"
	}
	return object{"bandscribe_version": pipeline.Version, "overall": overall, "checks": append(checks, disk)}, nil
}

func timestamp(now time.Time) float64 {
	return float64(now.UnixNano()) / 1e9
}
