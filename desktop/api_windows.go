package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"bandscribe/internal/audiocpp"
	"bandscribe/internal/gui"
	"bandscribe/internal/i18n"
	"bandscribe/internal/pipeline"
	"bandscribe/internal/tab"
)

type desktopAPI struct {
	base, dist string
	client     *http.Client
	close      func()
}

type projectMeta struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Filename string `json:"filename"`
	Status   string `json:"status"`
	Kind     string `json:"kind"`
	Audio    *struct {
		Duration float64
		Rate     int `json:"orig_sr"`
		Channels int `json:"orig_channels"`
	}
}

type desktopProject struct {
	Meta     projectMeta
	Config   json.RawMessage
	Manifest *struct {
		Status   string
		Warnings []string
		Exports  struct {
			GP *struct {
				Error, Alphatab string
				Verified        bool
				NotesWritten    int `json:"notes_written"`
				Mismatches      []string
			}
		}
	}
	Analysis *struct {
		BPM   float64 `json:"global_bpm"`
		Bars  []json.RawMessage
		Meter struct {
			Dominant [2]int
		}
		Key *struct{ Name string }
	}
	Reference *struct {
		Filename string
		Path     string
	}
	Stems *struct {
		Stems map[string]struct{ Activity *stemActivity }
	}
	Score        json.RawMessage
	ScoreVersion string `json:"score_version"`
	Exports      []string
	Job          *desktopJob
}

func (project *desktopProject) hasResult() bool {
	if project == nil {
		return false
	}
	if project.Meta.Kind == "score" {
		return len(project.Score) > 0 && string(project.Score) != "null" && len(project.Exports) > 0
	}
	return project.Manifest != nil && project.Manifest.Status == "done"
}

func (project *desktopProject) canReview() bool {
	return project.hasResult() && gui.PreviewExport(project.Exports) != ""
}

func (project *desktopProject) reviewUnavailable() string {
	if !project.hasResult() || project.canReview() {
		return ""
	}
	if len(project.Exports) > 0 {
		for _, name := range project.Exports {
			if !strings.EqualFold(filepath.Ext(name), ".mid") {
				return tr("desktop.noReviewableScore")
			}
		}
		return tr("desktop.midiOnly")
	}
	return tr("desktop.noReviewableScore")
}

type desktopJob struct {
	ID, Project, Status, Stage, Message string
	Overall, Elapsed                    float64
	VRAM                                float64 `json:"vram_gb"`
	ETA                                 *float64
	Error                               *string
	Stages                              []string
}

func (job *desktopJob) active() bool {
	return job != nil && (job.Status == "queued" || job.Status == "running")
}

type quickAnalysis struct {
	BPM     float64
	Meter   [2]int
	Key     string `json:"key_guess"`
	Changes int    `json:"tempo_changes"`
	Meters  int    `json:"meter_changes"`
}

type desktopInfo struct {
	Version, Notice string
	DefaultProfile  string `json:"default_profile"`
	Defaults        map[string]json.RawMessage
	Tunings         []tab.Tuning
	Models          []struct {
		ID, Name, Task, Status, Version string
		LicenseCode                     string   `json:"license_code"`
		LicenseWeights                  string   `json:"license_weights"`
		NonCommercial                   bool     `json:"non_commercial"`
		Gated                           bool     `json:"gated"`
		SourceURLs                      []string `json:"source_urls"`
	}
}

func (info desktopInfo) defaults(profile string) pipeline.Config {
	data := info.Defaults[profile]
	if data == nil {
		data = info.Defaults[info.DefaultProfile]
	}
	var config pipeline.Config
	_ = json.Unmarshal(data, &config)
	return config
}

type setupInfo struct {
	Cache, Profile string
	Device         audiocpp.Device
	Models         []pipeline.SetupModel
}

type systemChecks struct {
	Checks []struct{ Name, Status, Summary, Hint string }
}

type backendError struct {
	status int
	detail string
}

func (err *backendError) Error() string { return err.detail }

