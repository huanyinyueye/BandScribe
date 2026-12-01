package musicxml

import (
	"fmt"
	"slices"
	"strconv"

	"bandscribe/internal/rat"
	"bandscribe/internal/score"
	x "bandscribe/internal/xmltree"
)

// keyboardScore is what build writes before finishKeyboard: grand-staff tracks split into two
// parts (right hand, then left hand), transposing tracks at written pitch.
type keyboardScore struct {
	original *score.Score
	written  *score.Score
	grand    []int // written-score index of each right-hand part
}

func prepareKeyboard(s *score.Score) keyboardScore {
	written, grand := score.SplitGrandStaves(s)
	if written == s {
		copied := *s
		copied.Tracks = slices.Clone(s.Tracks)
		written = &copied
	}
	for index := range written.Tracks {
		track := &written.Tracks[index]
		shift := track.Transposition()
		if shift == 0 {
			continue
		}
		track.Notes = slices.Clone(track.Notes)
		for note := range track.Notes {
			track.Notes[note].Pitch = min(127, max(0, track.Notes[note].Pitch-shift))
		}
	}
	return keyboardScore{s, written, grand}
}

func partID(index int) string { return "P" + strconv.Itoa(index+1) }

func children(parent *x.Element, tag string) []*x.Element {
	var out []*x.Element
	for _, child := range parent.Children {
		if child.Tag == tag {
			out = append(out, child)
		}
	}
	return out
}

func findChild(parent *x.Element, tag string) *x.Element {
	for _, c := range parent.Children {
		if c.Tag == tag {
			return c
		}
	}
	return nil
}

func insertBefore(parent *x.Element, element *x.Element, tags ...string) {
	at := slices.IndexFunc(parent.Children, func(c *x.Element) bool { return slices.Contains(tags, c.Tag) })
	if at < 0 {
		at = len(parent.Children)
	}
	parent.Children = slices.Insert(parent.Children, at, element)
}

func text(value string) *x.Element {
	return &x.Element{Text: x.Str(value)}
}

func named(tag, value string) *x.Element {
	element := text(value)
	element.Tag = tag
	return element
}

// finishKeyboard adds <transpose>, merges each left-hand part into its right-hand part as staff
// 2 and writes sustain pedal directions.
func finishKeyboard(root *x.Element, prepared keyboardScore) error {
	parts := map[string]*x.Element{}
	for _, part := range children(root, "part") {
		for _, attr := range part.Attrs {
			if attr[0] == "id" {
				parts[attr[1]] = part
			}
		}
	}
	for index, track := range prepared.written.Tracks {
		if shift := track.Transposition(); shift != 0 && parts[partID(index)] != nil {
			transposePart(parts[partID(index)], shift)
		}
	}
	partList := findChild(root, "part-list")
	for _, right := range prepared.grand {
		rightPart, leftPart := parts[partID(right)], parts[partID(right+1)]
		mergeStaves(rightPart, leftPart)
		root.Children = slices.DeleteFunc(root.Children, func(c *x.Element) bool { return c == leftPart })
		partList.Children = slices.DeleteFunc(partList.Children, func(c *x.Element) bool {
			return c.Tag == "score-part" && slices.Contains(c.Attrs, [2]string{"id", partID(right + 1)})
		})
	}
	written := 0
	for _, track := range prepared.original.Tracks {
		part := parts[partID(written)]
		if part == nil {
			return fmt.Errorf("missing MusicXML part %s", partID(written))
		}
		staff := 1
		if track.GrandStaff() {
			staff = 2
			written++
		}
		written++
		spans, err := track.SustainPedals(prepared.original.Bars)
		if err != nil {
			return err
		}
		if len(spans) > 0 {
			writePedals(part, spans, staff)
		}
	}
	return nil
}

// transposePart writes a written→concert <transpose> and the written key signatures.
func transposePart(part *x.Element, shift int) {
	for _, measure := range children(part, "measure") {
		for _, attributes := range children(measure, "attributes") {
			for _, key := range children(attributes, "key") {
				if fifths := findChild(key, "fifths"); fifths != nil && fifths.Text != nil {
					value, _ := strconv.Atoi(*fifths.Text)
					fifths.Text = x.Str(strconv.Itoa(writtenFifths(value, shift)))
				}
			}
		}
	}
	measures := children(part, "measure")
	if len(measures) == 0 {
		return
	}
	attributes := findChild(measures[0], "attributes")
	if attributes == nil {
		return
	}
	transpose := &x.Element{Tag: "transpose"}
	transpose.Children = []*x.Element{named("diatonic", strconv.Itoa(diatonicSteps(shift))), named("chromatic", strconv.Itoa(shift))}
	insertBefore(attributes, transpose, "for-part", "directive", "measure-style")
}

