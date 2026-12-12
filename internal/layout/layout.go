// Package layout turns a track's notes into per-bar sequences of notated beats.
// The beat layout is based on bandscribe/notation/layout.py.
package layout

import (
	"cmp"
	"fmt"
	"slices"
	"sort"

	"bandscribe/internal/rat"
	"bandscribe/internal/score"
)

const LowConfText = "?"

type Beat struct {
	Duration int // 1 whole, 2 half, 4 quarter, 8, 16, 32, 64
	Dots     int
	Tuplet   *[2]int // {3, 2} = three in the time of two
	Rest     bool
	Tied     bool // every note continues the previous beat's notes
	TieStart bool
	Notes    []*score.Note
	Text     string // "" = none
	LengthQ  rat.Q
	tieFrom  []*score.Note
	tieTo    []*score.Note
}

func (b Beat) IsTied(note *score.Note) bool {
	return b.Tied || slices.Contains(b.tieFrom, note)
}

func (b Beat) IsTieStart(note *score.Note) bool {
	return b.TieStart || slices.Contains(b.tieTo, note)
}

func (b Beat) Articulations(note *score.Note) score.Articulations {
	if b.IsTied(note) {
		return score.Articulations{}
	}
	return note.Articulations()
}

// DefaultGrid is quantize.default_grid.
func DefaultGrid(denominator int) int {
	if denominator >= 8 {
		return 2
	}
	return 4
}

func valueLength(duration, dots int, tuplet *[2]int) rat.Q {
	length := rat.New(4, int64(duration))
	if dots != 0 {
		length = length.Mul(rat.New(3, 2))
	}
	if tuplet != nil {
		length = length.Mul(rat.New(int64(tuplet[1]), int64(tuplet[0])))
	}
	return length
}

type value struct{ duration, dots int }

func splitCells(k, offset int, bar score.Bar) []value {
	den := bar.Denominator
	compound := den == 8 && bar.Numerator%3 == 0
	var out []value
	for k > 0 {
		size, v, dots := 1, den, 0
		if compound {
			if offset%6 == 0 && k >= 6 {
				size, v, dots = 6, 2, 1
			} else if offset%3 == 0 && k >= 3 {
				size, v, dots = 3, 4, 1
			}
		} else if den == 4 && bar.Numerator == 3 && offset == 0 && k == 3 {
			size, v, dots = 3, 2, 1
		} else {
			for _, cand := range []int{8, 4, 2} {
				if cand <= k && offset%cand == 0 && den%cand == 0 {
					size, v = cand, den/cand
					break
				}
			}
		}
		out = append(out, value{v, dots})
		k -= size
		offset += size
	}
	return out
}

var binary = [][4]int{{8, 4, 0, 8}, {6, 8, 1, 2}, {4, 8, 0, 2}, {3, 16, 1, 1}, {2, 16, 0, 2}, {1, 32, 0, 1}}

func splitBinary(start, length int) []value {
	var out []value
	for length > 0 {
		for _, b := range binary {
			size, v, dots, align := b[0], b[1], b[2], b[3]
			if size <= length && pyMod(start, align) == 0 {
				out = append(out, value{v, dots})
				start += size
				length -= size
				break
			}
		}
	}
	return out
}

func splitTuplet(start, length, unitValue int) []int {
	var out []int
	for length > 0 {
		progressed := false
		for _, size := range []int{4, 2, 1} {
			if size <= length && pyMod(start, size) == 0 && unitValue/size >= 1 {
				out = append(out, unitValue/size)
				start += size
				length -= size
				progressed = true
				break
			}
		}
		if !progressed {
			panic("layout: tuplet span cannot be split") // Python loops forever here
		}
	}
	return out
}

func pyMod(a, b int) int {
	m := a % b
	if m != 0 && (m < 0) != (b < 0) {
		m += b
	}
	return m
}

type segment struct {
	start, end rat.Q
	notes      []*score.Note // nil = rest
	isRest     bool
}

