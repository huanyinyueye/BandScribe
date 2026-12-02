package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"
	"unsafe"

	"bandscribe/internal/audio"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// A new song is separated first, with nothing to answer. Then the song card
// lists the parts the separation really heard, each with how present it is
// and a short listen, the audible ones already ticked, and one button
// transcribes the ticked ones.

func init() {
	icons["stop"] = icon(`<rect x="6.5" y="6.5" width="11" height="11" rx="2" fill="currentColor" stroke="none"/>`)
}

var familyNames = map[string]string{"vocals": "人聲", "drums": "鼓", "bass": "貝斯", "guitar": "吉他", "piano": "鋼琴", "other": "其他"}

type stemActivity struct {
	Present        bool
	RelativeDB     float64 `json:"relative_db"`
	ActiveFraction float64 `json:"active_fraction"`
}

type stemPart struct {
	family   string
	activity *stemActivity // nil for a run older than the stem check
}

// parts are the separated stems that can be transcribed, in the order the
// instruments are listed elsewhere; every instrument when the stems are unknown.
func (project *desktopProject) parts(order []string) []stemPart {
	var out []stemPart
	for _, family := range order {
		if project.Stems == nil {
			out = append(out, stemPart{family: family})
		} else if stem, ok := project.Stems.Stems[family]; ok {
			out = append(out, stemPart{family, stem.Activity})
		}
	}
	return out
}

// The separation calls a stem present at 2 s of sound within 40 dB of the
// mix, which bleed from the other instruments passes. The suggestion asks for
// a part that is really played: within 24 dB of the mix for at least 15% of
// the song. "Other" is what the separator could not place, so it is suggested
// only when it is nearly as loud as the mix.
const (
	suggestDB       = -24
	suggestOtherDB  = -9
	suggestFraction = 0.15
)

func (part stemPart) suggested() bool {
	activity := part.activity
	if activity == nil || !activity.Present || activity.ActiveFraction < suggestFraction {
		return false
	}
	if part.family == "other" {
		return activity.RelativeDB >= suggestOtherDB
	}
	return activity.RelativeDB >= suggestDB
}

func (job *desktopJob) stemsOnly() bool {
	return job != nil && len(job.Stages) > 0 && job.Stages[len(job.Stages)-1] == "attribute"
}

// autoTranscribe skips the parts question: a new song is transcribed
// straight away and the separation's silent parts are left out, so nothing
// waits on the listener.
var autoTranscribe bool

func flowFile() string {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "flow.json")
}

func loadFlow() {
	var saved struct {
		AutoTranscribe bool `json:"auto_transcribe"`
	}
	if file := flowFile(); file != "" {
		if data, err := os.ReadFile(file); err == nil && json.Unmarshal(data, &saved) == nil {
			autoTranscribe = saved.AutoTranscribe
		}
	}
}

func saveFlow() {
	file := flowFile()
	if file == "" {
		return
	}
	data, _ := json.Marshal(map[string]bool{"auto_transcribe": autoTranscribe})
	if err := os.WriteFile(file, data, 0o644); err != nil {
		log.Printf("Save flow: %v", err)
	}
}

// startNew is how a new song starts: separation first, or straight to the
// whole transcription.
func (app *desktopApp) startNew() {
	if autoTranscribe {
		app.startRun()
	} else {
		app.startSeparation()
	}
}

// autoStart starts the song just imported once its models are known to be there.
func (app *desktopApp) autoStart() {
	id := app.projectID()
	if app.autoSeparate == "" || app.autoSeparate != id || app.busy || app.preparing != "" || app.jobPending() {
		return
	}
	missing, _, known := app.songModels()
	if !known {
		return
	}
	app.autoSeparate = ""
	if len(missing) == 0 {
		app.update(func() {
			if app.projectID() == id && !app.jobPending() {
				app.startNew()
			}
		})
	}
}

// separateView is a new song's card before its stems exist.
func (app *desktopApp) separateView(c *ui.Context, disabled bool) {
	title, body, glyph, label := "先分軌，聽聽這首歌有哪些聲部", "分完會依結果勾好聽得到的聲部，再由你決定要轉哪幾軌。", "stems", "分軌"
	if autoTranscribe {
		title, body, glyph, label = "直接轉譜", "分軌後不停下來問，聽不到聲音的聲部自動略過。", "play", "轉譜"
	}
	ui.Row(c).Gap(14).AlignItems(ui.Center).Children(func() {
		art(c, glyph, 44, true)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(16).FontWeight(600)
			ui.Text(c, body).FontSize(13).TextColor(pal.textVar)
		})
	})
	app.startRow(c, glyph, label, app.startNew, true, disabled)
	autoSwitch(c, disabled)
}

