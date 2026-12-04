package main

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Style A (docs/plans/2026-12-02-ui-directions-v3.html): tonal cards on a
// near-black (or soft lavender-white) surface, one violet primary, Material 3
// Expressive state layers and shapes. gui/src/shared/styles.css carries the
// same tokens for the WebView pages.
type palette struct {
	bg, s1, s2, s3, s4, line            ui.Color
	text, textVar, faint                ui.Color
	primary, onPrimary, pc, onPc        ui.Color
	sc, onSc, tc, onTc                  ui.Color
	ok, warn, err                       ui.Color
	paperInk                            ui.Color // the primary at tone 40, for marks on the white score
	primaryHex, trackHex, okHex, errHex string
}

// pal is the palette of the frame being built; view picks it from the
// system appearance (or the user's choice, mygo.Theme.SetSource).
var pal palette

// The names the views use, kept in step with pal.
var (
	colorLine, colorBone, colorFaint, colorAccent, colorDone, colorHover, colorAccentSoft ui.Color
)

func init() { applyPalette(true) }

// The color scheme the user picked (scheme_windows.go), and the switch to it
// in progress: a palette fades for paletteFade from the one shown before.
var (
	schemeID    = "violet"
	schemes     = map[string]palette{}
	shownKey    string
	fadeFrom    palette
	fadeAt      time.Time
	paletteFade = 360 * time.Millisecond
)

func targetPalette(dark bool) (palette, string) {
	key := fmt.Sprintf("%s|%t", schemeID, dark)
	target, ok := schemes[key]
	if !ok {
		target = schemeFor(schemeID, dark)
		schemes[key] = target
	}
	return target, key
}

// applyPalette sets pal for this frame and reports whether a fade is still
// running, in which case the view asks for the next frame.
func applyPalette(dark bool) bool {
	target, key := targetPalette(dark)
	if shownKey != "" && key != shownKey {
		fadeFrom, fadeAt = pal, time.Now()
	}
	shownKey = key
	pal = target
	fading := false
	if t := float32(time.Since(fadeAt)) / float32(paletteFade); t < 1 {
		t = 1 - (1-t)*(1-t)*(1-t)
		pal, fading = mixPalette(fadeFrom, target, t), true
	}
	colorLine, colorBone, colorFaint = pal.line, pal.s2, pal.faint
	colorAccent, colorDone = pal.primary, pal.ok
	colorHover, colorAccentSoft = pal.text.Alpha(0.08), pal.sc
	return fading
}

func styleTheme(c *ui.Context, dark bool) *ui.Theme {
	if applyPalette(dark) {
		c.After(16 * time.Millisecond)
	}
	theme := ui.LightTheme()
	if dark {
		theme = ui.DarkTheme()
	}
	theme.Background = pal.bg
	theme.Surface = pal.s3
	theme.SurfaceHover = pal.s4
	theme.SurfacePressed = pal.s4.Mix(pal.text, 0.08)
	theme.Border = pal.line
	theme.Text = pal.text
	theme.TextMuted = pal.textVar
	theme.Accent = pal.primary
	theme.AccentHover = pal.primary.Mix(pal.onPrimary, 0.08)
	theme.AccentPressed = pal.primary.Mix(pal.onPrimary, 0.12)
	theme.AccentText = pal.onPrimary
	theme.InactiveAccent = pal.primary
	theme.Danger = pal.err
	theme.Warning = pal.warn
	theme.Success = pal.ok
	theme.Selection = pal.primary.Alpha(0.35)
	theme.Focus = pal.primary.Alpha(0.7)
	theme.Inverse = pal.text
	theme.InverseText = pal.bg
	theme.Radius = 12
	return theme
}

// icon builds a 24 px stroke icon from path data.
func icon(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" ` +
		`stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">` + body + `</svg>`))
}

