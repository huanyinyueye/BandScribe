package main

import (
	"fmt"
	"slices"
	"strings"

	"bandscribe/internal/pipeline"
	"github.com/egoist/mygo/ui"
)

type selectOption struct{ value, label string }

func profileOptions() []selectOption {
	return []selectOption{
		{"lightweight", tr("desktop.profileLightweight")},
		{"balanced", tr("desktop.profileBalanced")},
		{"quality", tr("desktop.profileQuality")},
	}
}

// profileChoices are the transcription modes as icons.
func profileChoices() []iconOption {
	return []iconOption{
		{"lightweight", "p-light", tr("desktop.profileLightweightTip")},
		{"balanced", "p-balanced", tr("desktop.profileBalancedTip")},
		{"quality", "p-quality", tr("desktop.profileQualityTip")},
	}
}

func init() {
	icons["p-light"] = icon(`<path d="M20 4C10 4 5 9 5 19M5 19c7 0 12-4 13-11M9 15l4-4"/>`)
	icons["p-balanced"] = icon(`<path d="M4 17a8 8 0 1 1 16 0"/><path d="M12 17l4-5"/><circle cx="12" cy="17" r="1.2" fill="currentColor"/>`)
	icons["p-quality"] = icon(`<path d="M6 4h12l3 5-9 11L3 9zM3 9h18M9 4l3 16M15 4l-3 16"/>`)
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
	choice(c, tr("desktop.mode"), *value, profileOptions(), disabled, func(profile string) {
		*value = profile
		change()
	}).MaxWidth(390)
}

// projectSettings is the open song's transcription setup, shown on its card
// above the start button: mode, instruments and their tunings up front, the
// rest behind 進階.
// projectSettings are the song's advanced settings, under the parts: the
// mode, the title and the low-confidence threshold, and the models.
func (app *desktopApp) projectSettings(c *ui.Context, disabled bool) {
	cfg := &app.config
	theme := c.Theme()
	ui.Column(c).Gap(10).Padding(0, 0, 0, 24).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr("desktop.mode")).TextColor(theme.TextMuted)
			iconChoice(c, "profile", profileChoices(), cfg.Profile, disabled, func(profile string) {
				next := app.info.defaults(profile)
				next.Title, next.StemOverrides, next.Instruments = cfg.Title, cfg.StemOverrides, cfg.Instruments
				next.SplitGuitars, next.GuitarParts = cfg.SplitGuitars, cfg.GuitarParts
				app.config = next
			}).Label(tr("desktop.mode"))
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr("desktop.title")).TextColor(theme.TextMuted)
			ui.TextInput(c, &cfg.Title).Label(tr("desktop.title")).Placeholder(tr("desktop.titlePlaceholder")).Width(360).Disabled(disabled)
		})
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr("desktop.lowConfidenceValue", "value", fmt.Sprintf("%.2f", cfg.LowConfidence))).TextColor(theme.TextMuted)
			ui.Slider(c, &cfg.LowConfidence, 0, 1).Step(.05).Label(tr("desktop.lowConfidence")).Width(220).Disabled(disabled)
			hint(c, tr("desktop.lowConfidenceHint"))
			ui.Checkbox(c, &cfg.Strict, tr("desktop.strict")).Disabled(disabled)
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr("desktop.guitarParts")).TextColor(theme.TextMuted)
			choice(c, tr("desktop.guitarParts"), cfg.GuitarParts, []selectOption{
				{"", tr("desktop.guitarPartsAuto")},
				{"combined", tr("desktop.guitarPartsCombined")},
				{"pan", tr("desktop.guitarPartsPan")},
			}, disabled, func(value string) { cfg.GuitarParts = value }).MaxWidth(390)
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
				return tr("desktop.experimentalModel", "name", model.Name)
			}
			return model.Name
		}
	}
	return id
}

func (app *desktopApp) advancedSettings(c *ui.Context, cfg *pipeline.Config, disabled bool) {
	var primary []selectOption
	secondary := []selectOption{{"", tr("desktop.none")}}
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
	ui.Text(c, tr("desktop.primaryModel"))
	choice(c, tr("desktop.primaryModel"), cfg.Primary, primary, disabled, func(value string) {
		cfg.Primary = value
		if cfg.Secondary != nil && *cfg.Secondary == value {
			cfg.Secondary = nil
		}
	}).MaxWidth(520)
	secondaryID := ""
	if cfg.Secondary != nil {
		secondaryID = *cfg.Secondary
	}
	ui.Text(c, tr("desktop.secondaryModelFull"))
	choice(c, tr("desktop.secondaryModel"), secondaryID, secondary, disabled, func(value string) {
		cfg.Secondary = nil
		if value != "" {
			cfg.Secondary = &value
		}
	}).MaxWidth(520)
	ui.Text(c, tr("desktop.pitchedEngine"))
	engines := []selectOption{
		{"muscriptor_medium,basic_pitch", tr("desktop.engineBoth")},
		{"muscriptor_medium", tr("desktop.engineMuScriptor")},
		{"basic_pitch", tr("desktop.engineBasicPitch")},
	}
	choice(c, tr("desktop.pitchedEngine"), strings.Join(cfg.PitchedBackends, ","), engines, disabled, func(value string) {
		cfg.PitchedBackends = strings.Split(value, ",")
	}).MaxWidth(520)
	ui.Text(c, tr("desktop.drumEngine"))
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
	ui.Checkbox(c, &mix, tr("desktop.mixVote")).Disabled(disabled).OnChange(func() {
		cfg.MixVote = nil
		if mix {
			model := "muscriptor_medium"
			cfg.MixVote = &model
		}
	})
	if mix || slices.Contains(cfg.PitchedBackends, "muscriptor_medium") || slices.Contains(cfg.DrumBackends, "muscriptor_medium") {
		hint(c, tr("desktop.muscriptorSkipHint"))
	}
}
