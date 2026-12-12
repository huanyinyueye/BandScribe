package main

import (
	"bandscribe/internal/gui"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"bandscribe/internal/instrumentsettings"
	"bandscribe/internal/pipeline"
	"github.com/egoist/mygo"
)

type desktopApp struct {
	ctx      context.Context
	work     sync.WaitGroup
	window   *mygo.Window
	api      *desktopAPI
	info     desktopInfo
	tab      string
	err      string
	busy     bool
	ready    bool
	advanced bool
	rerun    bool // transcription settings shown again for a finished project

	partsFor     string // project whose parts were last ticked from its separation
	preview      string // stem being listened to
	previewSeq   int
	autoSeparate string // new song to separate as soon as its models are ready

	running map[string]*runningJob // every transcription followed, by job ID
	shell   shellState
	theme   string // "dark" or "light", as last drawn
	notice  *doneNotice

	project      *desktopProject
	config       pipeline.Config
	job          *desktopJob
	stopJobWatch context.CancelFunc
	reviews      map[string]projectReview
	quick        *quickAnalysis
	recent       []projectMeta
	recentError  string
	recentLimit  int
	recentSeq    int

	queue        []*workItem
	queueActive  *workItem
	queueProfile string

	models         *setupInfo
	prepareTotal   int64    // bytes the current preparation downloads
	prepareIDs     []string // models the current preparation covers
	modelProfile   string
	modelLoading   bool
	modelError     string
	preparing      string
	modelNotice    string
	storage        *storageInfo
	storageAt      time.Time
	storageNotice  string
	storageLoading bool
	verified       map[string]bool
	cancelPrepare  context.CancelFunc
	checks         *systemChecks
	checksLoading  bool
	checksError    string
	// The latest GitHub release, once asked.
	release         *releaseInfo
	releaseChecking bool
	// 設定's long lists start folded.
	showChecks, showLicenses bool
	// 匯出: the chosen format and where the last export went.
	exportFormat, exported string

	panel        *mygo.WebView
	panelLoading bool
	panelReady   bool
	panelError   string
	panelState   panelState
	closing      bool
	confirmed    bool
	picking      bool
}

type projectReview struct {
	version string
	session int
}

func (app *desktopApp) background(task func()) {
	app.work.Add(1)
	go func() {
		defer app.work.Done()
		task()
	}()
}

func (app *desktopApp) update(apply func()) {
	if app.ctx.Err() != nil {
		return
	}
	mygo.RunOnMain(func() {
		if app.ctx.Err() == nil {
			apply()
			app.window.Invalidate()
			if app.shell.panel != nil {
				app.shell.panel.Invalidate()
			}
		}
	})
}

func (app *desktopApp) initialize() {
	app.busy = true
	app.err = ""
	app.background(func() {
		api, err := startBackend(app.ctx)
		var info desktopInfo
		if err == nil {
			info, err = apiJSON[desktopInfo](app.ctx, api, http.MethodGet, "/api/info", nil)
		}
		adopted := false
		app.update(func() {
			app.busy = false
			if err != nil {
				app.fail(err)
				return
			}
			adopted = true
			app.api, app.info = api, info
			app.queueProfile, app.modelProfile = info.DefaultProfile, info.DefaultProfile
			app.loadRecent()
			app.askContributionConsent()
			if prefs.autoUpdateCheck() {
				app.checkRelease(false)
			}
		})
		if !adopted && api != nil {
			api.close()
		}
	})
}

func (app *desktopApp) fail(err error) {
	if err != nil {
		app.err = err.Error()
		log.Print(err)
	}
}

func desktopTask[T any](app *desktopApp, task func() (T, error), apply func(T)) {
	if app.api == nil || app.busy {
		return
	}
	app.busy, app.err = true, ""
	app.syncPanel()
	app.background(func() {
		value, err := task()
		app.update(func() {
			app.busy = false
			if err != nil {
				app.fail(err)
			} else {
				apply(value)
			}
			app.syncPanel()
		})
	})
}

func (app *desktopApp) loadRecent() {
	app.recentSeq++
	seq := app.recentSeq
	app.background(func() {
		items, err := apiJSON[[]projectMeta](app.ctx, app.api, http.MethodGet, "/api/projects", nil)
		app.update(func() {
			if seq != app.recentSeq {
				return
			}
			if err != nil {
				app.recentError = err.Error()
				return
			}
			app.recent, app.recentError = items, ""
		})
	})
}

