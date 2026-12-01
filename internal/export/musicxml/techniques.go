package musicxml

import (
	"slices"
	"strconv"

	"bandscribe/internal/layout"
	"bandscribe/internal/score"
	x "bandscribe/internal/xmltree"
)

type techniqueLink struct {
	tag, number, label string
}

type techniqueLinks struct {
	start, stop map[*score.Note][]techniqueLink
}

func findTechniqueLinks(bars [][2][]layout.Beat) techniqueLinks {
	links := techniqueLinks{map[*score.Note][]techniqueLink{}, map[*score.Note][]techniqueLink{}}
	for voice := range 2 {
		previous := make(map[int]*score.Note)
		for _, bar := range bars {
			for _, beat := range bar[voice] {
				for _, note := range beat.Notes {
					if beat.IsTied(note) || note.String == nil {
						continue
					}
					stringNumber := *note.String
					origin := previous[stringNumber]
					previous[stringNumber] = note
					if origin == nil {
						continue
					}
					number := strconv.Itoa(stringNumber + voice*8)
					for _, technique := range origin.Techniques {
						var tag, label string
						switch {
						case technique.Kind == score.SlideUp && note.Pitch > origin.Pitch,
							technique.Kind == score.SlideDown && note.Pitch < origin.Pitch:
							tag = "slide"
						case technique.Kind == score.HammerOn && note.Pitch > origin.Pitch:
							tag, label = "hammer-on", "H"
						case technique.Kind == score.PullOff && note.Pitch < origin.Pitch:
							tag, label = "pull-off", "P"
						}
						if tag != "" {
							link := techniqueLink{tag, number, label}
							links.start[origin] = append(links.start[origin], link)
							links.stop[note] = append(links.stop[note], link)
						}
					}
				}
			}
		}
	}
	return links
}

func writeTabTuning(attributes *x.Element, track *score.Track) {
	details := attributes.Sub("staff-details", nil)
	details.Sub("staff-lines", itoa(len(track.Tuning)))
	for index, pitch := range track.Tuning {
		tuning := details.Sub("staff-tuning", nil, "line", strconv.Itoa(len(track.Tuning)-index))
		step := steps[pitch%12]
		tuning.Sub("tuning-step", x.Str(step.step))
		if step.alter != 0 {
			tuning.Sub("tuning-alter", itoa(step.alter))
		}
		tuning.Sub("tuning-octave", itoa(pitch/12-1))
	}
	if track.Capo > 0 {
		details.Sub("capo", itoa(track.Capo))
	}
}

func hasTechnique(marks []score.Technique, kind score.TechniqueKind) bool {
	return slices.ContainsFunc(marks, func(mark score.Technique) bool { return mark.Kind == kind })
}

func writeTechniqueNotehead(note *x.Element, head string, marks []score.Technique) {
	if hasTechnique(marks, score.DeadNote) {
		head = "x"
	}
	if hasTechnique(marks, score.GhostNote) {
		if head == "" {
			head = "normal"
		}
		note.Sub("notehead", x.Str(head), "parentheses", "yes")
	} else if head != "" {
		note.Sub("notehead", x.Str(head))
	}
}

func writeTechniqueLinks(notations, technical *x.Element, links []techniqueLink, endpoint string) {
	for _, link := range links {
		if link.tag == "slide" && notations != nil {
			notations.Sub(link.tag, nil, "type", endpoint, "number", link.number, "line-type", "solid")
		} else if link.tag != "slide" && technical != nil {
			technical.Sub(link.tag, x.Str(link.label), "type", endpoint, "number", link.number)
		}
	}
}

func writeTechniqueNotations(notations *x.Element, marks []score.Technique, starts, stops []techniqueLink,
	note *score.Note, stringPosition bool, articulations score.Articulations) {
	if hasTechnique(marks, score.LetRing) {
		notations.Sub("tied", nil, "type", "let-ring")
	}
	writeTechniqueLinks(notations, nil, stops, "stop")
	writeTechniqueLinks(notations, nil, starts, "start")
	if stringPosition || len(marks)+len(starts)+len(stops) > 0 {
		technical := x.New("technical")
		if stringPosition {
			technical.Sub("string", itoa(*note.String))
			technical.Sub("fret", optInt(note.Fret))
		}
		writeTechniqueLinks(nil, technical, stops, "stop")
		writeTechniqueLinks(nil, technical, starts, "start")
		for _, mark := range marks {
			switch mark.Kind {
			case score.Bend, score.BendRelease, score.PreBend, score.PreBendRelease:
				writeBend(technical, mark)
			case score.NaturalHarmonic, score.ArtificialHarmonic:
				kind := "natural"
				if mark.Kind == score.ArtificialHarmonic {
					kind = "artificial"
				}
				technical.Sub("harmonic", nil).Sub(kind, nil)
			case score.Vibrato, score.WideVibrato:
				technical.Sub("smear", nil)
			case score.Tap:
				technical.Sub("tap", x.Str("T"))
			}
		}
		if len(technical.Children) != 0 {
			notations.Children = append(notations.Children, technical)
		}
	}
	marksElement := x.New("articulations")
	if articulations.Staccato {
		marksElement.Sub("staccato", nil)
	}
	switch articulations.Accent {
	case score.AccentNormal:
		marksElement.Sub("accent", nil)
	case score.AccentMarcato:
		marksElement.Sub("strong-accent", nil)
	}
	if articulations.Tenuto {
		marksElement.Sub("tenuto", nil)
	}
	for _, mark := range marks {
		switch mark.Kind {
		case score.SlideInBelow:
			marksElement.Sub("scoop", nil)
		case score.SlideInAbove:
			marksElement.Sub("plop", nil)
		case score.SlideOutUp:
			marksElement.Sub("doit", nil)
		case score.SlideOutDown:
			marksElement.Sub("falloff", nil)
		}
	}
	if len(marksElement.Children) != 0 {
		notations.Children = append(notations.Children, marksElement)
	}
}

func writeBend(technical *x.Element, mark score.Technique) {
	alteration := x.Str(strconv.FormatFloat(float64(mark.QuarterTones)/2, 'f', -1, 64))
	bend := technical.Sub("bend", nil)
	bend.Sub("bend-alter", alteration)
	if mark.Kind == score.PreBend || mark.Kind == score.PreBendRelease {
		bend.Sub("pre-bend", nil)
	}
	if mark.Kind == score.BendRelease || mark.Kind == score.PreBendRelease {
		bend = technical.Sub("bend", nil)
		bend.Sub("bend-alter", alteration)
		bend.Sub("release", nil)
	}
}

func writeTechniquePlayback(note *x.Element, marks []score.Technique) {
	if hasTechnique(marks, score.PalmMute) {
		note.Sub("play", nil).Sub("mute", x.Str("palm"))
	}
}
