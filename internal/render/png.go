// Package render draws a bar range of a score as a PNG so a CLI user or agent
// can check rhythm, pitch, tablature and confidence without the GUI. It is a
// diagnostic view (tablature numbers and piano roll), not engraved notation:
// engraving lives in alphaTab inside the WebView.
package render

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"slices"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"

	"bandscribe/internal/score"
)

type Options struct {
	TrackIDs []string // empty means every track
	First    int      // inclusive, zero-based
	Last     int      // inclusive, zero-based
}

var (
	background = color.RGBA{255, 255, 255, 255}
	ink        = color.RGBA{40, 44, 52, 255}
	faint      = color.RGBA{205, 210, 218, 255}
	barLine    = color.RGBA{120, 126, 138, 255}
	confident  = color.RGBA{38, 84, 160, 255}
	lowConf    = color.RGBA{214, 92, 20, 255}
	technique  = color.RGBA{128, 40, 150, 255}
	header     = color.RGBA{242, 244, 247, 255}
)

const (
	labelWidth   = 96
	headerHeight = 34
	quarterWidth = 44
	minBarWidth  = 110
	laneGap      = 10
	stringGap    = 13
	maxWidth     = 16000
)

// PNG writes the requested bars. Bar numbers shown are the same zero-based
// indexes the CLI and HTTP API use.
func PNG(sheet *score.Score, options Options, out io.Writer) error {
	if options.First < 0 || options.Last < options.First || options.Last >= len(sheet.Bars) {
		return fmt.Errorf("bar range %d to %d is outside the score (%d bars)", options.First, options.Last, len(sheet.Bars))
	}
	var tracks []*score.Track
	for index := range sheet.Tracks {
		track := &sheet.Tracks[index]
		if len(options.TrackIDs) == 0 || slices.Contains(options.TrackIDs, track.ID) {
			tracks = append(tracks, track)
		}
	}
	if len(tracks) == 0 {
		return fmt.Errorf("no matching tracks")
	}
	bars := sheet.Bars[options.First : options.Last+1]
	starts := make([]int, len(bars)+1)
	starts[0] = labelWidth
	for index, bar := range bars {
		starts[index+1] = starts[index] + max(minBarWidth, int(bar.LengthQ().Float()*quarterWidth))
	}
	width := starts[len(bars)] + 12
	if width > maxWidth {
		return fmt.Errorf("%d bars are too wide for one image, render at most about %d bars", len(bars), len(bars)*maxWidth/width)
	}
	lanes := make([]lane, len(tracks))
	height := headerHeight
	for index, track := range tracks {
		lanes[index] = newLane(track, options.First, options.Last)
		lanes[index].top = height + laneGap
		height = lanes[index].top + lanes[index].height
	}
	height += 26
	canvas := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(background), image.Point{}, draw.Src)
	fill(canvas, image.Rect(0, 0, width, headerHeight), header)

	previous := score.Bar{}
	if options.First > 0 {
		previous = sheet.Bars[options.First-1]
	}
	for index, bar := range bars {
		x := starts[index]
		text(canvas, x+4, 13, ink, fmt.Sprintf("%d", options.First+index))
		var marks []string
		if index == 0 || bar.BPM != previous.BPM {
			marks = append(marks, fmt.Sprintf("q=%.0f", bar.BPM))
		}
		if index == 0 || bar.Numerator != previous.Numerator || bar.Denominator != previous.Denominator {
			marks = append(marks, fmt.Sprintf("%d/%d", bar.Numerator, bar.Denominator))
		}
		if bar.Section != nil && *bar.Section != "" {
			marks = append(marks, "["+ascii(*bar.Section)+"]")
		}
		if bar.RepeatStart {
			marks = append(marks, "|:")
		}
		if bar.RepeatCount > 0 {
			marks = append(marks, fmt.Sprintf(":|x%d", bar.RepeatCount))
		}
		if !bar.Confident {
			marks = append(marks, "?")
		}
		text(canvas, x+4, 28, ink, clip(strings.Join(marks, " "), starts[index+1]-x-6))
		previous = bar
	}
	for index, lane := range lanes {
		lane.draw(canvas, bars, starts, options.First)
		text(canvas, 6, lane.top+lane.height/2+4, ink, clip(ascii(tracks[index].Name), labelWidth-10))
	}
	for _, x := range starts {
		vertical(canvas, x, headerHeight, height-26, barLine)
	}
	legendY := height - 9
	fill(canvas, image.Rect(8, legendY-8, 18, legendY+1), confident)
	text(canvas, 22, legendY, ink, "note")
	fill(canvas, image.Rect(64, legendY-8, 74, legendY+1), lowConf)
	text(canvas, 78, legendY, ink, "low confidence")
	text(canvas, 186, legendY, technique, "technique marks: b bend, / \\ slide, h p, ~ vibrato, PM, x dead, <> harmonic, T tap, LR let ring, g ghost")
	return png.Encode(out, canvas)
}

type lane struct {
	track      *score.Track
	notes      []score.Note
	top        int
	height     int
	tab        bool
	strings    int
	low, high  int
	pitchSpace int
}

