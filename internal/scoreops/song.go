package scoreops

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"bandscribe/internal/layout"
	"bandscribe/internal/rat"
	"bandscribe/internal/score"
	"bandscribe/internal/tab"
	"bandscribe/internal/transcription"
)

func init() {
	register("transpose-song", transposeSong)
	register("set-tuning", setTuning)
	register("set-chord", setChord)
	register("apply-chords", applyChords)
	register("set-lyric", setLyric)
	register("paste-lyrics", pasteLyrics)
}

type trackRange struct {
	TrackID  string `json:"track_id"`
	FirstBar *int   `json:"first_bar"`
	LastBar  *int   `json:"last_bar"`
}

func songTrack(sheet *score.Score, id string) (*score.Track, error) {
	for index := range sheet.Tracks {
		if sheet.Tracks[index].ID == id {
			return &sheet.Tracks[index], nil
		}
	}
	return nil, fmt.Errorf("%w: track %q does not exist", ErrInvalid, id)
}

func (selection trackRange) bars(count int) (int, int, error) {
	first, last := 0, count-1
	if selection.FirstBar != nil {
		first = *selection.FirstBar
	}
	if selection.LastBar != nil {
		last = *selection.LastBar
	}
	if first < 0 || last < first || last >= count {
		return 0, 0, fmt.Errorf("%w: invalid bar range %d–%d", ErrInvalid, first, last)
	}
	return first, last, nil
}

func transposeSong(sheet *score.Score, data json.RawMessage) error {
	var options struct {
		Semitones int `json:"semitones"`
	}
	if err := decodeOptions(data, &options); err != nil {
		return err
	}
	shift := options.Semitones
	if shift < -127 || shift > 127 {
		return fmt.Errorf("%w: semitones must be between -127 and 127", ErrInvalid)
	}
	if shift == 0 {
		return nil
	}
	for index := range sheet.Tracks {
		track := &sheet.Tracks[index]
		if track.Kind == "drums" {
			continue
		}
		for index := range track.Notes {
			note := &track.Notes[index]
			pitch := note.Pitch + shift
			if pitch < 0 || pitch > 127 {
				return fmt.Errorf("%w: %s bar %d pitch %d would be outside MIDI range", ErrInvalid, track.Name, note.Bar+1, note.Pitch)
			}
			note.Pitch = pitch
		}
		if track.Kind == "tab" {
			if err := shiftFingering(track, sheet.Bars, shift); err != nil {
				return err
			}
		}
		for index := range track.Chords {
			chord := &track.Chords[index]
			root, suffix, bass := score.SplitChordName(chord.Name)
			if root == "" {
				continue
			}
			flats := strings.Contains(root+bass, "b")
			chord.Name = score.PitchClassName(score.PitchClass(root)+shift, flats) + suffix
			if bass != "" {
				chord.Name += "/" + score.PitchClassName(score.PitchClass(bass)+shift, flats)
			}
			chord.Frets = nil
		}
		refreshChordDiagrams(track, sheet.Bars, 0, len(sheet.Bars)-1)
	}
	if fifths, present := sheet.KeyFifths(); present {
		fifths = transposeFifths(fifths, shift)
		sheet.Key["fifths"] = float64(fifths)
		tonic := fifths * 7
		if sheet.KeyMode() == "minor" {
			tonic += 9
		}
		if previous, ok := sheet.Key["tonic"].(float64); ok {
			sheet.Key["tonic"] = float64(((int(previous)+shift)%12 + 12) % 12)
		}
		if _, exists := sheet.Key["name"]; exists {
			sheet.Key["name"] = strings.TrimSpace(score.PitchClassName(tonic, fifths < 0) + " " + sheet.KeyMode())
		}
	}
	for index := range sheet.Bars {
		if key := sheet.Bars[index].Key; key != nil {
			key.Fifths = transposeFifths(key.Fifths, shift)
		}
	}
	return nil
}

func transposeFifths(fifths, shift int) int {
	best := 0
	for candidate := -7; candidate <= 7; candidate++ {
		if (7*(candidate-fifths)-shift)%12 != 0 {
			continue
		}
		if best == 0 || absInt(candidate) < absInt(best) {
			best = candidate
		}
		if candidate == 0 {
			return 0
		}
	}
	return best
}

