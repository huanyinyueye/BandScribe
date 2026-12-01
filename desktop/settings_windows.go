package main

import (
	"fmt"
	"slices"
	"strings"

	"bandscribe/internal/pipeline"
	"github.com/egoist/mygo/ui"
)

type selectOption struct{ value, label string }

var profileOptions = []selectOption{
	{"lightweight", "輕量（適合 CPU）"},
	{"balanced", "標準（單一高精度分離模型）"},
	{"quality", "高精度（雙模型交叉驗證）"},
}

func choice(c *ui.Context, label, value string, options []selectOption, disabled bool, change func(string)) ui.Element {
	names := make([]string, 0, len(options)+1)
	var selected string
	for _, option := range options {
		names = append(names, option.label)
		if option.value == value {
			selected = option.label
		}
	}
	if selected == "" {
		selected = value
		names = append(names, value)
	}
	return ui.Select(c.Key(label), &selected, names).Label(label).Disabled(disabled).OnChange(func() {
		for _, option := range options {
			if option.label == selected {
				change(option.value)
				return
			}
		}
	})
}

func profileSelect(c *ui.Context, value *string, disabled bool, change func()) {
	choice(c, "轉譜模式", *value, profileOptions, disabled, func(profile string) {
		*value = profile
		change()
	}).MaxWidth(390)
}

func (app *desktopApp) settingsView(c *ui.Context) {
	cfg := &app.config
	disabled := app.busy || app.jobPending()
	ui.Text(c, "轉譜模式")
	choice(c, "轉譜模式", cfg.Profile, profileOptions, disabled, func(profile string) {
		next := app.info.defaults(profile)
		next.Title, next.StemOverrides = cfg.Title, cfg.StemOverrides
		app.config = next
	}).MaxWidth(390)
	ui.Text(c, "標題")
	ui.TextInput(c, &cfg.Title).Label("標題").Placeholder("預設為檔名").MaxWidth(520).Disabled(disabled)
	ui.Divider(c)
	subheading(c, "樂器與調弦")
	families := map[string]string{"vocals": "人聲", "drums": "鼓", "bass": "貝斯", "guitar": "吉他", "piano": "鋼琴", "other": "其他"}
	ui.Row(c).Gap(14).Wrap().Children(func() {
		for _, family := range app.info.defaults("quality").Instruments {
			on := slices.Contains(cfg.Instruments, family)
			ui.Checkbox(c.Key(family), &on, families[family]).Disabled(disabled).OnChange(func() {
				cfg.Instruments = changedList(cfg.Instruments, family, on)
			})
		}
	})
	for _, tuning := range []struct {
		instrument string
		key        *string
	}{{"guitar", &cfg.GuitarTuning}, {"bass", &cfg.BassTuning}} {
		label := families[tuning.instrument] + "調弦"
		options := []selectOption{{"auto", "自動偵測（依最低音建議）"}}
		for _, item := range app.info.Tunings {
			if item.Instrument == tuning.instrument {
				options = append(options, selectOption{item.Key, item.Name})
			}
		}
		if len(cfg.CustomStrings[tuning.instrument]) > 0 {
			options = append(options, selectOption{"custom", "自訂（樂器設定）"})
		}
		ui.Text(c, label)
		choice(c, label, *tuning.key, options, disabled, func(value string) { *tuning.key = value }).MaxWidth(390)
	}
	ui.Divider(c)
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		subheading(c, fmt.Sprintf("低信心門檻 %.2f", cfg.LowConfidence))
		hint(c, "低於門檻的音會以「?」與橘色標示。")
	})
	ui.Slider(c, &cfg.LowConfidence, 0, 1).Step(.05).Label("低信心門檻").Width(280).Disabled(disabled)
	ui.Checkbox(c, &cfg.Strict, "直接移除低信心音").Disabled(disabled)
	ui.Divider(c)
	label := "展開進階模型設定"
	if app.advanced {
		label = "收合進階模型設定"
	}
	actionButton(c, "settings", label, false, false, func() { app.advanced = !app.advanced })
	if app.advanced {
		app.advancedSettings(c, cfg, disabled)
	}
	actionButton(c, "transcribe", "開始轉譜", true, disabled || len(cfg.Instruments) == 0, app.startRun)
	if app.job.active() {
		muted(c, "轉譜進行中，可到處理進度查看。")
	} else if app.jobPending() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			heartbeat(c, 22)
			muted(c, "正在更新轉譜結果")
		})
	}
}

