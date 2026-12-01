package musicxml

import (
	"slices"
	"strings"

	"bandscribe/internal/rat"
	"bandscribe/internal/score"
	x "bandscribe/internal/xmltree"
)

func writeLyric(note *x.Element, lyric *score.Lyric) {
	if lyric == nil {
		return
	}
	line := note.Sub("lyric", nil, "number", "1")
	if lyric.Syllabic != "" {
		line.Sub("syllabic", x.Str(lyric.Syllabic))
	}
	line.Sub("text", x.Str(lyric.Text))
}

func writeHarmonies(measure *x.Element, chords []score.Chord, bar int) {
	for _, chord := range chords {
		if chord.Bar != bar {
			continue
		}
		harmony := measure.Sub("harmony", nil, "placement", "above")
		root, quality, bass := score.SplitChordName(chord.Name)
		if root == "" {
			harmony.Sub("function", x.Str(chord.Name))
			harmony.Sub("kind", x.Str("none"))
		} else {
			writeHarmonyPitch(harmony, "root", root)
			kind := "other"
			for _, candidate := range score.ChordQualities {
				if candidate.Suffix == quality {
					kind = candidate.MusicXMLKind
					break
				}
			}
			harmony.Sub("kind", x.Str(kind), "text", quality)
			if bass != "" {
				writeHarmonyPitch(harmony, "bass", bass)
			}
		}
		if len(chord.Frets) > 0 {
			writeHarmonyFrame(harmony, chord.Frets)
		}
		if position := chord.Position(); position.Sign() > 0 {
			harmony.Sub("offset", itoa(int(position.Mul(rat.Int(Divisions)).RoundHalfEven())))
		}
	}
}

func writeHarmonyPitch(harmony *x.Element, tag, pitch string) {
	element := harmony.Sub(tag, nil)
	element.Sub(tag+"-step", x.Str(pitch[:1]))
	if strings.HasSuffix(pitch, "#") {
		element.Sub(tag+"-alter", itoa(1))
	} else if strings.HasSuffix(pitch, "b") {
		element.Sub(tag+"-alter", itoa(-1))
	}
}

func writeHarmonyFrame(harmony *x.Element, frets []int) {
	frame := harmony.Sub("frame", nil)
	first, last := 1, slices.Max(frets)
	if !slices.Contains(frets, 0) && last > 4 {
		first = last
		for _, fret := range frets {
			if fret > 0 {
				first = min(first, fret)
			}
		}
	}
	frame.Sub("frame-strings", itoa(len(frets)))
	frame.Sub("frame-frets", itoa(max(4, last-first+1)))
	if first > 1 {
		frame.Sub("first-fret", itoa(first))
	}
	for index, fret := range frets {
		if fret >= 0 {
			note := frame.Sub("frame-note", nil)
			note.Sub("string", itoa(index+1))
			note.Sub("fret", itoa(fret))
		}
	}
}
