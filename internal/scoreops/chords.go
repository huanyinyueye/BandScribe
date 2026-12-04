package scoreops

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"sort"

	"bandscribe/internal/harmony"
	"bandscribe/internal/layout"
	"bandscribe/internal/rat"
	"bandscribe/internal/score"
)

// ChordSuggestion is an inferred (or saved) chord with its ranked alternatives and its function
// in the score's key. Candidates are recomputed from the notes and never stored.
type ChordSuggestion struct {
	score.Chord
	Roman      string              `json:"roman,omitempty"`
	Candidates []harmony.Candidate `json:"candidates"`
}

const chordCandidates = 4

// How much each family's notes count toward the harmony. Vocals mostly carry melody (passing
// tones); bass notes count, but mainly decide the bass of the chord.
var familyWeight = map[string]float64{"guitar": 1, "piano": 1, "keys": 1, "strings": 0.8, "other": 0.6, "bass": 0.7, "vocals": 0.3}

// changePenalty is what a chord change between two beats costs, in candidate score units.
const changePenalty = 0.18

type timedNote struct {
	start, end float64 // quarter notes from the start of the song
	pitch      int
	weight     float64
	bass       bool
}

type harmonyContext struct {
	sheet   *score.Score
	notes   []timedNote // sorted by start
	longest float64
	key     harmony.Key
	hasKey  bool
	flats   bool
}

// newHarmonyContext gathers the notes of the source tracks (every pitched track when sources is
// empty).
func newHarmonyContext(sheet *score.Score, sources []string) harmonyContext {
	context := harmonyContext{sheet: sheet}
	context.key, context.hasKey = harmony.KeyOf(sheet)
	context.flats = context.hasKey && context.key.Fifths() < 0
	for index := range sheet.Tracks {
		track := &sheet.Tracks[index]
		if track.Kind == "drums" || (len(sources) > 0 && !slices.Contains(sources, track.ID)) {
			continue
		}
		family := cmp.Or(familyWeight[track.Family], 0.6)
		for _, note := range track.Notes {
			if note.Bar < 0 || note.Bar >= len(sheet.Bars) || note.Pitch < 0 || note.Pitch > 127 || note.DurQ.Sign() <= 0 {
				continue
			}
			start := sheet.Bars[note.Bar].StartQ.Add(note.PosQ).Float()
			weight := family * max(note.Conf, 0.2)
			if note.LowConf {
				weight /= 2
			}
			context.notes = append(context.notes, timedNote{start, start + note.DurQ.Float(), note.Pitch, weight, track.Family == "bass"})
			context.longest = max(context.longest, note.DurQ.Float())
		}
	}
	slices.SortFunc(context.notes, func(left, right timedNote) int { return cmp.Compare(left.start, right.start) })
	return context
}

type beatProfile struct {
	harmony.Profile
	bassWeights [12]float64
}

// profile sums the notes sounding in [start, end) quarter notes. The bass is the bass track's
// strongest pitch class, or without one the lowest note that sounds for a quarter of the window.
func (context harmonyContext) profile(start, end float64) beatProfile {
	result := beatProfile{Profile: harmony.Profile{Bass: -1}}
	first := sort.Search(len(context.notes), func(index int) bool { return context.notes[index].start >= start-context.longest })
	lowest, lowestFromBass := 128, false
	for _, note := range context.notes[first:] {
		if note.start >= end {
			break
		}
		overlap := min(note.end, end) - max(note.start, start)
		if overlap <= 0 {
			continue
		}
		class := note.pitch % 12
		result.Weights[class] += decayed(note.start, max(note.start, start), min(note.end, end)) * note.weight
		if overlap < (end-start)/4 {
			continue
		}
		if note.bass {
			result.bassWeights[class] += overlap * note.weight
			if !lowestFromBass || note.pitch < lowest {
				lowest, lowestFromBass = note.pitch, true
			}
		} else if !lowestFromBass && note.pitch < lowest {
			lowest = note.pitch
		}
	}
	if lowestFromBass {
		result.Bass = argmax(result.bassWeights)
	} else if lowest < 128 {
		result.Bass = lowest % 12
		result.bassWeights[result.Bass] = 1
	}
	return result
}

// sustainDecay (quarter notes) fades a note's weight after its attack: a chord held for a beat
// counts almost fully, a pad or a mistranscribed note held for bars stops colouring every later
// chord.
const sustainDecay = 3.0

// decayed is the integral of exp(-(t-onset)/sustainDecay) over [from, to).
func decayed(onset, from, to float64) float64 {
	return sustainDecay * (math.Exp(-(from-onset)/sustainDecay) - math.Exp(-(to-onset)/sustainDecay))
}

