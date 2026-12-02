package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"bandscribe/internal/pipeline"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func setupRoute(profile string) string {
	return "/api/models/setup?profile=" + url.QueryEscape(profile)
}

func (app *desktopApp) loadModels(profile string) {
	app.models, app.modelLoading, app.modelError, app.modelNotice = nil, true, "", ""
	app.background(func() {
		result, err := apiJSON[setupInfo](app.ctx, app.api, http.MethodGet, setupRoute(profile), nil)
		app.update(func() {
			app.modelLoading = false
			if err != nil {
				app.modelError = err.Error()
				return
			}
			app.models = &result
		})
	})
}

// prepareModels downloads and converts models one by one, then calls then
// (if any) once all of them are ready.
func (app *desktopApp) prepareModels(models []pipeline.SetupModel, then func()) {
	if len(models) == 0 || app.cancelPrepare != nil || app.job.active() || app.queueActive != nil || app.busy {
		return
	}
	profile := app.modelProfile
	ctx, cancel := context.WithCancel(app.ctx)
	app.cancelPrepare, app.preparing, app.modelError, app.modelNotice = cancel, models[0].ID, "", ""
	app.prepareTotal, app.prepareIDs = 0, nil
	for _, model := range models {
		app.prepareTotal += model.DownloadBytes
		app.prepareIDs = append(app.prepareIDs, model.ID)
	}
	if app.verified == nil {
		app.verified = make(map[string]bool)
	}
	// Byte progress: the setup listing reports the file arriving now.
	app.background(func() {
		ticker := time.NewTicker(700 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			result, err := apiJSON[setupInfo](ctx, app.api, http.MethodGet, setupRoute(profile), nil)
			if err == nil {
				app.update(func() {
					if ctx.Err() == nil {
						app.models = &result
					}
				})
			}
		}
	})
	app.background(func() {
		defer cancel()
		var failure error
		var name string
		for _, model := range models {
			name = model.Name
			app.update(func() { app.preparing = model.ID })
			path := "/api/models/setup/" + url.PathEscape(model.ID) + "?profile=" + url.QueryEscape(profile)
			result, err := apiJSON[setupInfo](ctx, app.api, http.MethodPost, path, nil)
			if err != nil {
				failure = err
				break
			}
			app.update(func() {
				app.models = &result
				app.verified[model.ID] = true
			})
		}
		app.update(func() {
			app.cancelPrepare, app.preparing = nil, ""
			switch {
			case ctx.Err() != nil:
				app.modelNotice = "已停止準備。已完成的模型會保留。"
			case failure == nil:
				app.modelNotice = "模型已準備完成。"
				if then != nil {
					then()
				}
			case strings.Contains(failure.Error(), "accept the model licence"):
				app.modelError = "MuScriptor 需要 Hugging Face 模型授權及讀取權杖。可先用基本模型轉譜。"
			default:
				app.modelError = fmt.Sprintf("%s 準備失敗。%s", name, failure)
			}
		})
	})
}

// songModels lists the basic models the song card's mode still lacks, once
// their state for that mode is known.
func (app *desktopApp) songModels() (missing []pipeline.SetupModel, bytes int64, known bool) {
	if app.models == nil || app.models.Profile != app.config.Profile {
		return nil, 0, false
	}
	for _, model := range app.models.Models {
		if !model.Gated && !model.Cached {
			missing = append(missing, model)
			bytes += model.DownloadBytes
		}
	}
	return missing, bytes, true
}

// followSongProfile keeps the model state on hand for the mode the song card
// will run.
func (app *desktopApp) followSongProfile() {
	if app.api == nil || app.cancelPrepare != nil || app.config.Profile == "" || app.modelLoading {
		return
	}
	if app.modelProfile != app.config.Profile || (app.models == nil && app.modelError == "") {
		app.modelProfile = app.config.Profile
		app.loadModels(app.modelProfile)
	}
}