func absInt(value int) int {
	return max(value, -value)
}

func setTuning(sheet *score.Score, data json.RawMessage) error {
	var options struct {
		TrackID string `json:"track_id"`
		Preset  string `json:"preset"`
		Strings []int  `json:"strings"`
		Capo    *int   `json:"capo"`
	}
	if err := decodeOptions(data, &options); err != nil {
		return err
	}
	track, err := songTrack(sheet, options.TrackID)
	if err != nil {
		return err
	}
	if track.Kind != "tab" {
		return fmt.Errorf("%w: tuning and capo require a TAB track", ErrInvalid)
	}
	if options.Preset != "" && options.Strings != nil {
		return fmt.Errorf("%w: choose either preset or strings", ErrInvalid)
	}
	previousTuning, previousCapo := track.Tuning, track.Capo
	if options.Preset != "" {
		tuning, err := tab.Lookup(options.Preset, track.Family)
		if err != nil {
			return fmt.Errorf("%w: %v", ErrInvalid, err)
		}
		track.Tuning, track.TuningKey = tuning.Strings, &tuning.Key
		if track.Info == nil {
			track.Info = map[string]any{}
		}
		track.Info["tuning_name"] = tuning.Name
	} else if options.Strings != nil {
		track.Tuning, track.TuningKey = options.Strings, nil
		delete(track.Info, "tuning_name")
	}
	if options.Capo != nil {
		track.Capo = *options.Capo
	}
	if len(track.Tuning) < 1 || len(track.Tuning) > 8 || track.Capo < 0 || track.Capo > tab.MaxFret {
		return fmt.Errorf("%w: use 1–8 strings and a capo fret from 0 to %d", ErrInvalid, tab.MaxFret)
	}
	for _, pitch := range track.Tuning {
		if pitch < 0 || pitch+track.Capo > 127 {
			return fmt.Errorf("%w: capo and tuning put an open string outside MIDI range", ErrInvalid)
		}
	}
	if previousCapo == track.Capo && slices.Equal(previousTuning, track.Tuning) {
		return nil
	}
	if err := refinger(track, sheet.Bars); err != nil {
		return err
	}
	for index := range track.Chords {
		track.Chords[index].Frets = nil
	}
	refreshChordDiagrams(track, sheet.Bars, 0, len(sheet.Bars)-1)
	return nil
}

// shiftFingering keeps every TAB note on its string and moves the fret with the
// transpose, the way a player moves the same shapes. Only notes whose fret would
// leave the neck get a new string (the nearest fret on another string), and only
// if that fails does the whole track go back to refinger.
func shiftFingering(track *score.Track, bars []score.Bar, shift int) error {
	tuning := track.SoundingTuning()
	maxFret := tab.DefaultOptions().MaxFret - track.Capo
	for index := range track.Notes {
		note := &track.Notes[index]
		if note.String == nil || note.Fret == nil || *note.String < 1 || *note.String > len(tuning) {
			return refinger(track, bars)
		}
		if fret := *note.Fret + shift; fret >= 0 && fret <= maxFret {
			note.Fret = new(fret)
			continue
		}
		nearest := func() (int, int) {
			best, bestFret := -1, 0
			for string, open := range tuning {
				fret := note.Pitch - open
				if fret < 0 || fret > maxFret {
					continue
				}
				if best < 0 || absInt(fret-*note.Fret) < absInt(bestFret-*note.Fret) {
					best, bestFret = string, fret
				}
			}
			return best, bestFret
		}
		best, bestFret := nearest()
		if best < 0 {
			// Off the neck on every string: move it by octaves into range and leave it for review.
			lowest, highest := slices.Min(tuning), slices.Max(tuning)+maxFret
			for note.Pitch > highest && note.Pitch-12 >= 0 {
				note.Pitch -= 12
			}
			for note.Pitch < lowest {
				note.Pitch += 12
			}
			note.LowConf, note.Conf = true, min(note.Conf, 0.2)
			if best, bestFret = nearest(); best < 0 {
				return refinger(track, bars)
			}
		}
		note.String, note.Fret = new(best+1), new(bestFret)
	}
	separateStrings(track, bars, tuning, maxFret)
	return nil
}

