package arrange

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"bandscribe/internal/rat"
	"bandscribe/internal/score"
	"bandscribe/internal/tab"
	"bandscribe/internal/transcription"
)

// Options are the 進階模式 choices of 換成…; the zero value is the simple-mode default.
type Options struct {
	// Line picks what a part with fewer voices keeps: "auto" (top line, or the lowest for
	// bass instruments), "top" or "bottom".
	Line string `json:"line,omitempty"`
	// Octave forces the whole-part octave shift instead of the best range fit.
	Octave *int `json:"octave,omitempty"`
	// Split is the keyboard hand split (MIDI pitch, default 60).
	Split int `json:"split,omitempty"`
}

// Report says what the re-arranging changed.
type Report struct {
	Instrument string `json:"instrument"`
	Octave     int    `json:"octave"`
	Kept       int    `json:"kept"`
	Folded     int    `json:"folded"`  // notes moved by an octave to fit the range
	Dropped    int    `json:"dropped"` // notes no player could add (voicing, fingering)
}

type item struct {
	note       score.Note
	start, end rat.Q
}

// Convert returns source re-arranged for target. The result always passes Check.
func Convert(source score.Track, bars []score.Bar, target Instrument, options Options) (score.Track, Report, error) {
	report := Report{Instrument: target.ID}
	if source.Kind == "drums" {
		return score.Track{}, report, fmt.Errorf("鼓譜沒有音高，無法換成%s", target.Name)
	}
	items := make([]item, 0, len(source.Notes))
	for _, note := range source.Notes {
		if note.Bar < 0 || note.Bar >= len(bars) {
			continue
		}
		start := bars[note.Bar].StartQ.Add(note.PosQ)
		note.String, note.Fret = nil, nil
		note.Voice = 1
		note.Flags = slices.DeleteFunc(slices.Clone(note.Flags), func(flag string) bool {
			return flag == score.HandLeftFlag || flag == score.HandRightFlag || flag == "unplayable"
		})
		if source.Kind != "tab" || target.Kind != "tab" {
			note.Techniques, note.TechniqueCandidates = nil, nil
		}
		items = append(items, item{note, start, start.Add(note.DurQ)})
	}
	sortItems(items)
	items = dedupe(items)
	total := len(items)

	line := options.Line
	if line == "" || line == "auto" {
		line = "top"
		if target.Bass {
			line = "bottom"
		}
	}
	if !target.Hands && target.Kind != "tab" && target.Voices > 0 {
		items = keepLine(items, line, target.Voices)
	} else if target.Kind == "tab" && target.Voices == 1 {
		items = keepLine(items, line, 1)
	}

	report.Octave = bestOctave(items, target)
	if options.Octave != nil {
		report.Octave = *options.Octave
	}
	for index := range items {
		pitch := items[index].note.Pitch + 12*report.Octave
		folded := pitch
		for folded < target.Low {
			folded += 12
		}
		for folded > target.High {
			folded -= 12
		}
		if folded < target.Low { // the range is narrower than an octave here; cannot happen in the catalog
			folded = target.Low
		}
		if folded != pitch {
			report.Folded++
		}
		items[index].note.Pitch = folded
	}
	sortItems(items)
	items = dedupe(items)

	var err error
	switch {
	case target.Hands:
		split := options.Split
		if split == 0 {
			split = score.DefaultHandSplit
		}
		items = splitHands(items, split)
	case target.Kind == "tab":
		items, err = finger(items, target)
	case target.Voices > 0:
		fit(items, func(item) int { return 0 }, target.Voices, pitchWide(DoubleStop))
	}
	if err != nil {
		return score.Track{}, report, err
	}

	track := source
	track.Info = maps.Clone(source.Info)
	target.Apply(&track, options.Split)
	track.Info["arranged_from"] = source.Name
	track.Chords = slices.Clone(source.Chords)
	for index := range track.Chords {
		track.Chords[index].Frets = nil // diagrams belong to the old instrument
	}
	track.Notes = make([]score.Note, 0, len(items))
	for _, entry := range items {
		note := entry.note
		note.DurQ = entry.end.Sub(entry.start)
		bar := bars[note.Bar]
		perQuarter := (bar.EndTime - bar.StartTime) / bar.LengthQ().Float()
		note.Onset = bar.StartTime + note.PosQ.Float()*perQuarter
		note.Offset = note.Onset + note.DurQ.Float()*perQuarter
		track.Notes = append(track.Notes, note)
	}
	report.Kept = len(track.Notes)
	report.Dropped = total - report.Kept
	return track, report, nil
}

