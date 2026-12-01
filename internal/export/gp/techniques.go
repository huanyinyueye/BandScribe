package gp

import (
	"slices"
	"strconv"

	"bandscribe/internal/score"
)

func gpTechniques(el, props *node, techniques []score.Technique, fret float64) {
	var slides byte
	for _, tech := range techniques {
		slides |= tech.SlideOutFlags()
		switch tech.Kind {
		case score.Bend, score.BendRelease, score.PreBend, score.PreBendRelease:
			gpBend(props, tech.BendPoints())
		case score.HammerOn, score.PullOff:
			property(props, "HopoOrigin", "Enable", nil)
		case score.NaturalHarmonic:
			property(props, "HarmonicType", "HType", str("Natural"))
			if fret > 0 {
				property(props, "HarmonicFret", "HFret", str(jsString(fret)))
			}
		case score.ArtificialHarmonic:
			property(props, "HarmonicType", "HType", str("Artificial"))
			property(props, "HarmonicFret", "HFret", str("12"))
		case score.Vibrato:
			el.add("Vibrato").setText("Slight")
		case score.WideVibrato:
			el.add("Vibrato").setText("Wide")
		case score.PalmMute:
			property(props, "PalmMuted", "Enable", nil)
		case score.GhostNote:
			el.add("AntiAccent").setText("Normal")
		case score.LetRing:
			el.add("LetRing")
		case score.DeadNote:
			property(props, "Muted", "Enable", nil)
		case score.Tap:
			property(props, "Tapped", "Enable", nil)
		}
	}
	if slides != 0 {
		property(props, "Slide", "Flags", str(strconv.Itoa(int(slides))))
	}
}

func gpBend(props *node, points []score.BendPoint) {
	property(props, "Bended", "Enable", nil)
	writePoint := func(label string, point score.BendPoint) {
		property(props, "Bend"+label+"Offset", "Float", str(strconv.Itoa(point.Position*100/60)))
		property(props, "Bend"+label+"Value", "Float", str(strconv.Itoa(point.QuarterTones*25)))
	}
	writePoint("Origin", points[0])
	if len(points) == 3 {
		property(props, "BendMiddleOffset1", "Float", str("50"))
		property(props, "BendMiddleValue", "Float", str(strconv.Itoa(points[1].QuarterTones*25)))
	}
	writePoint("Destination", points[len(points)-1])
}

// sourceNote is the score note a written note came from: build adds one gBeat per layout beat
// and one gNote per beat note, in order. Tied continuations carry no techniques of their own.
func sourceNote(n *gNote) *score.Note {
	beat, voice := n.beat, n.beat.voice
	track := voice.bar.staff.track
	if voice.bar.index >= len(track.sentBars) {
		return nil
	}
	beats := track.sentBars[voice.bar.index][voice.index]
	if beat.index >= len(beats) || n.index >= len(beats[beat.index].Notes) {
		return nil
	}
	sent := beats[beat.index].Notes[n.index]
	if beats[beat.index].IsTied(sent) {
		return nil
	}
	return sent
}

func writeNoteTechniques(el, props *node, n *gNote) {
	if sent := sourceNote(n); sent != nil && len(sent.Techniques) > 0 {
		marks := sent.Techniques
		if n.drum != nil {
			// writeDrumNote already writes a drum ghost; a second AntiAccent breaks the file.
			marks = slices.DeleteFunc(slices.Clone(marks), func(t score.Technique) bool { return t.Kind == score.GhostNote })
		}
		gpTechniques(el, props, marks, n.fret)
	}
}

// readCapo reads the CapoFret staff property back, so verification adds the capo to the
// open strings the way alphaTab's Note.stringTuning does.
func readCapo(props *node) float64 {
	for _, p := range childElements(props, "Property") {
		if name, _ := p.attr("name"); name == "CapoFret" {
			return parseIntSafe(innerText(p.child("Fret")), 0)
		}
	}
	return 0
}