// refinger assigns strings and frets for the track's notes under its current
// tuning and capo. A transcription can hold a few notes no fingering reaches
// (and a transpose or retune can push some out of range), so those move by
// octaves into the playable range and are marked low confidence for review
// instead of failing the whole edit.
func refinger(track *score.Track, bars []score.Bar) error {
	tuning := tab.Tuning{Strings: track.SoundingTuning()}
	if len(tuning.Strings) == 0 {
		return fmt.Errorf("%w: %s has no tuning", ErrInvalid, track.Name)
	}
	options := tab.DefaultOptions()
	options.ExactOnsets = true
	options.MaxFret -= track.Capo
	lowest, highest := slices.Min(tuning.Strings), slices.Max(tuning.Strings)+options.MaxFret
	for pass := 0; pass < 2; pass++ {
		notes, indices := refingerInput(track, bars)
		result := tab.Assign(notes, tuning, options)
		if len(result.Unplaced) > 0 {
			wide := options
			wide.MaxSpan = wide.MaxFret
			result = tab.Assign(notes, tuning, wide)
		}
		if len(result.Unplaced) == 0 || pass == 1 {
			for _, note := range result.Notes {
				key := refingerKey(note)
				index := indices[key][0]
				indices[key] = indices[key][1:]
				track.Notes[index].String, track.Notes[index].Fret = note.String, note.Fret
			}
			// Still unplaced after the octave move: more simultaneous notes than
			// strings. Give each its own lowest-fret string and leave it for review.
			for _, note := range result.Unplaced {
				key := refingerKey(note)
				index := indices[key][0]
				indices[key] = indices[key][1:]
				original := &track.Notes[index]
				best := -1
				for string, open := range tuning.Strings {
					fret := original.Pitch - open
					if fret >= 0 && fret <= options.MaxFret && (best < 0 || fret < original.Pitch-tuning.Strings[best]) {
						best = string
					}
				}
				if best < 0 {
					return fmt.Errorf("%w: %s has a note (MIDI %d) outside its strings", ErrInvalid, track.Name, original.Pitch)
				}
				original.String, original.Fret = new(best+1), new(original.Pitch-tuning.Strings[best])
				original.LowConf = true
				original.Conf = min(original.Conf, 0.2)
			}
			separateStrings(track, bars, tuning.Strings, options.MaxFret)
			return nil
		}
		for _, note := range result.Unplaced {
			for _, index := range indices[refingerKey(note)] {
				original := &track.Notes[index]
				for original.Pitch > highest && original.Pitch-12 >= 0 {
					original.Pitch -= 12
				}
				for original.Pitch < lowest {
					original.Pitch += 12
				}
				original.LowConf = true
				original.Conf = min(original.Conf, 0.2)
			}
		}
	}
	return fmt.Errorf("%w: %s still has notes without a playable fingering", ErrInvalid, track.Name)
}

type refingerNoteKey struct {
	onset, offset, confidence float64
	pitch                     int
}

func refingerKey(note transcription.Note) refingerNoteKey {
	return refingerNoteKey{note.Onset, note.Offset, note.Confidence, note.Pitch}
}

func refingerInput(track *score.Track, bars []score.Bar) ([]transcription.Note, map[refingerNoteKey][]int) {
	notes := make([]transcription.Note, 0, len(track.Notes))
	indices := map[refingerNoteKey][]int{}
	for index, note := range track.Notes {
		bar := bars[note.Bar]
		onset := bar.StartQ.Add(note.PosQ).Float()
		offset := bar.StartQ.Add(note.PosQ).Add(note.DurQ).Float()
		item := transcription.Note{Onset: onset, Offset: offset, Pitch: note.Pitch, Confidence: note.Conf}
		notes = append(notes, item)
		indices[refingerKey(item)] = append(indices[refingerKey(item)], index)
	}
	return notes, indices
}

type SongQuery struct {
	Version
	TrackID string `json:"track_id"`
	Bar     int    `json:"bar"`
}

