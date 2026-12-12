package main

import (
	"net/http"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// releaseInfo is /api/update: the latest GitHub release against this build.
type releaseInfo struct {
	Current   string    `json:"current"`
	Latest    string    `json:"latest"`
	Newer     bool      `json:"newer"`
	URL       string    `json:"url"`
	CheckedAt time.Time `json:"checked_at"`
	Error     string    `json:"error"`
}

// checkRelease asks the backend about the latest release; force skips its
// once-a-day cache.
func (app *desktopApp) checkRelease(force bool) {
	if app.api == nil || app.releaseChecking {
		return
	}
	app.releaseChecking = true
	path := "/api/update"
	if force {
		path += "?force=1"
	}
	app.background(func() {
		result, err := apiJSON[releaseInfo](app.ctx, app.api, http.MethodGet, path, nil)
		app.update(func() {
			app.releaseChecking = false
			if err != nil {
				result.Error = err.Error()
			}
			app.release = &result
		})
	})
}

func (app *desktopApp) updateAvailable() bool {
	return app.release != nil && app.release.Newer && app.release.URL != ""
}

// updateView is 設定's version row: the running version, the latest release
// and a button that opens its page, or a check button.
func (app *desktopApp) updateView(c *ui.Context) {
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		subheading(c, "BandScribe "+app.info.Version)
		hint(c, tr("desktop.aboutHint"))
		ui.Box(c).Grow(1)
		switch {
		case app.releaseChecking:
			inlineLoading(c, tr("desktop.updateChecking"))
		case app.updateAvailable():
			address := app.release.URL
			actionButton(c, "export", tr("desktop.updateDownload", "version", app.release.Latest), true, false, func() {
				app.background(func() {
					err := mygo.Shell.OpenExternal(address)
					app.update(func() { app.fail(err) })
				})
			})
		default:
			button(c, buttonText, "retry", tr("desktop.updateCheck"), false, false, false, func() { app.checkRelease(true) })
		}
	})
	if app.release == nil || app.releaseChecking {
		return
	}
	var status string
	switch {
	case app.updateAvailable():
		status = tr("desktop.updateNewer", "version", app.release.Latest)
	case app.release.Error != "":
		status = tr("desktop.updateFailed")
	case app.release.Latest != "":
		status = tr("desktop.updateLatest")
	}
	if status == "" {
		return
	}
	if !app.release.CheckedAt.IsZero() {
		status += " · " + tr("desktop.updateCheckedAt", "time", app.release.CheckedAt.Local().Format("2006-01-02 15:04"))
	}
	muted(c, status)
}

// updatePrefRow is the switch for the automatic check at launch.
func (app *desktopApp) updatePrefRow(c *ui.Context) {
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		subheading(c, tr("desktop.updateAuto"))
		hint(c, tr("desktop.updateAutoTip"))
		ui.Box(c).Grow(1)
		on := prefs.autoUpdateCheck()
		ui.Switch(c.Key("update-check"), &on).Label(tr("desktop.updateAuto")).OnChange(func() {
			prefs.UpdateCheck = &on
			savePrefs()
		})
	})
}
