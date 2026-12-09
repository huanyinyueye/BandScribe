package main

import (
	"net/http"
	"time"

	"github.com/egoist/mygo/ui"
)

// 設定 → 共享修正 and its first-launch question, asked after the contribution
// one. The backend (internal/shared) does the fingerprinting and talking;
// other people's corrections are listed in the review's bar editor.

func init() {
	icons["people"] = icon(`<circle cx="9" cy="8" r="3.5"/><path d="M3 20a6 6 0 0 1 12 0M15.5 4.8a3.5 3.5 0 0 1 0 6.4M17.5 14.2A6 6 0 0 1 21 20"/>`)
}

type sharedRecord struct {
	Project  string `json:"project"`
	Title    string `json:"title"`
	Status   string `json:"status"`
	Segments int    `json:"segments"`
}

type sharedStatus struct {
	Consent   string         `json:"consent"`
	Ask       bool           `json:"ask"`
	Records   []sharedRecord `json:"records"`
	LastError string         `json:"last_error"`
}

var sharedUI struct {
	status        *sharedStatus
	loaded        time.Time
	loading, busy bool
	err           string
}

// askSharedConsent asks once while the answer is unset (or the text changed);
// 不同意 is the Escape choice. It blocks, so call it from a background task.
func (app *desktopApp) askSharedConsent() {
	status, err := apiJSON[sharedStatus](app.ctx, app.api, http.MethodGet, "/api/shared", nil)
	if err != nil || !status.Ask {
		return
	}
	choice := app.ask(dialogSpec{icon: "people", title: tr("community.consentTitle"), body: tr("desktop.sharedConsentBody"), height: 430,
		actions: []dialogAction{{label: tr("community.decline"), kind: buttonText}, {label: tr("community.accept"), kind: buttonFilled}}})
	if choice >= 0 { // closed without an answer: ask again next launch
		app.setSharedConsent(choice == 1)
	}
}

func (app *desktopApp) setSharedConsent(granted bool) {
	api := app.api
	app.update(func() { sharedUI.busy = true })
	app.background(func() {
		status, err := apiJSON[sharedStatus](app.ctx, api, http.MethodPut, "/api/shared/consent", map[string]bool{"granted": granted})
		app.update(func() { sharedUI.busy = false; adoptShared(status, err) })
		if granted || err != nil || len(status.Records) == 0 {
			return
		}
		if app.ask(dialogSpec{icon: "trash", danger: true, title: tr("community.alsoDeleteTitle"), body: tr("community.alsoDeleteBody"),
			actions: []dialogAction{{label: tr("community.keep"), kind: buttonText}, {icon: "trash", label: tr("community.alsoDeleteConfirm"), kind: buttonFilled, danger: true}}}) == 1 {
			app.update(func() { app.loadShared(http.MethodDelete, "/api/shared") })
		}
	})
}

func adoptShared(status sharedStatus, err error) {
	sharedUI.loaded = time.Now()
	if err != nil {
		sharedUI.err = err.Error()
		return
	}
	sharedUI.status, sharedUI.err = &status, ""
}

func (app *desktopApp) loadShared(method, path string) {
	api := app.api
	sharedUI.loading = true
	app.background(func() {
		status, err := apiJSON[sharedStatus](app.ctx, api, method, path, nil)
		app.update(func() { sharedUI.loading = false; adoptShared(status, err) })
	})
}

// sharedView is 設定's 共享修正 card: the switch and the songs shared.
func (app *desktopApp) sharedView(c *ui.Context) {
	if app.api == nil {
		return
	}
	if !sharedUI.loading && !sharedUI.busy && time.Since(sharedUI.loaded) > 5*time.Second {
		app.loadShared(http.MethodGet, "/api/shared")
	}
	card(c).Gap(12).Children(func() {
		status := sharedUI.status
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			subheading(c, tr("community.title"))
			hint(c, tr("desktop.sharedConsentBody"))
			ui.Box(c).Grow(1)
			on := status != nil && status.Consent == "granted" && !status.Ask
			ui.Switch(c.Key("shared"), &on).Label(tr("community.switch")).
				Disabled(status == nil || sharedUI.busy).OnChange(func() { app.setSharedConsent(on) })
		})
		switch {
		case sharedUI.err != "":
			ui.Text(c, tr("desktop.sharedLoadFailed", "error", sharedUI.err)).TextColor(c.Theme().Danger)
		case status == nil:
			inlineLoading(c, tr("community.loading"))
		default:
			if len(status.Records) == 0 {
				muted(c, tr("community.nothingShared"))
			} else {
				muted(c, tr("community.songsShared", "count", len(status.Records)))
			}
			for _, record := range status.Records {
				state := tr("community.statusSent")
				if record.Status == "delete_pending" {
					state = tr("community.statusDeletePending")
				}
				muted(c.Key("shared-"+record.Project), tr("desktop.sharedRow", "title", record.Title, "segments", record.Segments, "state", state))
			}
			if status.LastError != "" {
				muted(c, tr("community.lastError", "error", status.LastError))
			}
			if len(status.Records) > 0 {
				button(c, buttonText, "trash", tr("community.deleteAll"), false, sharedUI.busy, false, func() {
					app.background(func() {
						if app.ask(dialogSpec{icon: "trash", danger: true, title: tr("community.deleteAllTitle"), body: tr("desktop.sharedDeleteAllBody"),
							actions: []dialogAction{{label: tr("common.cancel"), kind: buttonText}, {icon: "trash", label: tr("common.delete"), kind: buttonFilled, danger: true}}}) == 1 {
							app.update(func() { app.loadShared(http.MethodDelete, "/api/shared") })
						}
					})
				})
			}
			muted(c, tr("desktop.sharedPanelHint"))
		}
	})
}