type LyricTarget struct {
	NoteIndex int          `json:"note_index"`
	PosQ      string       `json:"pos_q"`
	Voice     int          `json:"voice"`
	Pitch     int          `json:"pitch"`
	Lyric     *score.Lyric `json:"lyric,omitempty"`
}

type SongDetails struct {
	Version
	Capo        int           `json:"capo"`
	Strings     []int         `json:"strings"`
	ChordSlots  []string      `json:"chord_slots"`
	Chords      []score.Chord `json:"chords"`
	Suggestions []score.Chord `json:"suggestions"`
	Lyrics      []LyricTarget `json:"lyrics"`
	Notes       []NoteTarget  `json:"notes"`
}

func QuerySong(project string, query SongQuery) (SongDetails, error) {
	record, err := readVersion(project, query.Version)
	if err != nil {
		return SongDetails{}, err
	}
	track, err := songTrack(record.Score, query.TrackID)
	if err != nil {
		return SongDetails{}, err
	}
	if query.Bar < 0 || query.Bar >= len(record.Score.Bars) {
		return SongDetails{}, fmt.Errorf("%w: bar %d does not exist", ErrInvalid, query.Bar)
	}
	details := SongDetails{
		Version: query.Version, Capo: track.Capo, Strings: nonNil(track.Tuning), Chords: []score.Chord{},
		ChordSlots: []string{}, Suggestions: []score.Chord{}, Lyrics: []LyricTarget{},
		Notes: barNotes(track, query.Bar),
	}
	if track.Kind != "drums" {
		voices := layout.TrackVoices(track, record.Score.Bars)[query.Bar]
		slots := chordSlots(voices)
		for _, pos := range slots {
			details.ChordSlots = append(details.ChordSlots, pos.String())
		}
		for _, chord := range track.Chords {
			if chord.Bar == query.Bar {
				details.Chords = append(details.Chords, chord)
			}
		}
		details.Suggestions = nonNil(inferChords(track, [][2][]layout.Beat{voices}, query.Bar))
	}
	if track.Family == "vocals" {
		for _, index := range vocalNotes(track, query.Bar, query.Bar, 0) {
			note := track.Notes[index]
			details.Lyrics = append(details.Lyrics, LyricTarget{index, note.PosQ.String(), note.VoiceNumber(), note.Pitch, note.Lyric})
		}
	}
	return details, nil
}

func nonNil[Value any](values []Value) []Value {
	if values == nil {
		return []Value{}
	}
	return values
}

func chordSlots(voices [2][]layout.Beat) []rat.Q {
	var slots []rat.Q
	for _, beats := range voices {
		position := rat.Int(0)
		for _, beat := range beats {
			slots = append(slots, position)
			position = position.Add(beat.LengthQ)
		}
	}
	slices.SortFunc(slots, rat.Q.Cmp)
	return slices.Compact(slots)
}

func setChord(sheet *score.Score, data json.RawMessage) error {
	var options struct {
		TrackID string `json:"track_id"`
		score.Chord
		Delete bool `json:"delete"`
	}
	if err := decodeOptions(data, &options); err != nil {
		return err
	}
	track, err := songTrack(sheet, options.TrackID)
	if err != nil {
		return err
	}
	chord := options.Chord
	position, err := score.ParseChordPosition(chord.PosQ)
	if err != nil || chord.Bar < 0 || chord.Bar >= len(sheet.Bars) || track.Kind == "drums" {
		return fmt.Errorf("%w: a valid position on a pitched track is required", ErrInvalid)
	}
	chord.PosQ = position.String()
	if !options.Delete {
		chord.Name = strings.TrimSpace(chord.Name)
		chord.Confidence = 0
		if err := chord.Validate(*track, sheet.Bars); err != nil {
			return fmt.Errorf("%w: %v", ErrInvalid, err)
		}
		voices := layout.TrackVoices(track, sheet.Bars)[chord.Bar]
		if !slices.Contains(chordSlots(voices), position) {
			return fmt.Errorf("%w: choose an existing beat at the chord position", ErrInvalid)
		}
		if len(chord.Frets) == 0 {
			chord.Frets = diagramAt(track, voices, position)
		}
	}
	track.Chords = slices.DeleteFunc(track.Chords, func(previous score.Chord) bool {
		return previous.Bar == chord.Bar && previous.Position().Equal(position)
	})
	if !options.Delete {
		track.Chords = append(track.Chords, chord)
		sortChords(track)
	}
	return nil
}

