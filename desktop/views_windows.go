package main

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var pageNames = map[string]string{
	"import": "音檔轉譜", "queue": "批次轉譜", "convert": "匯入樂譜",
	"settings": "轉譜設定", "progress": "處理進度", "score": "審譜", "stems": "分軌",
	"preview": "原音與參考譜", "export": "匯出", "models": "音訊模型", "about": "關於",
}

var statusNames = map[string]string{
	"new": "尚未處理", "waiting": "等待處理", "uploading": "匯入音檔", "starting": "檢查既有結果",
	"queued": "等待轉譜", "running": "轉譜中", "done": "已完成", "failed": "失敗", "cancelled": "已取消",
}

var stageNames = map[string]string{
	"load": "載入音訊", "beats": "節拍分析", "separate": "音源分離", "attribute": "樂器歸屬",
	"transcribe": "辨識音符", "tab": "指派指法", "notation": "量化與製譜", "qa": "品質檢查", "export": "匯出",
}

var profileNames = map[string]string{"lightweight": "輕量", "balanced": "標準", "quality": "高精度"}

func heading(c *ui.Context, title string) { ui.Text(c, title).FontSize(27).Bold() }

func subheading(c *ui.Context, title string) { ui.Text(c, title).FontSize(17).Bold() }

func muted(c *ui.Context, text string) { ui.Text(c, text).TextColor(c.Theme().TextMuted) }

func duration(seconds float64) string {
	return fmt.Sprintf("%d:%02d", int(seconds)/60, int(seconds)%60)
}

func (app *desktopApp) view(c *ui.Context) {
	theme := c.Theme()
	ui.Row(c).Fill().AlignItems(ui.Stretch).Background(theme.Background).Children(func() {
		ui.Column(c).Width(194).Padding(22, 12).Gap(16).Background(theme.Surface).Children(func() {
			ui.Column(c).Padding(0, 12).Gap(4).Children(func() {
				ui.Text(c, "BandScribe").FontSize(22).Bold()
				if app.project != nil {
					ui.Text(c, app.project.Meta.Name).FontSize(12).TextColor(theme.TextMuted).MaxWidth(148).TruncateMiddle()
				}
			})
			ui.Scroll(c).Grow(1).Children(func() {
				selected := app.tab
				ui.Sidebar(c, &selected, func() {
					item := func(page string, enabled bool) {
						label := pageNames[page]
						if page == "progress" && app.job.active() {
							label = fmt.Sprintf("%s  %.0f%%", label, 100*app.job.Overall)
						}
						if page == "queue" && app.queueActive != nil {
							count := 0
							for _, entry := range app.queue {
								if !entry.finished() {
									count++
								}
							}
							label = fmt.Sprintf("%s  %d", label, count)
						}
						ui.SidebarItem(c, page, nil, label).Disabled(!enabled).OnClick(func() { app.navigate(page) })
					}
					item("import", true)
					item("queue", app.api != nil)
					item("convert", app.api != nil)
					ui.Divider(c).Margin(10, 6)
					audio := app.project != nil && app.project.Meta.Kind != "score"
					item("settings", audio)
					item("progress", audio)
					if app.project.reviewUnavailable() == "" {
						item("score", app.project.canReview() && !app.busy && !app.jobPending())
					}
					item("stems", audio && app.project.hasResult() && !app.busy && !app.job.active())
					item("export", app.project.hasResult())
					ui.Divider(c).Margin(10, 6)
					item("models", app.api != nil)
					item("about", app.api != nil)
				}).Width(167)
			})
			ui.Text(c, "v"+app.info.Version).FontSize(12).TextColor(theme.TextMuted).Padding(0, 12)
		})
		ui.Column(c).Grow(1).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
			if app.err != "" {
				ui.Row(c).Padding(12, 24).Gap(14).AlignItems(ui.Center).Children(func() {
					ui.Text(c, app.err).TextColor(theme.Danger).Grow(1).MinWidth(0)
					ui.Button(c, "關閉訊息").OnClick(func() { app.err = "" })
				})
			}
			if isPanel(app.tab) {
				app.panelView(c)
				return
			}
			ui.Scroll(c.Key(app.tab)).Grow(1).Children(func() {
				ui.Column(c).WidthPercent(100).MaxWidth(1060).Padding(28, 36).Gap(18).Children(func() {
					heading(c, pageNames[app.tab])
					switch app.tab {
					case "import":
						app.importView(c)
					case "queue":
						app.queueView(c)
					case "settings":
						app.settingsView(c)
					case "progress":
						app.progressView(c)
					case "export":
						app.exportView(c)
					case "models":
						app.modelsView(c)
					case "about":
						app.aboutView(c)
					}
				})
			})
		})
	})
}