func argmax(values [12]float64) int {
	best := 0
	for index, value := range values {
		if value > values[best] {
			best = index
		}
	}
	return best
}

func (context harmonyContext) recognize(profile beatProfile) []harmony.Candidate {
	candidates := harmony.Recognize(profile.Profile, chordCandidates, context.flats)
	if context.hasKey {
		for index := range candidates {
			candidates[index].Roman = harmony.Roman(candidates[index].Name, context.key)
		}
	}
	return candidates
}

type chordBeat struct {
	bar        int
	pos        rat.Q // in the bar
	endPos     rat.Q
	start, end float64
	profile    beatProfile
	candidates []harmony.Candidate
}

// beats splits bars first..last into beats (dotted quarters in compound meters).
func (context harmonyContext) beats(first, last int) []chordBeat {
	var beats []chordBeat
	for index := first; index <= last; index++ {
		bar := context.sheet.Bars[index]
		step := bar.BeatQ()
		if bar.Denominator == 8 && bar.Numerator%3 == 0 && bar.Numerator > 3 {
			step = rat.New(3, 2)
		}
		for pos := rat.Int(0); pos.Less(bar.LengthQ()); pos = pos.Add(step) {
			start := bar.StartQ.Add(pos).Float()
			endPos := rat.Min(pos.Add(step), bar.LengthQ())
			end := bar.StartQ.Add(endPos).Float()
			beat := chordBeat{bar: index, pos: pos, endPos: endPos, start: start, end: end, profile: context.profile(start, end)}
			beat.candidates = context.recognize(beat.profile)
			beats = append(beats, beat)
		}
	}
	return beats
}

type chordSegment struct {
	first, last int // beat indices, inclusive
	candidates  []harmony.Candidate
}

// segments labels every beat with one of its candidates (Viterbi: candidate score minus a
// penalty per change; silent beats extend the chord before them), then names each run of
// equal labels from its summed profile.
func (context harmonyContext) segments(beats []chordBeat) []chordSegment {
	type state struct {
		score float64
		from  int
	}
	var voiced []int
	for index, beat := range beats {
		if len(beat.candidates) > 0 {
			voiced = append(voiced, index)
		}
	}
	if len(voiced) == 0 {
		return nil
	}
	table := make([][]state, len(voiced))
	for step, index := range voiced {
		candidates := beats[index].candidates
		table[step] = make([]state, len(candidates))
		for current, candidate := range candidates {
			table[step][current] = state{candidate.Score, -1}
			if step == 0 {
				continue
			}
			previous := beats[voiced[step-1]].candidates
			best := state{score: -1e9}
			for from, before := range previous {
				total := table[step-1][from].score + candidate.Score
				if before.Name != candidate.Name {
					total -= changePenalty
				}
				if total > best.score {
					best = state{total, from}
				}
			}
			table[step][current] = best
		}
	}
	labels := make([]string, len(voiced))
	choice := 0
	for index, value := range table[len(table)-1] {
		if value.score > table[len(table)-1][choice].score {
			choice = index
		}
	}
	for step := len(voiced) - 1; step >= 0; step-- {
		labels[step] = beats[voiced[step]].candidates[choice].Name
		choice = table[step][choice].from
	}
	var segments []chordSegment
	for step := 0; step < len(voiced); {
		end := step
		for end+1 < len(voiced) && labels[end+1] == labels[step] {
			end++
		}
		lastBeat := len(beats) - 1
		if end+1 < len(voiced) {
			lastBeat = voiced[end+1] - 1
		}
		total := beatProfile{Profile: harmony.Profile{Bass: -1}}
		for _, beat := range beats[voiced[step] : lastBeat+1] {
			total.Add(beat.profile.Profile)
			for class, weight := range beat.profile.bassWeights {
				total.bassWeights[class] += weight
			}
		}
		if total.bassWeights != [12]float64{} {
			total.Bass = argmax(total.bassWeights)
		}
		segment := chordSegment{voiced[step], lastBeat, context.recognize(total)}
		if count := len(segments); count > 0 && segments[count-1].candidates[0].Name == segment.candidates[0].Name {
			segments[count-1].last = segment.last
		} else {
			segments = append(segments, segment)
		}
		step = end + 1
	}
	return segments
}