var icons = map[string]*ui.SVG{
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
	"play":      ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor"><path d="M8 5.5v13c0 .6.6.9 1.1.6l10-6.5a.7.7 0 0 0 0-1.2l-10-6.5C8.6 4.6 8 4.9 8 5.5z"/></svg>`)),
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
	"minus":     icon(`<path d="M5 12h14"/>`),
	"theme":     icon(`<circle cx="12" cy="12" r="8"/><path d="M12 4a8 8 0 0 0 0 16z" fill="currentColor"/>`),
	"system":    icon(`<rect x="3" y="4" width="18" height="12" rx="2"/><path d="M8 20h8M12 16v4"/>`),
	"sun":       icon(`<circle cx="12" cy="12" r="4"/><path d="M12 2.5v2M12 19.5v2M2.5 12h2M19.5 12h2M5.3 5.3l1.4 1.4M17.3 17.3l1.4 1.4M5.3 18.7l1.4-1.4M17.3 6.7l1.4-1.4"/>`),
	"moon":      icon(`<path d="M20 14.5A8 8 0 0 1 9.5 4a8 8 0 1 0 10.5 10.5z"/>`),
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

// pressRadius is a button's corner while pressed: Material 3 Expressive
// squares a round button under the finger and springs it back.
func pressRadius(button ui.Element, round, pressed float32, disabled bool) float32 {
	target := round
	if button.Pressed() && !disabled {
		target = pressed
	}
	return button.AnimateTo("radius", target, ui.Animation{Spring: ui.SpringOptions{Duration: 320 * time.Millisecond, Bounce: 0.35}})
}

// iconButton is a round 40 px button showing an icon; its words are a
// tooltip and the accessible label. Hover lays an 8% state layer on it, and
// a press squares it.
func iconButton(c *ui.Context, name, tip string, disabled bool, onClick func()) ui.Element {
	button := ui.ButtonBase(c.Key("ib-"+name+tip)).Size(40, 40).Label(tip).Tooltip(tip).Disabled(disabled)
	button.Radius(pressRadius(button, 20, 12, disabled))
	color := pal.textVar
	switch {
	case disabled:
		color = pal.text.Alpha(0.38)
	case button.Pressed():
		button.Background(pal.text.Alpha(0.12))
		color = pal.text
	case button.Hovered():
		button.Background(pal.text.Alpha(0.08))
		color = pal.text
	}
	button.Children(func() { ui.Icon(c, icons[name]).Size(22, 22).TextColor(color) })
	return button.OnClick(onClick)
}

// toggleButton is an icon button that stays chosen: a primary-container
// rounded square when on, a circle when off.
func toggleButton(c *ui.Context, name, tip string, on, disabled bool, onClick func()) ui.Element {
	button := ui.ButtonBase(c.Key("tg-"+name+tip)).Size(44, 40).Label(tip).Tooltip(tip).Disabled(disabled)
	if on {
		button.Description(tr("desktop.selected"))
	}
	target := float32(20)
	if on {
		target = 12
	}
	button.Radius(button.AnimateTo("radius", target, ui.Animation{Spring: ui.SpringOptions{Duration: 320 * time.Millisecond, Bounce: 0.35}}))
	color := pal.textVar
	switch {
	case on && disabled:
		button.Background(pal.text.Alpha(0.10))
		color = pal.text.Alpha(0.38)
	case disabled:
		color = pal.text.Alpha(0.38)
	case on:
		button.Background(pal.pc)
		color = pal.onPc
	case button.Pressed():
		button.Background(pal.text.Alpha(0.12))
	case button.Hovered():
		button.Background(pal.text.Alpha(0.08))
		color = pal.text
	}
	button.Children(func() { ui.Icon(c, icons[name]).Size(22, 22).TextColor(color) })
	return button.OnClick(onClick)
}

// Button kinds of the component system.
const (
	buttonFilled = iota
	buttonTonal
	buttonOutlined
	buttonText
	buttonDanger // filled in the error color, for what throws work away
)

// button is the text button of the component system: a pill led by an
// icon. Large ones (56 px) are a page's main action. Disabled ones keep
// their shape on a 10% gray with 38% text; loading ones show the shape
// loader in place of the icon.
func button(c *ui.Context, kind int, name, label string, large, disabled, loading bool, onClick func()) ui.Element {
	height, pad, gap, iconSize, font := float32(40), float32(20), float32(8), float32(20), float32(14)
	if large {
		height, pad, gap, iconSize, font = 56, 28, 10, 24, 16
	}
	b := ui.ButtonBase(c.Key("btn-"+label)).Height(height).Padding(0, pad, 0, pad-4).Gap(gap).
		Label(label).Disabled(disabled || loading)
	b.Radius(pressRadius(b, height/2, height/5, disabled || loading))
	fg, bg := pal.onPrimary, pal.primary
	switch kind {
	case buttonTonal:
		fg, bg = pal.onSc, pal.sc
	case buttonOutlined:
		fg, bg = pal.textVar, ui.Color{}
		b.Border(1, pal.line)
	case buttonText:
		fg, bg = pal.primary, ui.Color{}
		b.Padding(0, 12, 0, 12)
	case buttonDanger:
		fg, bg = pal.bg, pal.err
	}
	switch {
	case disabled:
		fg = pal.text.Alpha(0.38)
		if kind == buttonFilled || kind == buttonTonal || kind == buttonDanger {
			bg = pal.text.Alpha(0.10)
		}
	case b.Pressed():
		bg = fg.Alpha(0.12).Over(orTransparent(bg))
	case b.Hovered():
		bg = fg.Alpha(0.08).Over(orTransparent(bg))
		if kind == buttonFilled {
			b.Shadow(0, 3, 10, 0, pal.primary.Alpha(0.3))
		}
	}
	b.Background(bg)
	b.Children(func() {
		switch {
		case loading:
			shapeLoader(c, iconSize, false, fg)
		case name != "":
			ui.Icon(c, icons[name]).Size(iconSize, iconSize).TextColor(fg)
		}
		ui.Text(c, label).FontSize(font).FontWeight(500).TextColor(fg)
	})
	return b.OnClick(onClick)
}

func orTransparent(c ui.Color) ui.Color {
	if c.A == 0 {
		return pal.bg.Alpha(0)
	}
	return c
}

// actionButton is the usual button: filled when primary, tonal otherwise.
func actionButton(c *ui.Context, name, label string, primary, disabled bool, onClick func()) ui.Element {
	kind := buttonTonal
	if primary {
		kind = buttonFilled
	}
	return button(c, kind, name, label, false, disabled, false, onClick)
}

// card is the container of the component system: a tonal surface with large
// rounded corners.
func card(c *ui.Context) ui.Element {
	return ui.Column(c).Background(pal.s2).Radius(24).Padding(20).Gap(14)
}

// hint is a small info icon whose sentence shows on hover, in place of a
// paragraph of explanation.
func hint(c *ui.Context, text string) {
	ui.Icon(c, icons["info"]).Size(16, 16).TextColor(colorFaint).Tooltip(text).Label(text)
}

func init() {
	icons["link"] = icon(`<path d="M14 4h6v6M20 4l-9 9M18 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h5"/>`)
	icons["expand"] = icon(`<path d="M6 9l6 6 6-6"/>`)
}

// disclosure is a section title that folds its body away; it reports
// whether the body shows.
func disclosure(c *ui.Context, key, title string, open *bool) bool {
	row := ui.ButtonBase(c.Key("disc-"+key)).Radius(12).Padding(4, 8, 4, 0).Gap(8).AlignItems(ui.Center).Justify(ui.Start).Label(title)
	if row.Hovered() {
		row.Background(pal.text.Alpha(0.06))
	}
	row.Children(func() {
		subheading(c, title)
		name := "open"
		if *open {
			name = "expand"
		}
		ui.Icon(c, icons[name]).Size(18, 18).TextColor(colorFaint)
	}).OnClick(func() { *open = !*open })
	return *open
}

// The shape loader morphs through Material 3 Expressive's shapes while it
// turns, in place of a spinner. Each shape is a radius per angle, so any
// two morph by mixing their radii.
const shapeSamples = 96

var loaderShapes = func() [][]float32 {
	polar := []func(t float64) float64{
		func(t float64) float64 { return 1 + 0.13*math.Cos(10*t) }, // soft burst
		func(t float64) float64 { return 1 + 0.08*math.Cos(9*t) },  // cookie
		func(t float64) float64 { // pentagon
			k := math.Pi / 5
			a := math.Mod(math.Mod(t, 2*k)+2*k, 2*k) - k
			return 0.86/math.Cos(a)*0.93 + 0.07
		},
		func(t float64) float64 { return 1 / math.Hypot(math.Cos(t), math.Sin(t)/0.62) }, // pill
		func(t float64) float64 { return 1 + 0.07*math.Cos(8*t) },                        // sunny
		func(t float64) float64 { return 1 + 0.12*math.Cos(4*t) },                        // four-leaf cookie
		func(t float64) float64 { return 1 / math.Hypot(math.Cos(t)/0.78, math.Sin(t)) }, // oval
	}
	shapes := make([][]float32, len(polar))
	for i, f := range polar {
		radii, top := make([]float32, shapeSamples), 0.0
		for j := range radii {
			v := f(2 * math.Pi * float64(j) / shapeSamples)
			radii[j], top = float32(v), max(top, v)
		}
		for j := range radii {
			radii[j] /= float32(top)
		}
		shapes[i] = radii
	}
	return shapes
}()

// loaderPath is the loader's outline at time t inside a square r.
func loaderPath(r ui.Rect, t float64) *ui.Path {
	seg := t / 0.65
	k := int(seg) % len(loaderShapes)
	f := min(1, (seg-math.Floor(seg))*1.35)
	if f < 0.5 {
		f = 4 * f * f * f
	} else {
		f = 1 - math.Pow(-2*f+2, 3)/2
	}
	a, b := loaderShapes[k], loaderShapes[(k+1)%len(loaderShapes)]
	rot := t*2.2 + f*0.6
	cx, cy, radius := r.X+r.W/2, r.Y+r.H/2, min(r.W, r.H)/2
	path := &ui.Path{}
	for i := range shapeSamples {
		v := float64(a[i] + (b[i]-a[i])*float32(f))
		angle := 2*math.Pi*float64(i)/shapeSamples + rot
		x, y := cx+float32(math.Cos(angle)*v)*radius, cy+float32(math.Sin(angle)*v)*radius
		if i == 0 {
			path.MoveTo(x, y)
		} else {
			path.LineTo(x, y)
		}
	}
	return path.Close()
}

// shapeLoader draws the loader size DIPs wide in color (the primary when
// zero); contained sets it on a primary-container circle.
func shapeLoader(c *ui.Context, size float32, contained bool, color ui.Color) ui.Element {
	c.After(16 * time.Millisecond)
	t := float64(time.Now().UnixMilli()%600000) / 1000
	if color.A == 0 {
		color = pal.primary
	}
	box := ui.Box(c).Size(size, size)
	inset := size * 0.06
	if contained {
		box.Radius(size / 2).Background(pal.pc)
		color, inset = pal.onPc, size*0.2
	}
	return box.Draw(func(p *ui.Painter, r ui.Rect) {
		p.FillPath(loaderPath(ui.Rect{X: r.X + inset, Y: r.Y + inset, W: r.W - 2*inset, H: r.H - 2*inset}, t), color)
	})
}

// loading centers a contained shape loader over a short line saying what loads.
func loading(c *ui.Context, text string) {
	ui.Column(c).Grow(1).Padding(80, 0).Gap(16).AlignItems(ui.Center).Justify(ui.Center).Label(text).Children(func() {
		shapeLoader(c, 64, true, ui.Color{})
		ui.Text(c, text).TextColor(c.Theme().TextMuted).FontSize(13)
	})
}

// wavyProgress is Material 3 Expressive's progress line: the done part
// waves, the rest is a flat track.
func wavyProgress(c *ui.Context, value float64, label string) ui.Element {
	value = max(0, min(1, value))
	c.After(33 * time.Millisecond)
	phase := float64(time.Now().UnixMilli()%100000) / 1000 * 4
	return ui.Box(c).Height(14).Label(label).Draw(func(p *ui.Painter, r ui.Rect) {
		mid := r.Y + r.H/2
		end := r.X + 2 + (r.W-4)*float32(value)
		if end+10 < r.X+r.W-2 {
			track := (&ui.Path{}).MoveTo(min(r.X+r.W-2, end+10), mid).LineTo(r.X+r.W-2, mid)
			p.StrokePath(track, 4, pal.s4)
		}
		if value <= 0 {
			return
		}
		wave := &ui.Path{}
		for x := r.X + 2; x <= end; x += 3 {
			y := mid + float32(math.Sin(float64(x-r.X)/7+phase))*3
			if x == r.X+2 {
				wave.MoveTo(x, y)
			} else {
				wave.LineTo(x, y)
			}
		}
		p.StrokePath(wave, 4, pal.primary)
	})
}

// inlineLoading is the shape loader beside a short line, for a part of a
// page that is still loading.
func inlineLoading(c *ui.Context, text string) {
	ui.Row(c).Gap(14).Padding(10, 4).AlignItems(ui.Center).Label(text).Children(func() {
		shapeLoader(c, 32, true, ui.Color{})
		ui.Text(c, text).TextColor(pal.textVar)
	})
}

// ringProgress is a progress ring size DIPs wide, the done part in the
// primary over a faint track.
func ringProgress(c *ui.Context, value float64, size float32) ui.Element {
	value = max(0, min(1, value))
	return ui.Box(c).Size(size, size).Draw(func(p *ui.Painter, r ui.Rect) {
		cx, cy, radius := r.X+r.W/2, r.Y+r.H/2, r.W/2-2.5
		p.StrokePath((&ui.Path{}).Circle(cx, cy, radius), 3, pal.s4)
		if value <= 0 {
			return
		}
		arc := &ui.Path{}
		steps := max(2, int(72*value))
		for i := 0; i <= steps; i++ {
			angle := -math.Pi/2 + 2*math.Pi*value*float64(i)/float64(steps)
			x, y := cx+radius*float32(math.Cos(angle)), cy+radius*float32(math.Sin(angle))
			if i == 0 {
				arc.MoveTo(x, y)
			} else {
				arc.LineTo(x, y)
			}
		}
		p.StrokePath(arc, 3, pal.primary)
	})
}

// art is a list row's 48 px rounded square with an icon, tinted primary for
// the selected row and tertiary otherwise.
func art(c *ui.Context, name string, size float32, primary bool) {
	bg, fg := pal.tc, pal.onTc
	if primary {
		bg, fg = pal.pc, pal.onPc
	}
	ui.Row(c).Size(size, size).Radius(size / 4).Background(bg).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
		ui.Icon(c, icons[name]).Size(size*0.46, size*0.46).TextColor(fg)
	})
}

