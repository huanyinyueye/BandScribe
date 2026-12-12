package main

import (
	"bandscribe/internal/gui"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var pageNameKeys = map[string]string{
	"import":      "desktop.pageImport",
	"queue":       "desktop.pageQueue",
	"convert":     "desktop.pageConvert",
	"score":       "desktop.pageScore",
	"stems":       "desktop.pageStems",
	"export":      "desktop.pageExport",
	"models":      "desktop.pageModels",
	"instruments": "desktop.pageInstruments",
	"about":       "desktop.pageAbout",
}

func pageName(id string) string { return trMap(pageNameKeys, id) }

var statusNameKeys = map[string]string{
	"new":       "desktop.statusNew",
	"waiting":   "desktop.statusWaiting",
	"uploading": "desktop.statusUploading",
	"starting":  "desktop.statusStarting",
	"queued":    "desktop.statusQueued",
	"running":   "desktop.statusRunning",
	"done":      "desktop.statusDone",
	"failed":    "desktop.statusFailed",
	"cancelled": "desktop.statusCancelled",
	"stems":     "desktop.statusStems",
}

func statusName(id string) string { return trMap(statusNameKeys, id) }

var stageNameKeys = map[string]string{
	"load":       "desktop.stageLoad",
	"beats":      "desktop.stageBeats",
	"separate":   "desktop.stageSeparate",
	"attribute":  "desktop.stageAttribute",
	"transcribe": "desktop.stageTranscribe",
	"tab":        "desktop.stageTab",
	"notation":   "desktop.stageNotation",
	"qa":         "desktop.stageQa",
	"export":     "desktop.stageExport",
}

func stageName(id string) string { return trMap(stageNameKeys, id) }

var stageActivityKeys = map[string]string{
	"load":       "desktop.activityLoad",
	"beats":      "desktop.activityBeats",
	"separate":   "desktop.activitySeparate",
	"attribute":  "desktop.activityAttribute",
	"transcribe": "desktop.activityTranscribe",
	"tab":        "desktop.activityTab",
	"notation":   "desktop.activityNotation",
	"qa":         "desktop.activityQa",
	"export":     "desktop.activityExport",
}

func stageActivity(id string) string { return trMap(stageActivityKeys, id) }

// jobActivity describes a running job in the UI language. The pipeline's own
// messages are English and name internal model IDs, so they are not shown.
func jobActivity(job *desktopJob) string {
	switch {
	case !job.active():
		return ""
	case job.Stage == "separate" && strings.HasPrefix(job.Message, "reused cached stems"):
		return tr("desktop.reusedStems")
	case strings.HasPrefix(job.Message, "downloading "):
		// "downloading <model> <received>/<total>": a gated model fetched inside the run.
		var model string
		var received, total int64
		if _, err := fmt.Sscanf(job.Message, "downloading %s %d/%d", &model, &received, &total); err == nil && total > 0 {
			name := model
			if strings.HasPrefix(model, "muscriptor") {
				name = "MuScriptor"
			}
			return tr("desktop.runDownloading", "name", name, "received", modelSize(received), "total", modelSize(total), "percent", received*100/total)
		}
	case job.Stage == "transcribe" && strings.Contains(strings.ToLower(job.Message), "muscriptor"):
		return tr("desktop.muscriptorRunning")
	}
	return stageActivity(job.Stage)
}

func remaining(seconds float64) string {
	if seconds < 60 {
		return tr("desktop.underAMinute")
	}
	return tr("desktop.aboutMinutes", "count", int(seconds+59)/60)
}

var profileNameKeys = map[string]string{
	"lightweight": "desktop.profileNameLightweight",
	"balanced":    "desktop.profileNameBalanced",
	"quality":     "desktop.profileNameQuality",
}

func profileName(id string) string { return trMap(profileNameKeys, id) }

func heading(c *ui.Context, title string) { ui.Text(c, title).FontSize(24).FontWeight(600) }

func subheading(c *ui.Context, title string) { ui.Text(c, title).FontSize(16).FontWeight(600) }

func muted(c *ui.Context, text string) { ui.Text(c, text).TextColor(c.Theme().TextMuted) }

func duration(seconds float64) string {
	return fmt.Sprintf("%d:%02d", int(seconds)/60, int(seconds)%60)
}

// pageHints replace a page's paragraph of explanation with an info icon
// next to its title.
var pageHintKeys = map[string]string{
	"import":      "desktop.hintImport",
	"queue":       "desktop.hintQueue",
	"export":      "desktop.hintExport",
	"models":      "desktop.hintModels",
	"instruments": "desktop.hintInstruments",
}

func pageHint(id string) string { return trMap(pageHintKeys, id) }

// projectPages are the pages about the open project, which show its name
// under their title.
var projectPages = map[string]bool{"export": true}

func (app *desktopApp) view(c *ui.Context) {
	dark := c.Theme().Dark
	c.SetTheme(styleTheme(c, dark))
	app.syncShell()
	app.autoStart()
	if theme := fmt.Sprintf("%t|%s", dark, schemeID); theme != app.theme {
		app.theme = theme
		app.syncPanel()
	}
	theme := c.Theme()
	ui.Row(c).Fill().AlignItems(ui.Stretch).Background(theme.Background).Children(func() {
		app.rail(c)
		ui.Column(c).Grow(1).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
			if isPanel(app.tab) {
				app.panelView(c)
				app.errorView(c)
				app.noticeView(c)
				return
			}
			defer app.noticeView(c)
			defer app.errorView(c)
			ui.Scroll(c.Key(app.tab)).Grow(1).Children(func() {
				// The page keeps a readable width and sits in the middle of wide windows.
				ui.Row(c).WidthPercent(100).Justify(ui.Center).Children(func() {
					ui.Column(c).WidthPercent(100).MaxWidth(1060).Padding(28, 36).Gap(18).Children(func() {
						ui.Column(c).Gap(4).Children(func() {
							ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
								heading(c, pageName(app.tab))
								if text := pageHint(app.tab); text != "" {
									hint(c, text)
								}
								if app.tab == "import" && app.project != nil && app.api != nil {
									// With a song open its card leads the page; new imports shrink to icons.
									ui.Box(c).Grow(1)
									iconButton(c, "import", tr("desktop.chooseAudio"), app.busy || app.picking, func() { app.chooseAudio(false) })
									iconButton(c, "queue", tr("desktop.addAudioFiles"), app.picking, func() { app.chooseAudio(true) })
									iconButton(c, "convert", tr("desktop.openScore"), app.busy || app.picking, app.openScore)
								}
							})
							if projectPages[app.tab] && app.project != nil {
								ui.Text(c, app.project.Meta.Name).TextColor(theme.TextMuted).TruncateMiddle()
							}
						})
						switch app.tab {
						case "import":
							app.importView(c)
						case "queue":
							app.queueView(c)
						case "export":
							app.exportView(c)
						case "models":
							app.modelsView(c)
						case "instruments":
							app.instrumentsView(c)
						case "about":
							app.aboutView(c)
						}
					})
				})
			})
		})
	})
}