func importedStaffSegments(track *score.Track, bars []score.Bar, voice int) []segment {
	type event struct {
		at   rat.Q
		note *score.Note
		end  bool
	}
	var events []event
	for index := range track.Notes {
		note := &track.Notes[index]
		if note.VoiceNumber() != voice {
			continue
		}
		start := bars[note.Bar].StartQ.Add(note.PosQ)
		events = append(events, event{at: start, note: note}, event{at: start.Add(note.DurQ), note: note, end: true})
	}
	sort.SliceStable(events, func(left, right int) bool { return events[left].at.Less(events[right].at) })
	cursor := bars[0].StartQ
	totalEnd := bars[len(bars)-1].EndQ()
	var segments []segment
	var active []*score.Note
	for _, next := range events {
		if cursor.Less(next.at) {
			notes := slices.Clone(active)
			if track.Kind == "tab" {
				slices.SortStableFunc(notes, func(a, b *score.Note) int {
					return cmp.Or(cmp.Compare(strOr0(a), strOr0(b)), cmp.Compare(a.Pitch, b.Pitch))
				})
			}
			segments = append(segments, segment{cursor, rat.Min(next.at, totalEnd), notes, len(active) == 0})
			cursor = next.at
		}
		if !cursor.Less(totalEnd) {
			break
		}
		if next.end {
			index := slices.Index(active, next.note)
			if index >= 0 {
				active = slices.Delete(active, index, index+1)
			}
		} else {
			active = append(active, next.note)
		}
	}
	if cursor.Less(totalEnd) {
		segments = append(segments, segment{cursor, totalEnd, nil, true})
	}
	return segments
}

type chunk struct {
	k    int
	a, b rat.Q
}

type rhythmValue struct {
	value
	units  int
	tuplet *[2]int
}

const rhythmUnitsPerQuarter = 48

var exactRhythms = func() []rhythmValue {
	var rhythms []rhythmValue
	for duration := 4; duration <= 64; duration *= 2 {
		units := 4 * rhythmUnitsPerQuarter / duration
		rhythms = append(rhythms,
			rhythmValue{value{duration, 0}, units, nil},
			rhythmValue{value{duration, 0}, units * 2 / 3, &[2]int{3, 2}})
		if units%2 == 0 {
			rhythms = append(rhythms, rhythmValue{value{duration, 1}, units * 3 / 2, nil})
		}
	}
	sort.SliceStable(rhythms, func(left, right int) bool { return rhythms[left].units > rhythms[right].units })
	return rhythms
}()

func exactRhythm(length rat.Q) ([]rhythmValue, bool) {
	units := length.Mul(rat.Int(rhythmUnitsPerQuarter))
	if units.D != 1 || units.N < 1 || units.N > 4*rhythmUnitsPerQuarter {
		return nil, false
	}
	best := make([][]rhythmValue, int(units.N)+1)
	best[0] = []rhythmValue{}
	for count := 1; count < len(best); count++ {
		for _, rhythm := range exactRhythms {
			prior := count - rhythm.units
			if prior >= 0 && best[prior] != nil && (best[count] == nil || len(best[prior])+1 < len(best[count])) {
				best[count] = append([]rhythmValue{rhythm}, best[prior]...)
			}
		}
	}
	result := best[units.N]
	return result, result != nil
}

// Track lays out all notes in one voice for the legacy GP5 exporter.
func Track(track *score.Track, bars []score.Bar) [][]Beat {
	return trackVoice(track, bars, 0)
}

// TrackVoices lays out each voice on its own timeline. Voice 2 is omitted from bars where it has no notes.
func TrackVoices(track *score.Track, bars []score.Bar) [][2][]Beat {
	out := make([][2][]Beat, len(bars))
	for i, beats := range trackVoice(track, bars, 1) {
		out[i][0] = beats
	}
	for i := range track.Notes {
		if track.Notes[i].Voice != 2 {
			continue
		}
		for bar, beats := range trackVoice(track, bars, 2) {
			for _, beat := range beats {
				if !beat.Rest {
					out[bar][1] = beats
					break
				}
			}
		}
		break
	}
	return out
}

type TimingError struct {
	Track string
	Bar   int
	Voice int
	Pitch int
}

func (err *TimingError) Error() string {
	return fmt.Sprintf("%s: cannot notate pitch %d in bar %d, voice %d at its original position and duration",
		err.Track, err.Pitch, err.Bar, err.Voice)
}

func CheckEditedTiming(track *score.Track, bars []score.Bar, beats [][2][]Beat) error {
	type span struct {
		start, duration rat.Q
	}
	edited := make(map[*score.Note]span)
	for index := range track.Notes {
		note := &track.Notes[index]
		if note.VoiceNumber() == 2 || slices.Contains(note.Sources, "human") {
			edited[note] = span{duration: rat.Int(0)}
		}
	}
	if len(edited) == 0 {
		return nil
	}
	for bar, voices := range beats {
		for _, voice := range voices {
			position := bars[bar].StartQ
			for _, beat := range voice {
				for _, note := range beat.Notes {
					actual, exists := edited[note]
					if !exists {
						continue
					}
					if actual.duration.N == 0 {
						actual.start = position
					}
					actual.duration = actual.duration.Add(beat.LengthQ)
					edited[note] = actual
				}
				position = position.Add(beat.LengthQ)
			}
		}
	}
	for index := range track.Notes {
		note := &track.Notes[index]
		actual, exists := edited[note]
		if !exists {
			continue
		}
		expected := bars[note.Bar].StartQ.Add(note.PosQ)
		strict := note.VoiceNumber() == 2 || slices.Contains(note.Flags, score.EditedTiming) ||
			(len(note.Sources) == 1 && note.Sources[0] == "human")
		if actual.duration.N == 0 || (strict && (!actual.duration.Equal(note.DurQ) || !actual.start.Equal(expected))) {
			return &TimingError{Track: track.Name, Bar: note.Bar + 1, Voice: note.VoiceNumber(), Pitch: note.Pitch}
		}
	}
	return nil
}

