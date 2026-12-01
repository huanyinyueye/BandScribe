package gp

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"bandscribe/internal/score"
)

// keyboardSplit is the score build() sees: each grand-staff track written as a right-hand track
// followed by its left hand. finish folds every pair back into one track with two staves.
type keyboardSplit struct {
	original *score.Score
	split    *score.Score
	grand    map[int]bool // split index of each right-hand track
}

func splitKeyboard(s *score.Score) keyboardSplit {
	split, grand := score.SplitGrandStaves(s)
	k := keyboardSplit{original: s, split: split, grand: map[int]bool{}}
	for _, index := range grand {
		k.grand[index] = true
	}
	return k
}

// needed reports whether the file differs from what build() wrote.
func (k keyboardSplit) needed() bool {
	if len(k.grand) > 0 {
		return true
	}
	for _, track := range k.original.Tracks {
		if track.Transposition() != 0 || track.Info["sustain_pedal"] != nil {
			return true
		}
	}
	return false
}

// finish rewrites score.gpif: merged grand staves, display transposition and sustain pedal
// automations. It also replaces the part and layout configurations in files.
func (k keyboardSplit) finish(gpif []byte, g *gScore, files [][2]any) ([]byte, error) {
	doc, err := parseXML(string(gpif))
	if err != nil {
		return nil, err
	}
	if len(doc.children) == 0 || doc.children[0].name != "GPIF" {
		return nil, fmt.Errorf("score.gpif has no GPIF root")
	}
	root := doc.children[0]
	tracksNode := root.child("Tracks")
	tracks := elements(tracksNode)
	if len(tracks) != len(g.tracks) {
		return nil, fmt.Errorf("score.gpif has %d tracks, expected %d", len(tracks), len(g.tracks))
	}
	notes := map[string]*node{}
	for _, note := range elements(root.child("Notes")) {
		id, _ := note.attr("id")
		notes[id] = note
	}
	bars, voices, beats := byID(root.child("Bars")), byID(root.child("Voices")), byID(root.child("Beats"))
	var masterBarIDs [][]string
	for _, masterBar := range elements(root.child("MasterBars")) {
		masterBarIDs = append(masterBarIDs, strings.Fields(childText(masterBar, "Bars")))
	}

	kept := &gScore{}
	splitIndex, staffIndex := 0, 0
	var finalTracks []*node
	for _, track := range k.original.Tracks {
		trackNode := tracks[splitIndex]
		kept.tracks = append(kept.tracks, g.tracks[splitIndex])
		staves := 1
		if k.grand[splitIndex] {
			left := elements(tracks[splitIndex+1].child("Staves"))
			staffNode := trackNode.child("Staves")
			staffNode.children = append(staffNode.children, left...)
			staves = 2
		}
		if shift := track.Transposition(); shift != 0 {
			octave := int(math.Floor(float64(shift) / 12))
			transpose := trackNode.child("Transpose")
			transpose.child("Chromatic").setText(strconv.Itoa(shift - 12*octave))
			transpose.child("Octave").setText(strconv.Itoa(octave))
			for _, ids := range masterBarIDs {
				for staff := staffIndex; staff < staffIndex+staves && staff < len(ids); staff++ {
					if err := transposeBar(bars[ids[staff]], voices, beats, notes, shift); err != nil {
						return nil, err
					}
				}
			}
		}
		spans, err := track.SustainPedals(k.original.Bars)
		if err != nil {
			return nil, err
		}
		writePedals(trackNode, spans, k.original.Bars)
		finalTracks = append(finalTracks, trackNode)
		splitIndex += staves
		staffIndex += staves
	}
	ids := make([]string, len(finalTracks))
	for index, trackNode := range finalTracks {
		ids[index] = strconv.Itoa(index)
		trackNode.setAttr("id", ids[index])
	}
	tracksNode.children = finalTracks
	root.child("MasterTrack").child("Tracks").setText(strings.Join(ids, " "))
	for index := range files {
		switch files[index][0] {
		case "Content/PartConfiguration":
			files[index][1] = partConfiguration(kept)
		case "Content/LayoutConfiguration":
			files[index][1] = layoutConfiguration(kept)
		}
	}
	var b strings.Builder
	b.WriteString("<?xml version='1.0' encoding='utf-8'?>\n")
	etWrite(&b, root)
	return []byte(b.String()), nil
}

func byID(parent *node) map[string]*node {
	out := map[string]*node{}
	for _, el := range elements(parent) {
		id, _ := el.attr("id")
		out[id] = el
	}
	return out
}

// transposeBar rewrites each note's TransposedPitch to the written pitch (concert − shift).
func transposeBar(bar *node, voices, beats, notes map[string]*node, shift int) error {
	if bar == nil {
		return nil
	}
	for _, voiceID := range strings.Fields(childText(bar, "Voices")) {
		voice := voices[voiceID]
		if voice == nil {
			continue
		}
		for _, beatID := range strings.Fields(childText(voice, "Beats")) {
			for _, noteID := range strings.Fields(childText(beats[beatID], "Notes")) {
				note := notes[noteID]
				if note == nil {
					continue
				}
				var midi, transposed *node
				for _, property := range elements(note.child("Properties")) {
					switch name, _ := property.attr("name"); name {
					case "Midi":
						midi = property.child("Number")
					case "TransposedPitch":
						transposed = property.child("Pitch")
					}
				}
				if midi == nil || transposed == nil {
					continue
				}
				concert, err := strconv.Atoi(strings.TrimSpace(midi.text))
				if err != nil {
					return fmt.Errorf("note %s: %w", noteID, err)
				}
				spelled, octave, err := resolveSpelling(0, float64(concert-shift))
				if err != nil {
					return err
				}
				transposed.child("Step").setText(steps[spelled.degree])
				transposed.child("Accidental").setText(accidentals[spelled.offset+2])
				transposed.child("Octave").setText(jsString(octave + 1))
			}
		}
	}
	return nil
}

func writePedals(track *node, spans []score.PedalSpan, bars []score.Bar) {
	if len(spans) == 0 {
		return
	}
	automations := track.child("Automations")
	if automations == nil {
		automations = track.add("Automations")
	}
	for _, mark := range score.PedalMarks(spans) {
		ratio := mark.PosQ.Div(bars[mark.Bar].LengthQ())
		value := "0 3"
		if mark.Down {
			value = "0 1"
		}
		automation := automations.add("Automation")
		automation.add("Type").setText("SustainPedal")
		automation.add("Linear").setText("false")
		automation.add("Bar").setText(strconv.Itoa(mark.Bar))
		automation.add("Position").setText(jsString(ratio.Float()))
		automation.add("Visible").setText("true")
		automation.add("Value").setText(value)
	}
}