// rail is the navigation rail: home (new audio, batches, score imports and
// the open song's settings and progress all live there), the open song's
// review, stems and export once it has a result, and the app at the bottom.
// The page in view sits on a pill that springs open.
func (app *desktopApp) rail(c *ui.Context) {
	ui.Column(c).Width(84).Padding(14, 0).Gap(2).AlignItems(ui.Center).Children(func() {
		version := "BandScribe"
		if app.info.Version != "" {
			version += " v" + app.info.Version
		}
		// The mascot is the way home from anywhere, like a site's logo.
		tip := tr("desktop.goHome", "version", version)
		home := ui.ButtonBase(c.Key("rail-logo")).Size(52, 52).Radius(16).Margin(0, 0, 10, 0).
			AlignItems(ui.Center).Justify(ui.Center).Label(tip).Tooltip(tip)
		scale := float32(1)
		switch {
		case home.Pressed():
			scale = 0.92
		case home.Hovered():
			scale = 1.06
		}
		home.Children(func() {
			size := 44 * home.AnimateTo("logo", scale, ui.Animation{Spring: ui.SpringOptions{Duration: 260 * time.Millisecond, Bounce: 0.4}})
			ui.Image(c, logoImage).Size(size, size).Radius(size * 0.22)
		})
		home.OnClick(func() { app.navigate("import") })
		app.railItem(c, "import", true)
		if project := app.project; project != nil && project.hasResult() {
			// The open song's name heads the pages that belong to it.
			ui.Box(c).Size(40, 1).Margin(8, 0, 6, 0).Background(pal.line)
			ui.Text(c, project.Meta.Name).FontSize(11).TextColor(pal.textVar).Width(72).MaxLines(2).
				TextAlign(ui.Center).Tooltip(project.Meta.Name).Margin(0, 0, 4, 0)
			if project.canReview() {
				app.railItem(c, "score", true)
			}
			if project.Meta.Kind != "score" {
				app.railItem(c, "stems", !app.busy && !app.job.active())
			}
			app.railItem(c, "export", true)
		}
		ui.Box(c).Grow(1)
		// 樂器 and 模型 are for 進階模式; models still download on the first transcription.
		if prefs.Advanced || app.tab == "instruments" || app.tab == "models" {
			app.railItem(c, "instruments", app.api != nil)
			app.railItem(c, "models", app.api != nil)
		}
		app.railItem(c, "about", true)
	})
}