// prepareProgress is how far the current preparation has come, 0–1, and the
// model it is on.
func (app *desktopApp) prepareProgress() (float64, string) {
	name := app.preparing
	var remaining int64
	if app.models != nil {
		for _, model := range app.models.Models {
			if model.ID == app.preparing {
				name = model.Name
			}
			if slices.Contains(app.prepareIDs, model.ID) && !model.Cached {
				remaining += max(0, model.DownloadBytes-model.Receiving)
			}
		}
	}
	if app.prepareTotal <= 0 {
		return 1, name
	}
	return 1 - float64(remaining)/float64(app.prepareTotal), name
}

// songModelsView stands in for the start button while the song's models
// download, and says what went wrong when they could not.
func (app *desktopApp) songModelsView(c *ui.Context) bool {
	theme := c.Theme()
	if app.preparing != "" {
		progress, name := app.prepareProgress()
		ui.Column(c).Gap(10).Children(func() {
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Image(c, ringSVG(int(progress*100), pal.primaryHex, 9, true)).Size(26, 26)
				ui.Text(c, fmt.Sprintf("%.0f%%", progress*100)).FontSize(22).FontWeight(300)
				text := "正在下載 " + name
				if progress >= 1 {
					text = "正在準備 " + name
				}
				ui.Text(c, text).TextColor(theme.TextMuted).MinWidth(0).TruncateMiddle()
				ui.Box(c).Grow(1)
				ui.Text(c, modelSize(int64(progress*float64(app.prepareTotal)))+" / "+modelSize(app.prepareTotal)).
					FontSize(13).TextColor(theme.TextMuted)
				iconButton(c, "close", "停止下載", false, app.cancelPrepare)
			})
			ui.Progress(c, progress).Label("模型下載進度")
		})
		return true
	}
	if app.modelError != "" {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons["warn"]).Size(18, 18).TextColor(theme.Danger)
			ui.Text(c, app.modelError).TextColor(theme.Danger).Grow(1).MinWidth(0)
		})
	}
	return false
}

func modelSize(bytes int64) string {
	if bytes >= 1e9 {
		return fmt.Sprintf("%.2f GB", float64(bytes)/1e9)
	}
	return fmt.Sprintf("%.1f MB", float64(bytes)/1e6)
}

func (app *desktopApp) modelsView(c *ui.Context) {
	disabled := app.preparing != "" || app.job.active() || app.queueActive != nil || app.busy
	profileSelect(c, &app.modelProfile, app.preparing != "" || app.modelLoading, func() {
		app.loadModels(app.modelProfile)
	})
	if app.modelError != "" {
		ui.Text(c, app.modelError).TextColor(c.Theme().Danger)
	}
	if app.modelNotice != "" {
		ui.Text(c, app.modelNotice)
	}
	if app.modelLoading {
		skeletonRows(c, 4)
		return
	}
	if app.models == nil {
		actionButton(c, "retry", "重新讀取模型狀態", false, false, func() { app.loadModels(app.modelProfile) })
		return
	}
	setup := app.models
	device := setup.Device.Description
	if device == "" {
		device = setup.Device.Name
	}
	muted(c, fmt.Sprintf("%s · 建議使用%s模式", device, profileNames[app.info.DefaultProfile]))
	subheading(c, "基本模型")
	var pending, optional []pipeline.SetupModel
	var missing int64
	for _, model := range setup.Models {
		if model.Gated {
			optional = append(optional, model)
			continue
		}
		if !model.Cached || !app.verified[model.ID] {
			pending = append(pending, model)
		}
		if !model.Cached {
			missing += model.DownloadBytes
		}
		app.modelRow(c, model, false, disabled)
	}
	ui.Row(c).Gap(9).Wrap().Children(func() {
		if len(pending) > 0 {
			label := "驗證並準備基本模型"
			if missing > 0 {
				label = "下載並安裝基本模型（" + modelSize(missing) + "）"
			}
			actionButton(c, "export", label, true, disabled, func() { app.prepareModels(pending, nil) })
		}
		if app.cancelPrepare != nil {
			actionButton(c, "close", "停止準備", false, false, app.cancelPrepare)
		}
		actionButton(c, "folder", "開啟模型資料夾", false, app.busy, func() {
			desktopTask(app, func() (struct{}, error) {
				return apiJSON[struct{}](app.ctx, app.api, http.MethodPost, "/api/models/open-folder", nil)
			}, func(struct{}) {})
		})
	})
	ui.Text(c, setup.Cache).FontSize(12).TextColor(colorFaint)
	if len(optional) > 0 {
		ui.Box(c).Height(1).Margin(8, 0).Background(colorLine)
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			subheading(c, "選用模型")
			hint(c, "MuScriptor 需要 Hugging Face 模型授權和讀取權杖。")
		})
		for _, model := range optional {
			app.modelRow(c, model, true, disabled)
		}
		ui.Row(c).Gap(9).Wrap().Children(func() {
			app.externalButton(c, "申請模型存取", "https://huggingface.co/MuScriptor/muscriptor-medium")
			app.externalButton(c, "讀取權杖說明", "https://huggingface.co/docs/hub/security-tokens")
		})
	}
}

