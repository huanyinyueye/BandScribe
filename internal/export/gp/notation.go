package gp

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"bandscribe/internal/layout"
	"bandscribe/internal/score"
)

// graceBeat marks a beat that prepareNotation inserted for the grace notes of the next beat.
type graceBeat struct {
	kind    string // GPIF GraceNotes: BeforeBeat or OnBeat
	pitches []int  // the score pitch of each written note
}

type beatNotation struct {
	dynamic string // GPIF Dynamic, "" keeps the writer's default
	hairpin score.Hairpin
	text    string
}

// notation carries the score's notation marks from build to the written GPIF tree.
type notation struct {
	sheet *score.Score
	beats map[*gBeat]beatNotation
	notes map[*gNote]*score.NoteMarks
}

// gpifGraceIndex keeps inserted grace beats outside the sent beat list, so code that maps a
// beat's index back to the layout skips them.
const gpifGraceIndex = math.MaxInt32

// prepareNotation reads the marks of every sent beat and inserts the grace-note beats. It runs
// after build, before writeGPIF.
func prepareNotation(g *gScore, sheet *score.Score) *notation {
	marks := &notation{sheet: sheet, beats: map[*gBeat]beatNotation{}, notes: map[*gNote]*score.NoteMarks{}}
	next := ids{}
	for _, tr := range g.tracks {
		for _, bar := range tr.staff.bars {
			next.bar = max(next.bar, bar.id+1)
			for _, voice := range bar.voices {
				for _, beat := range voice.beats {
					next.beat = max(next.beat, beat.id+1)
					for _, note := range beat.notes {
						next.note = max(next.note, note.id+1)
					}
				}
			}
		}
	}
	for _, tr := range g.tracks {
		dynamics := slices.ContainsFunc(tr.sent.Notes, func(note score.Note) bool {
			return note.Marks != nil && note.Marks.Dynamic != ""
		})
		current := map[int]string{}
		for _, bar := range tr.staff.bars {
			for _, voice := range bar.voices {
				sent := tr.sentBars[bar.index][voice.index]
				beats := slices.Clone(voice.beats)
				for _, beat := range beats {
					if beat.index >= len(sent) {
						continue
					}
					source := sent[beat.index]
					fresh := freshNotes(source)
					merged := score.BeatMarks(fresh)
					if merged.Dynamic != "" {
						current[voice.index] = strings.ToUpper(string(merged.Dynamic))
					}
					entry := beatNotation{hairpin: merged.Hairpin, text: merged.Text}
					if dynamics {
						entry.dynamic = current[voice.index]
					}
					marks.beats[beat] = entry
					for index, note := range source.Notes {
						if index < len(beat.notes) && note.Marks != nil && !source.IsTied(note) {
							marks.notes[beat.notes[index]] = note.Marks
						}
					}
					if len(fresh) == len(source.Notes) {
						if grace := insertGraceBeat(voice, beat, fresh, tr.sent, &next); grace != nil {
							marks.beats[grace] = beatNotation{dynamic: entry.dynamic}
						}
					}
				}
			}
		}
	}
	return marks
}

// freshNotes are the beat's notes that start here rather than continue a tie.
func freshNotes(beat layout.Beat) []*score.Note {
	var fresh []*score.Note
	for _, note := range beat.Notes {
		if !beat.IsTied(note) {
			fresh = append(fresh, note)
		}
	}
	return fresh
}

