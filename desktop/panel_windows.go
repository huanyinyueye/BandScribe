package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

type panelState struct {
	Page, Project string
	// Staged names a score the shell picked for the import page to open
	// and turn straight into a review project.
	Staged, StagedName string
	Running            bool
	HasResult          bool
	Revision           int
	ReviewSession      int
	Sequence           int
	// Theme is the appearance the shell draws in, "dark" or "light", and
	// Colors its color scheme as the WebView's CSS variables: the embedded
	// WebView does not follow mygo.Theme on its own.
	Theme  string
	Colors map[string]string
}

var panelChanged = mygo.NewEvent[panelState]("bandscribe:panel")

func isPanel(page string) bool {
	switch page {
	case "score", "stems", "convert":
		return true
	}
	return false
}

func (app *desktopApp) navigate(page string) {
	// A rerun publishes its result only when it ends, so the previous score stays open for review meanwhile.
	if page == "score" && !app.project.canReview() {
		return
	}
	app.tab = page
	switch page {
	case "models":
		if app.api != nil && app.models == nil && !app.modelLoading {
			app.loadModels(app.modelProfile)
		}
	case "about":
		if app.api != nil && app.checks == nil && !app.checksLoading {
			app.loadChecks()
		}
	}
	if isPanel(page) {
		app.openPanel()
	}
	app.syncPanel()
}

func (app *desktopApp) syncPanel() {
	state := app.panelState
	state.Page = ""
	if isPanel(app.tab) {
		state.Page = app.tab
	}
	state.Project = app.projectID()
	state.Running = app.busy || app.jobPending()
	state.HasResult = app.project.canReview()
	state.ReviewSession = app.reviews[state.Project].session
	if dark := strings.HasPrefix(app.theme, "true"); app.theme != "" {
		target, _ := targetPalette(dark)
		state.Theme, state.Colors = map[bool]string{true: "dark", false: "light"}[dark], target.cssVars()
	}
	state.Sequence++
	app.panelState = state
	if app.panelReady {
		if err := panelChanged.EmitPage(app.panel.Page(), state); err != nil {
			log.Print(err)
		}
	}
}

func (app *desktopApp) openPanel() {
	if app.api == nil || app.panel != nil || app.panelLoading {
		return
	}
	app.panelLoading, app.panelError = true, ""
	app.background(func() {
		index := filepath.Join(app.api.dist, "index.html")
		info, err := os.Stat(index)
		var message string
		switch {
		case err != nil || !info.Mode().IsRegular():
			message = "找不到預覽介面檔案。請將完整的 BandScribe 壓縮檔解壓到同一個資料夾。"
		case !mygo.WebViewAvailable():
			message = "開啟這個頁面需要 Microsoft Edge WebView2 Runtime，安裝後可在此重試。"
		}
		var panel *mygo.WebView
		app.update(func() {
			app.panelLoading = false
			if message != "" {
				app.panelError = message
				return
			}
			origin := app.api.base
			address := origin + "/?desktop=1"
			view, failure := app.window.NewWebView(mygo.WebViewOptions{URL: address,
				Page: mygo.PageOptions{TrustedOrigins: []string{origin}}})
			if failure != nil {
				app.panelError = failure.Error()
				return
			}
			panel = view
			app.panel = view
			view.Page().OnWillNavigate(func(event *mygo.NavigateEvent) {
				if event.URL == address {
					return
				}
				event.PreventDefault()
				openPanelLink(event.URL, event.UserInitiated)
			})
			view.Page().SetWindowOpenHandler(func(request mygo.WindowOpenRequest) *mygo.WindowOptions {
				openPanelLink(request.URL, request.UserInitiated)
				return nil
			})
			view.Page().OnPageTitleUpdated(func(event *mygo.TitleEvent) { event.PreventDefault() })
			log.Print("Desktop preview WebView created")
		})
		if panel == nil {
			return
		}
		timer := time.NewTimer(12 * time.Second)
		defer timer.Stop()
		select {
		case <-app.ctx.Done():
		case <-timer.C:
			app.update(func() {
				if app.panel == panel && !app.panelReady {
					app.panelError = "預覽介面仍在載入。你可以繼續等候或重試。"
				}
			})
		}
	})
}

