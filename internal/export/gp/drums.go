package gp

import (
	"bandscribe/internal/drumkit"
	"bandscribe/internal/layout"
	"bandscribe/internal/score"
)

// drumPerc is the Guitar Pro percussion articulation of a drum hit (a choked cymbal has its own).
func drumPerc(note *score.Note) float64 {
	return float64(drumkit.GPArticulation(note))
}

// addFlamGrace puts one grace stroke of the same drum just before a beat that holds flams.
// Guitar Pro writes a flam as a before-the-beat grace note; it takes no time in the bar.
func addFlamGrace(voice *gVoice, beat *gBeat, id *ids) {
	var flams []*gNote
	for _, note := range beat.notes {
		if note.drum != nil && drumkit.HasFlam(note.drum) && !note.tieDest {
			flams = append(flams, note)
		}
	}
	if len(flams) == 0 {
		return
	}
	grace := &gBeat{id: id.beat, voice: voice, duration: 32, tupNum: -1, tupDen: -1, grace: true,
		strLookup: map[float64]*gNote{}, valLookup: map[float64]*gNote{}}
	id.beat++
	for _, flam := range flams {
		note := &gNote{id: id.note, fret: nan, str: nan, octave: nan, tone: nan, perc: flam.perc}
		id.note++
		grace.addNote(note)
	}
	at := len(voice.beats) - 1
	for at >= 0 && voice.beats[at] != beat {
		at--
	}
	voice.beats = append(voice.beats[:at], append([]*gBeat{grace}, voice.beats[at:]...)...)
}

// writeDrumBeat marks a flam's grace beat.
func writeDrumBeat(el *node, beat *gBeat) {
	if beat.grace {
		el.add("GraceNotes").setText("BeforeBeat")
	}
}

// writeDrumNote writes a ghost drum hit in parentheses.
func writeDrumNote(el *node, note *gNote) {
	if note.drum != nil && drumkit.MarksOf(note.drum).Ghost {
		el.add("AntiAccent").setText("Normal")
	}
}

// drumTrack writes drum hands and feet as two voices.
func drumTrack(track *score.Track, bars []score.Bar) *score.Track {
	return drumkit.Voiced(track, bars)
}

// expectedDrumNotes is what the read-back must find for a drum hit: its articulation, and the
// flam's grace stroke as a note of its own.
func expectedDrumNotes(sent noteSignature, beat layout.Beat, note *score.Note) []noteSignature {
	sent[1] = drumPerc(note)
	out := []noteSignature{sent}
	if drumkit.HasFlam(note) && !beat.IsTied(note) {
		out = append(out, noteSignature{sent[0], sent[1], nil, nil, 0, sent[5], 0})
	}
	return out
}