// railIcons names each page's icon where it is not the page's own name.
var railIcons = map[string]string{
	"import": "import", "score": "score", "stems": "stems", "export": "export",
	"instruments": "instruments", "models": "models", "about": "settings",
}

var railNameKeys = map[string]string{
	"import":      "desktop.railImport",
	"score":       "desktop.railScore",
	"stems":       "desktop.railStems",
	"export":      "desktop.railExport",
	"instruments": "desktop.railInstruments",
	"models":      "desktop.railModels",
	"about":       "desktop.railAbout",
}

func railName(id string) string { return trMap(railNameKeys, id) }

func (app *desktopApp) railItem(c *ui.Context, page string, enabled bool) {
	tip := pageName(page)
	selected := app.tab == page || (page == "import" && (app.tab == "queue" || app.tab == "convert" && app.project == nil))
	busy := false
	progress := -1.0
	switch page {
	case "import":
		if run := app.activeRun(); run != nil {
			progress = run.job.Overall
			tip = tr("desktop.railRunTip", "page", tip, "name", run.name, "percent", fmt.Sprintf("%.0f", 100*run.job.Overall))
		}
		count := 0
		for _, entry := range app.queue {
			if !entry.finished() {
				count++
			}
		}
		if count > 0 {
			tip, busy = tip+tr("desktop.batchLeft", "count", count), true
		}
	case "about":
		if app.updateAvailable() {
			tip, busy = tip+tr("desktop.updateRailTip", "version", app.release.Latest), true
		}
	}
	item := ui.ButtonBase(c.Key("rail-"+page)).Width(80).Radius(16).Padding(2, 0, 6, 0).Gap(4).Label(tip).Tooltip(tip).
		Disabled(!enabled)
	if selected {
		item.Description(tr("desktop.currentPage"))
	}
	color := pal.textVar
	switch {
	case !enabled:
		color = pal.text.Alpha(0.38)
	case selected:
		color = pal.onSc
	}
	open := item.AnimateTo("pill", map[bool]float32{true: 1}[selected], ui.Animation{Spring: ui.SpringOptions{Duration: 380 * time.Millisecond, Bounce: 0.3}})
	hover := item.Hovered() && enabled && !selected
	item.Children(func() {
		ui.Column(c).Gap(4).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Size(56, 32).AlignItems(ui.Center).Justify(ui.Center).Draw(func(p *ui.Painter, r ui.Rect) {
				if hover {
					p.Fill(r, pal.text.Alpha(0.08), 16)
				}
				if open > 0.01 {
					w := r.W * (0.3 + 0.7*open)
					p.Fill(ui.Rect{X: r.X + (r.W-w)/2, Y: r.Y, W: w, H: r.H}, pal.sc.Alpha(min(1, open)), 16)
				}
			}).Children(func() {
				if progress >= 0 {
					// A running transcription rings the home icon with its progress.
					ringProgress(c, progress, 30).Absolute().Top(1).Left(13)
				}
				ui.Icon(c, icons[railIcons[page]]).Size(20, 20).TextColor(color)
				if busy {
					ui.Box(c).Absolute().Top(3).Right(12).Size(8, 8).Radius(4).Background(pal.primary)
				}
			})
			weight := 500
			if selected {
				weight = 600
			}
			ui.Text(c, railName(page)).FontSize(12).FontWeight(weight).TextColor(color)
		})
	})
	item.OnClick(func() { app.navigate(page) })
}

func (app *desktopApp) panelView(c *ui.Context) {
	if app.panel != nil {
		// Give WebView2 a visible surface while it loads the page that calls Ready.
		ui.Box(c).Grow(1).Children(func() {
			ui.WebView(c, app.panel).Fill()
			if !app.panelReady {
				ui.Column(c).Absolute().Top(0).Right(0).Bottom(0).Left(0).Background(c.Theme().Background).Children(func() {
					app.panelStatus(c)
				})
			}
		})
		return
	}
	app.panelStatus(c)
}

func (app *desktopApp) panelStatus(c *ui.Context) {
	if app.panelError == "" {
		loading(c, tr("desktop.openingPage", "page", pageName(app.tab)))
		return
	}
	ui.Column(c).Padding(28, 36).Gap(16).Children(func() {
		heading(c, pageName(app.tab))
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons["warn"]).Size(18, 18).TextColor(c.Theme().Danger)
			ui.Text(c, app.panelError)
		})
		ui.Row(c).Gap(10).Children(func() {
			actionButton(c, "retry", tr("common.retry"), true, false, app.retryPanel)
			if strings.Contains(app.panelError, "WebView2") {
				actionButton(c, "export", tr("desktop.downloadWebView2"), false, false, func() {
					app.background(func() {
						err := mygo.Shell.OpenExternal("https://developer.microsoft.com/microsoft-edge/webview2/#download")
						app.update(func() { app.fail(err) })
					})
				})
			}
		})
	})
}

