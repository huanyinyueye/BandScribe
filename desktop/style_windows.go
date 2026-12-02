package main

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

// Style B (docs/plans/2026-12-01-ui-directions.html): near-black, thin lines
// instead of cards, one blue accent, icons with their words on hover.
var (
	colorLine       = ui.Hex("#1f2226")
	colorBone       = ui.Hex("#17191c")
	colorFaint      = ui.Hex("#55595f")
	colorAccent     = ui.Hex("#4f8bff")
	colorDone       = ui.Hex("#5fd08a")
	colorHover      = ui.Hex("#16181b")
	colorAccentSoft = ui.RGBA(79, 139, 255, 0.14)
)

func styleTheme() *ui.Theme {
	theme := ui.DarkTheme()
	theme.Background = ui.Hex("#0c0d0f")
	theme.Surface = ui.Hex("#16181b")
	theme.SurfaceHover = ui.Hex("#1d2024")
	theme.SurfacePressed = ui.Hex("#24282c")
	theme.Border = ui.Hex("#2a2e33")
	theme.Text = ui.Hex("#ececef")
	theme.TextMuted = ui.Hex("#8d9199")
	theme.Accent = colorAccent
	theme.AccentHover = ui.Hex("#6b9dff")
	theme.AccentPressed = ui.Hex("#3f78e8")
	theme.AccentText = ui.Hex("#ffffff")
	theme.InactiveAccent = colorAccent
	theme.Danger = ui.Hex("#ff6b6b")
	theme.Warning = ui.Hex("#ff9f43")
	theme.Success = colorDone
	theme.Selection = ui.RGBA(79, 139, 255, 0.35)
	theme.Focus = ui.RGBA(79, 139, 255, 0.6)
	theme.Radius = 8
	return theme
}

// icon builds a 24 px stroke icon from path data.
func icon(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" ` +
		`stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">` + body + `</svg>`))
}

