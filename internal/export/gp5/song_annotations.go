package gp5

import (
	"slices"
	"strings"

	"bandscribe/internal/layout"
	"bandscribe/internal/rat"
	"bandscribe/internal/score"
)

type voiceLayout struct {
	bars     [][2][]layout.Beat
	previous [2]map[*score.Note]position
}

// trackLayout lays a track out the way encode writes it: exact voices for two-voice tracks and
// imported staves, the single-voice layout otherwise.
func trackLayout(src *score.Track, bars []score.Bar) (voiceLayout, error) {
	var result voiceLayout
	twoVoices := slices.ContainsFunc(src.Notes, func(note score.Note) bool { return note.VoiceNumber() == 2 })
	importedStaff := src.Kind == "staff" && slices.ContainsFunc(src.Notes, func(note score.Note) bool {
		return slices.Contains(note.Sources, "import")
	})
	if twoVoices || importedStaff {
		voices := layout.TrackVoices(src, bars)
		if err := layout.CheckEditedTiming(src, bars, voices); err != nil {
			return result, err
		}
		result.bars = voices
		result.previous[0] = make(map[*score.Note]position)
		if twoVoices {
			result.previous[1] = make(map[*score.Note]position)
		}
		return result, nil
	}
	result.bars = make([][2][]layout.Beat, len(bars))
	for index, beats := range layout.Track(src, bars) {
		result.bars[index][0] = beats
	}
	return result, nil
}

// writeLyrics writes the song header's lyrics block: GP5 keeps one lyrics track, so the first
// track with lyrics wins. Each voice-1 beat that sounds takes one chunk, as alphaTab and Guitar Pro
// apply them; "+" stands for a beat without a syllable. Text is Windows-1252 like every other
// GP5 string, so characters outside it (Japanese lyrics) read back as '?'.
func (w *writer) writeLyrics(tracks []track, layouts []voiceLayout) {
	number, first, text := 0, 0, ""
	for k := range tracks {
		found := false
		var tokens []string
		for index, voices := range layouts[k].bars {
			for _, beat := range voices[0] {
				if beat.Rest {
					continue
				}
				syllable := ""
				for _, note := range beat.Notes {
					if note.Lyric != nil && !beat.IsTied(note) {
						syllable = strings.Join(strings.Fields(note.Lyric.Text), "+")
						if note.Lyric.Syllabic == "begin" || note.Lyric.Syllabic == "middle" {
							syllable += "-"
						}
						break
					}
				}
				if syllable != "" && !found {
					first, found = index, true
				}
				if found {
					if syllable == "" {
						syllable = "+"
					}
					tokens = append(tokens, syllable)
				}
			}
		}
		for len(tokens) > 0 && tokens[len(tokens)-1] == "+" {
			tokens = tokens[:len(tokens)-1]
		}
		if found {
			number, text = k+1, strings.Join(tokens, " ") // position among the written tracks
			break
		}
	}
	w.i32(int64(number))
	for line := range 5 {
		if line == 0 && number > 0 {
			w.i32(int64(first + 1))
			w.intString(text)
			continue
		}
		w.i32(1)
		w.i32(0)
	}
}

func (w *writer) intString(s string) {
	b := cp1252(s)
	w.i32(int64(len(b)))
	w.buf.Write(b)
}

// chordAt is the chord written on beat j of a voice: the track's chord at that position, placed on
// the first voice when both voices have a beat there.
func chordAt(src *score.Track, bar, voice int, voices [2][]layout.Beat, j int) *score.Chord {
	if len(src.Chords) == 0 {
		return nil
	}
	position := rat.Int(0)
	for _, beat := range voices[voice][:j] {
		position = position.Add(beat.LengthQ)
	}
	if voice > 0 {
		primary := rat.Int(0)
		for _, beat := range voices[0] {
			if primary.Equal(position) {
				return nil
			}
			primary = primary.Add(beat.LengthQ)
		}
	}
	for index := range src.Chords {
		chord := &src.Chords[index]
		if chord.Bar == bar && chord.Position().Equal(position) {
			return chord
		}
	}
	return nil
}

// writeChord writes the GP5 chord diagram block (the "new" chord format of GP4 and later).
func (w *writer) writeChord(chord *score.Chord, strings int) {
	w.raw([]byte{1, 0, 0, 0, 0})     // new format, sharp, padding
	w.raw([]byte{0, 0, 0})           // root, type, extension
	w.i32(-1)                        // bass
	w.i32(0)                         // tonality
	w.raw([]byte{0})                 // add
	w.byteSizeString(chord.Name, 21) // name
	w.raw([]byte{0, 0, 0, 0})        // fifth, ninth, eleventh, padding
	first, last := 1, 0
	for _, fret := range chord.Frets {
		last = max(last, fret)
	}
	if last > 4 && !slices.Contains(chord.Frets, 0) {
		first = last
		for _, fret := range chord.Frets {
			if fret > 0 {
				first = min(first, fret)
			}
		}
	}
	w.i32(int64(first))
	for index := range 7 {
		fret := -1
		if index < len(chord.Frets) && index < strings {
			fret = chord.Frets[index]
		}
		w.i32(int64(fret))
	}
	w.raw(make([]byte, 1+5+25)) // no barres, barre frets, starts, ends, omissions, fingering
	w.raw([]byte{1})            // show the diagram
}

func beatWideVibrato(beat *layout.Beat) bool {
	for _, note := range beat.Notes {
		if !beat.IsTied(note) && slices.ContainsFunc(note.Techniques, func(tech score.Technique) bool {
			return tech.Kind == score.WideVibrato
		}) {
			return true
		}
	}
	return false
}