// Apply sets what makes track a part for this instrument: name, family, kind, GM program,
// tuning, clef, transposition and grand staff. Notes are left alone.
func (target Instrument) Apply(track *score.Track, split int) {
	track.Name = target.Name
	track.Family, track.Kind, track.MidiProgram = target.Family, target.Kind, target.Program
	track.Capo, track.TuningKey, track.Tuning = 0, nil, nil
	if track.Info == nil {
		track.Info = map[string]any{}
	}
	for _, key := range []string{"tuning_name", "staff_clef", "transposition", "grand_staff", "keyboard_split_point",
		"sustain_pedal", "notation_preference", "split_from_name", "imported_drums"} {
		delete(track.Info, key)
	}
	track.Info["instrument"] = target.ID
	if target.Clef != "" && (target.Kind == "staff" || target.ID == "ukulele") {
		track.Info["staff_clef"] = target.Clef
	}
	if target.Transposition != 0 {
		track.Info["transposition"] = target.Transposition
	}
	switch {
	case target.Hands:
		track.Info["grand_staff"] = true
		if split != 0 {
			track.Info["keyboard_split_point"] = split
		}
	case target.Kind == "staff":
		track.Info["grand_staff"] = false
	case target.Kind == "tab":
		tuning, _ := tuningFor(target)
		track.TuningKey, track.Tuning = &tuning.Key, slices.Clone(tuning.Strings)
		track.Info["tuning_name"] = tuning.Name
	}
}

func sortItems(items []item) {
	slices.SortStableFunc(items, func(left, right item) int {
		if c := left.start.Cmp(right.start); c != 0 {
			return c
		}
		return cmp.Compare(left.note.Pitch, right.note.Pitch)
	})
}

// dedupe keeps one note per (start, pitch), the longest; items must be sorted.
func dedupe(items []item) []item {
	out := items[:0]
	for _, entry := range items {
		if last := len(out) - 1; last >= 0 && out[last].start.Equal(entry.start) && out[last].note.Pitch == entry.note.Pitch {
			if out[last].end.Less(entry.end) {
				out[last].end = entry.end
			}
			continue
		}
		out = append(out, entry)
	}
	return out
}

// groups returns [start, end) index ranges of items sharing an onset.
func groups(items []item) [][2]int {
	var out [][2]int
	for start := 0; start < len(items); {
		end := start + 1
		for end < len(items) && items[end].start.Equal(items[start].start) {
			end++
		}
		out = append(out, [2]int{start, end})
		start = end
	}
	return out
}

// keepLine keeps, per onset, the top (or bottom) note and for two voices the nearest
// partner within a double stop, then cuts held notes so at most `voices` sound.
func keepLine(items []item, line string, voices int) []item {
	var kept []item
	for _, group := range groups(items) {
		chord := items[group[0]:group[1]] // ascending pitch
		lead := chord[len(chord)-1]
		partners := chord[:len(chord)-1]
		if line == "bottom" {
			lead, partners = chord[0], chord[1:]
		}
		kept = append(kept, lead)
		if voices < 2 {
			continue
		}
		for offset := range partners {
			// The partner next to the lead, inside a double stop.
			candidate := partners[len(partners)-1-offset]
			if line == "bottom" {
				candidate = partners[offset]
			}
			if interval := abs(candidate.note.Pitch - lead.note.Pitch); interval > 0 && interval <= DoubleStop {
				kept = append(kept, candidate)
				break
			}
		}
	}
	sortItems(kept)
	fit(kept, func(item) int { return 0 }, voices, pitchWide(DoubleStop))
	return kept
}