var icons = map[string]*ui.SVG{
	"logo":      icon(`<path d="M3 12h1M7 8v8M11 5v14M15 9v6M19 11v2"/>`),
	"import":    icon(`<path d="M9 18V6l10-2v12"/><circle cx="6" cy="18" r="3"/><circle cx="16" cy="16" r="3"/>`),
	"queue":     icon(`<path d="M4 6h12M4 12h12M4 18h8M18 15l3 3-3 3"/>`),
	"convert":   icon(`<path d="M6 3h9l4 4v14H6zM14 3v5h5M9 13h7M9 17h5"/>`),
	"settings":  icon(`<path d="M4 7h10M18 7h2M4 17h4M12 17h8M16 5v4M10 15v4"/>`),
	"progress":  icon(`<path d="M3 12h4l2-5 4 10 2-5h6"/>`),
	"score":     icon(`<path d="M4 20h4L19 9l-4-4L4 16zM13 7l4 4"/>`),
	"split":     icon(`<path d="M12 3v6M12 9l-6 6v6M12 9l6 6v6"/>`),
	"stems":     icon(`<path d="M5 4v16M10 8v8M15 5v14M20 9v6"/>`),
	"export":    icon(`<path d="M12 4v11M7 10l5 5 5-5M5 20h14"/>`),
	"models":    icon(`<path d="M7 7h10v10H7zM10 3v4M14 3v4M10 17v4M14 17v4M3 10h4M3 14h4M17 10h4M17 14h4"/>`),
	"about":     icon(`<circle cx="12" cy="12" r="9"/><path d="M12 11v6M12 7.5v.01"/>`),
	"preview":   icon(`<path d="M8 5v14l11-7z"/>`),
	"close":     icon(`<path d="M6 6l12 12M18 6 6 18"/>`),
	"check":     icon(`<path d="M5 12.5l4.5 4.5L19 7.5"/>`),
	"clock":     icon(`<circle cx="12" cy="12" r="8.5"/><path d="M12 7.5V12l3 2"/>`),
	"folder":    icon(`<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>`),
	"open":      icon(`<path d="M9 6l6 6-6 6"/>`),
	"back":      icon(`<path d="M15 6l-6 6 6 6"/>`),
	"retry":     icon(`<path d="M4 12a8 8 0 1 0 2.3-5.6M4 4v4h4"/>`),
	"add":       icon(`<path d="M12 5v14M5 12h14"/>`),
	"warn":      icon(`<path d="M12 4 2.5 20h19zM12 10v4M12 17v.01"/>`),
	"info":      icon(`<circle cx="12" cy="12" r="9"/><path d="M12 11v6M12 7.5v.01"/>`),
	"analyze":   icon(`<path d="M3 20h18M6 16v-4M10 16V8M14 16v-6M18 16V5"/>`),
	"save":      icon(`<path d="M5 4h11l3 3v13H5zM8 4v5h7M8 20v-6h8v6"/>`),
	"reference": icon(`<path d="M5 4.5A1.5 1.5 0 0 1 6.5 3H19v15H6.5A1.5 1.5 0 0 0 5 19.5zM5 19.5A1.5 1.5 0 0 0 6.5 21H19v-3M9 7h6M9 10.5h4"/>`),
	"swap":      icon(`<path d="M5 8h13l-3-3M19 16H6l3 3"/>`),
	"search":    icon(`<circle cx="11" cy="11" r="6.5"/><path d="M16 16l4.5 4.5"/>`),
	"trash":     icon(`<path d="M4 7h16M10 11v6M14 11v6M6 7l1 13h10l1-13M9 7V4h6v3"/>`),
	// pipeline stages
	"load":       icon(`<path d="M3 12h1M7 8v8M11 5v14M15 9v6M19 11v2"/>`),
	"beats":      icon(`<path d="M8 20 11 4h2l3 16M9.5 13h5M12 8l5-3"/>`),
	"separate":   icon(`<path d="M4 12h6M10 12l6-6h4M10 12l6 6h4M10 12h10"/>`),
	"attribute":  icon(`<circle cx="9" cy="9" r="4"/><path d="M3 20c.8-3 3.2-5 6-5s5.2 2 6 5M17 8h4M17 12h4"/>`),
	"transcribe": icon(`<path d="M12 17V4l6 2"/><circle cx="9" cy="17" r="3"/>`),
	"tab":        icon(`<path d="M4 6h16M4 10h16M4 14h16M4 18h16M9 4v16"/>`),
	"notation":   icon(`<path d="M4 6h16M4 10h16M4 14h16M4 18h16M8 8v8l3-2"/>`),
	"qa":         icon(`<path d="M12 3 5 6v6c0 4 3 7 7 9 4-2 7-5 7-9V6z"/>`),
	"exportfile": icon(`<path d="M6 3h9l4 4v14H6zM14 3v5h5"/>`),
}

// iconButton is a round 36 px button showing an icon; its words are a
// tooltip and the accessible label.
func iconButton(c *ui.Context, name, tip string, disabled bool, onClick func()) ui.Element {
	button := ui.ButtonBase(c.Key("ib-"+name+tip)).Size(36, 36).Radius(18).Label(tip).Tooltip(tip).Disabled(disabled)
	color := c.Theme().TextMuted
	if button.Hovered() && !disabled {
		button.Background(colorHover)
		color = c.Theme().Text
	}
	button.Children(func() { ui.Icon(c, icons[name]).Size(20, 20).TextColor(color) })
	return button.OnClick(onClick)
}

// actionButton is a text button led by an icon; primary fills it with the
// accent.
func actionButton(c *ui.Context, name, label string, primary, disabled bool, onClick func()) ui.Element {
	theme := c.Theme()
	button := ui.ButtonBase(c.Key("ab-"+label)).Height(34).Padding(0, 14, 0, 11).Gap(7).Radius(8).
		Label(label).Disabled(disabled)
	fg, bg := theme.Text, ui.Color{}
	switch {
	case primary:
		fg, bg = theme.AccentText, colorAccent
		if button.Hovered() && !disabled {
			bg = theme.AccentHover
		}
	default:
		button.Border(1, colorLine)
		if button.Hovered() && !disabled {
			bg = colorHover
		}
	}
	button.Background(bg)
	button.Children(func() {
		ui.Icon(c, icons[name]).Size(17, 17).TextColor(fg)
		ui.Text(c, label).TextColor(fg)
	})
	return button.OnClick(onClick)
}