func openPanelLink(address string, userInitiated bool) {
	target, err := url.Parse(address)
	if err != nil || !userInitiated || target.Hostname() == "" ||
		(target.Scheme != "https" && target.Scheme != "http") {
		return
	}
	go func() {
		if err := mygo.Shell.OpenExternal(target.String()); err != nil {
			log.Printf("Could not open external link for %s: %v", target.Hostname(), err)
			return
		}
		log.Printf("Opened external link for %s", target.Hostname())
	}()
}

func (app *desktopApp) retryPanel() {
	if app.panel != nil && !app.panelReady {
		app.panel.Destroy()
		app.panel = nil
	}
	app.openPanel()
}

func (app *desktopApp) close(event *mygo.CloseEvent) {
	if app.confirmed || !app.panelReady {
		return
	}
	event.PreventDefault()
	if app.closing {
		return
	}
	app.closing = true
	panel := app.panel
	app.background(func() {
		closeWindow := app.confirmDraft(panel, "關閉", "")
		app.update(func() {
			app.closing = false
			if closeWindow {
				app.confirmed = true
				app.window.Close()
			}
		})
	})
}

func (app *desktopApp) confirmDraft(panel *mygo.WebView, action, projectID string) bool {
	if panel == nil {
		return true
	}
	ctx, cancel := context.WithTimeout(app.ctx, 2*time.Second)
	defer cancel()
	query := `document.documentElement.hasAttribute("data-review-draft")`
	if projectID != "" {
		query = fmt.Sprintf(`JSON.parse(document.documentElement.getAttribute("data-review-draft-projects") || "[]").includes(%q)`, projectID)
	}
	dirty, err := panel.Page().EvalContext(ctx, query)
	if err == nil && dirty == false {
		return true
	}
	message := "還有未儲存的改音或對齊。"
	if err != nil {
		log.Printf("Check review draft: %v", err)
		message = "無法確認樂譜是否還有未儲存的修改。"
	}
	var confirmed bool
	if app.ctx.Err() == nil {
		mygo.RunOnMain(func() {
			if app.ctx.Err() == nil {
				confirmed = nativeMessage(app.window.NativeHandle(), "BandScribe",
					fmt.Sprintf("%s\r\n\r\n選擇「確定」會放棄草稿並%s。", message, action), 0x131) == 1
			}
		})
	}
	return confirmed
}

type panelBridge struct{ app *desktopApp }

func (bridge *panelBridge) Ready(ctx context.Context) (panelState, error) {
	app, caller := bridge.app, mygo.CallerPage(ctx)
	var state panelState
	err := errors.New("這個頁面無法控制 BandScribe")
	app.update(func() {
		if app.panel != nil && caller == app.panel.Page() {
			app.panelReady, app.panelError = true, ""
			state, err = app.panelState, nil
		}
	})
	return state, err
}

func (bridge *panelBridge) Action(ctx context.Context, action, project string) error {
	app, caller := bridge.app, mygo.CallerPage(ctx)
	err := errors.New("這個頁面無法執行此操作")
	app.update(func() {
		if app.panel == nil || caller != app.panel.Page() || !isPanel(app.tab) || app.busy {
			return
		}
		switch {
		case action == "convert" && app.tab == "score":
			app.navigate("convert")
		case action == "open" && app.tab == "convert" && project != "":
			app.openProject(project, true)
			app.loadRecent()
		case action == "review" && app.tab == "convert" && app.project.canReview() && app.projectID() == project:
			app.navigate("score")
		case action == "rerun" && app.tab == "stems" && app.projectID() == project && !app.jobPending():
			app.startRun()
		case action == "reference" && app.projectID() == project:
			// The review changed the reference; keep the song card in step.
			app.background(func() {
				latest, err := app.api.project(app.ctx, project)
				app.update(func() {
					if err != nil {
						app.fail(err)
					} else if app.projectID() == project {
						app.project.Reference = latest.Reference
					}
				})
			})
		default:
			return
		}
		err = nil
	})
	return err
}
