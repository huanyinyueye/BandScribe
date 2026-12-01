package musicxml

import (
	"bandscribe/internal/drumkit"
	"bandscribe/internal/layout"
	"bandscribe/internal/score"
	x "bandscribe/internal/xmltree"
)

// drumTrack writes drum hands and feet as two voices.
func drumTrack(track *score.Track, bars []score.Bar) *score.Track {
	return drumkit.Voiced(track, bars)
}

func drumDisplayOf(pitch int) drumDisplay {
	piece, ok := drumkit.ByPitch(pitch)
	if !ok {
		return drumDisplay{"C", 5, ""}
	}
	step, octave := piece.Display()
	return drumDisplay{step, octave, piece.Notehead}
}

// drumArticulations writes a choked cymbal with the staccato mark Guitar Pro also uses for it.
func drumArticulations(track *score.Track, beat layout.Beat, note *score.Note, marks score.Articulations) score.Articulations {
	if track.Kind == "drums" && !beat.IsTied(note) && drumkit.MarksOf(note).Choke {
		marks.Staccato = true
	}
	return marks
}

// writeFlams writes one slashed grace stroke of the same drum before each flammed hit.
func writeFlams(measure *x.Element, track *score.Track, beat layout.Beat, voice int, partID string) {
	if track.Kind != "drums" || beat.Rest {
		return
	}
	first := true
	for _, note := range beat.Notes {
		if beat.IsTied(note) || !drumkit.HasFlam(note) {
			continue
		}
		display := drumDisplayOf(note.Pitch)
		el := measure.Sub("note", nil)
		el.Sub("grace", nil, "slash", "yes")
		if !first {
			el.Sub("chord", nil)
		}
		first = false
		unpitched := el.Sub("unpitched", nil)
		unpitched.Sub("display-step", x.Str(display.step))
		unpitched.Sub("display-octave", itoa(display.octave))
		el.Sub("instrument", nil, "id", drumInstrumentID(partID, note.Pitch))
		el.Sub("voice", itoa(voice))
		el.Sub("type", x.Str("eighth"))
		if display.head != "" {
			el.Sub("notehead", x.Str(display.head))
		}
	}
}