func (app *desktopApp) importView(c *ui.Context) {
	if app.api == nil {
		if app.busy {
			loading(c, tr("desktop.startingEngine"))
		} else {
			actionButton(c, "retry", tr("desktop.reinitialize"), true, false, app.initialize)
		}
		return
	}
	if !app.ready {
		app.ready = true
		app.markReady()
	}
	if app.project != nil {
		app.importProjectView(c)
	} else {
		// The empty home is one drop card around the page's main action.
		over := ui.Row(c.Key("drop")).Radius(28).Padding(28).Gap(26).Wrap().AlignItems(ui.Center).Background(pal.s1)
		over.Children(func() {
			ui.Row(c).Size(96, 96).Radius(48).Background(pal.pc).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				if app.busy {
					shapeLoader(c, 60, false, pal.onPc)
				} else {
					ui.Icon(c, icons["import"]).Size(42, 42).TextColor(pal.onPc)
				}
			})
			ui.Column(c).Grow(1).MinWidth(260).Gap(16).Children(func() {
				ui.Text(c, tr("desktop.dropAudio")).FontSize(18).FontWeight(600)
				ui.Row(c).Gap(10).Wrap().AlignItems(ui.Center).Children(func() {
					button(c, buttonFilled, "import", tr("desktop.chooseAudio"), true, app.picking, app.busy, func() { app.chooseAudio(false) })
					button(c, buttonTonal, "queue", tr("desktop.addAudioFiles"), true, app.picking, false, func() { app.chooseAudio(true) })
					button(c, buttonOutlined, "convert", tr("desktop.openScore"), true, app.busy || app.picking, false, app.openScore)
					iconButton(c, "search", tr("desktop.searchScores"), false, func() { app.navigate("convert") })
				})
			})
		})
	}
	ui.Row(c).Gap(8).Margin(10, 0, 0, 4).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tr("desktop.recentProjects")).FontSize(15).FontWeight(600)
	})
	switch {
	case app.recentError != "":
		ui.Text(c, app.recentError).TextColor(c.Theme().Danger)
		iconButton(c, "retry", tr("desktop.reloadProjects"), false, app.loadRecent)
	case app.recent == nil:
		card(c).Children(func() { inlineLoading(c, tr("desktop.loadingProjects")) })
	case len(app.recent) == 0:
		muted(c, tr("desktop.noProjects"))
	default:
		card(c).Padding(10).Gap(4).Children(func() {
			for _, project := range app.recent[:min(app.recentLimit, len(app.recent))] {
				app.recentRow(c, project)
			}
		})
		if remaining := len(app.recent) - app.recentLimit; remaining > 0 {
			button(c, buttonText, "add", tr("desktop.showMore", "count", remaining), false, false, false,
				func() { app.recentLimit += 12 })
		}
	}
}

// recentRow is one project in the list: its art, name and length, how it
// stands, and the way in. The open song's row is tinted.
func (app *desktopApp) recentRow(c *ui.Context, project projectMeta) {
	theme := c.Theme()
	kind := "import"
	if project.Kind == "score" {
		kind = "convert"
	}
	current := project.ID == app.projectID()
	row := ui.ButtonBase(c.Key(project.ID)).Padding(8, 14, 8, 8).Gap(14).Radius(16).Justify(ui.Start).
		Label(tr("desktop.openProject", "name", project.Name)).Disabled(app.busy)
	switch {
	case current:
		row.Background(pal.sc)
	case row.Pressed() && !app.busy:
		row.Background(pal.text.Alpha(0.12))
	case row.Hovered() && !app.busy:
		row.Background(pal.text.Alpha(0.08))
	}
	row.Children(func() {
		art(c, kind, 48, current)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, project.Name).FontWeight(600).TruncateMiddle()
			if project.Audio != nil {
				ui.Text(c, duration(project.Audio.Duration)).FontSize(12.5).TextColor(pal.textVar)
			} else if project.Kind == "score" {
				ui.Text(c, tr("desktop.importedScore")).FontSize(12.5).TextColor(pal.textVar)
			}
		})
		status := statusName(project.Status)
		ui.Row(c).Size(28, 28).AlignItems(ui.Center).Justify(ui.Center).Tooltip(status).Label(status).Children(func() {
			switch project.Status {
			case "running", "queued":
				shapeLoader(c, 26, false, ui.Color{})
			case "done":
				ui.Icon(c, icons["check"]).Size(18, 18).TextColor(colorDone)
			case "stems":
				ui.Icon(c, icons["stems"]).Size(18, 18).TextColor(pal.primary)
			case "failed":
				ui.Icon(c, icons["warn"]).Size(18, 18).TextColor(theme.Danger)
			default:
				ui.Box(c).Size(7, 7).Radius(4).Border(1, theme.TextMuted)
			}
		})
		ui.Icon(c, icons["open"]).Size(18, 18).TextColor(colorFaint)
	})
	row.OnClick(func() { app.openProject(project.ID, true) })
}