func applyChords(sheet *score.Score, data json.RawMessage) error {
	var selection trackRange
	if err := decodeOptions(data, &selection); err != nil {
		return err
	}
	track, err := songTrack(sheet, selection.TrackID)
	if err != nil {
		return err
	}
	if track.Kind == "drums" {
		return fmt.Errorf("%w: chord inference requires a pitched track", ErrInvalid)
	}
	first, last, err := selection.bars(len(sheet.Bars))
	if err != nil {
		return err
	}
	voices := layout.TrackVoices(track, sheet.Bars)
	for _, chord := range inferChords(track, voices[first:last+1], first) {
		if !slices.ContainsFunc(track.Chords, func(current score.Chord) bool {
			return current.Bar == chord.Bar && current.Position().Equal(chord.Position())
		}) {
			track.Chords = append(track.Chords, chord)
		}
	}
	sortChords(track)
	return nil
}

func sortChords(track *score.Track) {
	slices.SortStableFunc(track.Chords, func(left, right score.Chord) int {
		return cmp.Or(cmp.Compare(left.Bar, right.Bar), left.Position().Cmp(right.Position()))
	})
}

func inferChords(track *score.Track, bars [][2][]layout.Beat, first int) []score.Chord {
	var candidates []score.Chord
	previous := ""
	for index, voices := range bars {
		groups := map[rat.Q][]*score.Note{}
		for _, beats := range voices {
			pos := rat.Int(0)
			for _, beat := range beats {
				for _, note := range beat.Notes {
					if !beat.IsTied(note) {
						groups[pos] = append(groups[pos], note)
					}
				}
				pos = pos.Add(beat.LengthQ)
			}
		}
		positions := make([]rat.Q, 0, len(groups))
		for position := range groups {
			positions = append(positions, position)
		}
		slices.SortFunc(positions, rat.Q.Cmp)
		for _, position := range positions {
			notes := groups[position]
			name, confidence := identifyChord(notes)
			if name == "" || name == previous {
				continue
			}
			previous = name
			candidates = append(candidates, score.Chord{
				Bar: first + index, PosQ: position.String(), Name: name,
				Frets: diagram(track, notes), Confidence: confidence,
			})
		}
	}
	return candidates
}

func identifyChord(notes []*score.Note) (string, float64) {
	if len(notes) < 2 {
		return "", 0
	}
	var classes [12]float64
	bass := 128
	for _, note := range notes {
		if note.Pitch >= 0 && note.Pitch < 128 {
			class := note.Pitch % 12
			classes[class] = max(classes[class], max(note.Conf, 0.01))
			bass = min(bass, note.Pitch)
		}
	}
	var count int
	var confidence float64
	for _, value := range classes {
		if value > 0 {
			count++
			confidence += value
		}
	}
	if count < 2 {
		return "", 0
	}
	bestName, bestRank := "", -1
	for root, probability := range classes {
		if probability == 0 {
			continue
		}
		for _, quality := range score.ChordQualities {
			if count != len(quality.Intervals) || slices.ContainsFunc(quality.Intervals, func(interval int) bool {
				return classes[(root+interval)%12] == 0
			}) {
				continue
			}
			rank := 1
			if root == bass%12 {
				rank++
			}
			if rank > bestRank {
				bestRank = rank
				bestName = score.PitchClassName(root, false) + quality.Suffix
				if root != bass%12 {
					bestName += "/" + score.PitchClassName(bass, false)
				}
			}
		}
	}
	return bestName, min(1, confidence/float64(count))
}

func diagram(track *score.Track, notes []*score.Note) []int {
	if track.Kind != "tab" || len(notes) < 2 {
		return nil
	}
	frets := make([]int, len(track.Tuning))
	for index := range frets {
		frets[index] = -1
	}
	for _, note := range notes {
		if note.String == nil || note.Fret == nil || *note.String < 1 || *note.String > len(frets) {
			return nil
		}
		index := *note.String - 1
		if frets[index] >= 0 && frets[index] != *note.Fret {
			return nil
		}
		frets[index] = *note.Fret
	}
	return frets
}

