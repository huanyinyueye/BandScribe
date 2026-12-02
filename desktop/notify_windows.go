package main

import (
	"fmt"
	"log"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Transcriptions are followed here apart from the song on screen, so a run
// keeps its progress ring and still announces itself after the user opens
// another song to review.

type runningJob struct {
	job  *desktopJob
	name string
}

type doneNotice struct {
	project, name string
	ok            bool
	at            time.Time
}

const notificationPrefix = "bandscribe-review:"

// track follows job until it ends, then announces it.
func (app *desktopApp) track(job *desktopJob, name string) {
	if !job.active() || app.running[job.ID] != nil {
		return
	}
	if app.running == nil {
		app.running = map[string]*runningJob{}
	}
	entry := &runningJob{job: job, name: name}
	app.running[job.ID] = entry
	app.background(func() {
		app.pollJob(app.ctx, job.ID, func(latest *desktopJob, err error) bool {
			if err != nil || latest == nil {
				return true
			}
			app.update(func() {
				entry.job = latest
				if !latest.active() && app.running[job.ID] == entry {
					delete(app.running, job.ID)
					app.announce(latest, name)
				}
			})
			return true
		})
	})
}

// activeRun is the running transcription the rail shows, if any.
func (app *desktopApp) activeRun() *runningJob {
	var found *runningJob
	for _, entry := range app.running {
		if found == nil || entry.job.Project == app.projectID() {
			found = entry
		}
	}
	return found
}

func (app *desktopApp) announce(job *desktopJob, name string) {
	app.loadRecent()
	if job.Status == "cancelled" {
		return
	}
	ok := job.Status == "done"
	if ok && job.Project == app.projectID() && (app.tab == "import" || app.tab == "score") && app.window.IsFocused() {
		return // the song on screen opens its review by itself
	}
	notice := &doneNotice{project: job.Project, name: name, ok: ok, at: time.Now()}
	app.notice = notice
	app.background(func() {
		select {
		case <-time.After(14 * time.Second):
		case <-app.ctx.Done():
			return
		}
		app.update(func() {
			if app.notice == notice {
				app.notice = nil
			}
		})
	})
	if app.window.IsFocused() {
		return
	}
	title := "轉譜完成"
	if !ok {
		title = "轉譜失敗"
	}
	body := name + "：點這裡開始審譜"
	if !ok {
		body = name + "：點這裡查看原因"
	}
	app.background(func() {
		err := mygo.NewNotification(mygo.NotificationOptions{ID: notificationPrefix + job.Project,
			Title: title, Body: body}).ShowContext(app.ctx)
		if err != nil {
			log.Printf("Show notification: %v", err)
		}
	})
}

// openNotified answers a click on a notification of announce.
func (app *desktopApp) openNotified(id string) {
	project, found := strings.CutPrefix(id, notificationPrefix)
	if !found || app.api == nil {
		return
	}
	app.update(func() {
		app.window.Restore()
		app.window.Focus()
		app.notice = nil
		app.openProject(project, true)
	})
}

// noticeView is the strip that slides up under the page when a run ends:
// a check that draws itself, the song, and the way into its review.
func (app *desktopApp) noticeView(c *ui.Context) {
	notice := app.notice
	if notice == nil {
		return
	}
	theme := c.Theme()
	age := float32(time.Since(notice.at).Seconds())
	if age < 1.2 {
		c.After(16 * time.Millisecond)
	}
	ease := func(t float32) float32 {
		t = max(0, min(1, t))
		return 1 - float32(math.Pow(float64(1-t), 3))
	}
	slide := ease(age / 0.28)
	color, glyph := colorDone, "check"
	if !notice.ok {
		color, glyph = theme.Danger, "warn"
	}
	ui.Column(c.Key("notice")).Height(64 * slide).Opacity(slide).Children(func() {
		ui.Box(c).Height(1).Background(colorLine)
		ui.Row(c).Grow(1).Padding(0, 20, 0, 28).Gap(14).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(34, 34).Children(func() {
				ui.Image(c, arc(int(100*ease((age-0.1)/0.5)), notice.ok)).Size(34, 34).Absolute().Top(0).Left(0)
				pop := ease((age - 0.5) / 0.25)
				size := 18 * pop
				ui.Row(c).Absolute().Top(0).Left(0).Size(34, 34).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
					ui.Icon(c, icons[glyph]).Size(size, size).TextColor(color)
				})
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				title := "轉譜完成"
				if !notice.ok {
					title = "轉譜失敗"
				}
				ui.Text(c, title).FontWeight(600)
				ui.Text(c, notice.name).FontSize(12).TextColor(theme.TextMuted).TruncateMiddle()
			})
			label, icon := "開始審譜", "score"
			if !notice.ok {
				label, icon = "查看", "open"
			}
			actionButton(c, icon, label, notice.ok, app.busy, func() {
				app.notice = nil
				app.openProject(notice.project, true)
			})
			iconButton(c, "close", "關閉通知", false, func() { app.notice = nil })
		})
	})
}

var arcs = map[string]*ui.SVG{}

// arc is the completion circle drawn to percent, green for a finished run
// and red for a failed one.
func arc(percent int, ok bool) *ui.SVG {
	percent = max(0, min(100, percent))
	color := "#5fd08a"
	if !ok {
		color = "#ff6b6b"
	}
	return ringSVG(percent, color, 7, false)
}

// ringSVG draws a progress circle of the given stroke width on a 100-unit
// box, optionally over a faint full track.
func ringSVG(percent int, color string, width float64, track bool) *ui.SVG {
	key := fmt.Sprintf("%d|%s|%g|%t", percent, color, width, track)
	if svg, ok := arcs[key]; ok {
		return svg
	}
	r := 50 - width/2 - 1
	body := ""
	if track {
		body = fmt.Sprintf(`<circle cx="50" cy="50" r="%g" stroke="#1f2226"/>`, r)
	}
	switch {
	case percent >= 100:
		body += fmt.Sprintf(`<circle cx="50" cy="50" r="%g" stroke="%s"/>`, r, color)
	case percent > 0:
		angle := 2 * math.Pi * float64(percent) / 100
		x, y := 50+r*math.Sin(angle), 50-r*math.Cos(angle)
		large := 0
		if percent > 50 {
			large = 1
		}
		body += fmt.Sprintf(`<path d="M50 %g A%g %g 0 %d 1 %.2f %.2f" stroke="%s"/>`, 50-r, r, r, large, x, y, color)
	}
	svg := ui.MustParseSVG([]byte(fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100" fill="none" stroke-width="%g" stroke-linecap="round">`, width) +
		body + `</svg>`))
	arcs[key] = svg
	return svg
}