func (app *desktopApp) panelView(c *ui.Context) {
	if app.panelReady {
		if app.tab == "preview" {
			ui.Row(c).Padding(14, 24).Gap(14).AlignItems(ui.Center).Children(func() {
				ui.Button(c, "返回音檔轉譜").OnClick(func() { app.navigate("import") })
				subheading(c, pageNames[app.tab])
			})
		}
		ui.WebView(c, app.panel).Grow(1)
		return
	}
	ui.Column(c).Padding(28, 36).Gap(16).Children(func() {
		heading(c, pageNames[app.tab])
		if app.panelError == "" {
			muted(c, "正在開啟預覽介面…")
			ui.Spinner(c)
		} else {
			ui.Text(c, app.panelError)
			ui.Row(c).Gap(10).Children(func() {
				ui.Button(c, "重試").OnClick(app.retryPanel)
				if strings.Contains(app.panelError, "WebView2") {
					ui.Button(c, "下載 WebView2").OnClick(func() {
						app.background(func() {
							err := mygo.Shell.OpenExternal("https://developer.microsoft.com/microsoft-edge/webview2/#download")
							app.update(func() { app.fail(err) })
						})
					})
				}
			})
		}
	})
}

func (app *desktopApp) importView(c *ui.Context) {
	muted(c, "從樂團錄音分離音軌、辨識音符，輸出 Guitar Pro、MIDI 或 MusicXML。")
	ui.Row(c).Gap(9).Wrap().Children(func() {
		ui.PrimaryButton(c, "選取音檔").Disabled(app.api == nil || app.busy || app.picking).
			OnClick(func() { app.chooseAudio(false) })
		ui.Button(c, "加入多份音檔").Disabled(app.api == nil || app.picking).
			OnClick(func() { app.chooseAudio(true) })
		ui.Button(c, "匯入 PDF 或現成樂譜").Disabled(app.api == nil).
			OnClick(func() { app.navigate("convert") })
	})
	if app.api == nil {
		if app.busy {
			muted(c, "正在初始化音訊引擎…")
		} else {
			ui.Button(c, "重新初始化").OnClick(app.initialize)
		}
		return
	}
	if !app.ready {
		app.ready = true
		app.markReady()
	}
	if app.busy {
		muted(c, "處理中…")
	}
	if app.project != nil {
		app.importProjectView(c)
	} else {
		muted(c, "也可將 MP3、WAV 或 FLAC 拖進視窗。第一次轉譜會自動下載所需模型。")
	}
	ui.Divider(c).Margin(8, 0)
	subheading(c, "最近的專案")
	switch {
	case app.recentError != "":
		ui.Text(c, app.recentError).TextColor(c.Theme().Danger)
		ui.Button(c, "重新讀取專案").OnClick(app.loadRecent)
	case app.recent == nil:
		muted(c, "讀取中…")
	case len(app.recent) == 0:
		muted(c, "還沒有專案。")
	default:
		for _, project := range app.recent[:min(app.recentLimit, len(app.recent))] {
			ui.Row(c.Key(project.ID)).Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Text(c, project.Name).Grow(1).MinWidth(0).TruncateMiddle()
				status := statusNames[project.Status]
				if project.Kind == "score" {
					status = "匯入樂譜"
				}
				muted(c, status)
				ui.Button(c, "開啟").Label("開啟 " + project.Name).Disabled(app.busy).
					OnClick(func() { app.openProject(project.ID, true) })
			})
		}
		if remaining := len(app.recent) - app.recentLimit; remaining > 0 {
			ui.Button(c, fmt.Sprintf("顯示更多專案（尚有 %d 個）", remaining)).
				OnClick(func() { app.recentLimit += 12 })
		}
	}
}