func diagramAt(track *score.Track, voices [2][]layout.Beat, target rat.Q) []int {
	var notes []*score.Note
	for _, beats := range voices {
		pos := rat.Int(0)
		for _, beat := range beats {
			if pos.Equal(target) {
				notes = append(notes, beat.Notes...)
				break
			}
			pos = pos.Add(beat.LengthQ)
		}
	}
	return diagram(track, notes)
}

func refreshChordDiagrams(track *score.Track, bars []score.Bar, first, last int) {
	if track.Kind != "tab" || len(track.Chords) == 0 {
		return
	}
	views := layout.TrackVoices(track, bars)
	for index := range track.Chords {
		chord := &track.Chords[index]
		if chord.Bar >= first && chord.Bar <= last {
			chord.Frets = diagramAt(track, views[chord.Bar], chord.Position())
		}
	}
}

func setLyric(sheet *score.Score, data json.RawMessage) error {
	var options struct {
		TrackID   string       `json:"track_id"`
		NoteIndex *int         `json:"note_index"`
		Lyric     *score.Lyric `json:"lyric"`
	}
	if err := decodeOptions(data, &options); err != nil {
		return err
	}
	track, err := songTrack(sheet, options.TrackID)
	if err != nil {
		return err
	}
	if track.Family != "vocals" || options.NoteIndex == nil || *options.NoteIndex < 0 || *options.NoteIndex >= len(track.Notes) {
		return fmt.Errorf("%w: an existing vocal note is required", ErrInvalid)
	}
	if lyric := options.Lyric; lyric != nil {
		lyric.Text = strings.TrimSpace(lyric.Text)
		if err := lyric.Validate(); err != nil {
			return fmt.Errorf("%w: %v", ErrInvalid, err)
		}
	}
	track.Notes[*options.NoteIndex].Lyric = options.Lyric
	return nil
}

func pasteLyrics(sheet *score.Score, data json.RawMessage) error {
	var options struct {
		trackRange
		Voice int    `json:"voice"`
		Text  string `json:"text"`
	}
	if err := decodeOptions(data, &options); err != nil {
		return err
	}
	track, err := songTrack(sheet, options.TrackID)
	if err != nil {
		return err
	}
	if track.Family != "vocals" || options.Voice < 0 || options.Voice > 2 {
		return fmt.Errorf("%w: lyrics require a vocal track and voice 1 or 2", ErrInvalid)
	}
	first, last, err := options.bars(len(sheet.Bars))
	if err != nil {
		return err
	}
	// A sung line takes one syllable per onset: when the transcription holds two notes at the
	// same position, the syllable goes on the highest one (vocalNotes sorts it first).
	indices := slices.CompactFunc(vocalNotes(track, first, last, max(1, options.Voice)), func(left, right int) bool {
		return track.Notes[left].Bar == track.Notes[right].Bar && track.Notes[left].PosQ.Equal(track.Notes[right].PosQ)
	})
	lyrics := splitLyrics(options.Text)
	if len(lyrics) == 0 || len(lyrics) > len(indices) {
		return fmt.Errorf("%w: %d syllables for %d vocal notes in the range", ErrInvalid, len(lyrics), len(indices))
	}
	for index, lyric := range lyrics {
		if lyric != nil {
			track.Notes[indices[index]].Lyric = lyric
		}
	}
	return nil
}

func vocalNotes(track *score.Track, first, last, voice int) []int {
	var indices []int
	for index, note := range track.Notes {
		if note.Bar >= first && note.Bar <= last && (voice == 0 || note.VoiceNumber() == voice) {
			indices = append(indices, index)
		}
	}
	slices.SortStableFunc(indices, func(left, right int) int {
		first, second := track.Notes[left], track.Notes[right]
		return cmp.Or(cmp.Compare(first.Bar, second.Bar), first.PosQ.Cmp(second.PosQ),
			cmp.Compare(first.VoiceNumber(), second.VoiceNumber()), cmp.Compare(second.Pitch, first.Pitch))
	})
	return indices
}