// hint is a small info icon whose sentence shows on hover, in place of a
// paragraph of explanation.
func hint(c *ui.Context, text string) {
	ui.Icon(c, icons["info"]).Size(16, 16).TextColor(colorFaint).Tooltip(text).Label(text)
}

// lubDub is the two-beat pulse scale at time t, a 1.4 s cycle.
func lubDub(t time.Time) float32 {
	phase := float64(t.UnixMilli()%1400) / 1400
	keys := [][2]float64{{0, 1}, {0.10, 1.45}, {0.20, 1.05}, {0.28, 1.3}, {0.40, 1}, {1, 1}}
	for i := 1; i < len(keys); i++ {
		if phase <= keys[i][0] {
			a, b := keys[i-1], keys[i]
			f := (phase - a[0]) / (b[0] - a[0])
			f = 0.5 - 0.5*math.Cos(math.Pi*f)
			return float32(a[1] + (b[1]-a[1])*f)
		}
	}
	return 1
}

// heartbeat is the loading mark: a dot beating twice, then resting.
func heartbeat(c *ui.Context, size float32) {
	c.After(40 * time.Millisecond)
	dot := size * 0.32 * lubDub(time.Now())
	ui.Row(c).Size(size, size).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
		ui.Box(c).Size(dot, dot).Radius(dot / 2).Background(colorAccent)
	})
}

// loading centers a heartbeat over a short line saying what loads.
func loading(c *ui.Context, text string) {
	ui.Column(c).Grow(1).Padding(80, 0).Gap(14).AlignItems(ui.Center).Justify(ui.Center).Label(text).Children(func() {
		heartbeat(c, 44)
		ui.Text(c, text).TextColor(c.Theme().TextMuted).FontSize(13)
	})
}

// bone is one skeleton block, fading in and out with the others.
func bone(c *ui.Context, width, height float32) ui.Element {
	c.After(60 * time.Millisecond)
	phase := float64(time.Now().UnixMilli()%1400) / 1400
	element := ui.Box(c).Height(height).Radius(6).Background(colorBone).
		Opacity(float32(0.55 + 0.45*(0.5-0.5*math.Cos(2*math.Pi*phase))))
	if width > 0 {
		element.Width(width)
	} else {
		element.Grow(1)
	}
	return element
}

// skeletonRows stands in for a list while it loads: an icon square, a
// title line and a shorter detail line per row.
func skeletonRows(c *ui.Context, rows int) {
	ui.Column(c).Gap(4).Label("讀取中").Children(func() {
		for i := range rows {
			ui.Row(c.Key(i)).Gap(12).Padding(10, 8).AlignItems(ui.Center).Children(func() {
				bone(c, 36, 36)
				ui.Column(c).Grow(1).Gap(8).Children(func() {
					bone(c, 0, 12)
					bone(c, 160, 10)
				})
			})
		}
	})
}

var rings = map[int]*ui.SVG{}

// ring is the progress circle at percent, drawn once per whole percent.
func ring(percent int) *ui.SVG {
	percent = max(0, min(100, percent))
	if svg, ok := rings[percent]; ok {
		return svg
	}
	const r, center = 92.0, 100.0
	arc := ""
	if percent >= 100 {
		arc = fmt.Sprintf(`<circle cx="100" cy="100" r="%g" stroke="%s"/>`, r, "#4f8bff")
	} else if percent > 0 {
		angle := 2 * math.Pi * float64(percent) / 100
		x, y := center+r*math.Sin(angle), center-r*math.Cos(angle)
		large := 0
		if percent > 50 {
			large = 1
		}
		arc = fmt.Sprintf(`<path d="M100 %g A%g %g 0 %d 1 %.2f %.2f" stroke="#4f8bff"/>`, center-r, r, r, large, x, y)
	}
	svg := ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 200 200" fill="none" stroke-width="4" stroke-linecap="round">` +
		`<circle cx="100" cy="100" r="92" stroke="#1f2226"/>` + arc + `</svg>`))
	rings[percent] = svg
	return svg
}