func (app *desktopApp) chooseAudio(batch bool) {
	if app.api == nil || app.picking || (!batch && app.busy) {
		return
	}
	app.picking = true
	app.background(func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: app.window, Title: tr("desktop.chooseAudio"), Multiple: batch,
			Filters: []mygo.FileFilter{{Name: tr("desktop.audioFilter"), Extensions: []string{"mp3", "wav", "flac"}}}})
		app.update(func() {
			app.picking = false
			if err != nil {
				app.fail(err)
			} else {
				app.acceptAudio(paths, batch)
			}
		})
	})
}

var referenceExtensions = []string{"gp", "gpx", "gp3", "gp4", "gp5", "musicxml", "mxl", "xml"}

func hasExtension(path string, extensions ...string) bool {
	return slices.Contains(extensions, strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), "."))
}

// acceptAudio imports dropped or chosen files. One recording becomes the open
// project; a score dropped with it becomes that project's reference, and a
// score dropped alone attaches to the open project.
func (app *desktopApp) acceptAudio(paths []string, batch bool) {
	var audio, scores []string
	for _, path := range paths {
		switch {
		case hasExtension(path, "mp3", "wav", "flac"):
			audio = append(audio, path)
		case hasExtension(path, referenceExtensions...):
			scores = append(scores, path)
		}
	}
	if len(audio) == 0 {
		switch {
		case len(scores) == 0 || batch:
		case app.project != nil && app.project.Meta.Kind != "score":
			app.attachReference(scores[0])
		default:
			app.stageScore(scores[0])
		}
		return
	}
	if batch || len(audio) > 1 {
		app.enqueue(audio)
		app.navigate("queue")
		return
	}
	previous := app.project
	desktopTask(app, func() (*desktopProject, error) {
		meta, err := app.api.upload(app.ctx, audio[0])
		if err != nil {
			return nil, err
		}
		if len(scores) > 0 {
			if err := app.api.uploadReference(app.ctx, meta.ID, scores[0]); err != nil {
				return nil, trWrap(err, "desktop.referenceAttachFailed")
			}
		}
		return app.api.project(app.ctx, meta.ID)
	}, func(project *desktopProject) {
		if project != nil {
			app.selectProject(project, previous, false)
			if project.Stems == nil && !project.hasResult() {
				// A new song starts straight away, once its models are known to be there.
				app.autoSeparate = project.Meta.ID
			}
		}
		app.loadRecent()
	})
}

var scoreExtensions = append([]string{"pdf", "atex", "alphatex", "mid", "midi"}, referenceExtensions...)

// openScore picks a Guitar Pro, MusicXML, alphaTex or PDF file and opens it
// for review without a recording, like opening a file in Guitar Pro.
func (app *desktopApp) openScore() {
	if app.api == nil || app.picking || app.busy {
		return
	}
	app.picking = true
	app.background(func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: app.window, Title: tr("desktop.openScore"),
			Filters: []mygo.FileFilter{{Name: tr("desktop.scoreFilter"), Extensions: scoreExtensions}}})
		app.update(func() {
			app.picking = false
			if err != nil {
				app.fail(err)
			} else if len(paths) > 0 {
				app.stageScore(paths[0])
			}
		})
	})
}

// stageScore hands path to the import page, which reads it with alphaTab and
// goes on to the review when the score converts cleanly.
func (app *desktopApp) stageScore(path string) {
	desktopTask(app, func() (struct{ ID, Filename string }, error) {
		return postFile[struct{ ID, Filename string }](app.ctx, app.api, "/api/scores/staged", path)
	}, func(staged struct{ ID, Filename string }) {
		app.panelState.Staged, app.panelState.StagedName = staged.ID, staged.Filename
		app.navigate("convert")
	})
}

func (app *desktopApp) chooseReference() {
	if app.api == nil || app.picking || app.busy || app.project == nil {
		return
	}
	app.picking = true
	app.background(func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: app.window, Title: tr("desktop.chooseReference"),
			Filters: []mygo.FileFilter{{Name: tr("desktop.referenceFilter"), Extensions: referenceExtensions}}})
		app.update(func() {
			app.picking = false
			if err != nil {
				app.fail(err)
			} else if len(paths) > 0 {
				app.attachReference(paths[0])
			}
		})
	})
}