func hexOf(c ui.Color) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

// The appearance the user picked, light, dark or the system's, and the color
// scheme are kept next to the app's other data and applied before the first
// window opens. An older file holds the mode alone.
type appearance struct {
	Mode   mygo.ThemeSource `json:"mode"`
	Scheme string           `json:"scheme"`
}

func appearanceFile() string {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "appearance")
}

func saveAppearance() {
	file := appearanceFile()
	if file == "" {
		return
	}
	data, _ := json.Marshal(appearance{Mode: mygo.Theme.Source(), Scheme: schemeID})
	if err := os.WriteFile(file, data, 0o644); err != nil {
		log.Printf("Save appearance: %v", err)
	}
}

func loadAppearance() {
	file := appearanceFile()
	if file == "" {
		return
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return
	}
	var saved appearance
	if json.Unmarshal(data, &saved) != nil {
		saved.Mode = mygo.ThemeSource(strings.TrimSpace(string(data)))
	}
	switch saved.Mode {
	case mygo.ThemeLight, mygo.ThemeDark, mygo.ThemeSystem:
		mygo.Theme.SetSource(saved.Mode)
	}
	if saved.Scheme != "" {
		schemeID = seedByID(saved.Scheme).ID
	}
}

// iconOption is one choice of an iconChoice: its value, icon and the words
// that show on hover.
type iconOption struct{ value, icon, tip string }

