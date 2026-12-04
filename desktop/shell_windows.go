package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"math"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// The Windows shell around the window: the taskbar button carries the
// running transcription's progress, and a notification-area icon opens a
// small panel of every run and batch item.

type shellState struct {
	tray  *mygo.Tray
	panel *mygo.Window // the tray's flyout, while open
	shown string       // what the taskbar and tray show now
}

func (app *desktopApp) startTray() {
	tray, err := mygo.NewTray(mygo.TrayOptions{ID: "bandscribe", Icon: windowIcon, ToolTip: "BandScribe"})
	if err != nil {
		log.Printf("Tray icon: %v", err)
		return
	}
	app.shell.tray = tray
	tray.OnClick(func() {
		if app.shell.panel != nil {
			app.shell.panel.Close()
			return
		}
		panel := mygo.NewFlyout(mygo.FlyoutOptions{
			Tray: tray, Placement: mygo.PlacementBottom, Width: 340, Height: 360,
			Focusable: true, Popover: true, Shadow: true, CornerRadius: 16,
			Content: ui.View(app.trayView),
		})
		panel.OnClosed(func() {
			if app.shell.panel == panel {
				app.shell.panel = nil
			}
		})
		app.shell.panel = panel
	})
}

// syncShell shows the running transcription, or a batch in progress, on
// the taskbar button and in the tray icon's tooltip. It runs with each
// frame and touches the shell only when what it shows changes.
func (app *desktopApp) syncShell() {
	progress, tip, waiting := -1.0, "BandScribe", 0
	for _, item := range app.queue {
		if !item.finished() {
			waiting++
		}
	}
	if run := app.activeRun(); run != nil {
		progress = run.job.Overall
		tip = tr("desktop.trayProgress", "name", run.name, "percent", fmt.Sprintf("%.0f", 100*progress))
	} else if item := app.queueActive; item != nil && item.job.active() {
		progress = item.job.Overall
		tip = tr("desktop.trayProgress", "name", item.name, "percent", fmt.Sprintf("%.0f", 100*progress))
	}
	if waiting > 0 {
		tip += tr("desktop.batchLeft", "count", waiting)
	}
	shown := fmt.Sprintf("%.0f|%d|%s", progress*100, waiting, tip)
	if shown == app.shell.shown || app.window == nil {
		return
	}
	app.shell.shown = shown
	switch {
	case progress >= 0:
		app.window.SetProgressBar(mygo.ProgressBar{Value: max(progress, 0.01)})
	case waiting > 0:
		app.window.SetProgressBar(mygo.ProgressBar{State: mygo.ProgressIndeterminate})
	default:
		app.window.SetProgressBar(mygo.ProgressBar{})
	}
	if app.shell.tray != nil {
		app.shell.tray.SetToolTip(tip)
	}
}

// trayView is the tray's panel: every run followed and every batch item,
// with the way into each result.
func (app *desktopApp) trayView(c *ui.Context) {
	c.SetTheme(styleTheme(c, c.Theme().Dark))
	ui.Column(c).Fill().Padding(14).Gap(6).Background(pal.s1).Children(func() {
		ui.Row(c).Gap(10).Padding(0, 4, 6, 4).AlignItems(ui.Center).Children(func() {
			ui.Image(c, logoImage).Size(24, 24).Radius(6)
			ui.Text(c, "BandScribe").FontWeight(600).Grow(1)
			iconButton(c, "open", tr("desktop.openApp"), false, func() { app.showWindow() })
		})
		rows := 0
		row := func(key, name, detail string, progress float64, done, failed bool, open func()) {
			rows++
			item := ui.ButtonBase(c.Key(key)).Padding(8).Gap(12).Radius(16).Justify(ui.Start).Label(name)
			if item.Hovered() && open != nil {
				item.Background(pal.text.Alpha(0.08))
			}
			item.Children(func() {
				switch {
				case progress >= 0:
					ui.Row(c).Size(40, 40).Radius(12).Background(pal.tc).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
						shapeLoader(c, 26, false, pal.onTc)
					})
				case failed:
					art(c, "warn", 40, false)
				case done:
					art(c, "check", 40, true)
				default:
					art(c, "clock", 40, false)
				}
				ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
					ui.Text(c, name).FontSize(13).FontWeight(600).TruncateMiddle()
					if progress >= 0 {
						wavyProgress(c, progress, tr("desktop.transcribeProgress"))
					} else {
						ui.Text(c, detail).FontSize(12).TextColor(pal.textVar)
					}
				})
			})
			if open != nil {
				item.OnClick(open)
			}
		}
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Gap(4).Children(func() {
				for id, run := range app.running {
					if app.queueHas(id) {
						continue
					}
					project := run.job.Project
					row("run-"+id, run.name, "", run.job.Overall, false, false, func() { app.showProject(project) })
				}
				for _, item := range app.queue {
					progress := -1.0
					if item.job.active() {
						progress = item.job.Overall
					}
					status := statusName(item.status)
					var open func()
					if item.status == "done" && item.projectID != "" {
						id := item.projectID
						open = func() { app.showProject(id) }
					}
					row(fmt.Sprintf("q-%p", item), item.name, status, progress, item.status == "done", item.status == "failed", open)
				}
			})
		})
		if rows == 0 {
			ui.Column(c).Grow(1).Gap(10).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				ui.Icon(c, icons["import"]).Size(32, 32).TextColor(pal.faint)
				ui.Text(c, tr("desktop.noRuns")).TextColor(pal.textVar)
			})
		}
	})
}

func (app *desktopApp) queueHas(jobID string) bool {
	for _, item := range app.queue {
		if item.job != nil && item.job.ID == jobID {
			return true
		}
	}
	return false
}

func (app *desktopApp) showWindow() {
	if app.shell.panel != nil {
		app.shell.panel.Close()
	}
	app.window.Restore()
	app.window.Show()
	app.window.Focus()
}

func (app *desktopApp) showProject(id string) {
	app.showWindow()
	if app.api != nil {
		app.openProject(id, true)
	}
}

// noticeImage is the picture of a system notification: a square in the
// song card's cover colors with a waveform, so it reads as BandScribe's
// without the app's logo.
func noticeImage(ok bool) []byte {
	const size = 128
	dark, _ := targetPalette(true)
	from, to := dark.pc, dark.tc
	if !ok {
		from, to = dark.tc, ui.Hex("#6b2b2b")
	}
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	mix := func(a, b uint8, t float64) uint8 { return uint8(float64(a) + (float64(b)-float64(a))*t) }
	for y := range size {
		for x := range size {
			t := float64(x+y) / (2 * size)
			img.Set(x, y, color.RGBA{mix(from.R, to.R, t), mix(from.G, to.G, t), mix(from.B, to.B, t), 255})
		}
	}
	bar := dark.onPc
	for i := range 15 {
		h := 10 + int(44*math.Abs(math.Sin(float64(i)*0.55)*math.Cos(float64(i)*0.17)))
		x0 := 19 + i*6
		for y := 64 - h/2; y < 64+h/2; y++ {
			for x := x0; x < x0+3; x++ {
				img.Set(x, y, color.RGBA{bar.R, bar.G, bar.B, 255})
			}
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil
	}
	return out.Bytes()
}