// attachReference stores path as the open project's reference score; an
// empty path removes it.
func (app *desktopApp) attachReference(path string) {
	id := app.projectID()
	desktopTask(app, func() (*desktopProject, error) {
		var err error
		if path == "" {
			_, err = apiJSON[struct{}](app.ctx, app.api, http.MethodDelete, projectRoute(id)+"/reference", nil)
		} else {
			err = app.api.uploadReference(app.ctx, id, path)
		}
		if err != nil {
			return nil, err
		}
		return app.api.project(app.ctx, id)
	}, func(project *desktopProject) {
		if project != nil && project.Meta.ID == app.projectID() {
			app.project.Reference = project.Reference
			app.panelState.Revision++
		}
	})
}

func (app *desktopApp) openProject(id string, review bool) {
	if review && id == app.projectID() && app.jobPending() && !app.project.canReview() {
		app.navigate("import")
		return
	}
	previous := app.project
	desktopTask(app, func() (*desktopProject, error) {
		return app.api.project(app.ctx, id)
	}, func(project *desktopProject) {
		if project != nil {
			app.selectProject(project, previous, review)
		}
	})
}

func (app *desktopApp) projectID() string {
	if app.project == nil {
		return ""
	}
	return app.project.Meta.ID
}

func (app *desktopApp) selectProject(project, previous *desktopProject, review bool) {
	same := app.projectID() == project.Meta.ID
	if !same {
		app.quick = nil
		profile := struct{ Profile string }{app.info.DefaultProfile}
		_ = json.Unmarshal(project.Config, &profile)
		cfg := app.info.defaults(profile.Profile)
		cfg.StemOverrides = nil
		_ = json.Unmarshal(project.Config, &cfg)
		cfg.StemsOnly = false
		app.config = cfg
		app.stopPreview()
	}
	if !same || (app.project == previous && !app.jobPending()) {
		app.setProject(project, false)
		app.setJob(project.Job)
	}
	if !same {
		app.rerun = false
	}
	switch {
	case review && app.project.canReview():
		app.navigate("score")
	default:
		app.navigate("import")
	}
}

func (app *desktopApp) setProject(project *desktopProject, completed bool) {
	if app.reviews == nil {
		app.reviews = make(map[string]projectReview)
	}
	review, seen := app.reviews[project.Meta.ID]
	if seen && project.hasResult() && (completed || review.version != project.ScoreVersion) {
		review.session++
	}
	review.version = project.ScoreVersion
	app.reviews[project.Meta.ID] = review
	app.project = project
}

func (app *desktopApp) jobPending() bool {
	return app.stopJobWatch != nil
}

func (app *desktopApp) analyze() {
	id := app.projectID()
	desktopTask(app, func() (quickAnalysis, error) {
		return apiJSON[quickAnalysis](app.ctx, app.api, http.MethodPost, projectRoute(id)+"/analyze", nil)
	}, func(result quickAnalysis) { app.quick = &result })
}

func (app *desktopApp) startRun()        { app.launch(false) }
func (app *desktopApp) startSeparation() { app.launch(true) }

// launch transcribes the open song, or only separates it so its parts can be
// chosen from what is really there.
func (app *desktopApp) launch(stemsOnly bool) {
	if app.project == nil || app.project.Meta.Kind == "score" || app.jobPending() {
		return
	}
	app.stopPreview()
	id, config, name := app.projectID(), app.config, app.project.Meta.Name
	config.StemsOnly = stemsOnly
	var instruments *instrumentsettings.Settings
	if page := &instrumentsState; page.dirty && !stemsOnly {
		draft := cloneSettings(page.draft)
		instruments = &draft
	}
	var panel *mygo.WebView
	if app.panelReady {
		panel = app.panel
	}
	desktopTask(app, func() (*desktopJob, error) {
		if !stemsOnly && !app.confirmDraft(panel, "rerun", id) {
			return nil, nil
		}
		project, err := app.api.project(app.ctx, id)
		if err != nil {
			return nil, err
		}
		var saved struct {
			StemOverrides map[string]string `json:"stem_overrides"`
		}
		if err := json.Unmarshal(project.Config, &saved); err != nil && len(project.Config) > 0 {
			return nil, err
		}
		config.StemOverrides = saved.StemOverrides
		if err := app.saveInstrumentDraft(app.ctx, instruments); err != nil {
			return nil, err
		}
		return app.api.run(app.ctx, id, config, false, false)
	}, func(job *desktopJob) {
		if job != nil {
			app.track(job, name)
			app.setJob(job)
			app.rerun = false
			app.navigate("import")
			app.loadRecent()
		}
	})
}