func (app *desktopApp) importProjectView(c *ui.Context) {
	project := app.project
	ui.Divider(c).Margin(4, 0)
	subheading(c, project.Meta.Filename)
	if audio := project.Meta.Audio; audio != nil {
		muted(c, fmt.Sprintf("%s   ·   %d Hz   ·   %d 聲道", duration(audio.Duration), audio.Rate, audio.Channels))
	}
	if analysis := project.Analysis; analysis != nil {
		key := "未判定"
		if analysis.Key != nil {
			key = analysis.Key.Name
		}
		ui.Text(c, fmt.Sprintf("%.1f BPM   ·   %d/%d   ·   %s   ·   %d 小節", analysis.BPM,
			analysis.Meter.Dominant[0], analysis.Meter.Dominant[1], key, len(analysis.Bars)))
	} else if quick := app.quick; quick != nil {
		ui.Text(c, fmt.Sprintf("%.1f BPM   ·   %d/%d   ·   %s（粗估）", quick.BPM, quick.Meter[0], quick.Meter[1], quick.Key))
		muted(c, fmt.Sprintf("%d 次變速，%d 次變拍", quick.Changes, quick.Meters))
	}
	if !app.jobPending() {
		if reason := project.reviewUnavailable(); reason != "" {
			muted(c, reason)
		}
	}
	if project.Meta.Kind != "score" && !project.hasResult() && !app.jobPending() {
		muted(c, "首次轉譜會自動下載模型。請確認你有權處理音檔，預設模型僅供非商業使用。")
	}
	ui.Row(c).Gap(9).Wrap().Children(func() {
		if app.jobPending() {
			ui.PrimaryButton(c, "查看處理進度").OnClick(func() { app.navigate("progress") })
		} else if project.canReview() {
			ui.PrimaryButton(c, "開始審譜").Disabled(app.busy).OnClick(func() { app.navigate("score") })
		} else if !project.hasResult() && project.Meta.Kind != "score" {
			ui.PrimaryButton(c, "開始轉譜").Disabled(app.busy || len(app.config.Instruments) == 0).OnClick(app.startRun)
		}
		if project.Meta.Kind != "score" {
			ui.Button(c, "轉譜設定").OnClick(func() { app.navigate("settings") })
			ui.Button(c, "播放原音與管理參考譜").OnClick(func() { app.navigate("preview") })
			if project.Analysis == nil {
				ui.Button(c, "分析速度、拍號、調性").Disabled(app.busy || app.job.active()).OnClick(app.analyze)
			}
		}
	})
}

func (app *desktopApp) queueView(c *ui.Context) {
	muted(c, "一次加入多份音檔，會依序處理。已有可用樂譜時，會保留並沿用既有結果。")
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.PrimaryButton(c, "加入音檔").Disabled(app.picking).OnClick(func() { app.chooseAudio(true) })
		ui.Text(c, "新增項目的轉譜模式")
		profileSelect(c, &app.queueProfile, false, func() {})
	})
	if len(app.queue) == 0 {
		muted(c, "還沒有音檔。")
	}
	for _, item := range app.queue {
		ui.Column(c.Key(item)).Gap(8).Children(func() {
			ui.Divider(c).Margin(6, 0)
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, item.name).Bold().Grow(1).MinWidth(0).TruncateMiddle()
				status := statusNames[item.status]
				if item.reused {
					status = "沿用既有結果"
				} else if item.cancelling {
					status = "取消中…"
				}
				muted(c, status)
				switch {
				case !item.finished():
					ui.Button(c, "取消").Label("取消 " + item.name).Disabled(item.cancelling).
						OnClick(func() { app.cancelItem(item) })
				case item.status == "done":
					ui.Button(c, "開啟結果").Label("開啟結果 " + item.name).Disabled(app.busy).
						OnClick(func() { app.openProject(item.projectID, true) })
				default:
					ui.Button(c, "重試").Label("重試 " + item.name).OnClick(func() { app.retryItem(item) })
				}
			})
			if item.job.active() {
				ui.Progress(c, item.job.Overall).Label("轉譜進度")
				muted(c, item.job.Message)
			}
			if item.err != "" {
				ui.Text(c, item.err).TextColor(c.Theme().Danger)
			}
		})
	}
}