func (app *desktopApp) modelRow(c *ui.Context, model pipeline.SetupModel, optional, disabled bool) {
	status := "待下載"
	switch {
	case model.ID == app.preparing:
		status = "準備中…"
	case !model.Cached:
	case app.verified[model.ID]:
		status = "已安裝"
	default:
		status = "已下載"
	}
	ui.Row(c.Key(model.ID)).Gap(12).Padding(6, 0).AlignItems(ui.Center).Children(func() {
		ui.Row(c).Size(26, 26).AlignItems(ui.Center).Justify(ui.Center).Tooltip(status).Label(status).Children(func() {
			switch {
			case model.ID == app.preparing:
				shapeLoader(c, 26, false, ui.Color{})
			case model.Cached:
				ui.Icon(c, icons["check"]).Size(18, 18).TextColor(colorDone)
			default:
				ui.Icon(c, icons["export"]).Size(18, 18).TextColor(colorFaint)
			}
		})
		ui.Text(c, model.Name).Grow(1).MinWidth(0).TruncateMiddle()
		muted(c, modelSize(model.Bytes))
		if optional {
			label := "驗證"
			if !model.Cached {
				label = "下載（" + modelSize(model.DownloadBytes) + "）"
			}
			actionButton(c, "check", label, false, disabled, func() { app.prepareModels([]pipeline.SetupModel{model}, nil) }).
				Label(label + " " + model.Name)
		}
	})
}

func (app *desktopApp) externalButton(c *ui.Context, label, address string) {
	actionButton(c, "open", label, false, false, func() {
		app.background(func() {
			err := mygo.Shell.OpenExternal(address)
			app.update(func() { app.fail(err) })
		})
	})
}

func (app *desktopApp) loadChecks() {
	app.checksLoading, app.checksError = true, ""
	app.background(func() {
		result, err := apiJSON[systemChecks](app.ctx, app.api, http.MethodGet, "/api/doctor", nil)
		app.update(func() {
			app.checksLoading = false
			if err != nil {
				app.checksError = err.Error()
			} else {
				app.checks = &result
			}
		})
	})
}

