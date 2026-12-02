package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"bandscribe/internal/instrumentsettings"
	"github.com/egoist/mygo/ui"
)

// The instruments page edits the per-instrument transcription defaults that
// every new job (desktop, web, CLI) starts from. It talks to the backend's
// /api/settings/instruments routes like the rest of the desktop app.

func init() {
	icons["expand"] = icon(`<path d="M9 6l6 6-6 6"/>`)
	icons["collapse"] = icon(`<path d="M6 9l6 6 6-6"/>`)
	icons["instruments"] = icon(`<path d="M14 4l6 6M17 7l-7.5 7.5M9.5 14.5a3.5 3.5 0 1 1-5 5 3.5 3.5 0 0 1 5-5z"/><path d="M6 17l1 1"/>`)
	icons["reset"] = icon(`<path d="M4 12a8 8 0 1 0 2.3-5.6M4 4v4h4"/>`)
	// notations
	icons["n-staff"] = icon(`<path d="M3 7h18M3 10h18M3 13h18M3 16h18"/><ellipse cx="9" cy="14.5" rx="2.2" ry="1.6" fill="currentColor"/><path d="M11.2 14.5V4"/>`)
	icons["n-tab"] = icon(`<path d="M3 6h18M3 10h18M3 14h18M3 18h18"/><path d="M7 4.5v15" stroke-width="2.6"/>`)
	icons["n-drums"] = icon(`<ellipse cx="12" cy="9" rx="8" ry="3"/><path d="M4 9v6c0 1.7 3.6 3 8 3s8-1.3 8-3V9"/>`)
	icons["n-numbered"] = icon(`<path d="M5 8l2-1.5V17M11 8.5a2 2 0 1 1 3.5 1.4L11 17h4M18 7h3l-1.8 3a2 2 0 1 1-1.7 3.4"/>`)
	icons["n-grand"] = icon(`<path d="M7 4h14M7 7h14M7 10h14M7 14h14M7 17h14M7 20h14"/><path d="M5 4c-2 1-1 6-2.5 8C4 14 3 19 5 20"/>`)
	// families
	icons["f-vocals"] = icon(`<path d="M12 3a3 3 0 0 1 3 3v6a3 3 0 0 1-6 0V6a3 3 0 0 1 3-3zM6 11a6 6 0 0 0 12 0M12 17v4"/>`)
	icons["f-guitar"] = icon(`<path d="M20 3 11 12M17.5 2.5l4 4M12 12c-3.5-2-7 0-7.6 2.7S6 20 9 20s5-2 5-4.5c0-1.4-.7-2.6-2-3.5z"/>`)
	icons["f-bass"] = icon(`<path d="M5 9.5a4.5 4.5 0 1 1 6.5 4C9 15 7 17 5 19"/><circle cx="6.4" cy="9.6" r="1.4" fill="currentColor"/><circle cx="17" cy="8" r="1" fill="currentColor"/><circle cx="17" cy="13" r="1" fill="currentColor"/>`)
	icons["f-piano"] = icon(`<rect x="3" y="5" width="18" height="14" rx="2"/><path d="M8 5v14M13 5v14M18 5v14"/><path d="M7 5h2v8H7zM12 5h2v8h-2zM17 5h2v8h-2z" fill="currentColor"/>`)
	icons["f-drums"] = icons["n-drums"]
	icons["f-other"] = icon(`<path d="M9 18V6l10-2v12"/><circle cx="6" cy="18" r="3"/><circle cx="16" cy="16" r="3"/>`)
}

// notationChoices are the notations worth choosing between per instrument;
// keyboards and drums have one that fits, so they get none.
var notationChoices = map[string][]iconOption{
	"guitar": {{"tab", "n-tab", "TAB 譜"}, {"staff", "n-staff", "五線譜"}},
	"bass":   {{"tab", "n-tab", "TAB 譜"}, {"staff", "n-staff", "五線譜"}},
	"vocals": {{"staff", "n-staff", "五線譜"}, {"numbered", "n-numbered", "簡譜"}},
	"other":  {{"staff", "n-staff", "五線譜"}, {"numbered", "n-numbered", "簡譜"}},
}

