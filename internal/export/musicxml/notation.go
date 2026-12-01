package musicxml

import (
	"slices"

	"bandscribe/internal/layout"
	"bandscribe/internal/rat"
	"bandscribe/internal/score"
	x "bandscribe/internal/xmltree"
)

// notationState writes one track's notation marks: dynamics, hairpins (wedges), words and grace
// notes before a beat, fermatas and fingering on its notes.
type notationState struct {
	track    *score.Track
	bar      score.Bar
	measure  *x.Element
	cursor   rat.Q
	hairpins map[int]score.Hairpin // the open wedge of each voice
}

func newNotation(track *score.Track) *notationState {
	return &notationState{track: track, hairpins: map[int]score.Hairpin{}}
}

func (state *notationState) startBar(bar score.Bar, measure *x.Element) {
	state.bar, state.measure = bar, measure
}

func (state *notationState) startVoice() { state.cursor = rat.Int(0) }

// before writes the directions that precede the beat and returns where its notes begin.
func (state *notationState) before(measure *x.Element, beat layout.Beat, voice, octaveShift int, partID string) int {
	if !beat.Rest {
		var fresh []*score.Note
		for _, note := range beat.Notes {
			if !beat.IsTied(note) {
				fresh = append(fresh, note)
			}
		}
		marks := score.BeatMarks(fresh)
		if open := state.hairpins[voice]; len(fresh) > 0 && open != marks.Hairpin {
			if open != "" {
				wedge(measure, "stop", voice)
			}
			if marks.Hairpin != "" {
				wedge(measure, string(marks.Hairpin), voice)
			}
			state.hairpins[voice] = marks.Hairpin
		}
		if marks.Dynamic != "" {
			direction := measure.Sub("direction", nil, "placement", "below")
			direction.Sub("direction-type", nil).Sub("dynamics", nil).Sub(string(marks.Dynamic), nil)
			direction.Sub("voice", itoa(voice))
			direction.Sub("sound", nil, "dynamics", itoaString(dynamicSound(marks.Dynamic)))
		}
		if marks.Text != "" {
			direction := measure.Sub("direction", nil, "placement", "above")
			direction.Sub("direction-type", nil).Sub("words", x.Str(marks.Text))
			direction.Sub("voice", itoa(voice))
		}
		if len(fresh) == len(beat.Notes) {
			state.graceNotes(measure, fresh, voice, octaveShift, partID)
		}
	}
	return len(measure.Children)
}

// after decorates the beat's written note or rest elements and advances the bar position.
func (state *notationState) after(measure *x.Element, start int, beat layout.Beat, voice int) {
	elements := measure.Children[start:]
	shape := ""
	if voice == 1 && state.bar.Marks != nil {
		for _, mark := range state.bar.Marks.Fermatas {
			if mark.Position().Equal(state.cursor) {
				shape = map[score.FermataKind]string{"short": "angled", "long": "square"}[mark.Kind]
				if shape == "" {
					shape = "normal"
				}
			}
		}
	}
	notes := 0
	for _, element := range elements {
		if element.Tag != "note" {
			continue
		}
		if shape != "" {
			notations(element).Sub("fermata", x.Str(shape), "type", "upright")
		}
		if !beat.Rest && notes < len(beat.Notes) {
			note := beat.Notes[notes]
			if note.Marks != nil && !beat.IsTied(note) && (note.Marks.LeftFinger != "" || note.Marks.RightFinger != "") {
				technical := child(notations(element), "technical")
				if finger := note.Marks.LeftFinger; finger != "" {
					technical.Sub("fingering", x.Str(leftFingerText(state.track, finger)))
				}
				if finger := note.Marks.RightFinger; finger != "" {
					technical.Sub("pluck", x.Str(pluckText[finger]))
				}
			}
		}
		notes++
	}
	state.cursor = state.cursor.Add(beat.LengthQ)
}

// finish closes the wedges still open at the end of the track.
func (state *notationState) finish() {
	if state.measure == nil {
		return
	}
	for voice, open := range state.hairpins {
		if open != "" {
			wedge(state.measure, "stop", voice)
		}
	}
}

func wedge(measure *x.Element, kind string, voice int) {
	if kind == string(score.Decrescendo) {
		kind = "diminuendo"
	}
	direction := measure.Sub("direction", nil, "placement", "below")
	direction.Sub("direction-type", nil).Sub("wedge", nil, "type", kind, "number", itoaString(voice))
	direction.Sub("voice", itoa(voice))
}

