package gui

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"bandscribe/internal/audio"
	"bandscribe/internal/pipeline"
	"bandscribe/internal/pyfmt"
)

var projectID = regexp.MustCompile(`^[a-zA-Z0-9]+$`)
var audioFormats = []string{".mp3", ".wav", ".flac"}
var referenceFormats = []string{".gp", ".gp3", ".gp4", ".gp5", ".gpx"}

func (server *Server) projectDir(id string) (string, error) {
	if projectID.MatchString(id) {
		info, err := server.projects.Lstat(id)
		if err == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
			return filepath.Join(server.projects.Name(), id), nil
		}
	}
	return "", apiError(http.StatusNotFound, "unknown project")
}

func inputFile(dir string) (string, error) {
	for _, ext := range audioFormats {
		path := filepath.Join(dir, "input"+ext)
		if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() {
			return path, nil
		}
	}
	return "", apiError(http.StatusNotFound, "project has no audio")
}

func (server *Server) list(*http.Request) (any, error) {
	dir, err := server.projects.Open(".")
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	dirs, err := dir.Readdir(-1)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(dirs, func(left, right os.FileInfo) int {
		return right.ModTime().Compare(left.ModTime())
	})
	items := []object{}
	for _, info := range dirs {
		if !info.IsDir() || !projectID.MatchString(info.Name()) {
			continue
		}
		dir := filepath.Join(server.projects.Name(), info.Name())
		var meta, manifest object
		if valid, _ := readJSON(filepath.Join(dir, "project.json"), &meta); !valid || len(meta) == 0 {
			continue
		}
		meta["status"] = "new"
		if _, err := readJSON(filepath.Join(dir, "run", "manifest.json"), &manifest); err == nil {
			if status, ok := manifest["status"].(string); ok {
				meta["status"] = status
			}
		}
		items = append(items, meta)
	}
	return items, nil
}

func uploadPart(r *http.Request) (*multipart.Part, error) {
	parts, err := r.MultipartReader()
	if err != nil {
		return nil, apiError(http.StatusBadRequest, "expected multipart file upload")
	}
	for {
		part, err := parts.NextPart()
		if err != nil {
			return nil, apiError(http.StatusBadRequest, "missing file")
		}
		if part.FormName() == "file" && part.FileName() != "" {
			return part, nil
		}
		part.Close()
	}
}

func (server *Server) upload(r *http.Request) (any, error) {
	part, err := uploadPart(r)
	if err != nil {
		return nil, err
	}
	name := filepath.Base(part.FileName())
	suffix := strings.ToLower(filepath.Ext(name))
	if !slices.Contains(audioFormats, suffix) {
		return nil, apiError(http.StatusBadRequest, "unsupported format; use MP3, WAV or FLAC")
	}
	pending, err := os.MkdirTemp(server.projects.Name(), ".upload-")
	if err != nil {
		return nil, err
	}
	defer os.Remove(pending)
	source := filepath.Join(pending, "input"+suffix)
	defer os.Remove(source)
	file, err := os.Create(source)
	if err != nil {
		return nil, err
	}
	digest := sha256.New()
	written, err := io.Copy(io.MultiWriter(file, digest), part)
	if err := errors.Join(err, file.Close()); err != nil {
		return nil, err
	}
	if written == 0 {
		return nil, apiError(http.StatusBadRequest, "empty file")
	}
	id := hex.EncodeToString(digest.Sum(nil))[:16]
	signal, err := server.runtime.Decode(r.Context(), source, false)
	if err != nil {
		return nil, apiError(http.StatusBadRequest, "cannot decode audio: "+err.Error())
	}
	info := object{"id": id, "name": strings.TrimSuffix(name, filepath.Ext(name)),
		"filename": name, "created": timestamp(time.Now())}
	server.edits.Lock()
	defer server.edits.Unlock()
	dir, err := server.projectDir(id)
	if err == nil {
		err = saveJSON(filepath.Join(dir, "project.json"), info)
	} else {
		meta := filepath.Join(pending, "project.json")
		defer os.Remove(meta)
		err = saveJSON(meta, info)
		if err == nil {
			err = os.Rename(pending, filepath.Join(server.projects.Name(), id))
		}
	}
	if err != nil {
		return nil, err
	}
	info["waveform"] = waveform(signal)
	return info, nil
}

func waveform(signal audio.Input) object {
	mono := signal.Mono()
	hop := max(1, len(mono)/1600)
	low, high := make([]float64, len(mono)/hop), make([]float64, len(mono)/hop)
	peak := float64(0)
	for index, sample := range mono {
		if index/hop < len(low) {
			frame := index / hop
			value := float64(sample)
			if index%hop == 0 {
				low[frame], high[frame] = value, value
			} else {
				low[frame], high[frame] = min(low[frame], value), max(high[frame], value)
			}
		}
		peak = max(peak, math.Abs(float64(sample)))
	}
	for index := range low {
		low[index], high[index] = pyfmt.Round(low[index], 4), pyfmt.Round(high[index], 4)
	}
	return object{"duration": pyfmt.Round(signal.Duration(), 3), "orig_sr": signal.OriginalRate,
		"orig_channels": signal.OriginalChannels, "sha256": signal.SHA256, "min": low, "max": high,
		"peak": pyfmt.Round(peak, 4)}
}

