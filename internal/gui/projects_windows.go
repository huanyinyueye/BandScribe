package gui

import (
	"bytes"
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
	"strconv"
	"strings"
	"time"

	"bandscribe/internal/audio"
	"bandscribe/internal/i18n"
	"bandscribe/internal/pipeline"
	"bandscribe/internal/pyfmt"
)

var projectID = regexp.MustCompile(`^[a-zA-Z0-9]+$`)
var audioFormats = []string{".mp3", ".wav", ".flac"}
var referenceFormats = []string{".gp", ".gp3", ".gp4", ".gp5", ".gpx", ".musicxml", ".mxl", ".xml"}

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
		if meta["kind"] == "score" {
			meta["status"] = "done"
		}
		server.edits.Lock()
		_ = restoreRun(dir)
		if _, err := readJSON(filepath.Join(dir, "run", "manifest.json"), &manifest); err == nil {
			if status, ok := manifest["status"].(string); ok {
				meta["status"] = status
			}
		}
		job := server.jobs.active(info.Name())
		if job != nil && (job.Status == "queued" || job.Status == "running") {
			meta["status"] = job.Status
		} else if meta["kind"] != "score" && meta["status"] != "done" && job == nil {
			if exports, err := runExports(filepath.Join(dir, "run")); err == nil {
				if state, _ := batchResult(dir, manifest, exports); state == "reuse" {
					meta["status"] = "done"
				}
			}
		}
		server.edits.Unlock()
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
		// The decoder names the temporary upload; the person knows the file by its own name.
		detail := strings.ReplaceAll(err.Error(), "decode "+source+": ", "")
		return nil, apiError(http.StatusBadRequest, "cannot decode audio: "+strings.ReplaceAll(detail, source, name))
	}
	if signal.Duration() < 1 {
		return nil, apiError(http.StatusBadRequest, "audio is shorter than one second")
	}
	info := object{"id": id, "name": strings.TrimSuffix(name, filepath.Ext(name)),
		"filename": name, "created": timestamp(time.Now()), "audio": audioDetails(signal)}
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
	if r.URL.Query().Get("summary") != "1" {
		info["waveform"] = waveform(signal)
	}
	return info, nil
}

func audioDetails(signal audio.Input) object {
	return object{"duration": pyfmt.Round(signal.Duration(), 3),
		"orig_sr": signal.OriginalRate, "orig_channels": signal.OriginalChannels}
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
	result := audioDetails(signal)
	result["sha256"], result["min"], result["max"], result["peak"] = signal.SHA256, low, high, pyfmt.Round(peak, 4)
	return result
}

func (server *Server) project(r *http.Request) (any, error) {
	id := r.PathValue("project")
	dir, err := server.projectDir(id)
	if err != nil {
		return nil, err
	}
	var meta object
	if _, err := readJSON(filepath.Join(dir, "project.json"), &meta); err != nil {
		return nil, err
	}
	out := object{"meta": meta, "waveform": nil}
	summary := r.URL.Query().Get("summary") == "1"
	if meta["kind"] != "score" && !summary {
		source, err := inputFile(dir)
		if err != nil {
			return nil, err
		}
		if out["waveform"], err = server.signals.get(r.Context(), source, "waveform", server.decodeSignal, waveform); err != nil {
			return nil, err
		}
	}
	server.edits.Lock()
	defer server.edits.Unlock()
	if err := restoreRun(dir); err != nil {
		return nil, err
	}
	job := server.jobs.active(id)
	out["job"] = job
	for field, path := range map[string]string{"config": "config.json",
		"analysis": "run/analysis.json", "stems": "run/stems/stems.json",
		"qa": "run/qa.json", "attribution": "run/notes/attribution.json", "reference": "reference.json"} {
		if summary && field == "stems" {
			// The summary keeps only how present each stem is, for choosing the parts to transcribe.
			var stems *struct {
				Stems map[string]struct {
					Activity json.RawMessage `json:"activity,omitempty"`
				} `json:"stems"`
			}
			if _, err := readJSON(filepath.Join(dir, path), &stems); err != nil {
				return nil, err
			}
			out[field] = stems
			continue
		}
		if summary && field != "config" && field != "analysis" && field != "reference" {
			continue
		}
		var data json.RawMessage
		if _, err := readJSON(filepath.Join(dir, path), &data); err != nil {
			return nil, err
		}
		out[field] = data
	}
	runDir := filepath.Join(dir, "run")
	scorePath := filepath.Join(runDir, "score.json")
	out["score"], err = scoreSummary(scorePath)
	if err != nil {
		return nil, err
	}
	if scoreInfo, statErr := os.Stat(scorePath); statErr == nil {
		out["score_version"] = strconv.FormatInt(scoreInfo.ModTime().UnixNano(), 10)
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return nil, statErr
	}
	exports, err := runExports(runDir)
	if err != nil {
		return nil, err
	}
	var manifest object
	if _, err := readJSON(filepath.Join(runDir, "manifest.json"), &manifest); err != nil {
		return nil, err
	}
	if meta["kind"] != "score" && job == nil {
		status, _ := manifest["status"].(string)
		state, err := batchResult(dir, manifest, exports)
		if err != nil {
			return nil, err
		}
		out["batch_result"] = state
		if state == "reuse" && status != "done" {
			if manifest == nil {
				manifest = object{}
			}
			manifest["status"] = "done"
			manifest["last_run_status"] = status
		}
	}
	out["manifest"] = manifest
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
		return nil, apiError(http.StatusBadRequest, "api.chooseGpOrMusicXml")
	}
	referenceDir := filepath.Join(dir, "reference")
	if err := os.MkdirAll(referenceDir, 0o755); err != nil {
		return nil, err
	}
	file, err := os.CreateTemp(referenceDir, ".upload-*.tmp")
	if err != nil {
		return nil, err
	}
	defer os.Remove(file.Name())
	digest := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(file, digest), part)
	if err := errors.Join(copyErr, file.Close()); err != nil {
		return nil, err
	}
	if written == 0 {
		return nil, apiError(http.StatusBadRequest, "score is empty")
	}
	if !referenceLooksValid(file.Name(), suffix) {
		return nil, apiError(http.StatusBadRequest, "api.unreadableGpOrMusicXml")
	}
	relative := "reference/" + hex.EncodeToString(digest.Sum(nil)) + suffix
	path := filepath.Join(dir, relative)
	server.edits.Lock()
	defer server.edits.Unlock()
	// An identical score may already be open for playback or download.
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() || info.Size() != written {
		if err := os.Rename(file.Name(), path); err != nil {
			return nil, err
		}
	}
	reference := object{"filename": name, "path": relative}
	if err := saveJSON(filepath.Join(dir, "reference.json"), reference); err != nil {
		return nil, err
	}
	return reference, nil
}