func insertGraceBeat(voice *gVoice, beat *gBeat, notes []*score.Note, track *score.Track, next *ids) *gBeat {
	grace := &graceBeat{kind: "BeforeBeat"}
	inserted := &gBeat{id: next.beat, index: gpifGraceIndex, voice: voice, duration: 16, tupNum: -1, tupDen: -1,
		strLookup: map[float64]*gNote{}, valLookup: map[float64]*gNote{}, grace: grace}
	used := map[int]bool{}
	for _, note := range notes {
		if note.Marks == nil || note.Marks.Grace == nil || note.Marks.Grace.Playable(track, *note) != nil {
			continue
		}
		pitch := note.Marks.Grace.Pitch(*note)
		n := &gNote{id: next.note, fret: nan, str: nan, octave: nan, tone: nan, perc: nan}
		switch track.Kind {
		case "drums":
			n.perc = float64(pitch)
		case "tab":
			stringNumber, fret, _ := score.GracePosition(track, *note, pitch)
			if used[stringNumber] {
				continue
			}
			used[stringNumber] = true
			n.str, n.fret = float64(len(track.Tuning)-stringNumber+1), float64(fret)
		default:
			n.octave = math.Floor(float64(pitch) / 12)
			n.tone = math.Mod(float64(pitch), 12)
		}
		if note.Marks.Grace.OnBeat {
			grace.kind = "OnBeat"
		}
		next.note++
		grace.pitches = append(grace.pitches, pitch)
		inserted.addNote(n)
		inserted.valLookup[key(n.realValue())] = n
	}
	if len(inserted.notes) == 0 {
		return nil
	}
	next.beat++
	position := slices.Index(voice.beats, beat)
	voice.beats = slices.Insert(voice.beats, position, inserted)
	return inserted
}

// expectedGraceNotes are the read-back signatures of the inserted grace notes.
func expectedGraceNotes(t *gTrack) []noteSignature {
	var out []noteSignature
	for _, bar := range t.staff.bars {
		for _, voice := range bar.voices {
			for _, beat := range voice.beats {
				if beat.grace == nil {
					continue
				}
				for index, n := range beat.notes {
					signature := noteSignature{bar.index, float64(beat.grace.pitches[index]), nil, nil, 0, voice.index + 1, 0}
					if t.sent.Kind == "tab" {
						signature[2], signature[3] = float64(len(t.sent.Tuning))-n.str+1, n.fret
					}
					out = append(out, signature)
				}
			}
		}
	}
	return out
}

var gpifFingers = map[score.Finger]string{"thumb": "P", "index": "I", "middle": "M", "ring": "A", "little": "C"}

var gpifDirections = map[score.Direction][2]string{
	"fine": {"Target", "Fine"}, "segno": {"Target", "Segno"}, "segno_segno": {"Target", "SegnoSegno"},
	"coda": {"Target", "Coda"}, "double_coda": {"Target", "DoubleCoda"},
	"da_capo": {"Jump", "DaCapo"}, "da_capo_al_coda": {"Jump", "DaCapoAlCoda"},
	"da_capo_al_double_coda": {"Jump", "DaCapoAlDoubleCoda"}, "da_capo_al_fine": {"Jump", "DaCapoAlFine"},
	"dal_segno": {"Jump", "DaSegno"}, "dal_segno_al_coda": {"Jump", "DaSegnoAlCoda"},
	"dal_segno_al_double_coda": {"Jump", "DaSegnoAlDoubleCoda"}, "dal_segno_al_fine": {"Jump", "DaSegnoAlFine"},
	"dal_segno_segno": {"Jump", "DaSegnoSegno"}, "dal_segno_segno_al_coda": {"Jump", "DaSegnoSegnoAlCoda"},
	"dal_segno_segno_al_double_coda": {"Jump", "DaSegnoSegnoAlDoubleCoda"},
	"dal_segno_segno_al_fine":        {"Jump", "DaSegnoSegnoAlFine"},
	"to_coda":                        {"Jump", "DaCoda"}, "to_double_coda": {"Jump", "DaDoubleCoda"},
}

// decorate writes the prepared marks into the GPIF tree that writeGPIF built.
func (marks *notation) decorate(root *node, g *gScore) {
	beatNodes, noteNodes := map[string]*node{}, map[string]*node{}
	for _, beat := range elements(root.child("Beats")) {
		id, _ := beat.attr("id")
		beatNodes[id] = beat
	}
	for _, note := range elements(root.child("Notes")) {
		id, _ := note.attr("id")
		noteNodes[id] = note
	}
	for _, tr := range g.tracks {
		for _, bar := range tr.staff.bars {
			for _, voice := range bar.voices {
				for _, beat := range voice.beats {
					element := beatNodes[strconv.Itoa(beat.id)]
					if element == nil {
						continue
					}
					if beat.grace != nil {
						insertBefore(element, "Rhythm", "GraceNotes").setText(beat.grace.kind)
					}
					if entry, ok := marks.beats[beat]; ok {
						entry.write(element)
					}
					for _, note := range beat.notes {
						if mark := marks.notes[note]; mark != nil {
							writeFingers(noteNodes[strconv.Itoa(note.id)], mark)
						}
					}
				}
			}
		}
	}
	for index, master := range elements(root.child("MasterBars")) {
		if index < len(marks.sheet.Bars) {
			writeBarMarks(master, marks.sheet.Bars[index])
		}
	}
	marks.writeTempoChanges(root.child("MasterTrack").child("Automations"), g)
}