// importProjectView is the open song on one page: what it is, its reference
// score, then either the transcription settings with the start button, the
// run's progress, or the way into the result.
func (app *desktopApp) importProjectView(c *ui.Context) {
	project := app.project
	theme := c.Theme()
	audio := project.Meta.Kind != "score"
	pending := app.jobPending()
	kind := "import"
	if !audio {
		kind = "convert"
	}
	fact := func(name, text, tip string) {
		ui.Row(c.Key(name + tip)).Gap(6).AlignItems(ui.Center).Tooltip(tip).Children(func() {
			ui.Icon(c, icons[name]).Size(16, 16).TextColor(theme.TextMuted)
			ui.Text(c, text).FontSize(13).TextColor(theme.TextMuted)
		})
	}
	// The song card: cover, name, what is known about it, its reference score.
	ui.Row(c.Key("hero")).Radius(28).Padding(20).Gap(22).AlignItems(ui.Center).Background(pal.s2).Children(func() {
		ui.Row(c).Size(128, 128).Radius(24).AlignItems(ui.Center).Justify(ui.Center).
			Draw(func(p *ui.Painter, r ui.Rect) {
				p.FillGradient(r, ui.LinearGradient{From: pal.pc, To: pal.tc, Angle: 135, Oklab: true}, 24)
			}).Children(func() {
			if app.busy && !pending {
				shapeLoader(c, 56, false, pal.onPc)
			} else {
				ui.Icon(c, icons[kind]).Size(52, 52).TextColor(pal.onPc)
			}
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(10).Children(func() {
			ui.Text(c, project.Meta.Filename).FontSize(24).FontWeight(600).TruncateMiddle()
			ui.Row(c).Gap(16).Wrap().AlignItems(ui.Center).Children(func() {
				if audio := project.Meta.Audio; audio != nil {
					fact("clock", duration(audio.Duration), tr("desktop.audioFact", "rate", audio.Rate, "channels", audio.Channels))
				}
				if analysis := project.Analysis; analysis != nil {
					key := tr("desktop.keyUnknown")
					if analysis.Key != nil {
						key = analysis.Key.Name
					}
					fact("beats", fmt.Sprintf("%.1f BPM", analysis.BPM), tr("desktop.averageTempo"))
					fact("notation", fmt.Sprintf("%d/%d", analysis.Meter.Dominant[0], analysis.Meter.Dominant[1]), tr("desktop.mainMeter"))
					fact("transcribe", key, tr("desktop.key"))
					fact("tab", tr("desktop.barCount", "count", len(analysis.Bars)), tr("desktop.bars"))
				} else if quick := app.quick; quick != nil {
					fact("beats", fmt.Sprintf("%.1f BPM", quick.BPM), tr("desktop.roughTempo", "count", quick.Changes))
					fact("notation", fmt.Sprintf("%d/%d", quick.Meter[0], quick.Meter[1]), tr("desktop.roughMeter", "count", quick.Meters))
					fact("transcribe", quick.Key, tr("desktop.roughKey"))
				} else if audio && !pending {
					iconButton(c, "analyze", tr("desktop.analyze"), app.busy || app.job.active(), app.analyze)
				}
			})
			if audio {
				app.referenceRow(c)
			} else {
				ui.Row(c).Children(func() {
					button(c, buttonFilled, "score", tr("desktop.startReview"), true, app.busy || !project.canReview(), false, func() { app.navigate("score") })
				})
			}
		})
	})
	if !audio {
		return
	}
	card(c).Radius(28).Padding(22).Gap(16).Children(func() { app.projectBody(c, pending) })
}

// projectBody is the song card's lower half: the run's progress, the way
// into the result, or the transcription settings with the start button.
func (app *desktopApp) projectBody(c *ui.Context, pending bool) {
	project := app.project
	theme := c.Theme()
	switch {
	case pending:
		app.jobProgress(c)
		if project.canReview() {
			// The previous score stays readable until the new one is published.
			actionButton(c, "score", tr("desktop.viewCurrentScore"), false, false, func() { app.navigate("score") })
		}
	case project.hasResult() && !app.rerun:
		if reason := project.reviewUnavailable(); reason != "" {
			muted(c, reason)
		}
		ui.Row(c).Gap(9).Wrap().Children(func() {
			if project.canReview() {
				button(c, buttonFilled, "score", tr("desktop.startReview"), true, app.busy, false, func() { app.navigate("score") })
			}
			button(c, buttonTonal, "settings", tr("desktop.rerunWithSettings"), true, app.busy, false, func() { app.rerun = true })
		})
		if project.Manifest != nil && len(project.Manifest.Warnings) > 0 {
			ui.Column(c).Gap(4).Children(func() {
				for _, warning := range project.Manifest.Warnings {
					ui.Text(c, warning).FontSize(12).TextColor(colorFaint)
				}
			})
		}
	default:
		if job := app.job; job != nil && job.Error != nil {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons["warn"]).Size(18, 18).TextColor(theme.Danger)
				ui.Text(c, *job.Error).TextColor(theme.Danger).Grow(1).MinWidth(0)
			})
		}
		disabled := app.busy || app.preparing != ""
		app.followSongProfile()
		if app.songModelsView(c) {
			return
		}
		if project.Stems == nil && !project.hasResult() {
			app.separateView(c, disabled)
		} else {
			app.partsView(c, disabled)
		}
	}
}

