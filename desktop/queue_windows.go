package main

import (
	"errors"
	"net/http"
	"path/filepath"
	"slices"

	"bandscribe/internal/pipeline"
	"github.com/egoist/mygo"
)

type workItem struct {
	path, name, projectID string
	config                pipeline.Config
	status, err           string
	job                   *desktopJob
	cancelling, reused    bool
	announced             bool
}

func (item *workItem) finished() bool {
	return item.status == "done" || item.status == "failed" || item.status == "cancelled"
}

func (app *desktopApp) enqueue(paths []string) {
	for _, path := range paths {
		app.queue = append(app.queue, &workItem{path: path, name: filepath.Base(path), status: "waiting",
			config: app.info.defaults(app.queueProfile)})
	}
	app.drainQueue()
}

func (app *desktopApp) drainQueue() {
	if app.queueActive != nil {
		return
	}
	index := slices.IndexFunc(app.queue, func(item *workItem) bool { return item.status == "waiting" })
	if index < 0 {
		return
	}
	item := app.queue[index]
	app.queueActive = item
	path, id, config := item.path, item.projectID, item.config
	item.status = "starting"
	if id == "" {
		item.status = "uploading"
	}
	app.background(func() {
		if id == "" {
			meta, err := app.api.upload(app.ctx, path)
			id = meta.ID
			proceed := false
			app.update(func() {
				item.projectID = id
				switch {
				case item.cancelling:
					app.finishItem(item, "cancelled", nil)
				case err != nil:
					app.finishItem(item, "failed", err)
				default:
					proceed = true
					item.status = "starting"
				}
			})
			if !proceed {
				return
			}
		}
		var panel *mygo.WebView
		app.update(func() {
			if app.panelReady {
				panel = app.panel
			}
		})
		job, err := app.api.run(app.ctx, id, config, true, panel != nil)
		var failure *backendError
		if panel != nil && errors.As(err, &failure) && failure.status == http.StatusPreconditionFailed {
			proceed := app.confirmDraft(panel, "rerun", id)
			app.update(func() { proceed = proceed && !item.cancelling })
			if !proceed {
				app.update(func() { app.finishItem(item, "cancelled", nil) })
				return
			}
			job, err = app.api.run(app.ctx, id, config, true, false)
		}
		app.update(func() {
			switch {
			case err != nil:
				app.finishItem(item, "failed", err)
			case job == nil:
				if item.cancelling {
					app.finishItem(item, "cancelled", nil)
				} else {
					item.reused = true
					app.finishItem(item, "done", nil)
				}
			default:
				item.job, item.status = job, job.Status
				if app.projectID() == job.Project && !app.job.active() {
					app.setJob(job)
					app.syncPanel()
				}
				if item.cancelling {
					app.cancelQueueJob(item)
				}
			}
		})
		if job == nil {
			return
		}
		app.pollJob(app.ctx, job.ID, func(job *desktopJob, err error) bool {
			keepWatching := false
			app.update(func() {
				if err != nil {
					var failure *backendError
					if errors.As(err, &failure) && failure.status == http.StatusNotFound {
						app.finishItem(item, "failed", err)
						return
					}
					item.err = tr("desktop.progressRetrying")
					keepWatching = true
					return
				}
				item.job, item.status, item.err = job, job.Status, ""
				if job.active() {
					keepWatching = true
				} else {
					var failure error
					if job.Error != nil {
						failure = errors.New(*job.Error)
					}
					app.finishItem(item, job.Status, failure)
				}
			})
			return keepWatching
		})
	})
}

func (app *desktopApp) finishItem(item *workItem, status string, err error) {
	item.status, item.cancelling = status, false
	if err != nil {
		item.err = err.Error()
	}
	app.queueActive = nil
	app.loadRecent()
	app.drainQueue()
	if app.queueActive == nil {
		app.announceBatch()
	}
}

func (app *desktopApp) cancelItem(item *workItem) {
	if item.finished() || item.cancelling {
		return
	}
	if item.status == "waiting" {
		item.status = "cancelled"
		return
	}
	item.cancelling = true
	if item.job != nil {
		app.cancelQueueJob(item)
	}
}

func (app *desktopApp) cancelQueueJob(item *workItem) {
	id := item.job.ID
	app.cancelJob(id, func(job *desktopJob) {
		if app.queueActive == item && item.job != nil && item.job.ID == id && job == nil {
			item.cancelling = false
			item.err = tr("desktop.cancelFailed", "error", app.err)
		}
	})
}

func (app *desktopApp) retryItem(item *workItem) {
	if item.status != "failed" && item.status != "cancelled" {
		return
	}
	index := slices.Index(app.queue, item)
	app.queue = slices.Delete(app.queue, index, index+1)
	item.status, item.err, item.job = "waiting", "", nil
	app.queue = append(app.queue, item)
	app.drainQueue()
}