// autoSwitch turns the parts question on or off for new songs.
func autoSwitch(c *ui.Context, disabled bool) {
	ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
		switchControl(c, "auto-transcribe", &autoTranscribe, "新歌分軌後直接轉譜", disabled, saveFlow)
		ui.Text(c, "新歌分軌後直接轉譜，不用先選")
		hint(c, "打開後，匯入的新歌會一路轉完，聽不到聲音的聲部自動略過；之後按「調整設定重新轉譜」仍可回來選聲部，分軌結果會沿用。批次轉譜一向直接轉完。")
	})
}

// partsView is the question after separation: which parts to transcribe.
func (app *desktopApp) partsView(c *ui.Context, disabled bool) {
	project := app.project
	cfg := &app.config
	parts := project.parts(app.info.defaults("quality").Instruments)
	if app.partsFor != project.Meta.ID {
		// The separation's answer comes first: every part it heard clearly.
		app.partsFor = project.Meta.ID
		if project.Manifest != nil && project.Manifest.Status == "stems" {
			cfg.Instruments = nil
			for _, part := range parts {
				if part.suggested() {
					cfg.Instruments = append(cfg.Instruments, part.family)
				}
			}
		}
	}
	ui.Column(c).Gap(2).Children(func() {
		ui.Text(c, "這首歌聽得到這些，要轉哪幾軌？").FontSize(16).FontWeight(600)
		ui.Text(c, "已依分軌結果勾好聽得清楚的聲部。按播放可以先聽這一軌最響的一段。").FontSize(13).TextColor(pal.textVar)
	})
	tracks := 0
	ui.Column(c).Gap(6).Children(func() {
		for _, part := range parts {
			app.partRow(c, part, disabled)
			if slices.Contains(cfg.Instruments, part.family) {
				tracks++
				if part.family == "guitar" && cfg.SplitGuitars {
					tracks++
				}
			}
		}
	})
	app.startRow(c, "play", fmt.Sprintf("轉譜 %d 軌", tracks), app.startRun, tracks > 0, disabled)
	if !project.hasResult() {
		autoSwitch(c, disabled)
	}
}

func (app *desktopApp) partRow(c *ui.Context, part stemPart, disabled bool) {
	cfg, project := &app.config, app.project
	family := part.family
	name := familyNames[family]
	on := slices.Contains(cfg.Instruments, family)
	level, description := float32(0), "這次分軌沒有記錄音量"
	if activity := part.activity; activity != nil {
		level = partLevel(*activity)
		switch {
		case !activity.Present:
			description = "幾乎沒有聲音"
		case part.suggested():
			description = fmt.Sprintf("約 %.0f%% 的時間有聲音", 100*activity.ActiveFraction)
		case family == "other":
			description = "分不出樂器的剩餘聲音，通常不用轉"
		default:
			description = "聲音很小，可能只是其他樂器滲進來"
		}
	}
	background := pal.s1
	if on {
		background = pal.s3
	}
	ui.Column(c.Key("part-"+family)).Radius(20).Background(background).Padding(6, 10, 6, 6).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			pick := ui.ButtonBase(c.Key("pick-" + family)).Grow(1).MinWidth(0).Padding(6).Gap(12).Radius(16).Justify(ui.Start).
				Label("轉譜" + name).Disabled(disabled)
			if on {
				pick.Description("已勾選")
			} else {
				pick.Description("未勾選")
			}
			if pick.Hovered() && !disabled {
				pick.Background(pal.text.Alpha(0.06))
			}
			pick.Children(func() {
				box := ui.Row(c).Size(24, 24).Radius(8).AlignItems(ui.Center).Justify(ui.Center)
				if on {
					box.Background(pal.primary).Children(func() {
						ui.Icon(c, icons["check"]).Size(18, 18).TextColor(pal.onPrimary)
					})
				} else {
					box.Border(2, pal.faint)
				}
				glyph := "f-" + family
				if icons[glyph] == nil {
					glyph = "f-other"
				}
				art(c, glyph, 40, on)
				ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
					ui.Text(c, name).FontSize(15).FontWeight(600)
					ui.Text(c, description).FontSize(12.5).TextColor(pal.textVar)
				})
				if part.activity != nil {
					ui.Box(c).Size(72, 6).Radius(3).Background(pal.s4).Tooltip(fmt.Sprintf("比整首歌小 %.0f dB", -part.activity.RelativeDB)).
						Draw(func(p *ui.Painter, r ui.Rect) {
							p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * level, H: r.H}, pal.primary, 3)
						})
				}
			})
			pick.OnClick(func() { cfg.Instruments = changedList(cfg.Instruments, family, !on) })
			glyph, tip := "play", "試聽"+name
			if app.preview == family {
				glyph, tip = "stop", "停止試聽"
			}
			iconButton(c, glyph, tip, project.Stems == nil, func() { app.togglePreview(family) })
		})
		if family == "guitar" && on {
			// Off by default: the split goes by register and cannot tell whether there really are two guitars.
			ui.Row(c).Gap(12).AlignItems(ui.Center).Padding(4, 0, 6, 46).Children(func() {
				switchControl(c, "split-guitars", &cfg.SplitGuitars, "分成節奏與主奏兩軌", disabled, func() {})
				ui.Text(c, "分成節奏與主奏兩軌")
				hint(c, "依音域把吉他拆成低音和弦（節奏）與高音旋律（主奏）。同音域的兩把吉他分不開，只有一把時也可能被拆開；審譜時可再合併。")
			})
		}
	})
}