func (app *desktopApp) cancelJob(jobID string, applied func(*desktopJob)) {
	app.background(func() {
		job, err := apiJSON[*desktopJob](app.ctx, app.api, http.MethodPost, "/api/jobs/"+jobID+"/cancel", nil)
		app.update(func() {
			if err != nil {
				app.fail(err)
			}
			applied(job)
		})
	})
}

func (app *desktopApp) setJob(initial *desktopJob) {
	if app.stopJobWatch != nil {
		app.stopJobWatch()
		app.stopJobWatch = nil
	}
	app.job = initial
	if !initial.active() {
		return
	}
	if app.project != nil && app.project.Meta.ID == initial.Project {
		app.track(initial, app.project.Meta.Name)
	}
	ctx, cancel := context.WithCancel(app.ctx)
	app.stopJobWatch = cancel
	app.background(func() {
		var finished *desktopJob
		app.pollJob(ctx, initial.ID, func(job *desktopJob, err error) bool {
			app.update(func() {
				if ctx.Err() != nil {
					return
				}
				if err != nil {
					app.fail(trWrap(err, "desktop.jobProgressFailed"))
					return
				}
				app.job = job
				if !job.active() {
					finished = job
					app.syncPanel()
				}
			})
			return ctx.Err() == nil
		})
		if finished != nil {
			app.refreshJobResult(ctx, finished)
		}
	})
}

func (app *desktopApp) refreshJobResult(ctx context.Context, job *desktopJob) {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	reported := false
	for ctx.Err() == nil {
		request, cancel := context.WithTimeout(ctx, 5*time.Second)
		project, err := app.api.project(request, job.Project)
		cancel()
		if err == nil {
			app.update(func() {
				if ctx.Err() != nil {
					return
				}
				app.setProject(project, job.Status == "done")
				next := job
				if project.Job.active() {
					next = project.Job
				}
				app.setJob(next)
				app.panelState.Revision++
				switch {
				case app.tab == "score" && !project.canReview():
					app.navigate("import")
				case app.tab == "import" && job.Status == "done" && project.canReview() && !app.jobPending():
					// The run was started from this page: go straight to the result.
					app.navigate("score")
				default:
					app.syncPanel()
				}
				app.loadRecent()
			})
			return
		}
		if ctx.Err() == nil && !reported {
			log.Printf("無法更新轉譜結果，正在重試：%v", err)
			reported = true
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return
		}
	}
}

func (app *desktopApp) pollJob(ctx context.Context, id string, update func(*desktopJob, error) bool) {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return
		}
		job, err := apiJSON[*desktopJob](ctx, app.api, http.MethodGet, "/api/jobs/"+id, nil)
		if !update(job, err) || (err == nil && !job.active()) {
			return
		}
	}
}

func (app *desktopApp) openFolder() {
	id := app.projectID()
	desktopTask(app, func() (struct{}, error) {
		return apiJSON[struct{}](app.ctx, app.api, http.MethodPost, projectRoute(id)+"/open-folder", nil)
	}, func(struct{}) {})
}

func (app *desktopApp) saveExport(source string) {
	id, title := app.projectID(), app.project.Meta.Name
	desktopTask(app, func() (string, error) {
		name := gui.ExportFilename(title, filepath.Base(source))
		extension := strings.TrimPrefix(filepath.Ext(name), ".")
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: app.window, Title: tr("desktop.saveFile", "name", name), DefaultPath: name,
			Filters: []mygo.FileFilter{{Name: extension, Extensions: []string{extension}}}})
		if err != nil || path == "" {
			return "", err
		}
		return path, app.api.save(app.ctx, id, source, path)
	}, func(path string) {
		if path != "" {
			log.Printf("Export saved: %s", path)
		}
	})
}

func (app *desktopApp) markReady() {
	log.Printf("Native import ready (pid %d)", os.Getpid())
}