// fit releases held notes at each onset so that, per lane, at most limit notes sound and
// the sounding set is not too wide to play. The newest held notes are kept first.
func fit(items []item, lane func(item) int, limit int, wide func([]item) bool) {
	for _, group := range groups(items) {
		start := items[group[0]].start
		for _, laneID := range lanes(items[group[0]:group[1]], lane) {
			var sounding []item
			for index := group[0]; index < group[1]; index++ {
				if lane(items[index]) == laneID {
					sounding = append(sounding, items[index])
				}
			}
			for index := group[0] - 1; index >= 0; index-- {
				held := items[index]
				if lane(held) != laneID || !start.Less(held.end) {
					continue
				}
				if len(sounding) >= limit || wide(append(slices.Clone(sounding), held)) {
					items[index].end = start
					continue
				}
				sounding = append(sounding, held)
			}
		}
	}
}

// pitchWide reports a sounding set wider than span semitones or with a repeated pitch.
func pitchWide(span int) func([]item) bool {
	return func(sounding []item) bool {
		low, high := 128, -1
		seen := map[int]bool{}
		for _, entry := range sounding {
			if seen[entry.note.Pitch] {
				return true
			}
			seen[entry.note.Pitch] = true
			low, high = min(low, entry.note.Pitch), max(high, entry.note.Pitch)
		}
		return high-low > span
	}
}

// fretWide reports fretted notes farther apart than MaxSpan frets or two on one string.
func fretWide(sounding []item) bool {
	low, high := 1<<30, -1
	strings := map[int]bool{}
	for _, entry := range sounding {
		if strings[*entry.note.String] {
			return true
		}
		strings[*entry.note.String] = true
		if fret := *entry.note.Fret; fret > 0 {
			low, high = min(low, fret), max(high, fret)
		}
	}
	return high >= 0 && high-low > MaxSpan
}