func (api *desktopAPI) request(ctx context.Context, method, path, contentType string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, api.base+path, body)
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set(i18n.Header, uiLang())
	res, err := api.client.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		return res, nil
	}
	defer res.Body.Close()
	var failure struct{ Detail string }
	_ = json.NewDecoder(res.Body).Decode(&failure)
	if failure.Detail == "" {
		failure.Detail = res.Status
	}
	return nil, &backendError{res.StatusCode, failure.Detail}
}

func apiJSON[T any](ctx context.Context, api *desktopAPI, method, path string, payload any) (T, error) {
	var result T
	var body io.Reader
	var contentType string
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return result, err
		}
		body = bytes.NewReader(data)
		contentType = "application/json"
	}
	res, err := api.request(ctx, method, path, contentType, body)
	if err != nil {
		return result, err
	}
	defer res.Body.Close()
	err = json.NewDecoder(res.Body).Decode(&result)
	return result, err
}

func projectRoute(id string) string { return "/api/projects/" + url.PathEscape(id) }

func (api *desktopAPI) project(ctx context.Context, id string) (*desktopProject, error) {
	project, err := apiJSON[*desktopProject](ctx, api, http.MethodGet, projectRoute(id)+"?summary=1", nil)
	if err == nil && project == nil {
		err = fmt.Errorf("%s", tr("desktop.projectSummaryFailed", "id", id))
	}
	return project, err
}

func (api *desktopAPI) upload(ctx context.Context, path string) (projectMeta, error) {
	return postFile[projectMeta](ctx, api, "/api/projects?summary=1", path)
}

func (api *desktopAPI) uploadReference(ctx context.Context, id, path string) error {
	_, err := postFile[struct{}](ctx, api, projectRoute(id)+"/reference", path)
	return err
}

// postFile streams one file as the multipart "file" field and decodes the reply.
func postFile[T any](ctx context.Context, api *desktopAPI, route, path string) (T, error) {
	var result T
	file, err := os.Open(path)
	if err != nil {
		return result, err
	}
	defer file.Close()
	var prefix, suffix bytes.Buffer
	writer := multipart.NewWriter(&prefix)
	if _, err := writer.CreateFormFile("file", filepath.Base(path)); err != nil {
		return result, err
	}
	fmt.Fprintf(&suffix, "\r\n--%s--\r\n", writer.Boundary())
	res, err := api.request(ctx, http.MethodPost, route, writer.FormDataContentType(),
		io.MultiReader(&prefix, file, &suffix))
	if err != nil {
		return result, err
	}
	defer res.Body.Close()
	err = json.NewDecoder(res.Body).Decode(&result)
	return result, err
}

func (api *desktopAPI) run(ctx context.Context, id string, cfg pipeline.Config, reuse, reuseOnly bool) (*desktopJob, error) {
	config := map[string]any{"profile": cfg.Profile, "title": cfg.Title, "instruments": cfg.Instruments,
		"separator_primary": cfg.Primary, "separator_secondary": cfg.Secondary,
		"pitched_transcribers": cfg.PitchedBackends, "drum_transcribers": cfg.DrumBackends,
		"mix_vote": cfg.MixVote, "low_confidence": cfg.LowConfidence, "strict": cfg.Strict,
		"guitar_tuning": cfg.GuitarTuning, "bass_tuning": cfg.BassTuning,
		"exports": cfg.Exports, "max_span": cfg.MaxSpan, "guitar_dp": cfg.GuitarDP}
	if !reuse {
		config["stem_overrides"] = cfg.StemOverrides
	}
	if cfg.StemsOnly {
		config["stems_only"] = true
	}
	return apiJSON[*desktopJob](ctx, api, http.MethodPost, projectRoute(id)+"/run",
		map[string]any{"config": config, "reuse_completed": reuse, "reuse_only": reuseOnly})
}

func (api *desktopAPI) save(ctx context.Context, id, source, target string) error {
	segments := strings.Split(source, "/")
	for index, segment := range segments {
		segments[index] = url.PathEscape(segment)
	}
	res, err := api.request(ctx, http.MethodGet, projectRoute(id)+"/files/"+strings.Join(segments, "/"), "", nil)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	file, err := os.CreateTemp(filepath.Dir(target), ".bandscribe-export-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, copyErr := io.Copy(file, res.Body)
	closeErr := file.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), target)
}