type instrumentSettingsDoc struct {
	Path     string                         `json:"path"`
	Saved    bool                           `json:"saved"`
	Settings instrumentsettings.Settings    `json:"settings"`
	Defaults instrumentsettings.Settings    `json:"defaults"`
	Catalog  instrumentsettings.CatalogView `json:"catalog"`
}

type instrumentsPage struct {
	loading, loaded, dirty bool
	err                    string
	doc                    instrumentSettingsDoc
	draft                  instrumentsettings.Settings
	open                   string
	strings                map[string]string // custom tuning as note names, per family
}

var instrumentsState instrumentsPage

const instrumentsRoute = "/api/settings/instruments"

func (page *instrumentsPage) adopt(doc instrumentSettingsDoc) {
	page.doc, page.loaded, page.dirty, page.err = doc, true, false, ""
	page.draft = cloneSettings(doc.Settings)
	page.strings = map[string]string{}
	for _, item := range page.draft.Instruments {
		if item.Tuning == "custom" {
			page.strings[item.Family] = noteNames(item.Strings)
		}
	}
}

func cloneSettings(s instrumentsettings.Settings) instrumentsettings.Settings {
	data, _ := json.Marshal(s)
	var out instrumentsettings.Settings
	_ = json.Unmarshal(data, &out)
	return out
}

func (app *desktopApp) instrumentsView(c *ui.Context) {
	page := &instrumentsState
	if app.api == nil {
		loading(c, "正在啟動")
		return
	}
	if !page.loaded && !page.loading {
		page.loading = true
		app.background(func() {
			doc, err := apiJSON[instrumentSettingsDoc](app.ctx, app.api, http.MethodGet, instrumentsRoute, nil)
			app.update(func() {
				page.loading = false
				if err != nil {
					page.err = err.Error()
					page.loaded = false
					return
				}
				page.adopt(doc)
			})
		})
	}
	if !page.loaded {
		if page.err != "" {
			ui.Row(c).Gap(12).Padding(12).Radius(20).Background(pal.s2).AlignItems(ui.Center).Children(func() {
				ui.Row(c).Size(36, 36).Radius(12).Background(pal.err.Alpha(0.2)).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
					ui.Icon(c, icons["warn"]).Size(20, 20).TextColor(pal.err)
				})
				ui.Text(c, "無法讀取樂器設定："+page.err).Grow(1).MinWidth(0)
				iconButton(c, "retry", "重新讀取", false, func() { page.err = "" })
			})
			return
		}
		loading(c, "正在讀取樂器設定")
		return
	}
	disabled := app.busy
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		hint(c, "新的轉譜會從這些預設開始，每首歌轉譜前仍可在歌曲頁調整。")
		hint(c, "設定檔："+page.doc.Path)
	})
	ui.Column(c).Gap(10).Children(func() {
		for index := range page.draft.Instruments {
			app.instrumentRow(c, page, index, disabled)
		}
	})
	if page.err != "" {
		ui.Text(c, page.err).TextColor(c.Theme().Danger)
	}
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		button(c, buttonFilled, "save", "儲存設定", true, disabled || !page.dirty, false, func() { app.saveInstruments(page) })
		button(c, buttonTonal, "close", "放棄變更", true, disabled || !page.dirty, false, func() { page.adopt(page.doc) })
		tip := "恢復預設"
		if !page.doc.Saved {
			tip = "目前就是預設值"
		}
		iconButton(c, "reset", tip, disabled || !page.doc.Saved, func() { app.resetInstruments(page) })
	})
}

// instrumentRow is one instrument's card: its art, a switch for whether it is
// transcribed, what it defaults to, and its settings when opened.
func (app *desktopApp) instrumentRow(c *ui.Context, page *instrumentsPage, index int, disabled bool) {
	item := &page.draft.Instruments[index]
	family := item.Family
	name := instrumentsettings.Label(instrumentsettings.Families, family)
	changed := func() { page.dirty = true }
	open := page.open == family
	card(c).Key("inst-"+family).Padding(12, 14, 12, 12).Gap(0).Children(func() {
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			glyph := "f-" + family
			if icons[glyph] == nil {
				glyph = "f-other"
			}
			art(c, glyph, 44, item.Enabled)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, name).FontSize(15).FontWeight(600)
				ui.Text(c, instrumentSummary(page, item)).FontSize(12.5).TextColor(pal.textVar).TruncateMiddle()
			})
			switchControl(c, "inst-on-"+family, &item.Enabled, "轉譜"+name, disabled, changed)
			tip, glyph := "展開"+name+"設定", "expand"
			if open {
				tip, glyph = "收合"+name+"設定", "collapse"
			}
			iconButton(c, glyph, tip, false, func() {
				if open {
					page.open = ""
				} else {
					page.open = family
				}
			})
		})
		if open {
			ui.Column(c.Key("inst-body-"+family)).Gap(14).Padding(16, 0, 6, 56).Children(func() {
				app.instrumentDetails(c, page, item, disabled || !item.Enabled)
			})
		}
	})
}

