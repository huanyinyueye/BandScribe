package gp

import (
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