func (state *notationState) graceNotes(measure *x.Element, notes []*score.Note, voice, octaveShift int, partID string) {
	written := 0
	for _, note := range notes {
		if note.Marks == nil || note.Marks.Grace == nil {
			continue
		}
		grace := note.Marks.Grace
		if grace.Playable(state.track, *note) != nil {
			continue
		}
		pitch := grace.Pitch(*note)
		element := measure.Sub("note", nil)
		if grace.OnBeat {
			element.Sub("grace", nil)
		} else {
			element.Sub("grace", nil, "slash", "yes")
		}
		if written > 0 {
			element.Sub("chord", nil)
		}
		written++
		if state.track.Kind == "drums" {
			display, ok := drums[pitch]
			if !ok {
				display = drumDisplay{"C", 5, ""}
			}
			unpitched := element.Sub("unpitched", nil)
			unpitched.Sub("display-step", x.Str(display.step))
			unpitched.Sub("display-octave", itoa(display.octave))
			element.Sub("instrument", nil, "id", drumInstrumentID(partID, pitch))
		} else {
			step := steps[((pitch%12)+12)%12]
			written := element.Sub("pitch", nil)
			written.Sub("step", x.Str(step.step))
			if step.alter != 0 {
				written.Sub("alter", itoa(step.alter))
			}
			written.Sub("octave", itoa(pyDiv(pitch, 12)-1+octaveShift))
		}
		element.Sub("voice", itoa(voice))
		element.Sub("type", x.Str("16th"))
		if state.track.Kind == "tab" {
			stringNumber, fret, _ := score.GracePosition(state.track, *note, pitch)
			technical := element.Sub("notations", nil).Sub("technical", nil)
			technical.Sub("string", itoa(stringNumber))
			technical.Sub("fret", itoa(fret))
		}
	}
}

// writeBarMarks writes a bar's navigation marks and tempo change above the first part.
func writeBarMarks(measure *x.Element, bar score.Bar) {
	if bar.Marks.Empty() {
		return
	}
	for _, direction := range bar.Marks.Directions {
		element := measure.Sub("direction", nil, "placement", "above")
		kind := element.Sub("direction-type", nil)
		switch direction {
		case "segno":
			kind.Sub("segno", nil)
			element.Sub("sound", nil, "segno", "segno")
		case "coda":
			kind.Sub("coda", nil)
			element.Sub("sound", nil, "coda", "coda")
		default:
			kind.Sub("words", x.Str(direction.Label()))
			switch {
			case direction == "fine":
				element.Sub("sound", nil, "fine", "yes")
			case direction == "to_coda":
				element.Sub("sound", nil, "tocoda", "coda")
			case direction == "da_capo" || direction == "da_capo_al_coda" || direction == "da_capo_al_fine":
				element.Sub("sound", nil, "dacapo", "yes")
			case direction == "dal_segno" || direction == "dal_segno_al_coda" || direction == "dal_segno_al_fine":
				element.Sub("sound", nil, "dalsegno", "segno")
			}
		}
	}
	if change := bar.Marks.TempoChange; change != "" {
		measure.Sub("direction", nil, "placement", "above").Sub("direction-type", nil).Sub("words", x.Str(change.Label()))
	}
}

func notations(note *x.Element) *x.Element { return child(note, "notations") }

func child(parent *x.Element, tag string) *x.Element {
	for _, existing := range parent.Children {
		if existing.Tag == tag {
			return existing
		}
	}
	return parent.Sub(tag, nil)
}

var pluckText = map[score.Finger]string{"thumb": "p", "index": "i", "middle": "m", "ring": "a", "little": "c"}

// leftFingerText numbers the fingers the way each instrument's players read them: piano counts the
// thumb as 1, fretted instruments count the index finger as 1 and write the thumb as T.
func leftFingerText(track *score.Track, finger score.Finger) string {
	index := slices.Index(score.Fingers, finger)
	if track.Kind != "tab" {
		return itoaString(index + 1)
	}
	if index == 0 {
		return "T"
	}
	return itoaString(index)
}

// dynamicSound is the MusicXML sound dynamics value (percent of forte = 90 velocity).
func dynamicSound(dynamic score.Dynamic) int {
	return []int{18, 36, 54, 71, 89, 106, 124, 141}[dynamic.Level()]
}

func itoaString(value int) string { return *itoa(value) }
