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

// projectSettings is the open song's transcription setup, shown on its card
// above the start button: mode, instruments and their tunings up front, the
// rest behind 進階.
func (app *desktopApp) projectSettings(c *ui.Context, disabled bool) {
	cfg := &app.config
	theme := c.Theme()
	families := map[string]string{"vocals": "人聲", "drums": "鼓", "bass": "貝斯", "guitar": "吉他", "piano": "鋼琴", "other": "其他"}
	labelled := func(label string, field func()) {
		ui.Row(c.Key("field-" + label)).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, label).TextColor(theme.TextMuted)
			field()
		})
	}
	ui.Row(c).Gap(18).Wrap().AlignItems(ui.Center).Children(func() {
		labelled("模式", func() {
			choice(c, "轉譜模式", cfg.Profile, profileOptions, disabled, func(profile string) {
				next := app.info.defaults(profile)
				next.Title, next.StemOverrides = cfg.Title, cfg.StemOverrides
				app.config = next
			}).MaxWidth(300)
		})
		for _, tuning := range []struct {
			instrument string
			key        *string
		}{{"guitar", &cfg.GuitarTuning}, {"bass", &cfg.BassTuning}} {
			if !slices.Contains(cfg.Instruments, tuning.instrument) {
				continue
			}
			label := families[tuning.instrument] + "調弦"
			options := []selectOption{{"auto", "自動偵測"}}
			for _, item := range app.info.Tunings {
				if item.Instrument == tuning.instrument {
					options = append(options, selectOption{item.Key, item.Name})
				}
			}
			if len(cfg.CustomStrings[tuning.instrument]) > 0 {
				options = append(options, selectOption{"custom", "自訂（樂器設定）"})
			}
			labelled(label, func() {
				choice(c, label, *tuning.key, options, disabled, func(value string) { *tuning.key = value }).MaxWidth(240)
			})
		}
	})
	ui.Row(c).Gap(16).Wrap().AlignItems(ui.Center).Children(func() {
		ui.Text(c, "樂器").TextColor(theme.TextMuted)
		for _, family := range app.info.defaults("quality").Instruments {
			on := slices.Contains(cfg.Instruments, family)
			ui.Checkbox(c.Key(family), &on, families[family]).Disabled(disabled).OnChange(func() {
				cfg.Instruments = changedList(cfg.Instruments, family, on)
			})
		}
		if slices.Contains(cfg.Instruments, "guitar") {
			// Off by default: the split goes by register and cannot tell whether there really are two guitars.
			ui.Row(c.Key("split-guitars")).Gap(6).AlignItems(ui.Center).
				Tooltip("把吉他依音域分成節奏（低音和弦）與主奏（高音旋律）兩軌。適合兩把吉他一高一低的編曲；同音域的兩把吉他分不開，只有一把時也可能被拆開。審譜時可再合併。").
				Children(func() {
					ui.Icon(c, icons["split"]).Size(16, 16).TextColor(theme.TextMuted)
					ui.Checkbox(c, &cfg.SplitGuitars, "分開吉他").Disabled(disabled)
				})
		}
	})
	toggle, tip := "expand", "展開進階設定"
	if app.advanced {
		toggle, tip = "collapse", "收合進階設定"
	}
	ui.ButtonBase(c.Key("advanced")).AlignSelf(ui.Start).Height(28).Gap(6).Padding(0, 6, 0, 2).Radius(6).Label(tip).Tooltip("標題、低信心門檻與模型").
		OnClick(func() { app.advanced = !app.advanced }).Children(func() {
		ui.Icon(c, icons[toggle]).Size(16, 16).TextColor(theme.TextMuted)
		ui.Text(c, "進階").TextColor(theme.TextMuted)
	})
	if !app.advanced {
		return
	}
	ui.Column(c).Gap(10).Padding(0, 0, 0, 24).Children(func() {
		labelled("標題", func() {
			ui.TextInput(c, &cfg.Title).Label("標題").Placeholder("預設為檔名").Width(360).Disabled(disabled)
		})
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Text(c, fmt.Sprintf("低信心門檻 %.2f", cfg.LowConfidence)).TextColor(theme.TextMuted)
			ui.Slider(c, &cfg.LowConfidence, 0, 1).Step(.05).Label("低信心門檻").Width(220).Disabled(disabled)
			hint(c, "低於門檻的音會以「?」與橘色標示。")
			ui.Checkbox(c, &cfg.Strict, "直接移除低信心音").Disabled(disabled)
		})
		app.advancedSettings(c, cfg, disabled)
	})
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
