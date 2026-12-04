package main

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/ui"
)

// Color schemes: each is a seed color turned into Material 3 tonal
// palettes (primary, secondary, tertiary, neutral, neutral variant), and
// those into the roles the views use, one set for dark and one for light.
// Tones are CIE L* (0 black, 100 white), as Material's tones are; hue and
// chroma are CIE LCh(ab), and a tone's chroma shrinks until it fits sRGB.
// docs/plans/2026-12-02-ui-directions-v3.html runs the same steps in JS.

type seedScheme struct {
	ID, NameKey string // NameKey is the dictionary key of the name
	Seed        string
}

var seedSchemes = []seedScheme{
	{"violet", "desktop.colorViolet", "#6750a4"},
	{"blue", "desktop.colorBlue", "#2f6fdf"},
	{"teal", "desktop.colorTeal", "#00838f"},
	{"green", "desktop.colorGreen", "#3a8f4c"},
	{"orange", "desktop.colorOrange", "#e8710a"},
	{"red", "desktop.colorRed", "#c62828"},
	{"pink", "desktop.colorPink", "#c2477e"},
	{"gray", "desktop.colorGray", "#6f7378"},
}

func seedByID(id string) seedScheme {
	for _, seed := range seedSchemes {
		if seed.ID == id {
			return seed
		}
	}
	return seedSchemes[0]
}

// tonal is one hue and chroma at every tone.
type tonal struct{ hue, chroma float64 }

func (t tonal) tone(tone float64) ui.Color {
	if tone >= 100 {
		return ui.Hex("#ffffff")
	}
	if tone <= 0 {
		return ui.Hex("#000000")
	}
	h := t.hue * math.Pi / 180
	for c := t.chroma; ; c -= 0.5 {
		if c < 0 {
			c = 0
		}
		r, g, b, ok := labToSRGB(tone, c*math.Cos(h), c*math.Sin(h))
		if ok || c == 0 {
			return ui.Color{R: r, G: g, B: b, A: 255}
		}
	}
}

func schemeFor(id string, dark bool) palette {
	seed := ui.Hex(seedByID(id).Seed)
	_, chroma, hue := srgbToLCh(seed)
	p := tonal{hue, max(chroma, 42)}
	s := tonal{hue, 14}
	t := tonal{math.Mod(hue+60, 360), 26}
	n := tonal{hue, 4}
	nv := tonal{hue, 8}
	if chroma < 12 { // a gray seed stays gray
		p, s, t, n, nv = tonal{hue, chroma}, tonal{hue, 4}, tonal{math.Mod(hue+60, 360), 8}, tonal{hue, 1.5}, tonal{hue, 3}
	}
	var out palette
	if dark {
		out = palette{
			bg: n.tone(6), s1: n.tone(10), s2: n.tone(12), s3: n.tone(17), s4: n.tone(22), line: nv.tone(30),
			text: n.tone(90), textVar: nv.tone(80), faint: nv.tone(60),
			primary: p.tone(80), onPrimary: p.tone(20), pc: p.tone(30), onPc: p.tone(90),
			sc: s.tone(30), onSc: s.tone(90), tc: t.tone(30), onTc: t.tone(90),
			ok: ui.Hex("#8fdc9a"), warn: ui.Hex("#ffb870"), err: ui.Hex("#ffb4ab"),
		}
	} else {
		out = palette{
			bg: n.tone(98), s1: n.tone(96), s2: n.tone(94), s3: n.tone(92), s4: n.tone(90), line: nv.tone(80),
			text: n.tone(10), textVar: nv.tone(30), faint: nv.tone(50),
			primary: p.tone(40), onPrimary: p.tone(100), pc: p.tone(90), onPc: p.tone(10),
			sc: s.tone(90), onSc: s.tone(10), tc: t.tone(90), onTc: t.tone(10),
			ok: ui.Hex("#2e7d32"), warn: ui.Hex("#b26a00"), err: ui.Hex("#ba1a1a"),
		}
	}
	out.paperInk = p.tone(40)
	out.primaryHex, out.trackHex, out.okHex, out.errHex = hexOf(out.primary), hexOf(out.s4), hexOf(out.ok), hexOf(out.err)
	return out
}