func instrumentSummary(page *instrumentsPage, item *instrumentsettings.Instrument) string {
	parts := []string{instrumentsettings.Label(instrumentsettings.Notations, item.Notation)}
	if item.Family == "guitar" || item.Family == "bass" {
		parts = append(parts, tuningLabel(page, item))
		if item.Capo > 0 {
			parts = append(parts, fmt.Sprintf("Capo %d", item.Capo))
		}
	}
	if item.Quantization.Grid != "auto" {
		parts = append(parts, instrumentsettings.Label(instrumentsettings.Grids, item.Quantization.Grid)+"格線")
	}
	if item.Quantization.Triplets != "auto" {
		parts = append(parts, instrumentsettings.Label(instrumentsettings.TripletModes, item.Quantization.Triplets))
	}
	if item.SplitPoint != nil {
		parts = append(parts, "分手點 "+noteName(*item.SplitPoint))
	}
	if techniquesOn(item) {
		parts = append(parts, "標出奏法建議")
	}
	return strings.Join(parts, "　")
}

func tuningLabel(page *instrumentsPage, item *instrumentsettings.Instrument) string {
	switch item.Tuning {
	case "auto":
		return "自動判斷調弦"
	case "custom":
		return fmt.Sprintf("自訂 %d 弦", len(item.Strings))
	}
	for _, tuning := range page.doc.Catalog.Tunings {
		if tuning.Key == item.Tuning {
			return tuning.Name
		}
	}
	return item.Tuning
}

func optionsOf(list []instrumentsettings.Option) []selectOption {
	out := make([]selectOption, 0, len(list))
	for _, option := range list {
		out = append(out, selectOption{option.ID, option.Label})
	}
	return out
}

func fieldLabel(c *ui.Context, text string) {
	ui.Text(c, text).Width(96).TextColor(c.Theme().TextMuted)
}

// instrumentDetails asks only what is the instrument's own: how it is
// written, the guitar's tuning and capo, the keyboard's split point, and
// whether to suggest techniques. The quantize grid, triplets and confidence
// thresholds stay in the settings file and are left to the transcriber.
func (app *desktopApp) instrumentDetails(c *ui.Context, page *instrumentsPage, item *instrumentsettings.Instrument, disabled bool) {
	family := item.Family
	name := instrumentsettings.Label(instrumentsettings.Families, family)
	changed := func() { page.dirty = true }
	field := func(label string, build func()) {
		ui.Row(c.Key("field-" + family + label)).Gap(12).AlignItems(ui.Center).Wrap().Children(func() {
			fieldLabel(c, label)
			build()
		})
	}
	if choices := notationChoices[family]; choices != nil {
		field("記譜", func() {
			iconChoice(c, family+"-notation", choices, item.Notation, disabled, func(value string) {
				item.Notation = value
				changed()
			}).Label(name + "預設記譜")
		})
	}
	if family == "guitar" || family == "bass" {
		app.tuningFields(c, page, item, disabled, field)
	}
	if family == "piano" && item.SplitPoint != nil {
		field("分手點", func() {
			stepper(c, "split-"+family, "鍵盤分手點", *item.SplitPoint, noteName(*item.SplitPoint), 36, 84, disabled, func(value int) {
				item.SplitPoint = &value
				changed()
			})
			hint(c, "分手點以上的音給右手（高音譜），以下給左手（低音譜）。")
		})
	}
	if len(instrumentsettings.Techniques(family)) > 0 {
		on := techniquesOn(item)
		ui.Row(c.Key("tech-" + family)).Gap(12).AlignItems(ui.Center).Children(func() {
			switchControl(c, "tech-on-"+family, &on, "標出"+name+"奏法建議", disabled, func() {
				if item.Techniques == nil {
					item.Techniques = map[string]instrumentsettings.Technique{}
				}
				for _, id := range instrumentsettings.TechniqueNames(family) {
					technique, ok := item.Techniques[id]
					if !ok {
						technique.Confidence = 0.8
					}
					technique.Enabled = on
					item.Techniques[id] = technique
				}
				changed()
			})
			ui.Text(c, "標出奏法建議").TextColor(map[bool]ui.Color{true: pal.text, false: pal.textVar}[on])
			hint(c, "推弦、滑音、悶音這類奏法只列為建議，審譜時確認後才寫進譜面。")
		})
	}
}