func changedList(values []string, value string, on bool) []string {
	if on {
		return append(slices.Clone(values), value)
	}
	return slices.DeleteFunc(slices.Clone(values), func(item string) bool { return item == value })
}

func (app *desktopApp) modelName(id string) string {
	for _, model := range app.info.Models {
		if model.ID == id {
			if model.Status == "disabled" {
				return model.Name + "（實驗性，可能耗時或失敗）"
			}
			return model.Name
		}
	}
	return id
}

func (app *desktopApp) advancedSettings(c *ui.Context, cfg *pipeline.Config, disabled bool) {
	var primary []selectOption
	secondary := []selectOption{{"", "不使用"}}
	for _, model := range app.info.Models {
		if model.Task != "separation" {
			continue
		}
		option := selectOption{model.ID, app.modelName(model.ID)}
		primary = append(primary, option)
		if model.ID != cfg.Primary && model.ID != "mvsep_mega53" {
			secondary = append(secondary, option)
		}
	}
	ui.Text(c, "主分離模型")
	choice(c, "主分離模型", cfg.Primary, primary, disabled, func(value string) {
		cfg.Primary = value
		if cfg.Secondary != nil && *cfg.Secondary == value {
			cfg.Secondary = nil
		}
	}).MaxWidth(520)
	secondaryID := ""
	if cfg.Secondary != nil {
		secondaryID = *cfg.Secondary
	}
	ui.Text(c, "交叉驗證分離模型（鼓、貝斯、人聲）")
	choice(c, "交叉驗證分離模型", secondaryID, secondary, disabled, func(value string) {
		cfg.Secondary = nil
		if value != "" {
			cfg.Secondary = &value
		}
	}).MaxWidth(520)
	ui.Text(c, "音高轉譜引擎")
	engines := []selectOption{
		{"muscriptor_medium,basic_pitch", "MuScriptor ＋ Basic Pitch（交叉驗證）"},
		{"muscriptor_medium", "只用 MuScriptor"},
		{"basic_pitch", "只用 Basic Pitch"},
	}
	choice(c, "音高轉譜引擎", strings.Join(cfg.PitchedBackends, ","), engines, disabled, func(value string) {
		cfg.PitchedBackends = strings.Split(value, ",")
	}).MaxWidth(520)
	ui.Text(c, "鼓轉譜引擎")
	ui.Row(c).Gap(14).Wrap().Children(func() {
		for _, engine := range []string{"muscriptor_medium", "adtof"} {
			on := slices.Contains(cfg.DrumBackends, engine)
			ui.Checkbox(c.Key(engine), &on, app.modelName(engine)).
				Disabled(disabled || (on && len(cfg.DrumBackends) == 1)).OnChange(func() {
				cfg.DrumBackends = changedList(cfg.DrumBackends, engine, on)
			})
		}
	})
	mix := cfg.MixVote != nil
	ui.Checkbox(c, &mix, "以原始混音轉譜投票（MuScriptor）").Disabled(disabled).OnChange(func() {
		cfg.MixVote = nil
		if mix {
			model := "muscriptor_medium"
			cfg.MixVote = &model
		}
	})
	if mix || slices.Contains(cfg.PitchedBackends, "muscriptor_medium") || slices.Contains(cfg.DrumBackends, "muscriptor_medium") {
		muted(c, "MuScriptor 需要 Hugging Face 模型授權。取不到權重時，轉譜會略過並在結果中註明。")
	}
}