// inferChords names the chords of bars first..last from every source track and places each
// change on a beat of the target track (the first beat inside the chord's span).
func inferChords(sheet *score.Score, track *score.Track, sources []string, first, last int) []ChordSuggestion {
	context := newHarmonyContext(sheet, sources)
	beats := context.beats(first, last)
	voices := layout.TrackVoices(track, sheet.Bars)
	var chords []ChordSuggestion
	previous := ""
	for _, segment := range context.segments(beats) {
		best := segment.candidates[0]
		if best.Name == previous {
			continue
		}
		bar, position, found := placeChord(voices, beats[segment.first:segment.last+1])
		if !found {
			continue
		}
		previous = best.Name
		chord := score.Chord{Bar: bar, PosQ: position.String(), Name: best.Name, Confidence: harmony.Confidence(segment.candidates)}
		chord.Frets = playedDiagram(track, voices[bar], position, best)
		chords = append(chords, ChordSuggestion{chord, best.Roman, segment.candidates})
	}
	return chords
}

// placeChord finds the target track's first sounding beat inside the span of beats.
func placeChord(voices [][2][]layout.Beat, span []chordBeat) (int, rat.Q, bool) {
	for index, beat := range span {
		if index > 0 && beat.bar == span[index-1].bar {
			continue
		}
		limit := beat.endPos
		for _, later := range span[index:] {
			if later.bar == beat.bar {
				limit = later.endPos
			}
		}
		for _, slot := range chordSlots(voices[beat.bar]) {
			if !slot.Less(beat.pos) && slot.Less(limit) && soundsAt(voices[beat.bar], slot) {
				return beat.bar, slot, true
			}
		}
	}
	return 0, rat.Int(0), false
}

// soundsAt reports whether a note (not a rest) starts at the slot in either voice.
func soundsAt(voices [2][]layout.Beat, target rat.Q) bool {
	for _, beats := range voices {
		position := rat.Int(0)
		for _, beat := range beats {
			if position.Equal(target) && !beat.Rest {
				return true
			}
			position = position.Add(beat.LengthQ)
		}
	}
	return false
}

// playedDiagram keeps the frets the guitar plays at the chord when they fit the chord's tones.
func playedDiagram(track *score.Track, voices [2][]layout.Beat, position rat.Q, chord harmony.Candidate) []int {
	frets := diagramAt(track, voices, position)
	tuning := track.SoundingTuning()
	for index, fret := range frets {
		if fret >= 0 && !slices.Contains(chord.Tones, (tuning[index]+fret)%12) && (tuning[index]+fret)%12 != chord.Bass {
			return nil
		}
	}
	return frets
}

// chordsAround returns the suggestions for one bar, analysed with a bar of context on each side,
// and the candidates of every chord slot in the bar.
func chordsAround(sheet *score.Score, track *score.Track, sources []string, bar int) ([]ChordSuggestion, map[string][]harmony.Candidate) {
	first, last := max(0, bar-1), min(len(sheet.Bars)-1, bar+1)
	var suggestions []ChordSuggestion
	for _, chord := range inferChords(sheet, track, sources, first, last) {
		if chord.Bar == bar {
			suggestions = append(suggestions, chord)
		}
	}
	context := newHarmonyContext(sheet, sources)
	slots := map[string][]harmony.Candidate{}
	voices := layout.TrackVoices(track, sheet.Bars)[bar]
	positions := chordSlots(voices)
	start := sheet.Bars[bar].StartQ
	step := sheet.Bars[bar].BeatQ()
	for index, slot := range positions {
		end := slot.Add(step)
		if index+1 < len(positions) && positions[index+1].Less(end) {
			end = rat.Max(positions[index+1], slot.Add(step.Div(rat.Int(2))))
		}
		end = rat.Min(end, sheet.Bars[bar].LengthQ())
		if candidates := context.recognize(context.profile(start.Add(slot).Float(), start.Add(end).Float())); len(candidates) > 0 {
			slots[slot.String()] = candidates
		}
	}
	return nonNil(suggestions), slots
}

// SongKey is the score's key as chord functions read it.
type SongKey struct {
	harmony.Key
	Name string `json:"name"`
}

func init() {
	register("set-key", setKey)
}

// setKey corrects the detected key: the key signature, and the reference for Roman numerals.
func setKey(sheet *score.Score, data json.RawMessage) error {
	var options harmony.Key
	if err := decodeOptions(data, &options); err != nil {
		return err
	}
	if options.Tonic < 0 || options.Tonic > 11 || (options.Mode != "major" && options.Mode != "minor") {
		return fmt.Errorf("%w: a tonic 0-11 and mode major or minor are required", ErrInvalid)
	}
	if sheet.Key == nil {
		sheet.Key = map[string]any{}
	}
	sheet.Key["tonic"] = float64(options.Tonic)
	sheet.Key["mode"] = options.Mode
	sheet.Key["fifths"] = float64(options.Fifths())
	sheet.Key["name"] = options.Name()
	return nil
}