// partLevel maps how loud a stem is against the whole song onto 0–1.
func partLevel(activity stemActivity) float32 {
	if !activity.Present {
		return 0.04
	}
	return float32(min(1, max(0.08, (activity.RelativeDB+40)/40)))
}

// startRow is the card's main button: it downloads the mode's missing models
// first when there are any.
func (app *desktopApp) startRow(c *ui.Context, glyph, label string, start func(), ready, disabled bool) {
	project := app.project
	missing, bytes, known := app.songModels()
	ui.Row(c).Gap(9).AlignItems(ui.Center).Wrap().Children(func() {
		run := start
		if len(missing) > 0 {
			label = fmt.Sprintf("下載模型並%s（%s）", label, modelSize(bytes))
			run = func() { app.prepareModels(missing, start) }
		}
		button(c, buttonFilled, glyph, label, true, (!known && app.modelError == "") || !ready, disabled, run)
		if app.modelError != "" {
			if app.config.Profile != "lightweight" {
				actionButton(c, "settings", "改用輕量模式", false, app.busy, func() {
					next := app.info.defaults("lightweight")
					next.Title, next.StemOverrides, next.Instruments = app.config.Title, app.config.StemOverrides, app.config.Instruments
					next.SplitGuitars = app.config.SplitGuitars
					app.config, app.modelError = next, ""
				})
			}
			iconButton(c, "folder", "開啟模型資料夾，可手動放入模型檔", app.busy, func() {
				desktopTask(app, func() (struct{}, error) {
					return apiJSON[struct{}](app.ctx, app.api, http.MethodPost, "/api/models/open-folder", nil)
				}, func(struct{}) {})
			})
		}
		toggle, tip := "expand", "進階設定：轉譜模式、標題、低信心門檻與模型"
		if app.advanced {
			toggle, tip = "collapse", "收合進階設定"
		}
		iconButton(c, toggle, tip, false, func() { app.advanced = !app.advanced })
		if app.rerun {
			iconButton(c, "close", "不重新轉譜", false, func() { app.rerun = false })
		}
		if !ready && label != "分軌" {
			muted(c, "至少勾一軌")
		} else if !project.hasResult() {
			hint(c, "請確認你有權處理音檔。預設模型僅供非商業使用。")
		}
	})
	if app.advanced {
		app.projectSettings(c, disabled)
	}
}

// Preview: the loudest seconds of a stem, played through the system's sound
// player so the native card needs no audio engine of its own.

const previewSeconds = 12

func (app *desktopApp) togglePreview(family string) {
	if app.preview == family {
		app.stopPreview()
		return
	}
	app.stopPreview()
	app.preview = family
	app.previewSeq++
	seq, id := app.previewSeq, app.projectID()
	app.background(func() {
		path, err := app.previewClip(app.ctx, id, family)
		if err == nil {
			err = playSound(path)
		}
		app.update(func() {
			if app.previewSeq != seq {
				return
			}
			if err != nil {
				app.preview = ""
				app.fail(fmt.Errorf("無法試聽%s：%w", familyNames[family], err))
				return
			}
			time.AfterFunc(previewSeconds*time.Second, func() {
				app.update(func() {
					if app.previewSeq == seq {
						app.preview = ""
					}
				})
			})
		})
	})
}

