// Package musicxml writes MusicXML 4.0, retaining the Python exporter's single-voice format.
package musicxml

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"bandscribe/internal/layout"
	"bandscribe/internal/pyfmt"
	"bandscribe/internal/rat"
	"bandscribe/internal/score"
	x "bandscribe/internal/xmltree"
)

const Divisions = 960

var types = map[int]string{1: "whole", 2: "half", 4: "quarter", 8: "eighth", 16: "16th", 32: "32nd", 64: "64th"}

var steps = [12]struct {
	step  string
	alter int
}{{"C", 0}, {"C", 1}, {"D", 0}, {"D", 1}, {"E", 0}, {"F", 0}, {"F", 1}, {"G", 0}, {"G", 1}, {"A", 0}, {"A", 1}, {"B", 0}}

type drumDisplay struct {
	step   string
	octave int
	head   string
}

func itoa(i int) *string { return x.Str(strconv.Itoa(i)) }

func pyDiv(a, b int) int { return int(math.Floor(float64(a) / float64(b))) }

func clef(t *score.Track) (sign string, line int, octaveChange int) {
	switch {
	case t.Kind == "drums":
		return "percussion", 2, 0
	case t.Info["staff_clef"] == "F4" && t.Kind == "staff":
		return "F", 4, 0
	case t.Info["staff_clef"] == "C3" && t.Kind == "staff":
		return "C", 3, 0
	case t.Info["staff_clef"] == "C4" && t.Kind == "staff":
		return "C", 4, 0
	case t.Info["staff_clef"] == "G2_8" && t.Kind == "staff": // octave treble for a low voice
		return "G", 2, -1
	case t.Info["staff_clef"] == "G2": // concert-pitch treble, also for a ukulele TAB
		return "G", 2, 0
	case t.Family == "bass":
		if t.Kind == "tab" {
			return "F", 4, -1
		}
		return "F", 4, 0
	case t.Family == "guitar":
		return "G", 2, -1
	}
	return "G", 2, 0
}

func duration(b layout.Beat) int {
	return int(b.LengthQ.Mul(rat.Int(Divisions)).Trunc())
}

func rhythm(el *x.Element, b layout.Beat) {
	el.Sub("type", x.Str(types[b.Duration]))
	for i := 0; i < b.Dots; i++ {
		el.Sub("dot", nil)
	}
	if b.Tuplet != nil {
		tm := el.Sub("time-modification", nil)
		tm.Sub("actual-notes", itoa(b.Tuplet[0]))
		tm.Sub("normal-notes", itoa(b.Tuplet[1]))
	}
}

func drumInstrumentID(partID string, pitch int) string {
	return partID + "-Drum" + strconv.Itoa(pitch)
}

func note(measure *x.Element, t *score.Track, b layout.Beat, n *score.Note, chord bool, voice, octaveShift int, partID string, links techniqueLinks) {
	el := measure.Sub("note", nil)
	if chord {
		el.Sub("chord", nil)
	}
	head := ""
	if t.Kind == "drums" {
		d := drumDisplayOf(n.Pitch)
		head = d.head
		up := el.Sub("unpitched", nil)
		up.Sub("display-step", x.Str(d.step))
		up.Sub("display-octave", itoa(d.octave))
	} else {
		st := steps[((n.Pitch%12)+12)%12]
		p := el.Sub("pitch", nil)
		p.Sub("step", x.Str(st.step))
		if st.alter != 0 {
			p.Sub("alter", itoa(st.alter))
		}
		p.Sub("octave", itoa(pyDiv(n.Pitch, 12)-1+octaveShift))
	}
	el.Sub("duration", itoa(duration(b)))
	tieFrom, tieTo := b.IsTied(n), b.IsTieStart(n)
	if tieFrom {
		el.Sub("tie", nil, "type", "stop")
	}
	if tieTo {
		el.Sub("tie", nil, "type", "start")
	}
	if t.Kind == "drums" {
		el.Sub("instrument", nil, "id", drumInstrumentID(partID, n.Pitch))
	}
	el.Sub("voice", itoa(voice))
	rhythm(el, b)
	techniques := n.Techniques
	if tieFrom {
		techniques = nil
	}
	writeTechniqueNotehead(el, head, techniques)
	technical := t.Kind == "tab" && n.String != nil
	marks := drumArticulations(t, b, n, b.Articulations(n))
	starts, stops := links.start[n], links.stop[n]
	if tieFrom || tieTo || technical || marks != (score.Articulations{}) || len(techniques)+len(starts)+len(stops) > 0 {
		notations := el.Sub("notations", nil)
		if tieFrom {
			notations.Sub("tied", nil, "type", "stop")
		}
		if tieTo {
			notations.Sub("tied", nil, "type", "start")
		}
		writeTechniqueNotations(notations, techniques, starts, stops, n, technical, marks)
	}
	if !tieFrom {
		writeLyric(el, n.Lyric)
	}
	writeTechniquePlayback(el, techniques)
}

