package gui

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"bandscribe/internal/appdata"
	"bandscribe/internal/contrib"
	"bandscribe/internal/i18n"
	"bandscribe/internal/layout"
	"bandscribe/internal/pipeline"
	"bandscribe/internal/shared"
	"bandscribe/internal/tab"
	"bandscribe/internal/update"
	"golang.org/x/sys/windows"
)

type object = map[string]any

type Server struct {
	runtime     *pipeline.Runtime
	projects    *os.Root
	jobs        jobQueue
	edits       sync.Mutex
	recognizing chan struct{}
	omr         omrEngine
	handler     http.Handler
	signals     *signalCache
	contrib     *contrib.Service
	shared      *shared.Service
}

func Open(rt *pipeline.Runtime, projects, dist, host string) (*Server, error) {
	if projects == "" {
		var err error
		if projects, err = appdata.Path("projects"); err != nil {
			return nil, err
		}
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
	server := &Server{runtime: rt, projects: root, recognizing: make(chan struct{}, 1), signals: newSignalCache()}
	server.jobs.start(rt, &server.edits)
	router := http.NewServeMux()
	router.HandleFunc("GET /api/info", jsonHandler(server.info))
	server.registerInstrumentSettingsRoutes(router)
	router.HandleFunc("GET /api/doctor", jsonHandler(server.doctor))
	router.HandleFunc("GET /api/update", jsonHandler(func(r *http.Request) (any, error) {
		return update.Check(r.Context(), pipeline.Version, r.URL.Query().Get("force") == "1"), nil
	}))
	router.HandleFunc("GET /api/models/setup", jsonHandler(server.modelSetup))
	router.HandleFunc("POST /api/models/setup/{model}", jsonHandler(server.prepareModel))
	router.HandleFunc("POST /api/models/open-folder", jsonHandler(server.openModelFolder))
	router.HandleFunc("DELETE /api/models/setup/{model}", jsonHandler(server.removeModel))
	router.HandleFunc("GET /api/storage", jsonHandler(server.storage))
	router.HandleFunc("POST /api/storage/clear-scratch", jsonHandler(server.clearScratch))
	router.HandleFunc("GET /api/scores/pdf-support", jsonHandler(server.pdfSupport))
	router.HandleFunc("POST /api/scores/recognize-pdf", server.recognizePDF)
	router.HandleFunc("POST /api/scores/pdf-engine", jsonHandler(server.installPDFEngine))
	router.HandleFunc("POST /api/scores/catalog", jsonHandler(searchScoreCatalog))
	router.HandleFunc("POST /api/scores/catalog/pdf", downloadCatalogPDF)
	router.HandleFunc("POST /api/scores/projects", server.createScoreProject)
	router.HandleFunc("POST /api/scores/staged", jsonHandler(server.stageScore))
	router.HandleFunc("GET /api/scores/staged/{id}", server.stagedScore)
	router.HandleFunc("POST /api/scores/musicxml", server.convertScoreMusicXML)
	router.HandleFunc("POST /api/scores/midi", server.importMIDI)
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
	router.HandleFunc("GET /api/projects/{project}/review", jsonHandler(server.getReview))
	router.HandleFunc("GET /api/projects/{project}/review/score", jsonHandler(server.queryScore))
	router.HandleFunc("GET /api/projects/{project}/review/score/history", jsonHandler(server.scoreHistory))
	router.HandleFunc("GET /api/projects/{project}/review/score/sections", jsonHandler(server.scoreSections))
	router.HandleFunc("POST /api/projects/{project}/review/score/edit", jsonHandler(server.editScore))
	router.HandleFunc("POST /api/projects/{project}/review/score/undo", jsonHandler(server.undoScore))
	router.HandleFunc("POST /api/projects/{project}/review/score/redo", jsonHandler(server.redoScore))
	router.HandleFunc("POST /api/projects/{project}/review/score/export", jsonHandler(server.exportScoreRevision))
	server.registerSongRoutes(router)
	router.HandleFunc("GET /api/projects/{project}/review/musicxml", server.exportReviewMusicXML)
	server.registerKeyboardRoutes(router)
	server.registerReviewSaveRoutes(router)
	router.HandleFunc("POST /api/projects/{project}/review/tracks", jsonHandler(server.addReviewTrack))
	router.HandleFunc("POST /api/projects/{project}/review/region/preview", jsonHandler(server.previewRegion))
	router.HandleFunc("POST /api/projects/{project}/review/region/apply", jsonHandler(server.saveRegion))
	router.HandleFunc("POST /api/projects/{project}/review/region/undo", jsonHandler(server.undoRegion))
	server.openContribution(router)
	server.openShared(router)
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
	server.registerPracticeRoutes(router)
	server.registerDrumRoutes(router)
	server.registerEnvelopeRoutes(router)
	router.Handle("GET /", staticFiles(dist))
	guard := http.NewCrossOriginProtection().Handler(router)
	server.handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host {
			writeError(w, apiError(http.StatusForbidden, "invalid host"))
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		// writeError translates its message into this language.
		w.Header().Set("Content-Language", i18n.FromRequest(r))
		guard.ServeHTTP(w, r)
	})
	return server, nil
}