// referenceLooksValid checks the file's signature against its extension, so
// a renamed audio or PDF file is refused when it is attached rather than
// when the review page fails to draw it.
func referenceLooksValid(path, suffix string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	head := make([]byte, 64<<10)
	n, _ := io.ReadFull(file, head)
	head = head[:n]
	switch suffix {
	case ".gp", ".mxl":
		return bytes.HasPrefix(head, []byte("PK\x03\x04"))
	case ".gpx":
		return bytes.HasPrefix(head, []byte("BCFZ")) || bytes.HasPrefix(head, []byte("BCFS"))
	case ".gp3", ".gp4", ".gp5":
		return bytes.Contains(head[:min(len(head), 40)], []byte("GUITAR PRO"))
	default: // .musicxml, .xml
		if bytes.HasPrefix(head, []byte{0xff, 0xfe}) || bytes.HasPrefix(head, []byte{0xfe, 0xff}) {
			return true // UTF-16 text; leave it to the score reader
		}
		return bytes.Contains(head, []byte("<score-partwise")) || bytes.Contains(head, []byte("<score-timewise"))
	}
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
	server.edits.Lock()
	project, err := server.projects.OpenRoot(id)
	if err != nil {
		server.edits.Unlock()
		writeError(w, missing)
		return
	}
	defer project.Close()
	file, err := project.Open(filepath.FromSlash(path))
	server.edits.Unlock()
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
	filename := info.Name()
	if strings.HasPrefix(path, "reference/") {
		var reference struct {
			Filename string `json:"filename"`
			Path     string `json:"path"`
		}
		if data, err := project.ReadFile("reference.json"); err == nil &&
			json.Unmarshal(data, &reference) == nil && reference.Path == path && reference.Filename != "" {
			filename = filepath.Base(reference.Filename)
		}
	}
	if strings.HasPrefix(path, "run/exports/") || strings.HasPrefix(path, "corrections/") {
		var meta struct {
			Name string `json:"name"`
		}
		if data, err := project.ReadFile("project.json"); err == nil && json.Unmarshal(data, &meta) == nil {
			filename = ExportFilenameIn(i18n.FromRequest(r), meta.Name, filename)
		}
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filename}))
	http.ServeContent(w, r, info.Name(), info.ModTime(), file)
}

// ExportFilename names a pipeline output after the project instead of the
// fixed input/corrected stems the run directory uses. Other names pass through.
// The corrected copy's suffix is in 繁體中文; ExportFilenameIn picks the language.
func ExportFilename(project, file string) string {
	return ExportFilenameIn(i18n.Chinese, project, file)
}

func ExportFilenameIn(lang, project, file string) string {
	ext := filepath.Ext(file)
	name := strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, strings.TrimSpace(project))
	if name == "" {
		return file
	}
	switch strings.TrimSuffix(file, ext) {
	case "input":
		return name + ext
	case "corrected":
		return name + i18n.T(lang, "api.correctedSuffix") + ext
	}
	return file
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