// writtenFifths moves a concert key signature to the written key, keeping it within ±7.
func writtenFifths(fifths, shift int) int {
	value := fifths + 7*-shift
	value = ((value % 12) + 12) % 12
	if value > 6 || (value == 6 && fifths < 0) {
		value -= 12
	}
	return value
}

var diatonicPerSemitone = [12]int{0, 1, 1, 2, 2, 3, 3, 4, 5, 5, 6, 6}

func diatonicSteps(chromatic int) int {
	sign := 1
	if chromatic < 0 {
		sign, chromatic = -1, -chromatic
	}
	return sign * (diatonicPerSemitone[chromatic%12] + 7*(chromatic/12))
}

// measureCursor is the time position at the end of a measure's music data.
func measureCursor(measure *x.Element) int {
	cursor := 0
	for _, c := range measure.Children {
		duration := findChild(c, "duration")
		if duration == nil || duration.Text == nil {
			continue
		}
		value, _ := strconv.Atoi(*duration.Text)
		switch {
		case c.Tag == "backup":
			cursor -= value
		case c.Tag == "forward", c.Tag == "note" && findChild(c, "chord") == nil:
			cursor += value
		}
	}
	return cursor
}

func setStaff(element *x.Element, staff int) {
	insertBefore(element, named("staff", strconv.Itoa(staff)), "beam", "notations", "lyric", "play", "listen", "sound")
}

func mergeStaves(right, left *x.Element) {
	rightMeasures, leftMeasures := children(right, "measure"), children(left, "measure")
	for index, measure := range rightMeasures {
		for _, c := range measure.Children {
			if c.Tag == "note" || c.Tag == "direction" {
				setStaff(c, 1)
			}
		}
		if index == 0 {
			if attributes := findChild(measure, "attributes"); attributes != nil {
				insertBefore(attributes, named("staves", "2"), "part-symbol", "instruments", "clef")
				clefs := children(attributes, "clef")
				if len(clefs) > 0 {
					clefs[0].Attrs = append(clefs[0].Attrs, [2]string{"number", "1"})
					bass := &x.Element{Tag: "clef", Attrs: [][2]string{{"number", "2"}}}
					bass.Children = []*x.Element{named("sign", "F"), named("line", "4")}
					at := slices.Index(attributes.Children, clefs[0]) + 1
					attributes.Children = slices.Insert(attributes.Children, at, bass)
				}
			}
		}
		if index >= len(leftMeasures) {
			continue
		}
		var moved []*x.Element
		if cursor := measureCursor(measure); cursor > 0 {
			backup := &x.Element{Tag: "backup"}
			backup.Children = []*x.Element{named("duration", strconv.Itoa(cursor))}
			moved = append(moved, backup)
		}
		for _, c := range leftMeasures[index].Children {
			switch c.Tag {
			case "note":
				if voice := findChild(c, "voice"); voice != nil && voice.Text != nil {
					number, _ := strconv.Atoi(*voice.Text)
					voice.Text = x.Str(strconv.Itoa(number + 4))
				}
				setStaff(c, 2)
				moved = append(moved, c)
			case "direction":
				setStaff(c, 2)
				moved = append(moved, c)
			case "backup", "forward":
				moved = append(moved, c)
			}
		}
		closing := slices.IndexFunc(measure.Children, func(c *x.Element) bool {
			return c.Tag == "barline" && slices.Contains(c.Attrs, [2]string{"location", "right"})
		})
		if closing < 0 {
			closing = len(measure.Children)
		}
		measure.Children = slices.Insert(measure.Children, closing, moved...)
	}
}

func writePedals(part *x.Element, spans []score.PedalSpan, staff int) {
	measures := children(part, "measure")
	for _, mark := range score.PedalMarks(spans) {
		if mark.Bar >= len(measures) {
			continue
		}
		measure := measures[mark.Bar]
		kind := "stop"
		if mark.Down {
			kind = "start"
		}
		direction := &x.Element{Tag: "direction", Attrs: [][2]string{{"placement", "below"}}}
		directionType := &x.Element{Tag: "direction-type"}
		directionType.Children = []*x.Element{{Tag: "pedal", Attrs: [][2]string{{"type", kind}, {"line", "yes"}}}}
		direction.Children = []*x.Element{directionType}
		if offset := mark.PosQ.Mul(rat.Int(Divisions)).Trunc(); offset != 0 {
			direction.Children = append(direction.Children, &x.Element{Tag: "offset", Text: x.Str(strconv.FormatInt(offset, 10)), Attrs: [][2]string{{"sound", "yes"}}})
		}
		direction.Children = append(direction.Children, named("staff", strconv.Itoa(staff)))
		insertBefore(measure, direction, "note", "backup", "forward")
	}
}