// techniquesOn is whether any technique of the instrument is suggested.
func techniquesOn(item *instrumentsettings.Instrument) bool {
	for _, technique := range item.Techniques {
		if technique.Enabled {
			return true
		}
	}
	return false
}

// standardTunings are what a string count starts from in a custom tuning.
var standardTunings = map[string]map[int]string{
	"guitar": {6: "guitar_standard", 7: "guitar7_standard", 8: "guitar8_standard"},
	"bass":   {4: "bass_standard", 5: "bass5_standard", 6: "bass6_standard"},
}

func (app *desktopApp) tuningFields(c *ui.Context, page *instrumentsPage, item *instrumentsettings.Instrument, disabled bool, field func(string, func())) {
	family := item.Family
	name := instrumentsettings.Label(instrumentsettings.Families, family)
	changed := func() { page.dirty = true }
	presetStrings := func(key string) []int {
		for _, tuning := range page.doc.Catalog.Tunings {
			if tuning.Key == key {
				return slices.Clone(tuning.Strings)
			}
		}
		return nil
	}
	field("調弦", func() {
		options := []selectOption{{"auto", "自動判斷（依最低音）"}}
		for _, tuning := range page.doc.Catalog.Tunings {
			if tuning.Instrument == family {
				options = append(options, selectOption{tuning.Key, fmt.Sprintf("%s（%d 弦）", tuning.Name, len(tuning.Strings))})
			}
		}
		options = append(options, selectOption{"custom", "自訂各弦音高"})
		choice(c, name+"預設調弦", item.Tuning, options, disabled, func(value string) {
			if value == "custom" && item.Tuning != "custom" {
				start := presetStrings(item.Tuning)
				if start == nil {
					start = presetStrings(standardTunings[family][instrumentsettings.StringCounts(family)[0]])
				}
				item.Strings = start
				page.strings[family] = noteNames(start)
			} else if value != "custom" {
				item.Strings = nil
				delete(page.strings, family)
			}
			item.Tuning = value
			changed()
		}).MaxWidth(360)
	})
	if item.Tuning == "custom" {
		field("弦數", func() {
			var counts []selectOption
			for _, count := range instrumentsettings.StringCounts(family) {
				counts = append(counts, selectOption{strconv.Itoa(count), fmt.Sprintf("%d 弦", count)})
			}
			choice(c, name+"弦數", strconv.Itoa(len(item.Strings)), counts, disabled, func(value string) {
				count, _ := strconv.Atoi(value)
				item.Strings = presetStrings(standardTunings[family][count])
				page.strings[family] = noteNames(item.Strings)
				changed()
			}).MaxWidth(160)
			text := page.strings[family]
			ui.TextInput(c.Key("strings-"+family), &text).Label(name + "各弦音高").Placeholder("由高到低，例如 G2 D2 A1 E1 B0").
				Width(280).Disabled(disabled).OnChange(func() {
				page.strings[family] = text
				if pitches, err := parseNoteNames(text); err == nil {
					item.Strings = pitches
				}
				changed()
			})
			if _, err := parseNoteNames(page.strings[family]); err != nil {
				ui.Icon(c, icons["warn"]).Size(16, 16).TextColor(c.Theme().Warning).Tooltip(err.Error()).Label(err.Error())
			}
		})
	}
	if family != "guitar" {
		return
	}
	field("移調夾", func() {
		stepper(c, "capo-"+family, name+"移調夾格數", item.Capo, strconv.Itoa(item.Capo), 0, 12, disabled, func(value int) {
			item.Capo = value
			changed()
		})
		hint(c, "TAB 的格數從移調夾算起，0 表示不夾。")
	})
}