func (server *Server) project(r *http.Request) (any, error) {
	id := r.PathValue("project")
	dir, err := server.projectDir(id)
	if err != nil {
		return nil, err
	}
	source, err := inputFile(dir)
	if err != nil {
		return nil, err
	}
	signal, err := server.runtime.Decode(r.Context(), source, false)
	if err != nil {
		return nil, err
	}
	out := object{"waveform": waveform(signal), "job": server.jobs.active(id)}
	for field, path := range map[string]string{"meta": "project.json", "config": "config.json",
		"manifest": "run/manifest.json", "analysis": "run/analysis.json", "stems": "run/stems/stems.json",
		"qa": "run/qa.json", "attribution": "run/notes/attribution.json", "reference": "reference.json"} {
		var data json.RawMessage
		if _, err := readJSON(filepath.Join(dir, path), &data); err != nil {
			return nil, err
		}
		out[field] = data
	}
	out["score"], err = scoreSummary(filepath.Join(dir, "run", "score.json"))
	if err != nil {
		return nil, err
	}
	exports := []string{}
	files, err := os.ReadDir(filepath.Join(dir, "run", "exports"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	for _, file := range files {
		if file.Type().IsRegular() {
			exports = append(exports, file.Name())
		}
	}
	out["exports"] = exports
	return out, nil
}

func (server *Server) analyze(r *http.Request) (any, error) {
	dir, err := server.projectDir(r.PathValue("project"))
	if err != nil {
		return nil, err
	}
	source, err := inputFile(dir)
	if err != nil {
		return nil, err
	}
	result, err := server.runtime.QuickAnalysis(r.Context(), source)
	if errors.Is(err, pipeline.ErrBusy) {
		return nil, apiError(http.StatusConflict, err.Error())
	}
	return result, err
}

func (server *Server) uploadReference(r *http.Request) (any, error) {
	dir, err := server.projectDir(r.PathValue("project"))
	if err != nil {
		return nil, err
	}
	part, err := uploadPart(r)
	if err != nil {
		return nil, err
	}
	name := filepath.Base(part.FileName())
	suffix := strings.ToLower(filepath.Ext(name))
	if !slices.Contains(referenceFormats, suffix) {
		return nil, apiError(http.StatusBadRequest, "use a Guitar Pro file (.gp, .gp3, .gp4, .gp5, .gpx)")
	}
	const limit = 50 << 20
	data, err := io.ReadAll(io.LimitReader(part, limit+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data) > limit {
		return nil, apiError(http.StatusBadRequest, "score is empty or exceeds 50 MiB")
	}
	digest := sha256.Sum256(data)
	relative := "reference/" + hex.EncodeToString(digest[:]) + suffix
	path := filepath.Join(dir, relative)
	server.edits.Lock()
	defer server.edits.Unlock()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return nil, err
	}
	reference := object{"filename": name, "path": relative}
	return reference, saveJSON(filepath.Join(dir, "reference.json"), reference)
}

func (server *Server) clearReference(r *http.Request) (any, error) {
	dir, err := server.projectDir(r.PathValue("project"))
	if err != nil {
		return nil, err
	}
	server.edits.Lock()
	defer server.edits.Unlock()
	err = os.Remove(filepath.Join(dir, "reference.json"))
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	return object{"cleared": true}, err
}

func (server *Server) override(r *http.Request) (any, error) {
	dir, err := server.projectDir(r.PathValue("project"))
	if err != nil {
		return nil, err
	}
	var request struct {
		State *string `json:"state"`
	}
	if err := decode(r, &request); err != nil {
		return nil, err
	}
	if request.State != nil && *request.State != "absent" {
		return nil, apiError(http.StatusBadRequest, "state must be 'absent' or null")
	}
	server.edits.Lock()
	defer server.edits.Unlock()
	path := filepath.Join(dir, "config.json")
	config := map[string]json.RawMessage{}
	if _, err := readJSON(path, &config); err != nil {
		return nil, err
	}
	overrides := map[string]string{}
	if saved := config["stem_overrides"]; len(saved) != 0 {
		if err := json.Unmarshal(saved, &overrides); err != nil {
			return nil, err
		}
		if overrides == nil {
			overrides = map[string]string{}
		}
	}
	if request.State == nil {
		delete(overrides, r.PathValue("stem"))
	} else {
		overrides[r.PathValue("stem")] = *request.State
	}
	config["stem_overrides"], err = json.Marshal(overrides)
	if err != nil {
		return nil, err
	}
	return object{"stem_overrides": overrides}, saveJSON(path, config)
}

func (server *Server) serveProjectFile(w http.ResponseWriter, r *http.Request) {
	missing := apiError(http.StatusNotFound, "file not found")
	id := r.PathValue("project")
	if _, err := server.projectDir(id); err != nil {
		writeError(w, err)
		return
	}
	path := r.PathValue("path")
	if !filepath.IsLocal(path) {
		writeError(w, missing)
		return
	}
	project, err := server.projects.OpenRoot(id)
	if err != nil {
		writeError(w, missing)
		return
	}
	defer project.Close()
	file, err := project.Open(filepath.FromSlash(path))
	if err != nil {
		writeError(w, missing)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		writeError(w, missing)
		return
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": info.Name()}))
	http.ServeContent(w, r, info.Name(), info.ModTime(), file)
}

func (server *Server) openFolder(r *http.Request) (any, error) {
	dir, err := server.projectDir(r.PathValue("project"))
	if err != nil {
		return nil, err
	}
	folder := filepath.Join(dir, "run", "exports")
	if info, err := os.Stat(folder); err != nil || !info.IsDir() {
		return nil, apiError(http.StatusNotFound, "nothing exported yet")
	}
	command := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "explorer.exe"), folder)
	if err := command.Start(); err != nil {
		return nil, err
	}
	go command.Wait()
	return object{"path": folder}, nil
}