// staticFiles serves the WebView build. Vite names everything under assets/ by its content
// hash, so the WebView keeps those for good instead of asking again on every page load;
// index.html and the other fixed names are checked each time so an update shows at once.
func staticFiles(dist string) http.Handler {
	files := http.FileServer(http.Dir(dist))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, hashed := strings.CutPrefix(r.URL.Path, "/assets/")
		if info, err := os.Stat(filepath.Join(dist, "assets", filepath.FromSlash(name))); hashed && filepath.IsLocal(name) && err == nil && info.Mode().IsRegular() {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, r)
	})
}

func (server *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	server.handler.ServeHTTP(w, r)
}

func (server *Server) Close() error {
	server.jobs.close()
	return server.projects.Close()
}

// requestError is an error the user sees. detail is a dictionary key
// (internal/i18n/locales/<lang>/api.json) with args as name/value pairs, or
// plain text; writeError translates it into the request's language.
type requestError struct {
	status int
	detail string
	code   string
	args   []any
}

func (err *requestError) Error() string { return i18n.T(i18n.English, err.detail, err.args...) }

func apiError(status int, message string) error {
	return &requestError{status: status, detail: message}
}

// apiErrorf is apiError with placeholder values: apiErrorf(400, "api.barOverflow", "bar", 3).
func apiErrorf(status int, key string, args ...any) error {
	return &requestError{status: status, detail: key, args: args}
}

// errorLang is the language the server handler picked for this response.
func errorLang(w http.ResponseWriter) string {
	if lang := w.Header().Get("Content-Language"); lang != "" {
		return lang
	}
	return i18n.Chinese
}