func (app *desktopApp) progressView(c *ui.Context) {
	job := app.job
	if job == nil {
		status := "尚未開始。"
		if app.project.Manifest != nil {
			status = statusNames[app.project.Manifest.Status]
		}
		ui.Text(c, status)
	} else {
		subheading(c, statusNames[job.Status])
		ui.Progress(c, job.Overall).Label("轉譜進度")
		muted(c, fmt.Sprintf("%.0f%%   ·   已經過 %s", job.Overall*100, duration(job.Elapsed)))
		if job.ETA != nil && job.active() {
			muted(c, "預估剩餘 "+duration(*job.ETA))
		}
		if job.Message != "" {
			ui.Text(c, job.Message)
		}
		if job.Error != nil {
			ui.Text(c, *job.Error).TextColor(c.Theme().Danger)
		}
		ui.Row(c).Gap(12).Wrap().Children(func() {
			for _, stage := range job.Stages {
				text := stageNames[stage]
				element := ui.Text(c.Key(stage), text)
				if stage == job.Stage && job.active() {
					element.Bold().TextColor(c.Theme().Accent)
				} else {
					element.TextColor(c.Theme().TextMuted)
				}
			}
		})
	}
	if app.project.Manifest != nil && !app.jobPending() {
		for _, warning := range app.project.Manifest.Warnings {
			ui.Text(c, warning).TextColor(c.Theme().TextMuted)
		}
	}
	if app.jobPending() && !job.active() {
		muted(c, "正在更新轉譜結果…")
	} else if !app.jobPending() {
		if reason := app.project.reviewUnavailable(); reason != "" {
			muted(c, reason)
		}
	}
	ui.Row(c).Gap(9).Children(func() {
		if job.active() {
			ui.Button(c, "取消轉譜").OnClick(func() {
				app.cancelJob(job.ID, func(result *desktopJob) {
					if result != nil && app.job != nil && app.job.ID == result.ID && result.active() {
						app.job = result
					}
				})
			})
		} else {
			if app.project.canReview() && !app.jobPending() {
				ui.PrimaryButton(c, "查看樂譜").Disabled(app.busy).OnClick(func() { app.navigate("score") })
			}
			ui.Button(c, "轉譜設定").OnClick(func() { app.navigate("settings") })
		}
	})
}

func (app *desktopApp) exportView(c *ui.Context) {
	project := app.project
	ui.Button(c, "開啟輸出資料夾").Disabled(app.busy).OnClick(app.openFolder)
	if project.canReview() {
		subheading(c, "修訂譜")
		ui.Button(c, "另存修正版 Guitar Pro").Disabled(app.busy || app.job.active() || app.jobPending()).OnClick(app.saveCorrectedExport)
	}
	subheading(c, "原始樂譜")
	names := map[string]string{".gp": "Guitar Pro 8", ".gp5": "Guitar Pro 5", ".mid": "MIDI", ".musicxml": "MusicXML"}
	entry := func(label, source string) {
		ui.Row(c.Key(source)).Gap(14).AlignItems(ui.Center).Children(func() {
			ui.Text(c, label).Bold()
			ui.Text(c, filepath.Base(source)).Grow(1).MinWidth(0).TruncateMiddle()
			ui.Button(c, "另存").Label("另存 " + filepath.Base(source)).Disabled(app.busy).
				OnClick(func() { app.saveExport(source) })
		})
	}
	for _, file := range project.Exports {
		entry(names[filepath.Ext(file)], "run/exports/"+file)
	}
	if project.Manifest != nil {
		if gp := project.Manifest.Exports.GP; gp != nil {
			switch {
			case gp.Error != "":
				ui.Text(c, "Guitar Pro 匯出失敗。"+gp.Error).TextColor(c.Theme().Danger)
			case gp.Verified:
				muted(c, fmt.Sprintf("alphaTab %s 讀回 %d 個音符頭，與樂譜一致。", gp.Alphatab, gp.NotesWritten))
			default:
				for _, mismatch := range gp.Mismatches {
					muted(c, mismatch)
				}
			}
		}
		subheading(c, "執行紀錄")
		entry("執行紀錄", "run/manifest.json")
		if project.Meta.Kind != "score" {
			entry("品質檢查", "run/qa.json")
		}
	}
	if project.Meta.Kind != "score" {
		muted(c, "預設音訊模型僅供非商業使用。匯出前請比對原音並校對譜面。")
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
