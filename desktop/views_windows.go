package main

import (
	"bandscribe/internal/gui"
	"fmt"
	"math"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var pageNames = map[string]string{
	"import": "音檔轉譜", "queue": "批次轉譜", "convert": "匯入樂譜",
	"score": "審譜", "stems": "分軌",
	"export": "匯出", "models": "音訊模型", "instruments": "樂器設定", "about": "關於",
}

var statusNames = map[string]string{
	"new": "尚未處理", "waiting": "等待處理", "uploading": "匯入音檔", "starting": "檢查既有結果",
	"queued": "等待轉譜", "running": "轉譜中", "done": "已完成", "failed": "失敗", "cancelled": "已取消",
}

var stageNames = map[string]string{
	"load": "載入音訊", "beats": "節拍分析", "separate": "音源分離", "attribute": "樂器歸屬",
	"transcribe": "辨識音符", "tab": "指派指法", "notation": "量化與製譜", "qa": "品質檢查", "export": "匯出",
}

var stageActivities = map[string]string{
	"load": "正在讀取音檔", "beats": "正在分析節拍", "separate": "正在分離各樂器音軌",
	"attribute": "正在判斷各音軌的樂器", "transcribe": "正在辨識音符", "tab": "正在安排吉他與貝斯指法",
	"notation": "正在量化並製作樂譜", "qa": "正在檢查樂譜", "export": "正在寫出檔案",
}

// jobActivity describes a running job in Chinese. The pipeline's own
// messages are English and name internal model IDs, so they are not shown.
func jobActivity(job *desktopJob) string {
	switch {
	case !job.active():
		return ""
	case job.Stage == "separate" && strings.HasPrefix(job.Message, "reused cached stems"):
		return "沿用先前分離的音軌"
	case strings.HasPrefix(job.Message, "downloading "):
		// "downloading <model> <received>/<total>": a gated model fetched inside the run.
		var model string
		var received, total int64
		if _, err := fmt.Sscanf(job.Message, "downloading %s %d/%d", &model, &received, &total); err == nil && total > 0 {
			name := model
			if strings.HasPrefix(model, "muscriptor") {
				name = "MuScriptor"
			}
			return fmt.Sprintf("正在下載 %s %s / %s（%d%%）", name, modelSize(received), modelSize(total), received*100/total)
		}
	case job.Stage == "transcribe" && strings.Contains(strings.ToLower(job.Message), "muscriptor"):
		return "正在用 MuScriptor 辨識音符，這一步最久"
	}
	return stageActivities[job.Stage]
}

func remaining(seconds float64) string {
	if seconds < 60 {
		return "不到 1 分鐘"
	}
	return fmt.Sprintf("約 %d 分鐘", int(seconds+59)/60)
}

var profileNames = map[string]string{"lightweight": "輕量", "balanced": "標準", "quality": "高精度"}

func heading(c *ui.Context, title string) { ui.Text(c, title).FontSize(24).FontWeight(600) }

func subheading(c *ui.Context, title string) { ui.Text(c, title).FontSize(16).FontWeight(600) }

func muted(c *ui.Context, text string) { ui.Text(c, text).TextColor(c.Theme().TextMuted) }

func duration(seconds float64) string {
	return fmt.Sprintf("%d:%02d", int(seconds)/60, int(seconds)%60)
}

// pageHints replace a page's paragraph of explanation with an info icon
// next to its title.
var pageHints = map[string]string{
	"import":      "從樂團錄音分離音軌、辨識音符，輸出 Guitar Pro、MIDI 或 MusicXML。可把 MP3、WAV、FLAC 連同參考譜一起拖進視窗；第一次轉譜會自動下載所需模型。",
	"queue":       "一次加入多份音檔，依序處理。已有可用樂譜時，會保留並沿用既有結果。",
	"export":      "預設音訊模型僅供非商業使用。匯出前請比對原音並校對譜面。",
	"models":      "第一次轉譜會自動下載並準備所需模型，也可在這裡先準備。",
	"instruments": "各樂器的弦數、調弦、量化與奏法提示門檻。轉譜與命令列都會套用這裡的預設值。",
}

// projectPages are the pages about the open project, which show its name
// under their title.
var projectPages = map[string]bool{"export": true}

func (app *desktopApp) view(c *ui.Context) {
	dark := c.Theme().Dark
	c.SetTheme(styleTheme(dark))
	app.syncShell()
	if theme := map[bool]string{true: "dark", false: "light"}[dark]; theme != app.theme {
		app.theme = theme
		app.syncPanel()
	}
	theme := c.Theme()
	ui.Row(c).Fill().AlignItems(ui.Stretch).Background(theme.Background).Children(func() {
		app.rail(c)
		ui.Column(c).Grow(1).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
			if app.err != "" {
				ui.Row(c).Padding(10, 20, 10, 28).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icons["warn"]).Size(18, 18).TextColor(theme.Danger)
					ui.Text(c, app.err).TextColor(theme.Danger).Grow(1).MinWidth(0)
					iconButton(c, "close", "關閉訊息", false, func() { app.err = "" })
				})
				ui.Box(c).Height(1).Background(colorLine)
			}
			if isPanel(app.tab) {
				app.panelView(c)
				app.noticeView(c)
				return
			}
			defer app.noticeView(c)
			ui.Scroll(c.Key(app.tab)).Grow(1).Children(func() {
				ui.Column(c).WidthPercent(100).MaxWidth(1060).Padding(28, 36).Gap(18).Children(func() {
					ui.Column(c).Gap(4).Children(func() {
						ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
							heading(c, pageNames[app.tab])
							if text := pageHints[app.tab]; text != "" {
								hint(c, text)
							}
							if app.tab == "import" && app.project != nil && app.api != nil {
								// With a song open its card leads the page; new imports shrink to icons.
								ui.Box(c).Grow(1)
								iconButton(c, "import", "選取音檔", app.busy || app.picking, func() { app.chooseAudio(false) })
								iconButton(c, "queue", "加入多份音檔", app.picking, func() { app.chooseAudio(true) })
								iconButton(c, "convert", "開啟樂譜", app.busy || app.picking, app.openScore)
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
		ui.Row(c).Size(48, 48).Radius(14).Background(pal.pc).Margin(0, 0, 10, 0).AlignItems(ui.Center).Justify(ui.Center).
			Tooltip(version).Children(func() {
			ui.Icon(c, icons["logo"]).Size(24, 24).TextColor(pal.onPc)
		})
		app.railItem(c, "import", true)
		if project := app.project; project != nil && project.hasResult() {
			if project.canReview() {
				app.railItem(c, "score", true)
			}
			if project.Meta.Kind != "score" {
				app.railItem(c, "stems", !app.busy && !app.job.active())
			}
			app.railItem(c, "export", true)
		}
		ui.Box(c).Grow(1)
		app.railItem(c, "instruments", app.api != nil)
		app.railItem(c, "models", app.api != nil)
		app.railItem(c, "about", app.api != nil)
		app.themeButton(c)
	})
}

var railNames = map[string]string{
	"import": "轉譜", "score": "審譜", "stems": "分軌", "export": "匯出",
	"instruments": "樂器", "models": "模型", "about": "關於",
}

func (app *desktopApp) railItem(c *ui.Context, page string, enabled bool) {
	tip := pageNames[page]
	selected := app.tab == page || (page == "import" && (app.tab == "queue" || app.tab == "convert" && app.project == nil))
	busy := false
	progress := -1.0
	switch page {
	case "import":
		if run := app.activeRun(); run != nil {
			progress = run.job.Overall
			tip = fmt.Sprintf("%s（%s 轉譜 %.0f%%）", tip, run.name, 100*run.job.Overall)
		}
		count := 0
		for _, entry := range app.queue {
			if !entry.finished() {
				count++
			}
		}
		if count > 0 {
			tip, busy = fmt.Sprintf("%s（批次剩 %d 首）", tip, count), true
		}
	}
	item := ui.ButtonBase(c.Key("rail-"+page)).Width(80).Radius(16).Padding(2, 0, 6, 0).Gap(4).Label(tip).Tooltip(tip).
		Disabled(!enabled)
	if selected {
		item.Description("目前頁面")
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
					ui.Image(c, ringSVG(int(progress*100), pal.primaryHex, 7, true)).Size(30, 30).Absolute().Top(1).Left(13)
				}
				ui.Icon(c, icons[page]).Size(20, 20).TextColor(color)
				if busy {
					ui.Box(c).Absolute().Top(3).Right(12).Size(8, 8).Radius(4).Background(pal.primary)
				}
			})
			weight := 500
			if selected {
				weight = 600
			}
			ui.Text(c, railNames[page]).FontSize(12).FontWeight(weight).TextColor(color)
		})
	})
	item.OnClick(func() { app.navigate(page) })
}