func writeVoice(measure *x.Element, track *score.Track, beats []layout.Beat, voice, octaveShift int, partID string, links techniqueLinks, chords []score.Chord, marks *notationState) {
	position := rat.Int(0)
	marks.startVoice()
	for _, beat := range beats {
		writeHarmoniesAt(measure, chords, position)
		position = position.Add(beat.LengthQ)
		if beat.Text != "" {
			direction := measure.Sub("direction", nil, "placement", "above")
			direction.Sub("direction-type", nil).Sub("words", x.Str(beat.Text))
		}
		start := marks.before(measure, beat, voice, octaveShift, partID)
		if beat.Rest {
			el := measure.Sub("note", nil)
			el.Sub("rest", nil)
			el.Sub("duration", itoa(duration(beat)))
			el.Sub("voice", itoa(voice))
			rhythm(el, beat)
		}
		writeFlams(measure, track, beat, voice, partID)
		for i, n := range beat.Notes {
			note(measure, track, beat, n, i > 0, voice, octaveShift, partID, links)
		}
		marks.after(measure, start, beat, voice)
	}
}

// optInt mirrors _sub(parent, tag, value): None leaves the element empty.
func optInt(v *int) *string {
	if v == nil {
		return nil
	}
	return itoa(*v)
}

func build(s *score.Score) (*x.Element, error) {
	bars, err := score.NormalizeSinglePassRepeat(s.Bars)
	if err != nil {
		return nil, err
	}
	root := x.New("score-partwise", "version", "4.0")
	work := root.Sub("work", nil)
	title := s.Title
	if title == "" {
		title = "Untitled"
	}
	work.Sub("work-title", x.Str(title))
	ident := root.Sub("identification", nil)
	enc := ident.Sub("encoding", nil)
	enc.Sub("software", x.Str("BandScribe"))
	ident.Sub("rights", x.Str("Automatic transcription. '?' marks low-confidence notes. Non-commercial use only."))
	partList := root.Sub("part-list", nil)
	for i := 1; i <= len(s.Tracks); i++ {
		t := &s.Tracks[i-1]
		id := "P" + strconv.Itoa(i)
		sp := partList.Sub("score-part", nil, "id", id)
		sp.Sub("part-name", x.Str(t.Name))
		if t.Kind == "drums" {
			var pitches []int
			for _, note := range t.Notes {
				if !slices.Contains(pitches, note.Pitch) {
					pitches = append(pitches, note.Pitch)
				}
			}
			slices.Sort(pitches)
			for _, pitch := range pitches {
				sp.Sub("score-instrument", nil, "id", drumInstrumentID(id, pitch)).
					Sub("instrument-name", x.Str("Percussion (MIDI "+strconv.Itoa(pitch)+")"))
			}
			for _, pitch := range pitches {
				instrument := sp.Sub("midi-instrument", nil, "id", drumInstrumentID(id, pitch))
				instrument.Sub("midi-channel", itoa(10))
				instrument.Sub("midi-unpitched", itoa(pitch+1))
			}
			continue
		}
		sp.Sub("score-instrument", nil, "id", id+"-I1").Sub("instrument-name", x.Str(t.Name)) // readers bind midi-instrument to it
		mi := sp.Sub("midi-instrument", nil, "id", id+"-I1")
		ch := min(16, i)
		if i >= 10 {
			ch = min(16, i+1)
		}
		mi.Sub("midi-channel", itoa(ch))
		mi.Sub("midi-program", itoa(t.MidiProgram+1))
	}
	fifths, hasFifths := s.KeyFifths()
	initialKey := score.KeySignature{Fifths: fifths, Mode: s.KeyMode()}
	if _, ok := s.Key["mode"]; !ok {
		initialKey.Mode = "major"
	}
	for i := 1; i <= len(s.Tracks); i++ {
		t := drumTrack(&s.Tracks[i-1], s.Bars)
		partID := "P" + strconv.Itoa(i)
		part := root.Sub("part", nil, "id", partID)
		lay := layout.TrackVoices(t, s.Bars)
		if err := layout.CheckEditedTiming(t, s.Bars, lay); err != nil {
			return nil, err
		}
		links := findTechniqueLinks(lay)
		sign, line, octaveChange := clef(t)
		octaveShift := 0
		if octaveChange == -1 {
			octaveShift = 1
		}
		var lastSig [2]int
		haveSig := false
		var lastBPM, lastSoundBPM float64
		haveBPM, haveSound := false, false
		marks := newNotation(t)
		for bi, bar := range bars {
			voices := lay[bi]
			measure := part.Sub("measure", nil, "number", strconv.Itoa(bar.Index+1))
			marks.startBar(bar, measure)
			sig := [2]int{bar.Numerator, bar.Denominator}
			writeTime := bar.Index == 0 || !haveSig || sig != lastSig
			barKey := bar.Key
			if barKey == nil && bar.Index == 0 && hasFifths {
				barKey = &initialKey
			}
			writeKey := barKey != nil && t.Kind != "drums"
			if writeTime || writeKey {
				attrs := measure.Sub("attributes", nil)
				if bar.Index == 0 {
					attrs.Sub("divisions", itoa(Divisions))
				}
				if writeKey {
					key := attrs.Sub("key", nil)
					key.Sub("fifths", itoa(barKey.Fifths))
					key.Sub("mode", x.Str(barKey.Mode))
				}
				if writeTime {
					tm := attrs.Sub("time", nil)
					tm.Sub("beats", itoa(bar.Numerator))
					tm.Sub("beat-type", itoa(bar.Denominator))
					lastSig, haveSig = sig, true
				}
				if bar.Index == 0 {
					c := attrs.Sub("clef", nil)
					c.Sub("sign", x.Str(sign))
					if sign != "percussion" {
						c.Sub("line", itoa(line))
					}
					if octaveChange != 0 {
						c.Sub("clef-octave-change", itoa(octaveChange))
					}
					if t.Kind == "tab" && len(t.Tuning) > 0 {
						writeTabTuning(attrs, t)
					}
				}
			}
			startEnding := bar.Endings != 0 && (bi == 0 || bars[bi-1].Endings != bar.Endings || bars[bi-1].RepeatCount > 0)
			if bar.RepeatStart || startEnding {
				barline := measure.Sub("barline", nil, "location", "left")
				if bar.RepeatStart {
					barline.Sub("bar-style", x.Str("heavy-light"))
				}
				if startEnding {
					labels := bar.Endings.Labels()
					barline.Sub("ending", x.Str(strings.Join(labels, "., ")+"."),
						"number", strings.Join(labels, ","), "type", "start")
				}
				if bar.RepeatStart {
					barline.Sub("repeat", nil, "direction", "forward")
				}
			}
			if i == 1 {
				visible := !haveBPM || math.Abs(bar.BPM-lastBPM) >= 1
				if visible {
					d := measure.Sub("direction", nil, "placement", "above")
					met := d.Sub("direction-type", nil).Sub("metronome", nil)
					met.Sub("beat-unit", x.Str("quarter"))
					met.Sub("per-minute", x.Str(strconv.FormatInt(pyfmt.RoundInt(bar.BPM), 10)))
					d.Sub("sound", nil, "tempo", pyfmt.Repr(pyfmt.Round(bar.BPM, 2)))
					lastBPM, haveBPM = bar.BPM, true
					lastSoundBPM, haveSound = bar.BPM, true
				} else if !haveSound || math.Abs(bar.BPM-lastSoundBPM) > 0.005 {
					measure.Sub("sound", nil, "tempo", pyfmt.Repr(pyfmt.Round(bar.BPM, 2)))
					lastSoundBPM, haveSound = bar.BPM, true
				}
			}
			if bar.Section != nil && *bar.Section != "" && i == 1 {
				d := measure.Sub("direction", nil, "placement", "above")
				d.Sub("direction-type", nil).Sub("rehearsal", x.Str(*bar.Section))
			}
			if i == 1 {
				writeBarMarks(measure, bar)
			}
			inline, shifted := splitHarmonies(t.Chords, bar.Index, voices[0])
			writeHarmonies(measure, shifted, bar.Index)
			writeVoice(measure, t, voices[0], 1, octaveShift, partID, links, inline, marks)
			if len(voices[1]) > 0 {
				cursor := 0
				for _, beat := range voices[0] {
					cursor += duration(beat)
				}
				if cursor > 0 {
					measure.Sub("backup", nil).Sub("duration", itoa(cursor))
				}
				writeVoice(measure, t, voices[1], 2, octaveShift, partID, links, nil, marks)
			}
			endEnding := bar.Endings != 0 && (bi+1 == len(bars) || bars[bi+1].Endings != bar.Endings || bar.RepeatCount > 0)
			if bar.RepeatCount > 0 || endEnding {
				barline := measure.Sub("barline", nil, "location", "right")
				if bar.RepeatCount > 0 {
					barline.Sub("bar-style", x.Str("light-heavy"))
				}
				if endEnding {
					kind := "discontinue"
					if bar.RepeatCount > 0 {
						kind = "stop"
					}
					barline.Sub("ending", nil, "number", strings.Join(bar.Endings.Labels(), ","), "type", kind)
				}
				if bar.RepeatCount > 0 {
					barline.Sub("repeat", nil, "direction", "backward", "times", strconv.Itoa(bar.RepeatCount))
				}
			}
		}
		marks.finish()
	}
	return root, nil
}

const header = `<?xml version="1.0" encoding="UTF-8"?>` + "\n" +
	`<!DOCTYPE score-partwise PUBLIC "-//Recordare//DTD MusicXML 4.0 Partwise//EN" "http://www.musicxml.org/dtds/partwise.dtd">` + "\n"

func Bytes(s *score.Score) ([]byte, error) {
	keyboard := prepareKeyboard(s)
	root, err := build(keyboard.written)
	if err != nil {
		return nil, err
	}
	if err := finishKeyboard(root, keyboard); err != nil {
		return nil, err
	}
	x.Indent(root)
	return []byte(header + root.String()), nil
}

func Write(s *score.Score, path string) error {
	data, err := Bytes(s)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}