// appearanceView picks light, dark or the system's, and the color scheme:
// icons and color swatches whose names show on hover.
func (app *desktopApp) appearanceView(c *ui.Context) {
	dark := c.Theme().Dark
	card(c).Gap(18).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Label("明暗").Children(func() {
			source := mygo.Theme.Source()
			for _, mode := range []struct {
				source mygo.ThemeSource
				icon   string
				tip    string
			}{{mygo.ThemeSystem, "system", "跟隨系統"}, {mygo.ThemeLight, "sun", "亮色"}, {mygo.ThemeDark, "moon", "深色"}} {
				toggleButton(c, mode.icon, mode.tip, source == mode.source, func() {
					mygo.Theme.SetSource(mode.source)
					saveAppearance()
				})
			}
		})
		ui.Row(c).Gap(10).Wrap().AlignItems(ui.Center).Label("配色").Children(func() {
			for _, seed := range seedSchemes {
				shown := schemes[fmt.Sprintf("%s|%t", seed.ID, dark)]
				if shown.primary.A == 0 {
					shown = schemeFor(seed.ID, dark)
					schemes[fmt.Sprintf("%s|%t", seed.ID, dark)] = shown
				}
				on := seed.ID == schemeID
				swatch := ui.ButtonBase(c.Key("sw-"+seed.ID)).Size(48, 48).Label(seed.Name).Tooltip(seed.Name)
				if on {
					swatch.Description("已選取")
				}
				target := float32(24)
				if on {
					target = 14
				}
				radius := swatch.AnimateTo("radius", target, ui.Animation{Spring: ui.SpringOptions{Duration: 340 * time.Millisecond, Bounce: 0.4}})
				hover := swatch.Hovered()
				swatch.Radius(radius).Draw(func(p *ui.Painter, r ui.Rect) {
					inset := float32(4)
					if hover && !on {
						inset = 2
					}
					inner := ui.Rect{X: r.X + inset, Y: r.Y + inset, W: r.W - 2*inset, H: r.H - 2*inset}
					p.Fill(inner, shown.primary, radius-inset)
					if on {
						check := (&ui.Path{}).MoveTo(r.X+17, r.Y+24).LineTo(r.X+22, r.Y+29).LineTo(r.X+31, r.Y+19)
						p.StrokePath(check, 2.6, shown.onPrimary)
					}
				})
				if on {
					swatch.Border(2, pal.text)
				}
				id := seed.ID
				swatch.OnClick(func() {
					schemeID = id
					saveAppearance()
				})
			}
		})
	})
}

func (app *desktopApp) aboutView(c *ui.Context) {
	app.appearanceView(c)
	subheading(c, "BandScribe "+app.info.Version)
	ui.Text(c, "在這台電腦上分離音軌與轉譜。服務僅供本機連線。")
	hint(c, "預設流程使用 MuScriptor（CC BY-NC 4.0）及 ADTOF（CC BY-NC-SA 4.0），僅供個人、非商業使用。")
	ui.Divider(c)
	subheading(c, "環境檢測")
	switch {
	case app.checksLoading:
		skeletonRows(c, 3)
	case app.checksError != "":
		ui.Text(c, app.checksError).TextColor(c.Theme().Danger)
		actionButton(c, "retry", "重新檢測", false, false, app.loadChecks)
	case app.checks != nil:
		for _, check := range app.checks.Checks {
			ui.Text(c.Key(check.Name), check.Name+" · "+check.Summary)
			if check.Status != "ok" && check.Hint != "" {
				muted(c, check.Hint)
			}
		}
	}
	ui.Divider(c)
	subheading(c, "模型與授權")
	license := func(value string) string {
		if value == "" {
			return "未標示"
		}
		return value
	}
	tasks := map[string]string{"separation": "音源分離", "transcription": "音符辨識",
		"drum_transcription": "鼓譜辨識", "beat_tracking": "節拍偵測"}
	roles := map[string]string{"default": "預設使用", "candidate": "候選", "baseline": "比較基準", "disabled": "停用"}
	label := func(names map[string]string, value string) string {
		if name, ok := names[value]; ok {
			return name
		}
		return value
	}
	for _, model := range app.info.Models {
		ui.Column(c.Key(model.ID)).Gap(6).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
				ui.Text(c, strings.TrimSpace(model.Name+" "+model.Version)).Bold().Grow(1).MinWidth(0)
				if len(model.SourceURLs) > 0 {
					app.externalButton(c, "來源", model.SourceURLs[0])
				}
			})
			info := fmt.Sprintf("%s · %s · 程式授權 %s · 權重授權 %s", label(tasks, model.Task),
				label(roles, model.Status), license(model.LicenseCode), license(model.LicenseWeights))
			if model.NonCommercial {
				info += "（非商用）"
			}
			if model.Gated {
				info += " · 需授權"
			}
			muted(c, info)
		})
	}
}