// themeButton cycles the appearance: the system's, light, dark.
func (app *desktopApp) themeButton(c *ui.Context) {
	names := map[mygo.ThemeSource]string{mygo.ThemeSystem: "外觀：跟隨系統", mygo.ThemeLight: "外觀：亮色", mygo.ThemeDark: "外觀：深色"}
	source := mygo.Theme.Source()
	iconButton(c, "theme", names[source]+"（按一下切換）", false, func() {
		next := map[mygo.ThemeSource]mygo.ThemeSource{mygo.ThemeSystem: mygo.ThemeLight, mygo.ThemeLight: mygo.ThemeDark, mygo.ThemeDark: mygo.ThemeSystem}[source]
		mygo.Theme.SetSource(next)
		saveThemeSource(next)
	})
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
		loading(c, "正在開啟"+pageNames[app.tab])
		return
	}
	ui.Column(c).Padding(28, 36).Gap(16).Children(func() {
		heading(c, pageNames[app.tab])
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons["warn"]).Size(18, 18).TextColor(c.Theme().Danger)
			ui.Text(c, app.panelError)
		})
		ui.Row(c).Gap(10).Children(func() {
			actionButton(c, "retry", "重試", true, false, app.retryPanel)
			if strings.Contains(app.panelError, "WebView2") {
				actionButton(c, "export", "下載 WebView2", false, false, func() {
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
			loading(c, "正在啟動音訊引擎")
		} else {
			actionButton(c, "retry", "重新初始化", true, false, app.initialize)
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
				ui.Text(c, "把音檔拖進視窗，或").FontSize(18).FontWeight(600)
				ui.Row(c).Gap(10).Wrap().AlignItems(ui.Center).Children(func() {
					button(c, buttonFilled, "import", "選取音檔", true, app.picking, app.busy, func() { app.chooseAudio(false) })
					button(c, buttonTonal, "queue", "加入多份音檔", true, app.picking, false, func() { app.chooseAudio(true) })
					button(c, buttonOutlined, "convert", "開啟樂譜", true, app.busy || app.picking, false, app.openScore)
					iconButton(c, "search", "搜尋譜庫與 PDF 辨識", false, func() { app.navigate("convert") })
				})
			})
		})
	}
	ui.Row(c).Gap(8).Margin(10, 0, 0, 4).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "最近的專案").FontSize(15).FontWeight(600)
	})
	switch {
	case app.recentError != "":
		ui.Text(c, app.recentError).TextColor(c.Theme().Danger)
		actionButton(c, "retry", "重新讀取專案", false, false, app.loadRecent)
	case app.recent == nil:
		card(c).Padding(10).Children(func() { skeletonRows(c, 3) })
	case len(app.recent) == 0:
		muted(c, "還沒有專案。")
	default:
		card(c).Padding(10).Gap(4).Children(func() {
			for _, project := range app.recent[:min(app.recentLimit, len(app.recent))] {
				app.recentRow(c, project)
			}
		})
		if remaining := len(app.recent) - app.recentLimit; remaining > 0 {
			button(c, buttonText, "add", fmt.Sprintf("顯示更多（尚有 %d 個）", remaining), false, false, false,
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
		Label("開啟 " + project.Name).Disabled(app.busy)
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
				ui.Text(c, "匯入樂譜").FontSize(12.5).TextColor(pal.textVar)
			}
		})
		status := statusNames[project.Status]
		ui.Row(c).Size(28, 28).AlignItems(ui.Center).Justify(ui.Center).Tooltip(status).Label(status).Children(func() {
			switch project.Status {
			case "running", "queued":
				shapeLoader(c, 26, false, ui.Color{})
			case "done":
				ui.Icon(c, icons["check"]).Size(18, 18).TextColor(colorDone)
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
					fact("clock", duration(audio.Duration), fmt.Sprintf("長度 · %d Hz · %d 聲道", audio.Rate, audio.Channels))
				}
				if analysis := project.Analysis; analysis != nil {
					key := "未判定"
					if analysis.Key != nil {
						key = analysis.Key.Name
					}
					fact("beats", fmt.Sprintf("%.1f BPM", analysis.BPM), "平均速度")
					fact("notation", fmt.Sprintf("%d/%d", analysis.Meter.Dominant[0], analysis.Meter.Dominant[1]), "主要拍號")
					fact("transcribe", key, "調性")
					fact("tab", fmt.Sprintf("%d 小節", len(analysis.Bars)), "小節數")
				} else if quick := app.quick; quick != nil {
					fact("beats", fmt.Sprintf("%.1f BPM", quick.BPM), fmt.Sprintf("粗估速度，%d 次變速", quick.Changes))
					fact("notation", fmt.Sprintf("%d/%d", quick.Meter[0], quick.Meter[1]), fmt.Sprintf("粗估拍號，%d 次變拍", quick.Meters))
					fact("transcribe", quick.Key, "粗估調性")
				} else if audio && !pending {
					iconButton(c, "analyze", "粗估速度、拍號與調性", app.busy || app.job.active(), app.analyze)
				}
			})
			if audio {
				app.referenceRow(c)
			} else {
				ui.Row(c).Children(func() {
					button(c, buttonFilled, "score", "開始審譜", true, app.busy || !project.canReview(), false, func() { app.navigate("score") })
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
			actionButton(c, "score", "先看目前的譜", false, false, func() { app.navigate("score") })
		}
	case project.hasResult() && !app.rerun:
		if reason := project.reviewUnavailable(); reason != "" {
			muted(c, reason)
		}
		ui.Row(c).Gap(9).Wrap().Children(func() {
			if project.canReview() {
				button(c, buttonFilled, "score", "開始審譜", true, app.busy, false, func() { app.navigate("score") })
			}
			button(c, buttonTonal, "settings", "調整設定重新轉譜", true, app.busy, false, func() { app.rerun = true })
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
		app.projectSettings(c, app.busy || app.preparing != "")
		app.followSongProfile()
		if app.songModelsView(c) {
			return
		}
		missing, bytes, known := app.songModels()
		ui.Row(c).Gap(9).AlignItems(ui.Center).Children(func() {
			label, start := "開始轉譜", app.startRun
			if project.hasResult() {
				label = "重新轉譜"
			}
			if len(missing) > 0 {
				// First run: fetch what this mode needs here, then go straight on.
				label = fmt.Sprintf("下載模型並%s（%s）", label, modelSize(bytes))
				start = func() { app.prepareModels(missing, app.startRun) }
			}
			button(c, buttonFilled, "play", label, true, (!known && app.modelError == "") || len(app.config.Instruments) == 0,
				app.busy || app.preparing != "", start)
			if app.modelError != "" {
				if app.config.Profile != "lightweight" {
					actionButton(c, "settings", "改用輕量模式", false, app.busy, func() {
						next := app.info.defaults("lightweight")
						next.Title, next.StemOverrides = app.config.Title, app.config.StemOverrides
						app.config, app.modelError = next, ""
					})
				}
				iconButton(c, "folder", "開啟模型資料夾，可手動放入模型檔", app.busy, func() {
					desktopTask(app, func() (struct{}, error) {
						return apiJSON[struct{}](app.ctx, app.api, http.MethodPost, "/api/models/open-folder", nil)
					}, func(struct{}) {})
				})
			}
			if app.rerun {
				actionButton(c, "close", "取消", false, false, func() { app.rerun = false })
			}
			if len(app.config.Instruments) == 0 {
				muted(c, "至少選一種樂器")
			} else if !project.hasResult() {
				hint(c, "請確認你有權處理音檔。預設模型僅供非商業使用。")
			}
		})
	}
}

// referenceRow is the song's optional reference score: compared and played
// by synth in the review, never used by the transcription.
func (app *desktopApp) referenceRow(c *ui.Context) {
	theme := c.Theme()
	reference := app.project.Reference
	disabled := app.busy || app.picking
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, icons["reference"]).Size(18, 18).TextColor(theme.TextMuted).Tooltip("參考譜")
		if reference == nil {
			actionButton(c, "add", "附加參考譜", false, disabled, app.chooseReference)
			hint(c, "Guitar Pro 或 MusicXML，也可直接拖進視窗。只在審譜時對照與試聽，不影響轉譜。")
			return
		}
		ui.Text(c, reference.Filename).MinWidth(0).TruncateMiddle().Tooltip("審譜時從樂譜選單切換到參考譜對照")
		iconButton(c, "swap", "更換參考譜", disabled, app.chooseReference)
		iconButton(c, "trash", "移除參考譜", disabled, func() { app.attachReference("") })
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
				activity = "正在更新轉譜結果"
			}
			ui.Text(c, activity).TextColor(theme.TextMuted).MinWidth(0)
			ui.Box(c).Grow(1)
			ui.Row(c).Gap(5).AlignItems(ui.Center).Tooltip("已經過 " + duration(job.Elapsed)).Children(func() {
				ui.Icon(c, icons["clock"]).Size(14, 14).TextColor(theme.TextMuted)
				text := duration(job.Elapsed)
				if job.ETA != nil && active {
					text = remaining(*job.ETA)
				}
				ui.Text(c, text).FontSize(13).TextColor(theme.TextMuted)
			})
			if active {
				iconButton(c, "close", "取消轉譜", false, func() {
					app.cancelJob(job.ID, func(result *desktopJob) {
						if result != nil && app.job != nil && app.job.ID == result.ID && result.active() {
							app.job = result
						}
					})
				})
			}
		})
		wavyProgress(c, job.Overall, "轉譜進度")
	})
}

