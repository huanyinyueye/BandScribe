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
	batch         bool // the batch queue emptied: name sums it up, the button opens the queue
}

const (
	notificationPrefix = "bandscribe-review:"
	queueNotification  = "bandscribe-queue"
)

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
	for _, item := range app.queue {
		if item.job != nil && item.job.ID == job.ID {
			return // a batch run: the batch announces itself when the queue empties
		}
	}
	ok := job.Status == "done"
	if ok && job.Project == app.projectID() && (app.tab == "import" || app.tab == "score") && app.window.IsFocused() {
		return // the song on screen opens its review by itself
	}
	title, body := "轉譜完成", name+"：點這裡開始審譜"
	if !ok {
		title, body = "轉譜失敗", name+"：點這裡查看原因"
	}
	app.notify(&doneNotice{project: job.Project, name: name, ok: ok, at: time.Now()}, notificationPrefix+job.Project, title, body)
}

// announceBatch tells that the batch queue has nothing left to run, once per batch.
func (app *desktopApp) announceBatch() {
	done, failed := 0, 0
	for _, item := range app.queue {
		if item.announced || !item.finished() {
			continue
		}
		item.announced = true
		switch item.status {
		case "done":
			done++
		case "failed":
			failed++
		}
	}
	if done+failed == 0 {
		return
	}
	summary := fmt.Sprintf("%d 首完成", done)
	if failed > 0 {
		summary += fmt.Sprintf("，%d 首失敗", failed)
	}
	title := "批次轉譜完成"
	if done == 0 {
		title = "批次轉譜失敗"
	}
	app.notify(&doneNotice{name: summary, ok: done > 0, at: time.Now(), batch: true}, queueNotification, title, summary+"：點這裡查看")
}

// notify shows the strip under the page for a while and, when the window is
// not in front, a system notification too.
func (app *desktopApp) notify(notice *doneNotice, id, title, body string) {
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
	app.window.FlashFrame(true)
	image := noticeImage(notice.ok)
	app.background(func() {
		err := mygo.NewNotification(mygo.NotificationOptions{ID: id, Title: title, Body: body, Image: image}).ShowContext(app.ctx)
		if err != nil {
			log.Printf("Show notification: %v", err)
		}
	})
}

// openNotified answers a click on a notification of announce.
func (app *desktopApp) openNotified(id string) {
	project, found := strings.CutPrefix(id, notificationPrefix)
	if (!found && id != queueNotification) || app.api == nil {
		return
	}
	app.update(func() {
		app.window.Restore()
		app.window.Focus()
		app.notice = nil
		if found {
			app.openProject(project, true)
		} else {
			app.navigate("queue")
		}
	})
}

// noticeView is the card that springs up in the corner when a run ends: a
// burst that pops in with a check drawing itself, the song, and the way into
// its review.
func (app *desktopApp) noticeView(c *ui.Context) {
	notice := app.notice
	if notice == nil {
		return
	}
	theme := c.Theme()
	age := float32(time.Since(notice.at).Seconds())
	if age < 1.4 {
		c.After(16 * time.Millisecond)
	}
	ease := func(t float32) float32 {
		t = max(0, min(1, t))
		return 1 - float32(math.Pow(float64(1-t), 3))
	}
	// A spring that overshoots a little, for the card and the burst.
	spring := func(t float32) float32 {
		t = max(0, min(1, t))
		return 1 - float32(math.Exp(-6*float64(t))*math.Cos(9*float64(t)))
	}
	slide := spring(age / 0.55)
	color := pal.ok
	if !notice.ok {
		color = pal.err
	}
	box := ui.Row(c.Key("notice")).Width(400).Padding(16).Gap(14).Radius(24).
		Background(pal.s3).Shadow(0, 14, 36, 0, ui.RGBA(0, 0, 0, 0.35)).AlignItems(ui.Center).
		Opacity(ease(age/0.25)).Translate(0, 36*(1-slide))
	if isPanel(app.tab) {
		// A WebView covers anything drawn over it: the card sits under it.
		box.AlignSelf(ui.End).Margin(10, 24, 16, 0)
	} else {
		box.Absolute().Right(24).Bottom(24)
	}
	box.Children(func() {
		pop, drawn := spring((age-0.1)/0.6), ease((age-0.45)/0.35)
		ui.Box(c).Size(52, 52).Draw(func(p *ui.Painter, r ui.Rect) {
			cx, cy, size := r.X+r.W/2, r.Y+r.H/2, r.W*pop
			p.FillPath(loaderPath(ui.Rect{X: cx - size/2, Y: cy - size/2, W: size, H: size}, 0), color)
			mark := &ui.Path{}
			if notice.ok {
				mark.MoveTo(cx-9, cy+1).LineTo(cx-3, cy+7).LineTo(cx+10, cy-7)
			} else {
				mark.MoveTo(cx, cy-9).LineTo(cx, cy+2).MoveTo(cx, cy+8).LineTo(cx, cy+8.5)
			}
			if drawn > 0 {
				p.StrokePath(mark.Trim(0, drawn), 3.2, pal.bg)
			}
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			title := "轉譜完成"
			switch {
			case notice.batch && notice.ok:
				title = "批次轉譜完成"
			case notice.batch:
				title = "批次轉譜失敗"
			case !notice.ok:
				title = "轉譜失敗"
			}
			ui.Text(c, title).FontSize(15).FontWeight(600)
			ui.Text(c, notice.name).FontSize(12.5).TextColor(theme.TextMuted).TruncateMiddle()
		})
		label, icon := "開始審譜", "score"
		if !notice.ok || notice.batch {
			label, icon = "查看", "open"
		}
		actionButton(c, icon, label, notice.ok && !notice.batch, app.busy, func() {
			app.notice = nil
			if notice.batch {
				app.navigate("queue")
			} else {
				app.openProject(notice.project, true)
			}
		})
		iconButton(c, "close", "關閉通知", false, func() { app.notice = nil })
	})
}

var arcs = map[string]*ui.SVG{}

// ringSVG draws a progress circle of the given stroke width on a 100-unit
// box, optionally over a faint full track.
func ringSVG(percent int, color string, width float64, track bool) *ui.SVG {
	key := fmt.Sprintf("%d|%s|%g|%t|%s", percent, color, width, track, pal.trackHex)
	if svg, ok := arcs[key]; ok {
		return svg
	}
	r := 50 - width/2 - 1
	body := ""
	if track {
		body = fmt.Sprintf(`<circle cx="50" cy="50" r="%g" stroke="%s"/>`, r, pal.trackHex)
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

// errorView is the card that floats at the bottom of the page while app.err
// is set, in place of a red bar across the top; it stays until closed.
func (app *desktopApp) errorView(c *ui.Context) {
	if app.err == "" {
		return
	}
	box := ui.Row(c.Key("error")).MaxWidth(640).Padding(10, 10, 10, 14).Gap(12).Radius(20).
		Background(pal.s3).Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.32)).AlignItems(ui.Center).Label(app.err)
	if isPanel(app.tab) {
		box.AlignSelf(ui.Center).Margin(10, 24, 10, 24)
	} else {
		box.Absolute().Left(36).Right(36).Bottom(110)
	}
	box.Children(func() {
		ui.Row(c).Size(36, 36).Radius(12).Background(pal.err.Alpha(0.2)).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			ui.Icon(c, icons["warn"]).Size(20, 20).TextColor(pal.err)
		})
		ui.Text(c, app.err).FontSize(13).Grow(1).MinWidth(0)
		iconButton(c, "close", "關閉訊息", false, func() { app.err = "" })
	})
}
