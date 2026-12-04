package gui

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"bandscribe/internal/pipeline"
	"bandscribe/internal/pyfmt"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

var stageWeights = map[string]float64{
	"load": 0.01, "beats": 0.03, "separate": 0.30, "attribute": 0.03,
	"transcribe": 0.55, "tab": 0.01, "notation": 0.03, "qa": 0.01, "export": 0.03,
}

type jobView struct {
	ID            string   `json:"id"`
	Project       string   `json:"project"`
	Status        string   `json:"status"`
	Stage         string   `json:"stage"`
	StageFraction float64  `json:"stage_fraction"`
	Overall       float64  `json:"overall"`
	Message       string   `json:"message"`
	Error         *string  `json:"error"`
	Elapsed       float64  `json:"elapsed"`
	ETA           *float64 `json:"eta"`
	VRAM          float64  `json:"vram_gb"`
	Stages        []string `json:"stages"`
	Version       int      `json:"version"`
}

type job struct {
	view    jobView
	ctx     context.Context
	cancel  context.CancelFunc
	config  pipeline.Config
	dir     string
	source  string
	out     string
	started time.Time
	ended   time.Time
	change  chan struct{}
	// base is the progress etaSkip into the run, which the estimate counts
	// from; eta is the last smoothed estimate, made at etaAt.
	base  *progressMark
	eta   float64
	etaAt time.Time
}

type progressMark struct {
	at      time.Time
	overall float64
}

const (
	// etaSkip leaves out the first seconds of a run, where reused stems
	// jump the bar to 37% at once and elapsed/overall would promise minutes
	// that the remaining stages never give back.
	etaSkip = 10 * time.Second
	// etaSettle is how many seconds a new raw estimate takes to replace the
	// previous one: backends report progress only between whole stems.
	etaSettle = 30.0
)

func (item *job) update() {
	item.view.Version++
	close(item.change)
	item.change = make(chan struct{})
}

func (item *job) snapshot() *jobView {
	viewport := item.view
	if !item.started.IsZero() {
		ended := item.ended
		if ended.IsZero() {
			ended = time.Now()
		}
		elapsed := ended.Sub(item.started).Seconds()
		viewport.Elapsed = pyfmt.Round(elapsed, 1)
		if viewport.Status == "running" {
			if eta, ok := item.estimate(time.Now(), viewport.Overall); ok {
				viewport.ETA = new(pyfmt.Round(eta, 0))
			}
		}
	}
	viewport.StageFraction = pyfmt.Round(viewport.StageFraction, 4)
	viewport.Overall = pyfmt.Round(viewport.Overall, 4)
	return &viewport
}

// estimate returns the seconds left at the average rate since base, eased
// toward the previous estimate. Before progress moves past base it keeps
// the previous estimate. The caller holds the queue mutex.
func (item *job) estimate(now time.Time, overall float64) (float64, bool) {
	if item.base == nil || overall <= item.base.overall {
		return item.eta, !item.etaAt.IsZero()
	}
	eta := (1 - overall) * now.Sub(item.base.at).Seconds() / (overall - item.base.overall)
	if !item.etaAt.IsZero() {
		step := now.Sub(item.etaAt).Seconds()
		previous := max(0, item.eta-step)
		eta = previous + (eta-previous)*min(1, step/etaSettle)
	}
	item.eta, item.etaAt = eta, now
	return eta, true
}

func terminal(status string) bool {
	return status == "done" || status == "failed" || status == "cancelled"
}

type jobQueue struct {
	mutex    sync.Mutex
	ready    *sync.Cond
	items    map[string]*job
	projects map[string]*job
	pending  []*job
	stopping bool
	finished chan struct{}
}

func (queue *jobQueue) start(rt *pipeline.Runtime, edits *sync.Mutex) {
	queue.ready = sync.NewCond(&queue.mutex)
	queue.items = map[string]*job{}
	queue.projects = map[string]*job{}
	queue.finished = make(chan struct{})
	go func() {
		defer close(queue.finished)
		for {
			queue.mutex.Lock()
			for len(queue.pending) == 0 && !queue.stopping {
				queue.ready.Wait()
			}
			if queue.stopping {
				queue.mutex.Unlock()
				return
			}
			item := queue.pending[0]
			queue.pending[0] = nil
			queue.pending = queue.pending[1:]
			if terminal(item.view.Status) {
				queue.mutex.Unlock()
				continue
			}
			item.view.Status, item.started = "running", time.Now()
			item.update()
			queue.mutex.Unlock()
			queue.run(rt, edits, item)
		}
	}()
}