func (app *desktopApp) queueView(c *ui.Context) {
	theme := c.Theme()
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		actionButton(c, "add", "加入音檔", true, app.picking, func() { app.chooseAudio(true) })
		ui.Row(c).Gap(8).AlignItems(ui.Center).Tooltip("新加入的音檔用這個轉譜模式").Children(func() {
			ui.Icon(c, icons["settings"]).Size(18, 18).TextColor(theme.TextMuted)
			profileSelect(c, &app.queueProfile, false, func() {})
		})
	})
	if len(app.queue) == 0 {
		ui.Column(c).Padding(60, 0).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons["queue"]).Size(40, 40).TextColor(pal.faint)
			muted(c, "還沒有音檔，可直接拖進視窗。")
		})
	}
	for _, item := range app.queue {
		ui.Column(c.Key(item)).Gap(8).Padding(12, 14, 12, 12).Radius(20).Background(pal.s2).Children(func() {
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				status := statusNames[item.status]
				if item.reused {
					status = "沿用既有結果"
				} else if item.cancelling {
					status = "取消中…"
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
					iconButton(c, "close", "取消 "+item.name, item.cancelling, func() { app.cancelItem(item) })
				case item.status == "done":
					iconButton(c, "open", "開啟結果 "+item.name, app.busy, func() { app.openProject(item.projectID, true) })
				default:
					iconButton(c, "retry", "重試 "+item.name, false, func() { app.retryItem(item) })
				}
			})
			if item.job.active() {
				wavyProgress(c, item.job.Overall, "轉譜進度")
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
			name := stageNames[stage]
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

func (app *desktopApp) exportView(c *ui.Context) {
	project := app.project
	theme := c.Theme()
	ui.Row(c).Gap(9).Wrap().Children(func() {
		actionButton(c, "folder", "開啟輸出資料夾", false, app.busy, app.openFolder)
		if project.canReview() {
			actionButton(c, "save", "另存修正版 Guitar Pro", true, app.busy || app.job.active() || app.jobPending(),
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
				iconButton(c, "export", "另存 "+file, app.busy, func() { app.saveExport(source) })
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
				ui.Text(c, "Guitar Pro 匯出失敗。"+gp.Error).TextColor(theme.Danger)
			case gp.Verified:
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icons["check"]).Size(16, 16).TextColor(colorDone)
					ui.Text(c, fmt.Sprintf("alphaTab %s 讀回 %d 個音符頭，與樂譜一致", gp.Alphatab, gp.NotesWritten)).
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
			ui.Text(c, "執行紀錄").TextColor(theme.TextMuted)
		})
		ui.Column(c).Children(func() {
			entry("執行紀錄", "run/manifest.json")
			if project.Meta.Kind != "score" {
				entry("品質檢查", "run/qa.json")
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
			return "", fmt.Errorf("尚無已儲存的修訂。請先在「審譜」儲存修改")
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