// referenceRow is the song's optional reference score: compared and played
// by synth in the review, never used by the transcription.
func (app *desktopApp) referenceRow(c *ui.Context) {
	theme := c.Theme()
	reference := app.project.Reference
	disabled := app.busy || app.picking
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, icons["reference"]).Size(18, 18).TextColor(theme.TextMuted).Tooltip(tr("desktop.referenceScore"))
		if reference == nil {
			actionButton(c, "add", tr("desktop.attachReference"), false, disabled, app.chooseReference)
			hint(c, tr("desktop.referenceHint"))
			return
		}
		ui.Text(c, reference.Filename).MinWidth(0).TruncateMiddle().Tooltip(tr("desktop.referenceTip"))
		iconButton(c, "swap", tr("desktop.replaceReference"), disabled, app.chooseReference)
		iconButton(c, "trash", tr("desktop.removeReference"), disabled, func() { app.attachReference("") })
	})
}

// jobProgress shows the running transcription in place of the settings.
func (app *desktopApp) jobProgress(c *ui.Context) {
	theme := c.Theme()
	job := app.job
	if job == nil {
		return
	}
	active := job.active()
	ui.Column(c).Gap(14).Children(func() {
		app.stageSteps(c, job)
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			shapeLoader(c, 44, true, ui.Color{})
			ui.Text(c, fmt.Sprintf("%.0f%%", job.Overall*100)).FontSize(24).FontWeight(500)
			activity := jobActivity(job)
			if !active {
				activity = tr("desktop.updatingResult")
			}
			ui.Text(c, activity).TextColor(theme.TextMuted).MinWidth(0)
			ui.Box(c).Grow(1)
			ui.Row(c).Gap(5).AlignItems(ui.Center).Tooltip(tr("desktop.elapsed", "time", duration(job.Elapsed))).Children(func() {
				ui.Icon(c, icons["clock"]).Size(14, 14).TextColor(theme.TextMuted)
				text := duration(job.Elapsed)
				if job.ETA != nil && active {
					text = remaining(*job.ETA)
				}
				ui.Text(c, text).FontSize(13).TextColor(theme.TextMuted)
			})
			if active {
				iconButton(c, "close", tr("desktop.cancelRun"), false, func() {
					app.cancelJob(job.ID, func(result *desktopJob) {
						if result != nil && app.job != nil && app.job.ID == result.ID && result.active() {
							app.job = result
						}
					})
				})
			}
		})
		wavyProgress(c, job.Overall, tr("desktop.transcribeProgress"))
	})
}

func (app *desktopApp) queueView(c *ui.Context) {
	theme := c.Theme()
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		actionButton(c, "add", tr("desktop.addAudio"), true, app.picking, func() { app.chooseAudio(true) })
		ui.Row(c).Gap(8).AlignItems(ui.Center).Tooltip(tr("desktop.queueModeTip")).Children(func() {
			ui.Icon(c, icons["settings"]).Size(18, 18).TextColor(theme.TextMuted)
			profileSelect(c, &app.queueProfile, false, func() {})
		})
	})
	if len(app.queue) == 0 {
		ui.Column(c).Padding(60, 0).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons["queue"]).Size(40, 40).TextColor(pal.faint)
			muted(c, tr("desktop.queueEmpty"))
		})
	}
	for _, item := range app.queue {
		ui.Column(c.Key(item)).Gap(8).Padding(12, 14, 12, 12).Radius(20).Background(pal.s2).Children(func() {
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				status := statusName(item.status)
				if item.reused {
					status = tr("desktop.reusedResult")
				} else if item.cancelling {
					status = tr("desktop.cancelling")
				}
				ui.Row(c).Size(26, 26).AlignItems(ui.Center).Justify(ui.Center).Tooltip(status).Label(status).Children(func() {
					switch {
					case item.job.active() || item.cancelling:
						shapeLoader(c, 26, false, ui.Color{})
					case item.status == "done":
						ui.Icon(c, icons["check"]).Size(18, 18).TextColor(colorDone)
					case item.status == "failed":
						ui.Icon(c, icons["warn"]).Size(18, 18).TextColor(theme.Danger)
					default:
						ui.Icon(c, icons["clock"]).Size(18, 18).TextColor(colorFaint)
					}
				})
				ui.Text(c, item.name).Grow(1).MinWidth(0).TruncateMiddle()
				switch {
				case !item.finished():
					iconButton(c, "close", tr("desktop.cancelItem", "name", item.name), item.cancelling, func() { app.cancelItem(item) })
				case item.status == "done":
					iconButton(c, "open", tr("desktop.openResult", "name", item.name), app.busy, func() { app.openProject(item.projectID, true) })
				default:
					iconButton(c, "retry", tr("desktop.retryItem", "name", item.name), false, func() { app.retryItem(item) })
				}
			})
			if item.job.active() {
				wavyProgress(c, item.job.Overall, tr("desktop.transcribeProgress"))
				ui.Text(c, jobActivity(item.job)).FontSize(12).TextColor(theme.TextMuted)
			}
			if item.err != "" {
				ui.Text(c, item.err).TextColor(theme.Danger)
			}
		})
	}
}

