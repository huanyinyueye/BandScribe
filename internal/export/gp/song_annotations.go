package gp

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"bandscribe/internal/layout"
	"bandscribe/internal/rat"
	"bandscribe/internal/score"
)

func writeSongBeat(parent *node, beat *gBeat) {
	voice, bar := beat.voice, beat.voice.bar
	track := bar.staff.track
	beats := track.sentBars[bar.index][voice.index]
	if beat.index >= len(beats) {
		return
	}
	if len(track.sent.Chords) > 0 {
		position := rat.Int(0)
		for _, previous := range beats[:beat.index] {
			position = position.Add(previous.LengthQ)
		}
		playChord := true
		if voice.index > 0 {
			primaryPosition := rat.Int(0)
			for _, primaryBeat := range track.sentBars[bar.index][0] {
				if primaryPosition.Equal(position) {
					playChord = false
					break
				}
				primaryPosition = primaryPosition.Add(primaryBeat.LengthQ)
			}
		}
		if playChord {
			for index, chord := range track.sent.Chords {
				if chord.Bar == bar.index && chord.Position().Equal(position) {
					parent.add("Chord").setText(strconv.Itoa(index))
					break
				}
			}
		}
	}
	lyrics := beatLyrics(beats[beat.index])
	if len(lyrics) > 0 {
		lines := parent.add("Lyrics")
		for _, lyric := range lyrics {
			lines.add("Line").setCData(lyric)
		}
	}
}

func beatLyrics(beat layout.Beat) []string {
	var lyrics []string
	for _, note := range beat.Notes {
		if note.Lyric != nil && !beat.IsTied(note) {
			text := note.Lyric.Text
			if note.Lyric.Syllabic == "begin" || note.Lyric.Syllabic == "middle" {
				text += "-"
			}
			lyrics = append(lyrics, text)
		}
	}
	return lyrics
}

func writeSongLyrics(parent *node, track *gTrack) {
	lyrics := parent.add("Lyrics").setAttr("dispatched", "true")
	found, firstBar := false, 0
	var tokens []string
	for index, voices := range track.sentBars {
		for _, beat := range voices[0] {
			if beat.Rest {
				continue
			}
			text := beatLyrics(beat)
			if len(text) > 0 {
				if !found {
					firstBar, found = index, true
				}
				tokens = append(tokens, strings.Join(strings.Fields(text[0]), "+"))
			} else {
				tokens = append(tokens, "+")
			}
		}
		if !found {
			tokens = tokens[:0]
		}
	}
	if found {
		for len(tokens) > 0 && tokens[len(tokens)-1] == "+" {
			tokens = tokens[:len(tokens)-1]
		}
		line := lyrics.add("Line")
		line.add("Text").setCData(strings.Join(tokens, " "))
		line.add("Offset").setText(strconv.Itoa(firstBar))
	}
}

func writeSongChords(properties *node, track *score.Track) {
	for _, name := range []string{"DiagramCollection", "DiagramWorkingSet"} {
		items := properties.add("Property").setAttr("name", name).add("Items")
		for index, chord := range track.Chords {
			writeSongChord(items, index, chord)
		}
	}
}

func writeSongChord(items *node, index int, chord score.Chord) {
	item := items.add("Item").setAttr("id", strconv.Itoa(index)).setAttr("name", chord.Name)
	if len(chord.Frets) == 0 {
		return
	}
	base, last := diagramFrets(chord.Frets)
	diagram := item.add("Diagram").setAttr("stringCount", strconv.Itoa(len(chord.Frets))).
		setAttr("fretCount", strconv.Itoa(max(5, last-base+1))).setAttr("baseFret", strconv.Itoa(base)).
		setAttr("barStates", strings.TrimSpace(strings.Repeat("1 ", len(chord.Frets))))
	for index, fret := range chord.Frets {
		if fret >= 0 {
			diagram.add("Fret").setAttr("string", strconv.Itoa(len(chord.Frets)-index-1)).
				setAttr("fret", strconv.Itoa(fret-base))
		}
	}
	diagram.add("Fingering")
	for _, property := range []struct{ name, value string }{
		{"ShowName", "true"}, {"ShowDiagram", "true"}, {"ShowFingering", "false"},
	} {
		diagram.add("Property").setAttr("name", property.name).setAttr("type", "bool").setAttr("value", property.value)
	}
	root, quality, bass := score.SplitChordName(chord.Name)
	if root == "" {
		return
	}
	model := diagram.add("Chord")
	writeSongChordNote(model, "KeyNote", root)
	if bass == "" {
		bass = root
	}
	writeSongChordNote(model, "BassNote", bass)
	for _, kind := range score.ChordQualities {
		if kind.Suffix == quality {
			for _, interval := range kind.Intervals[1:] {
				writeSongDegree(model, interval, kind.Suffix)
			}
			break
		}
	}
}

func diagramFrets(frets []int) (base, last int) {
	for _, fret := range frets {
		last = max(last, fret)
	}
	if !slices.Contains(frets, 0) && last > 4 {
		base = last
		for _, fret := range frets {
			if fret > 0 {
				base = min(base, fret)
			}
		}
		base--
	}
	return base, last
}

func writeSongChordNote(parent *node, tag, pitch string) {
	accidental := "Natural"
	if strings.HasSuffix(pitch, "#") {
		accidental = "Sharp"
	} else if strings.HasSuffix(pitch, "b") {
		accidental = "Flat"
	}
	parent.add(tag).setAttr("step", pitch[:1]).setAttr("accidental", accidental)
}

func writeSongDegree(parent *node, interval int, suffix string) {
	degrees := map[int][2]string{
		2: {"Second", "Major"}, 3: {"Third", "Minor"}, 4: {"Third", "Major"},
		5: {"Fourth", "Perfect"}, 6: {"Fifth", "Diminished"}, 7: {"Fifth", "Perfect"},
		8: {"Fifth", "Augmented"}, 9: {"Sixth", "Major"}, 10: {"Seventh", "Minor"}, 11: {"Seventh", "Major"},
	}
	degree := degrees[interval]
	if interval == 2 && strings.HasSuffix(suffix, "9") {
		degree[0] = "Ninth"
	}
	if interval == 5 && strings.HasSuffix(suffix, "11") {
		degree[0] = "Eleventh"
	}
	if interval == 9 && strings.HasSuffix(suffix, "13") {
		degree = [2]string{"Thirteenth", "Major"}
	}
	if interval == 9 && suffix == "dim7" {
		degree = [2]string{"Seventh", "Diminished"}
	}
	if degree[0] == "" {
		panic(fmt.Sprintf("unknown chord degree: %d", interval))
	}
	parent.add("Degree").setAttr("interval", degree[0]).setAttr("alteration", degree[1]).setAttr("omitted", "false")
}