func lanes(items []item, lane func(item) int) []int {
	var out []int
	for _, entry := range items {
		if id := lane(entry); !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// bestOctave is the whole-part shift that leaves the fewest notes outside the range,
// then the one closest to the instrument's middle register.
func bestOctave(items []item, target Instrument) int {
	if len(items) == 0 {
		return 0
	}
	pitches := make([]int, len(items))
	for index, entry := range items {
		pitches[index] = entry.note.Pitch
	}
	slices.Sort(pitches)
	median := pitches[len(pitches)/2]
	center := (target.Low + target.High) / 2
	best, bestOutside, bestDistance := 0, len(items)+1, 1<<30
	for octave := -4; octave <= 4; octave++ {
		outside := 0
		for _, pitch := range pitches {
			if shifted := pitch + 12*octave; shifted < target.Low || shifted > target.High {
				outside++
			}
		}
		distance := abs(median + 12*octave - center)
		if outside < bestOutside || (outside == bestOutside && distance < bestDistance) {
			best, bestOutside, bestDistance = octave, outside, distance
		}
	}
	return best
}

// splitHands gives each onset's chord to the two hands (below / at or above split), keeps
// each hand within HandSpan and HandNotes, and pins the choice with hand flags.
func splitHands(items []item, split int) []item {
	var kept []item
	for _, group := range groups(items) {
		chord := items[group[0]:group[1]]
		var left, right []item
		for _, entry := range chord {
			if entry.note.Pitch < split {
				left = append(left, entry)
			} else {
				right = append(right, entry)
			}
		}
		// Right hand: the top note and what lies within reach below it; the rest goes left.
		if len(right) > 0 {
			top := right[len(right)-1].note.Pitch
			for len(right) > 0 && top-right[0].note.Pitch > HandSpan {
				left = append(left, right[0])
				right = right[1:]
			}
		}
		slices.SortStableFunc(left, func(a, b item) int { return cmp.Compare(a.note.Pitch, b.note.Pitch) })
		if len(left) > 0 {
			bottom := left[0].note.Pitch
			var reach []item
			for _, entry := range left {
				if entry.note.Pitch-bottom <= HandSpan {
					reach = append(reach, entry)
				} else if len(right) == 0 || (right[len(right)-1].note.Pitch-entry.note.Pitch <= HandSpan && len(right) < HandNotes) {
					right = append([]item{entry}, right...)
				}
			}
			left = reach
			slices.SortStableFunc(right, func(a, b item) int { return cmp.Compare(a.note.Pitch, b.note.Pitch) })
		}
		if len(right) > HandNotes {
			right = append(right[:1:1], right[len(right)-HandNotes+1:]...) // keep the outer notes
		}
		if len(left) > HandNotes {
			left = append(left[:HandNotes-1:HandNotes-1], left[len(left)-1])
		}
		for _, entry := range left {
			entry.note.Flags = append(entry.note.Flags, score.HandLeftFlag)
			kept = append(kept, entry)
		}
		for _, entry := range right {
			entry.note.Flags = append(entry.note.Flags, score.HandRightFlag)
			kept = append(kept, entry)
		}
	}
	sortItems(kept)
	fit(kept, handOf, HandNotes, pitchWide(HandSpan))
	return kept
}

func handOf(entry item) int {
	if slices.Contains(entry.note.Flags, score.HandLeftFlag) {
		return 1
	}
	return 0
}

func tuningFor(target Instrument) (tab.Tuning, error) {
	for _, tuning := range tab.Tunings() {
		if tuning.Key == target.Tuning {
			return tuning, nil
		}
	}
	return tab.Tuning{}, fmt.Errorf("unknown tuning %q", target.Tuning)
}

type fingerKey struct {
	start float64
	pitch int
}

// finger trims each chord to the string count (keeping outer notes, dropping doubled pitch
// classes first), fingers the part with the TAB DP and drops what has no playable shape.
func finger(items []item, target Instrument) ([]item, error) {
	tuning, err := tuningFor(target)
	if err != nil {
		return nil, err
	}
	var reduced []item
	for _, group := range groups(items) {
		chord := slices.Clone(items[group[0]:group[1]])
		for len(chord) > len(tuning.Strings) {
			victim := len(chord) - 2 // an inner note, below the top
			seen := map[int]int{}
			for _, entry := range chord {
				seen[entry.note.Pitch%12]++
			}
			for index := 1; index < len(chord)-1; index++ {
				if seen[chord[index].note.Pitch%12] > 1 {
					victim = index
					break
				}
			}
			chord = slices.Delete(chord, victim, victim+1)
		}
		reduced = append(reduced, chord...)
	}
	options := tab.DefaultOptions()
	options.ExactOnsets = true
	options.MaxFret = target.MaxFret
	options.MaxSpan = MaxSpan
	notes := make([]transcription.Note, len(reduced))
	index := map[fingerKey]int{}
	for position, entry := range reduced {
		onset := entry.start.Float()
		notes[position] = transcription.Note{Onset: onset, Offset: entry.end.Float(), Pitch: entry.note.Pitch,
			Confidence: entry.note.Conf}
		index[fingerKey{onset, entry.note.Pitch}] = position
	}
	result := tab.Assign(notes, tuning, options)
	var kept []item
	for _, note := range result.Notes {
		entry := reduced[index[fingerKey{note.Onset, note.Pitch}]]
		entry.note.String, entry.note.Fret = new(*note.String), new(*note.Fret)
		kept = append(kept, entry)
	}
	sortItems(kept)
	fit(kept, func(item) int { return 0 }, len(tuning.Strings), fretWide)
	return kept, nil
}

func abs(value int) int {
	if value < 0 {
		return -value
	}
	return value
}

// Label is the instrument's display name, or the ID when unknown.
func Label(id string) string {
	if instrument, ok := Lookup(id); ok {
		return instrument.Name
	}
	return strings.TrimSpace(id)
}