func (app *desktopApp) stopPreview() {
	if app.preview == "" {
		return
	}
	app.preview = ""
	app.previewSeq++
	_ = playSound("")
}

// previewClip fetches the stem and writes its loudest stretch as 16-bit PCM,
// which the system player reads.
func (app *desktopApp) previewClip(ctx context.Context, id, family string) (string, error) {
	dir := filepath.Join(os.TempDir(), "BandScribe-preview")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	res, err := app.api.request(ctx, http.MethodGet, projectRoute(id)+"/files/run/stems/"+url.PathEscape(family)+".wav", "", nil)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	source := filepath.Join(dir, "stem.wav")
	file, err := os.Create(source)
	if err != nil {
		return "", err
	}
	_, err = io.Copy(file, res.Body)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}
	stem, err := audio.ReadWAV(source)
	if err != nil {
		return "", err
	}
	first, last := loudestStretch(stem, previewSeconds)
	if old, _ := filepath.Glob(filepath.Join(dir, family+"-*.wav")); len(old) > 0 {
		for _, path := range old {
			_ = os.Remove(path) // one still playing stays until the next time
		}
	}
	clip := filepath.Join(dir, fmt.Sprintf("%s-%d.wav", family, time.Now().UnixNano()))
	return clip, writePCM16(clip, stem, first, last)
}

// loudestStretch is the frame range of the given length with the most energy.
func loudestStretch(samples audio.Samples, seconds int) (int, int) {
	frames := samples.Frames()
	length := min(frames, seconds*samples.Rate)
	second := max(1, samples.Rate)
	energy := make([]float64, (frames+second-1)/second)
	for frame := range frames {
		for channel := range samples.Channels {
			value := float64(samples.Data[frame*samples.Channels+channel])
			energy[frame/second] += value * value
		}
	}
	best, bestEnergy := 0, -1.0
	window := max(1, length/second)
	for start := 0; start+window <= len(energy); start++ {
		var sum float64
		for _, value := range energy[start : start+window] {
			sum += value
		}
		if sum > bestEnergy {
			best, bestEnergy = start, sum
		}
	}
	first := min(best*second, frames-length)
	return first, first + length
}

func writePCM16(path string, samples audio.Samples, first, last int) error {
	count := (last - first) * samples.Channels
	data := make([]byte, 44+2*count)
	copy(data, "RIFF")
	binary.LittleEndian.PutUint32(data[4:], uint32(36+2*count))
	copy(data[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(data[16:], 16)
	binary.LittleEndian.PutUint16(data[20:], 1)
	binary.LittleEndian.PutUint16(data[22:], uint16(samples.Channels))
	binary.LittleEndian.PutUint32(data[24:], uint32(samples.Rate))
	binary.LittleEndian.PutUint32(data[28:], uint32(samples.Rate*samples.Channels*2))
	binary.LittleEndian.PutUint16(data[32:], uint16(samples.Channels*2))
	binary.LittleEndian.PutUint16(data[34:], 16)
	copy(data[36:], "data")
	binary.LittleEndian.PutUint32(data[40:], uint32(2*count))
	for index, value := range samples.Data[first*samples.Channels : last*samples.Channels] {
		scaled := math.Round(float64(max(-1, min(1, value))) * 32767)
		binary.LittleEndian.PutUint16(data[44+2*index:], uint16(int16(scaled)))
	}
	return os.WriteFile(path, data, 0o644)
}

var procPlaySound = syscall.NewLazyDLL("winmm.dll").NewProc("PlaySoundW")

// playSound plays a WAV file without waiting, replacing what was playing; an
// empty path stops it.
func playSound(path string) error {
	const sndAsync, sndNoDefault, sndFilename = 0x1, 0x2, 0x20000
	if path == "" {
		procPlaySound.Call(0, 0, 0)
		return nil
	}
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	if ok, _, callErr := procPlaySound.Call(uintptr(unsafe.Pointer(name)), 0, sndAsync|sndNoDefault|sndFilename); ok == 0 {
		return fmt.Errorf("系統播放器無法播放：%v", callErr)
	}
	return nil
}