// stageSteps shows the pipeline as a row of round icons: done ones tonal
// and checked, the current one filled and breathing between a circle and a
// rounded square; each names its stage on hover.
func (app *desktopApp) stageSteps(c *ui.Context, job *desktopJob) {
	current := slices.Index(job.Stages, job.Stage)
	if job.Status == "done" {
		current = len(job.Stages)
	}
	ui.Row(c).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
		for index, stage := range job.Stages {
			name := stageName(stage)
			step := ui.Row(c.Key(stage)).Size(34, 34).AlignItems(ui.Center).Justify(ui.Center).Tooltip(name).Label(name)
			glyph, color, radius := icons[stage], pal.faint, float32(17)
			if stage == "export" {
				glyph = icons["exportfile"]
			}
			switch {
			case index < current:
				glyph, color = icons["check"], pal.onSc
				step.Background(pal.sc)
			case index == current && job.active():
				color = pal.onPrimary
				step.Background(pal.primary)
				c.After(16 * time.Millisecond)
				phase := float64(time.Now().UnixMilli()%1800) / 1800
				radius = float32(10 + 7*(0.5+0.5*math.Cos(2*math.Pi*phase)))
			default:
				step.Background(pal.s3)
			}
			step.Radius(radius).Children(func() { ui.Icon(c, glyph).Size(16, 16).TextColor(color) })
		}
	})
}

// exportFormats are the score formats one 匯出 writes, in menu order.
func exportFormats() []selectOption {
	return []selectOption{
		{".gp", tr("desktop.formatGp")}, {".gp5", tr("desktop.formatGp5")},
		{".mid", tr("desktop.formatMidi")}, {".musicxml", tr("desktop.formatMusicXML")},
	}
}

// exportView is one need, one action: pick a format, 匯出 writes it into
// the export folder. 進階模式 adds the per-file list and the run records.
func (app *desktopApp) exportView(c *ui.Context) {
	project := app.project
	theme := c.Theme()
	if app.exportFormat == "" {
		app.exportFormat = ".gp"
	}
	busy := app.busy || app.job.active() || app.jobPending()
	card(c).Gap(14).Children(func() {
		ui.Row(c).Gap(12).AlignItems(ui.Center).Wrap().Children(func() {
			choice(c, tr("desktop.format"), app.exportFormat, exportFormats(), busy, func(value string) {
				app.exportFormat = value
			}).MaxWidth(260)
			button(c, buttonFilled, "export", tr("common.export"), true, busy, false, func() { app.exportTo(app.exportFormat) })
			hint(c, tr("desktop.exportTip"))
		})
		dir := filepath.Join(exportsDir(), gui.ExportFilename(project.Meta.Name, "input"))
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons["folder"]).Size(16, 16).TextColor(theme.TextMuted)
			text := dir
			if app.exported != "" {
				text = tr("desktop.savedTo", "path", app.exported)
			}
			ui.Text(c, text).FontSize(13).TextColor(theme.TextMuted).Grow(1).MinWidth(0).TruncateMiddle()
			iconButton(c, "folder", tr("desktop.openFolder"), false, func() { app.openPath(dir) })
			iconButton(c, "swap", tr("desktop.changeExportFolder"), false, func() {
				app.pickFolder(tr("desktop.pickExports"), exportsDir(), func(path string) {
					prefs.Exports = path
					savePrefs()
				})
			})
		})
	})
	if prefs.Advanced {
		app.exportDetails(c)
	}
}

