package main

import (
	"cmp"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Our own dialog, in place of the system's message box: a card in a flyout
// window over the middle of the app's window. A flyout is a window of its
// own, so the card shows over the review's WebView too.

type dialogAction struct {
	icon, label string
	kind        int // buttonFilled, buttonTonal, buttonText…
	danger      bool
}

type dialogSpec struct {
	icon, title, body string
	danger            bool
	height            int            // 0 = 250
	actions           []dialogAction // the last is the main one; Escape picks the first when there are several
	checks            []dialogCheck  // checkboxes under the body, read after ask returns
}

// dialogCheck is one checkbox of a dialog with its explanation.
type dialogCheck struct {
	label, hint string
	value       *bool
}

// ask shows the dialog and waits for a choice: the index of the action
// chosen, or -1 when the dialog closed without one. It blocks, so it runs
// off the main goroutine, as the draft checks do.
func (app *desktopApp) ask(spec dialogSpec) int {
	result := make(chan int, 1)
	mygo.RunOnMain(func() {
		if app.ctx.Err() != nil {
			result <- -1
			return
		}
		var (
			once   sync.Once
			flyout *mygo.Window
		)
		// Closing the flyout calls OnClosed, which chooses again: close it
		// outside the Once, or the second choice waits on the first forever.
		choose := func(index int) {
			first := false
			once.Do(func() {
				result <- index
				first = true
			})
			if first && index >= 0 && flyout != nil {
				flyout.Close()
			}
		}
		const width = 440
		height := cmp.Or(spec.height, 250)
		w, h := app.window.ContentSize()
		flyout = mygo.NewFlyout(mygo.FlyoutOptions{
			Parent: app.window, Anchor: mygo.Rectangle{X: w / 2, Y: max(0, h/2-height/2)}, Placement: mygo.PlacementBottom,
			Width: width, Height: height, Focusable: true, Shadow: true, CornerRadius: 28,
			Content: ui.View(func(c *ui.Context) { dialogView(c, spec, choose) }),
		})
		flyout.OnClosed(func() { choose(-1) })
	})
	select {
	case index := <-result:
		return index
	case <-app.ctx.Done():
		return -1
	}
}

func dialogView(c *ui.Context, spec dialogSpec, choose func(int)) {
	c.SetTheme(styleTheme(c, c.Theme().Dark))
	ui.Column(c).Fill().Padding(24).Gap(10).Background(pal.s3).Children(func() {
		bg, fg := pal.pc, pal.onPc
		if spec.danger {
			bg, fg = pal.err.Alpha(0.2), pal.err
		}
		ui.Row(c).Size(44, 44).Radius(14).Background(bg).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			ui.Icon(c, icons[spec.icon]).Size(24, 24).TextColor(fg)
		})
		ui.Text(c, spec.title).FontSize(20).FontWeight(600).Margin(4, 0, 0, 0)
		if spec.body != "" {
			ui.Text(c, spec.body).FontSize(13.5).TextColor(pal.textVar)
		}
		for _, check := range spec.checks {
			ui.Column(c.Key("check-"+check.label)).Gap(2).Margin(6, 0, 0, 0).Children(func() {
				ui.Checkbox(c, check.value, check.label)
				if check.hint != "" {
					ui.Text(c, check.hint).FontSize(12.5).TextColor(pal.textVar).Margin(0, 0, 0, 28)
				}
			})
		}
		ui.Box(c).Grow(1)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			for index, action := range spec.actions {
				kind := action.kind
				if action.danger {
					kind = buttonDanger
				}
				b := button(c, kind, action.icon, action.label, false, false, false, func() { choose(index) })
				if index == 0 && len(spec.actions) > 1 { // a lone action is a confirmation: Escape just closes
					b.KeyShortcuts(0, ui.KeyEscape)
				}
			}
		})
	})
}