func newLane(track *score.Track, first, last int) lane {
	result := lane{track: track}
	for _, note := range track.Notes {
		if note.Bar >= first && note.Bar <= last {
			result.notes = append(result.notes, note)
		}
	}
	if track.Kind == "tab" && len(track.Tuning) > 0 {
		result.tab, result.strings = true, len(track.Tuning)
		result.height = (result.strings-1)*stringGap + 30
		return result
	}
	result.low, result.high = 60, 72
	for index, note := range result.notes {
		if index == 0 {
			result.low, result.high = note.Pitch, note.Pitch
		}
		result.low, result.high = min(result.low, note.Pitch), max(result.high, note.Pitch)
	}
	result.low, result.high = result.low-1, result.high+1
	result.pitchSpace = 4
	if result.high-result.low < 14 {
		result.pitchSpace = 6
	}
	result.height = max(56, (result.high-result.low+1)*result.pitchSpace+12)
	return result
}

func (l lane) draw(canvas *image.RGBA, bars []score.Bar, starts []int, first int) {
	right := starts[len(starts)-1]
	horizontal(canvas, labelWidth, right, l.top, faint)
	horizontal(canvas, labelWidth, right, l.top+l.height, faint)
	position := func(note score.Note) (int, int) {
		bar := bars[note.Bar-first]
		x0, span := starts[note.Bar-first], starts[note.Bar-first+1]-starts[note.Bar-first]
		length := bar.LengthQ().Float()
		left := x0 + int(note.PosQ.Float()/length*float64(span))
		end := x0 + int(note.PosQ.Add(note.DurQ).Float()/length*float64(span))
		return left, max(left+3, min(end, right))
	}
	if l.tab {
		for index := range l.strings {
			horizontal(canvas, labelWidth, right, l.top+15+index*stringGap, faint)
		}
		for _, note := range l.notes {
			if note.String == nil || note.Fret == nil || *note.String < 1 || *note.String > l.strings {
				continue
			}
			x, _ := position(note)
			y := l.top + 15 + (*note.String-1)*stringGap
			label := fmt.Sprintf("%d", *note.Fret)
			fill(canvas, image.Rect(x-1, y-6, x+len(label)*7+1, y+6), background)
			text(canvas, x, y+4, noteColor(note), label)
			if marks := techniqueMarks(note); marks != "" {
				text(canvas, x, y-6, technique, marks)
			}
		}
		return
	}
	for _, note := range l.notes {
		x0, x1 := position(note)
		y := l.top + 6 + (l.high-note.Pitch)*l.pitchSpace
		fill(canvas, image.Rect(x0, y, x1, y+max(3, l.pitchSpace-1)), noteColor(note))
		if marks := techniqueMarks(note); marks != "" {
			text(canvas, x0, y-1, technique, marks)
		}
	}
	text(canvas, labelWidth+3, l.top+l.height-3, barLine, pitchName(l.low+1))
	text(canvas, labelWidth+3, l.top+12, barLine, pitchName(l.high-1))
}

func noteColor(note score.Note) color.Color {
	if note.LowConf {
		return lowConf
	}
	return confident
}

var techniqueCodes = map[score.TechniqueKind]string{
	score.Bend: "b", score.BendRelease: "br", score.PreBend: "pb", score.PreBendRelease: "pbr",
	score.SlideUp: "/", score.SlideDown: "\\", score.SlideInBelow: "/", score.SlideInAbove: "\\",
	score.SlideOutUp: "/", score.SlideOutDown: "\\", score.HammerOn: "h", score.PullOff: "p",
	score.NaturalHarmonic: "<>", score.ArtificialHarmonic: "<>", score.Vibrato: "~",
	score.PalmMute: "PM", score.GhostNote: "g", score.LetRing: "LR", score.DeadNote: "x", score.Tap: "T",
}

func techniqueMarks(note score.Note) string {
	var marks []string
	for _, tech := range note.Techniques {
		if code, ok := techniqueCodes[tech.Kind]; ok {
			marks = append(marks, code)
		} else {
			marks = append(marks, string(tech.Kind))
		}
	}
	return strings.Join(marks, "")
}

func pitchName(pitch int) string {
	names := []string{"C", "C#", "D", "D#", "E", "F", "F#", "G", "G#", "A", "A#", "B"}
	return fmt.Sprintf("%s%d", names[((pitch%12)+12)%12], pitch/12-1)
}

// ascii keeps the built-in bitmap font legible; other characters become '?'.
func ascii(value string) string {
	return strings.Map(func(r rune) rune {
		if r < 32 || r > 126 {
			return '?'
		}
		return r
	}, value)
}

func clip(value string, width int) string {
	if limit := width / 7; len(value) > limit {
		return value[:max(0, limit)]
	}
	return value
}

func text(canvas *image.RGBA, x, y int, ink color.Color, value string) {
	drawer := font.Drawer{Dst: canvas, Src: image.NewUniform(ink), Face: basicfont.Face7x13, Dot: fixed.P(x, y)}
	drawer.DrawString(value)
}

func fill(canvas *image.RGBA, rect image.Rectangle, ink color.Color) {
	draw.Draw(canvas, rect.Intersect(canvas.Bounds()), image.NewUniform(ink), image.Point{}, draw.Src)
}

func horizontal(canvas *image.RGBA, x0, x1, y int, ink color.Color) {
	fill(canvas, image.Rect(x0, y, x1, y+1), ink)
}

func vertical(canvas *image.RGBA, x, y0, y1 int, ink color.Color) {
	fill(canvas, image.Rect(x, y0, x+1, y1), ink)
}