// exportTo writes one format of the open song into the export folder: Guitar
// Pro from the saved review revision when there is one, else the transcription.
func (app *desktopApp) exportTo(ext string) {
	project := app.project
	id, name := app.projectID(), project.Meta.Name
	source := ""
	for _, file := range project.Exports {
		if filepath.Ext(file) == ext {
			source = "run/exports/" + file
		}
	}
	route := projectRoute(id)
	desktopTask(app, func() (string, error) {
		if ext == ".gp" && project.canReview() {
			review, err := apiJSON[struct {
				Revision int `json:"revision"`
			}](app.ctx, app.api, http.MethodGet, route+"/review", nil)
			if err == nil && review.Revision > 0 {
				result, err := apiJSON[struct {
					Path string `json:"path"`
				}](app.ctx, app.api, http.MethodPost, route+"/corrections/export", nil)
				if err != nil {
					return "", err
				}
				source = result.Path
			}
		}
		if source == "" {
			return "", errors.New(tr("desktop.formatMissing"))
		}
		dir := filepath.Join(exportsDir(), gui.ExportFilename(name, "input"))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
		target := filepath.Join(dir, gui.ExportFilename(name, "input"+ext))
		return target, app.api.save(app.ctx, id, source, target)
	}, func(path string) {
		if id == app.projectID() {
			app.exported = path
			log.Printf("Export saved: %s", path)
		}
	})
}

// exportDetails is 進階模式's per-file list with the run records.
func (app *desktopApp) exportDetails(c *ui.Context) {
	project := app.project
	theme := c.Theme()
	ui.Row(c).Gap(9).Wrap().Children(func() {
		iconButton(c, "folder", tr("desktop.openOutputFolder"), app.busy, app.openFolder)
		if project.canReview() {
			iconButton(c, "save", tr("desktop.saveCorrectedGp"), app.busy || app.job.active() || app.jobPending(),
				app.saveCorrectedExport)
		}
	})
	names := map[string]string{".gp": "Guitar Pro 8", ".gp5": "Guitar Pro 5", ".mid": "MIDI", ".musicxml": "MusicXML"}
	entry := func(label, source string) {
		file := gui.ExportFilename(project.Meta.Name, filepath.Base(source))
		ui.Column(c.Key(source)).Children(func() {
			ui.Row(c).Gap(14).Padding(8, 0).AlignItems(ui.Center).Children(func() {
				ui.Text(c, label).Width(120).TextColor(theme.TextMuted)
				ui.Text(c, file).Grow(1).MinWidth(0).TruncateMiddle()
				iconButton(c, "export", tr("desktop.saveAs", "name", file), app.busy, func() { app.saveExport(source) })
			})
			ui.Box(c).Height(1).Background(colorLine)
		})
	}
	ui.Column(c).Children(func() {
		for _, file := range project.Exports {
			entry(names[filepath.Ext(file)], "run/exports/"+file)
		}
	})
	if project.Manifest != nil {
		if gp := project.Manifest.Exports.GP; gp != nil {
			switch {
			case gp.Error != "":
				ui.Text(c, tr("desktop.gpExportFailed", "error", gp.Error)).TextColor(theme.Danger)
			case gp.Verified:
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icons["check"]).Size(16, 16).TextColor(colorDone)
					ui.Text(c, tr("desktop.gpVerified", "version", gp.Alphatab, "count", gp.NotesWritten)).
						FontSize(12).TextColor(theme.TextMuted)
				})
			default:
				for _, mismatch := range gp.Mismatches {
					muted(c, mismatch)
				}
			}
		}
		ui.Row(c).Gap(8).Margin(10, 0, 0, 0).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons["qa"]).Size(16, 16).TextColor(theme.TextMuted)
			ui.Text(c, tr("desktop.runRecords")).TextColor(theme.TextMuted)
		})
		ui.Column(c).Children(func() {
			entry(tr("desktop.runRecords"), "run/manifest.json")
			if project.Meta.Kind != "score" {
				entry(tr("desktop.stageQa"), "run/qa.json")
			}
		})
	}
}

func (app *desktopApp) saveCorrectedExport() {
	id := app.projectID()
	route := projectRoute(id)
	desktopTask(app, func() (string, error) {
		review, err := apiJSON[struct {
			Revision int `json:"revision"`
		}](app.ctx, app.api, http.MethodGet, route+"/review", nil)
		if err != nil {
			return "", err
		}
		if review.Revision == 0 {
			return "", errors.New(tr("desktop.noSavedRevision"))
		}
		result, err := apiJSON[struct {
			Path string `json:"path"`
		}](app.ctx, app.api, http.MethodPost, route+"/corrections/export", nil)
		return result.Path, err
	}, func(source string) {
		if id == app.projectID() {
			app.saveExport(source)
		}
	})
}