// iconChoice is a row of toggle buttons in a tonal container, one chosen.
func iconChoice(c *ui.Context, key string, options []iconOption, value string, disabled bool, change func(string)) ui.Element {
	return ui.Row(c.Key("choice-" + key)).Gap(2).Padding(4).Radius(24).Background(pal.s3).AlignItems(ui.Center).Children(func() {
		for _, option := range options {
			toggleButton(c, option.icon, option.tip, option.value == value, disabled, func() {
				if option.value != value {
					change(option.value)
				}
			})
		}
	})
}

// switchControl is Material 3's switch: a pill track whose thumb grows and
// slides across with a check when on.
func switchControl(c *ui.Context, key string, on *bool, label string, disabled bool, change func()) ui.Element {
	sw := ui.ButtonBase(c.Key("sw-"+key)).Size(52, 32).Radius(16).Label(label).Disabled(disabled)
	if *on {
		sw.Description(tr("desktop.on"))
	} else {
		sw.Description(tr("desktop.off"))
	}
	spring := ui.Animation{Spring: ui.SpringOptions{Duration: 300 * time.Millisecond, Bounce: 0.3}}
	position := sw.AnimateTo("on", map[bool]float32{true: 1}[*on], spring)
	pressed := sw.AnimateTo("press", map[bool]float32{true: 1}[sw.Pressed() && !disabled], spring)
	track, thumb, border := pal.s4, pal.faint, pal.faint
	if *on {
		track, thumb, border = pal.primary, pal.onPrimary, pal.primary
	}
	if disabled {
		track, thumb, border = track.Alpha(0.38), thumb.Alpha(0.38), border.Alpha(0.38)
	}
	sw.Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(r, border, 16)
		p.Fill(ui.Rect{X: r.X + 2, Y: r.Y + 2, W: r.W - 4, H: r.H - 4}, track, 14)
		size := 16 + 8*position + 4*pressed
		x := r.X + 16 + (r.W-32)*position - size/2
		y := r.Y + r.H/2 - size/2
		p.Fill(ui.Rect{X: x, Y: y, W: size, H: size}, thumb, size/2)
		if position > 0.6 && !disabled {
			cx, cy := x+size/2, y+size/2
			check := (&ui.Path{}).MoveTo(cx-4.5, cy).LineTo(cx-1.5, cy+3).LineTo(cx+4.5, cy-3.5)
			p.StrokePath(check, 2, pal.primary.Alpha((position-0.6)/0.4))
		}
	})
	return sw.OnClick(func() {
		*on = !*on
		change()
	})
}

// stepper is a value between minus and plus icon buttons, shown as text.
func stepper(c *ui.Context, key, label string, value int, text string, low, high int, disabled bool, change func(int)) ui.Element {
	return ui.Row(c.Key("step-" + key)).Gap(2).Padding(4).Radius(24).Background(pal.s3).AlignItems(ui.Center).Label(label).Children(func() {
		iconButton(c, "minus", tr("desktop.decrease", "name", label), disabled || value <= low, func() { change(value - 1) })
		ui.Text(c, text).FontSize(16).FontWeight(600).Width(44).TextAlign(ui.Center)
		iconButton(c, "add", tr("desktop.increase", "name", label), disabled || value >= high, func() { change(value + 1) })
	})
}