func (app *desktopApp) saveInstruments(page *instrumentsPage) {
	for _, item := range page.draft.Instruments {
		if item.Tuning != "custom" {
			continue
		}
		if _, err := parseNoteNames(page.strings[item.Family]); err != nil {
			page.err = instrumentsettings.Label(instrumentsettings.Families, item.Family) + "的自訂調弦：" + err.Error()
			return
		}
	}
	draft := cloneSettings(page.draft)
	page.err = ""
	desktopTask(app, func() (instrumentSettingsDoc, error) {
		return apiJSON[instrumentSettingsDoc](app.ctx, app.api, http.MethodPut, instrumentsRoute, draft)
	}, func(doc instrumentSettingsDoc) {
		page.adopt(doc)
		app.refreshTranscriptionDefaults()
	})
}

func (app *desktopApp) resetInstruments(page *instrumentsPage) {
	desktopTask(app, func() (instrumentSettingsDoc, error) {
		return apiJSON[instrumentSettingsDoc](app.ctx, app.api, http.MethodPost, instrumentsRoute+"/reset", nil)
	}, func(doc instrumentSettingsDoc) {
		page.adopt(doc)
		app.refreshTranscriptionDefaults()
	})
}

// refreshTranscriptionDefaults reloads the profile defaults, which carry the
// saved instrument settings, so the next run from this window uses them.
func (app *desktopApp) refreshTranscriptionDefaults() {
	app.background(func() {
		info, err := apiJSON[desktopInfo](app.ctx, app.api, http.MethodGet, "/api/info", nil)
		app.update(func() {
			if err != nil {
				app.fail(err)
				return
			}
			app.info = info
			if !app.job.active() && !app.jobPending() && app.config.Profile != "" {
				next := info.defaults(app.config.Profile)
				next.Title, next.StemOverrides = app.config.Title, maps.Clone(app.config.StemOverrides)
				app.config = next
			}
		})
	})
}

var noteLetters = []string{"C", "C#", "D", "D#", "E", "F", "F#", "G", "G#", "A", "A#", "B"}

// noteName spells a MIDI pitch with C4 = 60.
func noteName(pitch int) string {
	return noteLetters[pitch%12] + strconv.Itoa(pitch/12-1)
}

func noteNames(pitches []int) string {
	names := make([]string, len(pitches))
	for index, pitch := range pitches {
		names[index] = noteName(pitch)
	}
	return strings.Join(names, " ")
}

// parseNoteNames reads "E4 B3 G3" (or MIDI numbers) into pitches, highest first.
func parseNoteNames(text string) ([]int, error) {
	fields := strings.Fields(strings.ReplaceAll(text, ",", " "))
	if len(fields) == 0 {
		return nil, fmt.Errorf("請輸入各弦音高")
	}
	pitches := make([]int, 0, len(fields))
	for _, field := range fields {
		pitch, err := strconv.Atoi(field)
		if err != nil {
			pitch, err = parseNoteName(field)
		}
		if err != nil || pitch < 0 || pitch > 127 {
			return nil, fmt.Errorf("看不懂「%s」，請用 E2、F#1 或 MIDI 編號", field)
		}
		if len(pitches) > 0 && pitch >= pitches[len(pitches)-1] {
			return nil, fmt.Errorf("請由最高的弦寫到最低的弦")
		}
		pitches = append(pitches, pitch)
	}
	return pitches, nil
}

func parseNoteName(text string) (int, error) {
	if len(text) < 2 {
		return 0, fmt.Errorf("short")
	}
	base := strings.Index("C D EF G A B", strings.ToUpper(text[:1]))
	if base < 0 || text[0] == ' ' {
		return 0, fmt.Errorf("letter")
	}
	rest := text[1:]
	switch {
	case strings.HasPrefix(rest, "#"):
		base, rest = base+1, rest[1:]
	case strings.HasPrefix(rest, "b"):
		base, rest = base-1, rest[1:]
	}
	octave, err := strconv.Atoi(rest)
	if err != nil {
		return 0, err
	}
	return (octave+1)*12 + base, nil
}