func (queue *jobQueue) run(rt *pipeline.Runtime, edits *sync.Mutex, item *job) {
	err := item.ctx.Err()
	out := item.out
	configPath := filepath.Join(item.dir, "config.json")
	config := item.config
	var initialConfig pipeline.Config
	previousScore := false
	if err == nil {
		edits.Lock()
		_, err = os.Lstat(filepath.Join(item.out, "score.json"))
		if errors.Is(err, os.ErrNotExist) {
			err = saveJSON(configPath, config)
		} else if err == nil {
			previousScore = true
			_, err = readJSON(configPath, &initialConfig)
		}
		edits.Unlock()
	}
	if err == nil && previousScore && config.StemsOnly {
		// Its stems are already cached with the score; a stems-only run would replace the score with nothing.
		err = apiError(http.StatusConflict, "api.songHasScore")
	}
	if err == nil && previousScore {
		staged, stageErr := stageRun(item.dir, item.out, config.ReuseCache)
		err = stageErr
		if err == nil {
			out = staged
			defer os.RemoveAll(staged)
		}
	}
	if err == nil {
		_, err = rt.Run(item.ctx, item.source, out, item.config, func(stage string, fraction float64, message string) {
			queue.mutex.Lock()
			defer queue.mutex.Unlock()
			if item.ctx.Err() != nil {
				return
			}
			item.view.Stage, item.view.StageFraction = stage, fraction
			if message != "" {
				item.view.Message = message
			}
			// Weighted over this job's own stages, so a stems-only run still ends at 100%.
			var weight, total float64
			for _, name := range item.view.Stages {
				total += stageWeights[name]
			}
			for _, name := range item.view.Stages {
				if name == stage {
					item.view.Overall = (weight + fraction*stageWeights[name]) / total
					break
				}
				weight += stageWeights[name]
			}
			if now := time.Now(); item.base == nil && now.Sub(item.started) >= etaSkip {
				item.base = &progressMark{now, item.view.Overall}
			}
			item.update()
		})
	}
	if err == nil && out != item.out {
		edits.Lock()
		err = item.ctx.Err()
		if err == nil {
			var currentConfig pipeline.Config
			if _, err = readJSON(configPath, &currentConfig); err == nil {
				if !maps.Equal(initialConfig.StemOverrides, currentConfig.StemOverrides) {
					config.StemOverrides = currentConfig.StemOverrides
				}
				err = publishRun(item.dir, out, func() error { return saveJSON(configPath, config) })
			}
		}
		edits.Unlock()
	}
	queue.mutex.Lock()
	defer queue.mutex.Unlock()
	switch {
	case err == nil:
		item.view.Status, item.view.Overall, item.view.StageFraction = "done", 1, 1
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		item.view.Status = "cancelled"
		item.view.Message = "cancelled"
	default:
		item.view.Status, item.view.Error = "failed", new(err.Error())
	}
	item.ended = time.Now()
	delete(queue.projects, strings.ToLower(item.view.Project))
	item.cancel()
	item.update()
}

func (queue *jobQueue) enqueue(id, dir, source string, config pipeline.Config, reuseCompleted, reuseOnly bool) (*jobView, error) {
	queue.mutex.Lock()
	defer queue.mutex.Unlock()
	if queue.stopping {
		return nil, apiError(http.StatusConflict, "application is shutting down")
	}
	key := strings.ToLower(id)
	if queue.projects[key] != nil {
		return nil, apiError(http.StatusConflict, "this project already has a job in progress")
	}
	if err := restoreRun(dir); err != nil {
		return nil, err
	}
	if reuseCompleted {
		var manifest object
		runDir := filepath.Join(dir, "run")
		if _, err := readJSON(filepath.Join(runDir, "manifest.json"), &manifest); err != nil {
			return nil, err
		}
		exports, err := runExports(runDir)
		if err != nil {
			return nil, err
		}
		state, err := batchResult(dir, manifest, exports)
		if err != nil || state == "reuse" {
			return nil, err
		}
		if state == "blocked" {
			return nil, apiError(http.StatusConflict, unavailableBatchScore)
		}
		if reuseOnly {
			return nil, apiError(http.StatusPreconditionFailed, "api.needsRetranscribe")
		}
	}
	var random [6]byte
	rand.Read(random[:])
	jobID := hex.EncodeToString(random[:])
	ctx, cancel := context.WithCancel(context.Background())
	stages := pipeline.Stages[:]
	if config.StemsOnly {
		stages = stages[:slices.Index(stages, "attribute")+1]
	}
	item := &job{view: jobView{ID: jobID, Project: id, Status: "queued", Stages: stages},
		ctx: ctx, cancel: cancel, config: config, dir: dir, source: source, out: filepath.Join(dir, "run"),
		change: make(chan struct{})}
	queue.items[jobID], queue.projects[key] = item, item
	queue.pending = append(queue.pending, item)
	queue.ready.Signal()
	return item.snapshot(), nil
}

func (queue *jobQueue) active(project string) *jobView {
	queue.mutex.Lock()
	defer queue.mutex.Unlock()
	if item := queue.projects[strings.ToLower(project)]; item != nil {
		return item.snapshot()
	}
	return nil
}

func (queue *jobQueue) get(id string) (*jobView, <-chan struct{}) {
	queue.mutex.Lock()
	defer queue.mutex.Unlock()
	if item := queue.items[id]; item != nil {
		return item.snapshot(), item.change
	}
	return nil, nil
}

