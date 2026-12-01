package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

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

func (app *desktopApp) prepareModels(models []pipeline.SetupModel) {
	if len(models) == 0 || app.cancelPrepare != nil || app.job.active() || app.queueActive != nil || app.busy {
		return
	}
	profile := app.modelProfile
	ctx, cancel := context.WithCancel(app.ctx)
	app.cancelPrepare, app.preparing, app.modelError, app.modelNotice = cancel, models[0].ID, "", ""
	if app.verified == nil {
		app.verified = make(map[string]bool)
	}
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
			case strings.Contains(failure.Error(), "accept the model licence"):
				app.modelError = "MuScriptor 需要 Hugging Face 模型授權及讀取權杖。可先用基本模型轉譜。"
			default:
				app.modelError = fmt.Sprintf("%s 準備失敗。%s", name, failure)
			}
		})
	})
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
		muted(c, "正在讀取模型狀態…")
		return
	}
	if app.models == nil {
		ui.Button(c, "重新讀取模型狀態").OnClick(func() { app.loadModels(app.modelProfile) })
		return
	}
	setup := app.models
	device := setup.Device.Description
	if device == "" {
		device = setup.Device.Name
	}
	muted(c, fmt.Sprintf("%s · 建議使用%s模式", device, profileNames[app.info.DefaultProfile]))
	muted(c, "第一次轉譜會自動下載並準備所需模型。也可在這裡先準備。")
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
			ui.PrimaryButton(c, label).Disabled(disabled).OnClick(func() { app.prepareModels(pending) })
		}
		if app.cancelPrepare != nil {
			ui.Button(c, "停止準備").OnClick(app.cancelPrepare)
		}
		ui.Button(c, "前往音檔轉譜").OnClick(func() { app.navigate("import") })
		ui.Button(c, "開啟模型資料夾").Disabled(app.busy).OnClick(func() {
			desktopTask(app, func() (struct{}, error) {
				return apiJSON[struct{}](app.ctx, app.api, http.MethodPost, "/api/models/open-folder", nil)
			}, func(struct{}) {})
		})
	})
	muted(c, setup.Cache)
	if len(optional) > 0 {
		ui.Divider(c)
		subheading(c, "選用模型")
		muted(c, "MuScriptor 需要 Hugging Face 模型授權和讀取權杖。")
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
	ui.Row(c.Key(model.ID)).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Text(c, model.Name).Grow(1).MinWidth(0).TruncateMiddle()
		muted(c, modelSize(model.Bytes))
		muted(c, status)
		if optional {
			label := "驗證"
			if !model.Cached {
				label = "下載（" + modelSize(model.DownloadBytes) + "）"
			}
			ui.Button(c, label).Label(label + " " + model.Name).Disabled(disabled).
				OnClick(func() { app.prepareModels([]pipeline.SetupModel{model}) })
		}
	})
}

func (app *desktopApp) externalButton(c *ui.Context, label, address string) {
	ui.Button(c, label).OnClick(func() {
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

func (app *desktopApp) aboutView(c *ui.Context) {
	subheading(c, "BandScribe "+app.info.Version)
	ui.Text(c, "在這台電腦上分離音軌與轉譜。服務僅供本機連線。")
	muted(c, "預設流程使用 MuScriptor（CC BY-NC 4.0）及 ADTOF（CC BY-NC-SA 4.0），僅供個人、非商業使用。")
	ui.Divider(c)
	subheading(c, "環境檢測")
	switch {
	case app.checksLoading:
		muted(c, "檢測中…")
	case app.checksError != "":
		ui.Text(c, app.checksError).TextColor(c.Theme().Danger)
		ui.Button(c, "重新檢測").OnClick(app.loadChecks)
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
			return "未確認"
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
			info := fmt.Sprintf("%s · %s · 程式 %s · 權重 %s", model.Task, model.Status,
				license(model.LicenseCode), license(model.LicenseWeights))
			if model.NonCommercial {
				info += "（非商用）"
			}
			if model.Gated {
				info += " · 需授權"
			}
			muted(c, info)
			if model.LicenseNote != "" {
				muted(c, model.LicenseNote)
			}
		})
	}
}
