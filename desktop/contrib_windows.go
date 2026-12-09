package main

import (
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
)

// 設定 → 資料貢獻 and the first-launch question. The backend
// (internal/contrib) does the building, sealing and sending.

func init() {
	icons["lock"] = icon(`<rect x="5" y="11" width="14" height="10" rx="2"/><path d="M8 11V7a4 4 0 0 1 8 0v4"/>`)
}

type contribRecord struct {
	ID          string `json:"contribution_id"`
	Title       string `json:"title"`
	Status      string `json:"status"`
	BarsChanged int    `json:"bars_changed"`
	SealedBytes int    `json:"sealed_bytes"`
}

type contribStatus struct {
	Consent     string          `json:"consent"`
	Ask         bool            `json:"ask"`
	ServerReady bool            `json:"server_ready"`
	Records     []contribRecord `json:"records"`
	Queued      int             `json:"queued"`
}

var contribUI struct {
	status        *contribStatus
	loaded        time.Time
	loading, busy bool
	err           string
}

// askContributionConsent is the one launch question for model contributions
// and shared corrections: two checkboxes, both ticked unless already answered
// otherwise, each saved to its own consent. It shows while either answer is
// missing (or its text changed); closing it answers nothing and asks again next launch.
func (app *desktopApp) askContributionConsent() {
	api := app.api
	app.background(func() {
		contrib, err := apiJSON[contribStatus](app.ctx, api, http.MethodGet, "/api/contribution", nil)
		if err != nil {
			return
		}
		shared, err := apiJSON[sharedStatus](app.ctx, api, http.MethodGet, "/api/shared", nil)
		if err != nil || (!contrib.Ask && !shared.Ask) {
			return
		}
		contribOn := contrib.Ask || contrib.Consent == "granted"
		shareOn := shared.Ask || shared.Consent == "granted"
		choice := app.ask(dialogSpec{icon: "lock", title: tr("community.startTitle"), body: tr("community.startLead"), height: 470,
			checks: []dialogCheck{
				{label: tr("community.startContrib"), hint: tr("community.startContribHint"), value: &contribOn},
				{label: tr("community.startShare"), hint: tr("community.startShareHint"), value: &shareOn},
			},
			actions: []dialogAction{{label: tr("community.startConfirm"), kind: buttonFilled}}})
		if choice < 0 {
			return // closed without an answer: ask again next launch
		}
		app.setContributionConsent(contribOn)
		app.setSharedConsent(shareOn)
	})
}

func (app *desktopApp) setContributionConsent(granted bool) {
	api := app.api
	app.update(func() { contribUI.busy = true })
	app.background(func() {
		status, err := apiJSON[contribStatus](app.ctx, api, http.MethodPut, "/api/contribution/consent", map[string]bool{"granted": granted})
		app.update(func() { contribUI.busy = false; adoptContribution(status, err) })
		if granted || err != nil || !slices.ContainsFunc(status.Records, func(r contribRecord) bool { return r.Status == "sent" }) {
			return
		}
		if app.ask(dialogSpec{icon: "trash", danger: true, title: tr("export.contribAlsoDeleteTitle"),
			body:    tr("export.contribAlsoDeleteBody"),
			actions: []dialogAction{{label: tr("export.contribKeep"), kind: buttonText}, {icon: "trash", label: tr("export.contribAlsoDeleteConfirm"), kind: buttonFilled, danger: true}}}) == 1 {
			app.update(func() { app.loadContribution(http.MethodDelete, "/api/contribution") })
		}
	})
}

func adoptContribution(status contribStatus, err error) {
	contribUI.loaded = time.Now()
	if err != nil {
		contribUI.err = err.Error()
		return
	}
	contribUI.status, contribUI.err = &status, ""
}

func (app *desktopApp) loadContribution(method, path string) {
	api := app.api
	contribUI.loading = true
	app.background(func() {
		status, err := apiJSON[contribStatus](app.ctx, api, method, path, nil)
		app.update(func() { contribUI.loading = false; adoptContribution(status, err) })
	})
}

// contributionView is 設定's 資料貢獻 card: the consent switch and what was shared.
func (app *desktopApp) contributionView(c *ui.Context) {
	if app.api == nil {
		return
	}
	// Songs shared from the review or by the background worker show up while 設定 is open.
	if !contribUI.loading && !contribUI.busy && time.Since(contribUI.loaded) > 5*time.Second {
		app.loadContribution(http.MethodGet, "/api/contribution")
	}
	card(c).Gap(12).Children(func() {
		status := contribUI.status
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			subheading(c, tr("export.contribTitle"))
			hint(c, tr("desktop.contribConsentBody"))
			ui.Box(c).Grow(1)
			on := status != nil && status.Consent == "granted" && !status.Ask
			ui.Switch(c.Key("contribution"), &on).Label(tr("export.contribSwitch")).
				Disabled(status == nil || contribUI.busy).OnChange(func() { app.setContributionConsent(on) })
		})
		switch {
		case contribUI.err != "":
			ui.Text(c, tr("desktop.contribLoadFailed", "error", contribUI.err)).TextColor(c.Theme().Danger)
		case status == nil:
			inlineLoading(c, tr("desktop.contribLoading"))
		default:
			summary := tr("desktop.contribShared", "sent", len(status.Records)-status.Queued, "queued", status.Queued)
			if !status.ServerReady {
				summary = tr("desktop.contribServerOff", "n", len(status.Records))
			}
			muted(c, summary)
			for _, record := range status.Records {
				muted(c.Key("contrib-"+record.ID), tr("desktop.contribRow", "title", record.Title, "bars", record.BarsChanged,
					"size", fmt.Sprintf("%.1f", float64(record.SealedBytes)/1024), "state", tr(contribStatusKey[record.Status])))
			}
			if len(status.Records) > 0 {
				button(c, buttonText, "trash", tr("desktop.contribDeleteAll"), false, contribUI.busy, false, func() {
					app.background(func() {
						if app.ask(dialogSpec{icon: "trash", danger: true, title: tr("export.contribDeleteAllTitle"),
							body:    tr("desktop.contribDeleteAllBody"),
							actions: []dialogAction{{label: tr("common.cancel"), kind: buttonText}, {icon: "trash", label: tr("common.delete"), kind: buttonFilled, danger: true}}}) == 1 {
							app.update(func() { app.loadContribution(http.MethodDelete, "/api/contribution") })
						}
					})
				})
			}
			muted(c, tr("desktop.contribPanelHint"))
		}
	})
}

var contribStatusKey = map[string]string{"queued": "export.contribStatusQueued", "sent": "export.contribStatusSent",
	"rejected": "export.contribStatusRejected", "delete_pending": "export.contribStatusDeletePending"}