func (queue *jobQueue) cancel(id string) *jobView {
	queue.mutex.Lock()
	defer queue.mutex.Unlock()
	item := queue.items[id]
	if item == nil {
		return nil
	}
	queue.cancelJob(item)
	return item.snapshot()
}

func (queue *jobQueue) cancelJob(item *job) {
	if terminal(item.view.Status) {
		return
	}
	item.cancel()
	item.view.Message = "cancellation requested"
	if item.view.Status == "queued" {
		item.view.Status = "cancelled"
		item.view.Message = "cancelled"
		delete(queue.projects, strings.ToLower(item.view.Project))
	}
	item.update()
}

func (queue *jobQueue) close() {
	queue.mutex.Lock()
	queue.stopping = true
	for _, item := range queue.projects {
		queue.cancelJob(item)
	}
	queue.ready.Signal()
	queue.mutex.Unlock()
	<-queue.finished
}

var editableConfig = map[string]bool{
	"profile": true, "separator_primary": true, "separator_secondary": true, "pitched_transcribers": true,
	"drum_transcribers": true, "mix_vote": true, "low_confidence": true, "strict": true, "guitar_tuning": true,
	"bass_tuning": true, "instruments": true, "exports": true, "title": true, "max_span": true,
	"guitar_dp": true, "stem_overrides": true, "stems_only": true,
}

func (server *Server) submit(r *http.Request) (any, error) {
	id := r.PathValue("project")
	dir, err := server.projectDir(id)
	if err != nil {
		return nil, err
	}
	source, err := inputFile(dir)
	if err != nil {
		return nil, err
	}
	var request struct {
		Config         map[string]json.RawMessage `json:"config"`
		ReuseCompleted bool                       `json:"reuse_completed"`
		ReuseOnly      bool                       `json:"reuse_only"`
	}
	if err := decode(r, &request); err != nil {
		return nil, err
	}
	for key, value := range request.Config {
		if !editableConfig[key] {
			return nil, apiError(http.StatusBadRequest, "unknown config field: "+key)
		}
		if key != "separator_secondary" && key != "mix_vote" && bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			delete(request.Config, key)
		}
	}
	profile := server.runtime.DefaultProfile()
	if value, ok := request.Config["profile"]; ok {
		if err := json.Unmarshal(value, &profile); err != nil {
			return nil, apiError(http.StatusBadRequest, "invalid profile")
		}
	}
	config, err := server.runtime.Config(profile)
	if err != nil {
		return nil, apiError(http.StatusBadRequest, err.Error())
	}
	if _, ok := request.Config["guitar_dp"]; ok {
		config.GuitarDP = nil
	}
	overrides, err := json.Marshal(request.Config)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(overrides, &config); err != nil {
		return nil, apiError(http.StatusBadRequest, err.Error())
	}
	if err := config.Validate(); err != nil {
		return nil, apiError(http.StatusBadRequest, err.Error())
	}
	server.edits.Lock()
	defer server.edits.Unlock()
	if _, sent := request.Config["stem_overrides"]; request.ReuseCompleted && !sent {
		var saved struct {
			StemOverrides map[string]string `json:"stem_overrides"`
		}
		if _, err := readJSON(filepath.Join(dir, "config.json"), &saved); err != nil {
			return nil, err
		}
		config.StemOverrides = saved.StemOverrides
	}
	return server.jobs.enqueue(id, dir, source, config, request.ReuseCompleted || request.ReuseOnly, request.ReuseOnly)
}

func (server *Server) job(r *http.Request) (any, error) {
	id := r.PathValue("job")
	view, change := server.jobs.get(id)
	if view == nil {
		return nil, apiError(http.StatusNotFound, "unknown job")
	}
	wait, _ := strconv.ParseFloat(r.URL.Query().Get("wait"), 64)
	version, _ := strconv.Atoi(r.URL.Query().Get("version"))
	if wait > 0 && r.URL.Query().Has("version") && view.Version == version && !terminal(view.Status) {
		timer := time.NewTimer(time.Duration(min(wait, 25) * float64(time.Second)))
		defer timer.Stop()
		select {
		case <-r.Context().Done():
		case <-timer.C:
		case <-change:
		}
		view, _ = server.jobs.get(id)
	}
	return view, nil
}

func (server *Server) cancel(r *http.Request) (any, error) {
	view := server.jobs.cancel(r.PathValue("job"))
	if view == nil {
		return nil, apiError(http.StatusNotFound, "unknown job")
	}
	return view, nil
}

func (server *Server) watch(w http.ResponseWriter, r *http.Request) {
	connection, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer connection.CloseNow()
	ctx := connection.CloseRead(r.Context())
	for {
		view, change := server.jobs.get(r.PathValue("job"))
		if view == nil {
			connection.Close(4404, "unknown job")
			return
		}
		writeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := wsjson.Write(writeCtx, connection, view)
		cancel()
		if err != nil {
			return
		}
		if terminal(view.Status) {
			connection.Close(websocket.StatusNormalClosure, "")
			return
		}
		timer := time.NewTimer(2 * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-change:
		case <-timer.C:
		}
		timer.Stop()
	}
}