// cssVars are the WebView's tokens (gui/src/shared/styles.css) for a palette.
func (p palette) cssVars() map[string]string {
	return map[string]string{
		"--surface": hexOf(p.bg), "--s1": hexOf(p.s1), "--s2": hexOf(p.s2), "--s3": hexOf(p.s3), "--s4": hexOf(p.s4),
		"--on-surface": hexOf(p.text), "--on-var": hexOf(p.textVar), "--faint": hexOf(p.faint),
		"--line": hexOf(p.line), "--line-2": hexOf(p.line.Mix(p.textVar, 0.18)),
		"--primary": hexOf(p.primary), "--on-primary": hexOf(p.onPrimary), "--pc": hexOf(p.pc), "--on-pc": hexOf(p.onPc),
		"--sc": hexOf(p.sc), "--on-sc": hexOf(p.onSc), "--tc": hexOf(p.tc), "--on-tc": hexOf(p.onTc),
		"--accent-hover": hexOf(p.primary.Mix(p.onPrimary, 0.12)),
		"--hover":        fmt.Sprintf("rgba(%d, %d, %d, 0.08)", p.text.R, p.text.G, p.text.B),
		"--warn":         hexOf(p.warn), "--bad": hexOf(p.err), "--good": hexOf(p.ok), "--low": hexOf(p.warn),
		"--paper-ink": hexOf(p.paperInk), "--wave": hexOf(p.s4.Mix(p.textVar, 0.25)), "--paper": map[bool]string{true: "#f3f1ec", false: "#ffffff"}[p.bg.R < 128],
	}
}

// mixPalette is a palette part way from a to b, for the switch between
// schemes to fade rather than jump.
func mixPalette(a, b palette, f float32) palette {
	m := func(x, y ui.Color) ui.Color { return x.MixOklab(y, f) }
	out := palette{
		bg: m(a.bg, b.bg), s1: m(a.s1, b.s1), s2: m(a.s2, b.s2), s3: m(a.s3, b.s3), s4: m(a.s4, b.s4), line: m(a.line, b.line),
		text: m(a.text, b.text), textVar: m(a.textVar, b.textVar), faint: m(a.faint, b.faint),
		primary: m(a.primary, b.primary), onPrimary: m(a.onPrimary, b.onPrimary), pc: m(a.pc, b.pc), onPc: m(a.onPc, b.onPc),
		sc: m(a.sc, b.sc), onSc: m(a.onSc, b.onSc), tc: m(a.tc, b.tc), onTc: m(a.onTc, b.onTc),
		ok: m(a.ok, b.ok), warn: m(a.warn, b.warn), err: m(a.err, b.err), paperInk: m(a.paperInk, b.paperInk),
	}
	out.primaryHex, out.trackHex, out.okHex, out.errHex = b.primaryHex, b.trackHex, b.okHex, b.errHex
	return out
}

// ---- CIE Lab ⇄ sRGB (D65) ----

func srgbToLinear(v float64) float64 {
	if v <= 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

func linearToSRGB(v float64) float64 {
	if v <= 0.0031308 {
		return 12.92 * v
	}
	return 1.055*math.Pow(v, 1/2.4) - 0.055
}

const refX, refY, refZ = 0.95047, 1.0, 1.08883

func labF(t float64) float64 {
	if t > 216.0/24389 {
		return math.Cbrt(t)
	}
	return (24389.0/27*t + 16) / 116
}

func labFInv(t float64) float64 {
	if t*t*t > 216.0/24389 {
		return t * t * t
	}
	return (116*t - 16) / (24389.0 / 27)
}

func srgbToLCh(c ui.Color) (l, chroma, hue float64) {
	r, g, b := srgbToLinear(float64(c.R)/255), srgbToLinear(float64(c.G)/255), srgbToLinear(float64(c.B)/255)
	x := (0.4124*r + 0.3576*g + 0.1805*b) / refX
	y := (0.2126*r + 0.7152*g + 0.0722*b) / refY
	z := (0.0193*r + 0.1192*g + 0.9505*b) / refZ
	fx, fy, fz := labF(x), labF(y), labF(z)
	l, a, bb := 116*fy-16, 500*(fx-fy), 200*(fy-fz)
	hue = math.Atan2(bb, a) * 180 / math.Pi
	if hue < 0 {
		hue += 360
	}
	return l, math.Hypot(a, bb), hue
}

func labToSRGB(l, a, b float64) (uint8, uint8, uint8, bool) {
	fy := (l + 16) / 116
	fx, fz := fy+a/500, fy-b/200
	x, y, z := labFInv(fx)*refX, labFInv(fy)*refY, labFInv(fz)*refZ
	lin := [3]float64{
		3.2406*x - 1.5372*y - 0.4986*z,
		-0.9689*x + 1.8758*y + 0.0415*z,
		0.0557*x - 0.2040*y + 1.0570*z,
	}
	var out [3]uint8
	ok := true
	for i, v := range lin {
		if v < -0.0005 || v > 1.0005 {
			ok = false
		}
		s := linearToSRGB(min(1, max(0, v)))
		out[i] = uint8(math.Round(s * 255))
	}
	return out[0], out[1], out[2], ok
}