func trackVoice(track *score.Track, bars []score.Bar, voice int) [][]Beat {
	if len(bars) == 0 {
		return nil
	}
	drums := track.Kind == "drums"
	importedDrums := drums && track.Info["imported_drums"] == true
	// Imported staves and tabs keep each note's own length, e.g. a chord where only some notes tie on.
	exactStaff := voice != 0 && (track.Kind == "staff" || track.Kind == "tab") && slices.ContainsFunc(track.Notes, func(note score.Note) bool {
		return slices.Contains(note.Sources, "import")
	})
	startsQ := make([]rat.Q, len(bars))
	for i, b := range bars {
		startsQ[i] = b.StartQ
	}
	totalEnd := bars[len(bars)-1].EndQ()

	cellEnd := func(absQ rat.Q) rat.Q {
		// bisect_right(starts_q, abs_q) - 1
		i := sort.Search(len(startsQ), func(j int) bool { return absQ.Less(startsQ[j]) }) - 1
		if i < 0 {
			i = 0
		}
		bar := bars[i]
		c := absQ.Sub(bar.StartQ).Div(bar.BeatQ()).Floor()
		return bar.StartQ.Add(rat.Int(c + 1).Mul(bar.BeatQ()))
	}

	type group struct {
		at    rat.Q
		notes []*score.Note
	}
	var groups []*group
	index := map[rat.Q]*group{}
	for i := range track.Notes {
		n := &track.Notes[i]
		if voice != 0 && n.VoiceNumber() != voice {
			continue
		}
		at := bars[n.Bar].StartQ.Add(n.PosQ)
		g, ok := index[at]
		if !ok {
			g = &group{at: at}
			index[at] = g
			groups = append(groups, g)
		}
		g.notes = append(g.notes, n)
	}
	sort.SliceStable(groups, func(i, j int) bool { return groups[i].at.Less(groups[j].at) })

	var segments []segment
	cursor := bars[0].StartQ
	if exactStaff {
		segments = importedStaffSegments(track, bars, voice)
		groups = nil
		cursor = totalEnd
	}
	for i, g := range groups {
		s := g.at
		if !s.Less(totalEnd) {
			break
		}
		nxt := totalEnd
		if i+1 < len(groups) {
			nxt = groups[i+1].at
		}
		longest := g.notes[0].DurQ
		for _, n := range g.notes[1:] {
			longest = rat.Max(longest, n.DurQ)
		}
		end := rat.Min(rat.Min(nxt, s.Add(longest)), totalEnd)
		if drums && !importedDrums {
			end = rat.Min(end, cellEnd(s))
		}
		if cursor.Less(s) {
			segments = append(segments, segment{cursor, s, nil, true})
		}
		notes := append([]*score.Note(nil), g.notes...)
		sort.SliceStable(notes, func(a, b int) bool {
			sa, sb := strOr0(notes[a]), strOr0(notes[b])
			if sa != sb {
				return sa < sb
			}
			return notes[a].Pitch < notes[b].Pitch
		})
		segments = append(segments, segment{s, end, notes, false})
		cursor = end
	}
	if cursor.Less(totalEnd) {
		segments = append(segments, segment{cursor, totalEnd, nil, true})
	}

	out := make([][]Beat, 0, len(bars))
	segI := 0
	emitted := map[int]bool{}
	var previous *Beat
	zero := rat.Int(0)
	for _, bar := range bars {
		var beats []Beat
		den, bq := bar.Denominator, bar.BeatQ()
		cells := make([][]chunk, 0, bar.Numerator)
		for c := 0; c < bar.Numerator; c++ {
			c0 := bar.StartQ.Add(rat.Int(int64(c)).Mul(bq))
			c1 := bar.StartQ.Add(rat.Int(int64(c + 1)).Mul(bq))
			for segI < len(segments) && !c0.Less(segments[segI].end) {
				segI++
			}
			var chunks []chunk
			for k := segI; k < len(segments) && segments[k].start.Less(c1); k++ {
				a, b := rat.Max(segments[k].start, c0), rat.Min(segments[k].end, c1)
				if a.Less(b) {
					chunks = append(chunks, chunk{k, a.Sub(c0), b.Sub(c0)})
				}
			}
			cells = append(cells, chunks)
		}

		emit := func(k, duration, dots int, tuplet *[2]int) {
			seg := segments[k]
			first := !emitted[k]
			emitted[k] = true
			text := ""
			if len(seg.notes) > 0 && first {
				for _, n := range seg.notes {
					if n.LowConf || slices.Contains(n.Flags, score.TabUnplaced) {
						text = LowConfText
						break
					}
				}
			}
			tied := !exactStaff && len(seg.notes) > 0 && !first
			if tied {
				previous.TieStart = true
			}
			next := Beat{Duration: duration, Dots: dots, Tuplet: tuplet, Rest: seg.isRest,
				Tied: tied, Notes: seg.notes, Text: text, LengthQ: valueLength(duration, dots, tuplet)}
			if exactStaff && previous != nil {
				for _, note := range next.Notes {
					if slices.Contains(previous.Notes, note) {
						previous.tieTo = append(previous.tieTo, note)
						next.tieFrom = append(next.tieFrom, note)
					}
				}
			}
			beats = append(beats, next)
			previous = &beats[len(beats)-1]
		}

		for c := 0; c < len(cells); {
			chunks := cells[c]
			full := len(chunks) == 1 && chunks[0].a.Equal(zero) && chunks[0].b.Equal(bq)
			if full {
				k := chunks[0].k
				run := 1
				for c+run < len(cells) && len(cells[c+run]) == 1 && cells[c+run][0].k == k &&
					cells[c+run][0].a.Equal(zero) && cells[c+run][0].b.Equal(bq) {
					run++
				}
				for _, v := range splitCells(run, c, bar) {
					emit(k, v.duration, v.dots, nil)
				}
				c += run
				continue
			}
			s, ok := track.Grid[[2]int{bar.Index, c}]
			if !ok {
				s = DefaultGrid(den)
			}
			unit := rat.New(1, 8)
			if s == 3 || s == 6 {
				unit = bq.Div(rat.Int(int64(s)))
			}
			if voice != 0 {
				edited, offGrid := false, false
				for _, ch := range chunks {
					offGrid = offGrid || ch.a.Div(unit).D != 1 || ch.b.Div(unit).D != 1
					for _, note := range segments[ch.k].notes {
						// Imported notes keep the source rhythm, e.g. sixteenths and a sixteenth triplet in one beat.
						edited = edited || note.VoiceNumber() == 2 || slices.Contains(note.Sources, "human") ||
							slices.Contains(note.Sources, "import")
					}
				}
				if (edited || exactStaff || importedDrums) && offGrid {
					rhythms := make([][]rhythmValue, len(chunks))
					complete := true
					for index, ch := range chunks {
						rhythms[index], complete = exactRhythm(ch.b.Sub(ch.a))
						if !complete {
							break
						}
					}
					if complete {
						for index, ch := range chunks {
							for _, rhythm := range rhythms[index] {
								emit(ch.k, rhythm.duration, rhythm.dots, rhythm.tuplet)
							}
						}
						c++
						continue
					}
				}
			}
			if s == 3 || s == 6 {
				unitValue := 2 * den * s / 3
				for _, ch := range chunks {
					start, stop := gridSpan(ch, unit)
					for _, v := range splitTuplet(start, stop-start, unitValue) {
						emit(ch.k, v, 0, &[2]int{3, 2})
					}
				}
			} else {
				for _, ch := range chunks {
					start, stop := gridSpan(ch, unit)
					for _, v := range splitBinary(start, stop-start) {
						emit(ch.k, v.duration, v.dots, nil)
					}
				}
			}
			c++
		}
		out = append(out, beats)
	}
	return out
}

// gridSpan is the chunk's start and end in grid units. A note off the cell's grid (a sixteenth
// in a triplet beat) snaps both ends to the nearest unit, so neighbouring chunks still share a
// boundary and the beat stays full; truncating each chunk's length on its own left beats short.
func gridSpan(ch chunk, unit rat.Q) (int, int) {
	return int(ch.a.Div(unit).RoundHalfEven()), int(ch.b.Div(unit).RoundHalfEven())
}

func strOr0(n *score.Note) int {
	if n.String == nil {
		return 0
	}
	return *n.String
}