func writeError(w http.ResponseWriter, err error) {
	var expected *requestError
	if errors.As(err, &expected) {
		body := object{"detail": i18n.T(errorLang(w), expected.detail, expected.args...)}
		if expected.code != "" {
			body["code"] = expected.code
		}
		writeJSON(w, expected.status, body)
		return
	}
	var message *i18n.Message
	if errors.As(err, &message) {
		writeJSON(w, http.StatusUnprocessableEntity, object{"detail": message.In(errorLang(w))})
		return
	}
	var timing *layout.TimingError
	if errors.As(err, &timing) {
		writeJSON(w, http.StatusUnprocessableEntity, object{"detail": i18n.T(errorLang(w), "api.timingError",
			"track", timing.Track, "bar", timing.Bar, "voice", timing.Voice, "pitch", timing.Pitch)})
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
	for _, profile := range pipeline.DesktopProfiles {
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
	return object{"version": pipeline.Version, "defaults": defaults, "raw_defaults": raw, "default_profile": server.runtime.DefaultProfile(),
		"tunings": tab.Tunings(), "models": models,
		"notice": "Personal, non-commercial use only: the default pipeline uses weights under CC BY-NC 4.0 (MuScriptor) and CC BY-NC-SA 4.0 (ADTOF). Output must not be used commercially."}, nil
}

func (server *Server) doctor(r *http.Request) (any, error) {
	lang := i18n.FromRequest(r)
	checks := []object{{"name": i18n.T(lang, "api.doctorRuntime"), "status": "ok", "summary": pipeline.Version}}
	for _, device := range server.runtime.Devices() {
		checks = append(checks, object{"name": i18n.T(lang, "api.doctorDevice", "backend", strings.ToUpper(device.Backend)),
			"status": "ok", "summary": device.Name})
	}
	overall := "ok"
	path := server.projects.Name()
	pathPtr, err := windows.UTF16PtrFromString(path)
	var available uint64
	if err == nil {
		err = windows.GetDiskFreeSpaceEx(pathPtr, &available, nil, nil)
	}
	disk := object{"name": i18n.T(lang, "api.doctorDisk"), "status": "ok", "details": object{"path": path}}
	if err != nil {
		disk["status"], disk["summary"] = "warn", i18n.T(lang, "api.doctorDiskUnreadable", "path", path, "error", err)
	} else {
		free := float64(available) / (1 << 30)
		disk["summary"] = i18n.T(lang, "api.doctorDiskFree", "free", fmt.Sprintf("%.1f", free), "path", path)
		disk["details"].(object)["free_gb"] = free
		if available < 20<<30 {
			disk["status"] = "warn"
			disk["hint"] = i18n.T(lang, "api.doctorDiskHint")
		}
	}
	if disk["status"] == "warn" {
		overall = "warn"
	}
	return object{"bandscribe_version": pipeline.Version, "overall": overall, "checks": append(checks, disk)}, nil
}

func (server *Server) setupProfile(r *http.Request) (string, error) {
	profile := r.URL.Query().Get("profile")
	if profile == "" {
		profile = server.runtime.DefaultProfile()
	}
	if !slices.Contains(pipeline.DesktopProfiles[:], profile) {
		return "", apiError(http.StatusBadRequest, "api.unknownProfile")
	}
	return profile, nil
}

func (server *Server) modelSetup(r *http.Request) (any, error) {
	profile, err := server.setupProfile(r)
	if err != nil {
		return nil, err
	}
	models, err := server.runtime.SetupModels(profile)
	if err != nil {
		return nil, err
	}
	for i := range models {
		if models[i].ID == pipeline.CUBLASID {
			models[i].Name = i18n.T(i18n.FromRequest(r), "api.cublasName", "name", models[i].Name)
		}
	}
	return object{"cache": server.runtime.ModelCache(), "profile": profile, "models": models,
		"device": server.runtime.ModelDevice()}, nil
}

func (server *Server) prepareModel(r *http.Request) (any, error) {
	id := r.PathValue("model")
	profile, err := server.setupProfile(r)
	if err != nil {
		return nil, err
	}
	models, err := server.runtime.SetupModels(profile)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(models, func(model pipeline.SetupModel) bool { return model.ID == id }) {
		return nil, apiError(http.StatusNotFound, "api.unknownModel")
	}
	if err := server.runtime.PrepareSetupModel(r.Context(), id); err != nil {
		return nil, apiError(http.StatusBadGateway, err.Error())
	}
	return server.modelSetup(r)
}

func (server *Server) openModelFolder(*http.Request) (any, error) {
	cache := server.runtime.ModelCache()
	if err := os.MkdirAll(cache, 0o755); err != nil {
		return nil, err
	}
	explorer := filepath.Join(os.Getenv("SystemRoot"), "explorer.exe")
	command := exec.Command(explorer, cache)
	if err := command.Start(); err != nil {
		return nil, err
	}
	go func() { _ = command.Wait() }()
	return object{"opened": true}, nil
}

func timestamp(now time.Time) float64 {
	return float64(now.UnixNano()) / 1e9
}