func (entry beatNotation) write(element *node) {
	if entry.dynamic != "" {
		if dynamic := element.child("Dynamic"); dynamic != nil {
			dynamic.setText(entry.dynamic)
		}
	}
	if entry.hairpin != "" {
		hairpin := "Crescendo"
		if entry.hairpin == score.Decrescendo {
			hairpin = "Decrescendo"
		}
		insertBefore(element, "Rhythm", "Hairpin").setText(hairpin)
	}
	if entry.text != "" {
		if free := element.child("FreeText"); free != nil {
			free.setCData(free.text + " " + entry.text)
		} else {
			insertBefore(element, "Rhythm", "FreeText").setCData(entry.text)
		}
	}
}

func writeFingers(element *node, marks *score.NoteMarks) {
	if element == nil {
		return
	}
	if finger := gpifFingers[marks.LeftFinger]; finger != "" {
		insertBefore(element, "InstrumentArticulation", "LeftFingering").setText(finger)
	}
	if finger := gpifFingers[marks.RightFinger]; finger != "" {
		insertBefore(element, "InstrumentArticulation", "RightFingering").setText(finger)
	}
}

func writeBarMarks(master *node, bar score.Bar) {
	marks := bar.Marks
	if marks.Empty() {
		return
	}
	if len(marks.Directions) > 0 {
		directions := master.add("Directions")
		for _, direction := range marks.Directions {
			if tag := gpifDirections[direction]; tag[0] != "" {
				directions.add(tag[0]).setText(tag[1])
			}
		}
	}
	if len(marks.Fermatas) > 0 {
		fermatas := master.add("Fermatas")
		for _, fermata := range marks.Fermatas {
			if !fermata.Inside(bar) {
				continue
			}
			kind := "Medium"
			switch fermata.Kind {
			case "short":
				kind = "Short"
			case "long":
				kind = "Long"
			}
			element := fermatas.add("Fermata")
			element.add("Type").setText(kind)
			element.add("Length").setText("0.5")
			element.add("Offset").setText(fermata.Position().String())
		}
	}
}

// writeTempoChanges labels the bar's first tempo automation accel. or rit. and makes it linear,
// adding an automation at the bar's current tempo when the bar has none.
func (marks *notation) writeTempoChanges(automations *node, g *gScore) {
	if automations == nil {
		return
	}
	current := 120.0
	for index, master := range g.masterBars {
		if len(master.tempos) > 0 && master.tempos[0].ratio == 0 {
			current = master.tempos[0].value
		}
		bar := marks.sheet.Bars[min(index, len(marks.sheet.Bars)-1)]
		if bar.Marks == nil || bar.Marks.TempoChange == "" {
			if len(master.tempos) > 0 {
				current = master.tempos[len(master.tempos)-1].value
			}
			continue
		}
		var target *node
		for _, automation := range elements(automations) {
			if childText(automation, "Type") == "Tempo" && childText(automation, "Bar") == strconv.Itoa(index) &&
				childText(automation, "Position") == "0" {
				target = automation
				break
			}
		}
		if target == nil {
			tempoAutomationNode(automations, index, "0", true, current)
			target = automations.children[len(automations.children)-1]
		}
		target.child("Linear").setText("true")
		target.child("Visible").setText("true")
		target.add("Text").setText(bar.Marks.TempoChange.Label())
		if len(master.tempos) > 0 {
			current = master.tempos[len(master.tempos)-1].value
		}
	}
}

// insertBefore adds a child named name before the first child named anchor (or at the end).
func insertBefore(parent *node, anchor, name string) *node {
	child := &node{name: name}
	for index, existing := range parent.children {
		if existing.name == anchor {
			parent.children = slices.Insert(parent.children, index, child)
			return child
		}
	}
	parent.children = append(parent.children, child)
	return child
}
