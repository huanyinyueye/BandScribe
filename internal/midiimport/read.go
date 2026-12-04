// Package midiimport reads a Standard MIDI File into an editable score: one track per
// (MIDI track, channel), the tempo map, time and key signatures, drums on channel 10, and
// instruments from the GM program (clef, transposition, grand staff, TAB when it fingers
// every note).
package midiimport

import (
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"bandscribe/internal/arrange"
	"bandscribe/internal/rat"
	"bandscribe/internal/score"
	"bandscribe/internal/tab"
	"bandscribe/internal/transcription"
)

// Positions are counted in units of 1/48 quarter: every bar line (x/32 meters at most),
// 32nd notes and 8th/16th triplets fall on it, and the layout writes it exactly.
const units = 48

const (
	maxBars   = 2000
	maxTracks = 24
	drumChan  = 9
)

type note struct {
	start, end int // ticks
	pitch, vel int
}

type part struct {
	track, channel int
	name           string
	program        int
	notes          []note
}

type tempoEvent struct{ tick, micros int }
type meterEvent struct{ tick, num, den int }
type keyEvent struct{ tick, fifths, minor int }

type file struct {
	ppq    int
	parts  []*part
	tempos []tempoEvent
	meters []meterEvent
	keys   []keyEvent
	names  map[int]string
}

// Read parses data and returns the score. Title names it.
func Read(data []byte, title string) (*score.Score, error) {
	parsed, err := parse(data)
	if err != nil {
		return nil, err
	}
	return build(parsed, title)
}

func parse(data []byte) (*file, error) {
	if len(data) < 14 || string(data[:4]) != "MThd" {
		return nil, errors.New("not a Standard MIDI File")
	}
	size := int(binary.BigEndian.Uint32(data[4:8]))
	if size < 6 || 8+size > len(data) {
		return nil, errors.New("broken MIDI header")
	}
	format := int(binary.BigEndian.Uint16(data[8:10]))
	division := int(binary.BigEndian.Uint16(data[12:14]))
	if format > 1 {
		return nil, fmt.Errorf("MIDI format %d (independent sequences) is not supported", format)
	}
	if division&0x8000 != 0 || division == 0 {
		return nil, errors.New("SMPTE-timed MIDI files are not supported")
	}
	parsed := &file{ppq: division, names: map[int]string{}}
	parts := map[[2]int]*part{}
	position, trackIndex := 8+size, 0
	for position+8 <= len(data) {
		kind, length := string(data[position:position+4]), int(binary.BigEndian.Uint32(data[position+4:position+8]))
		position += 8
		if length < 0 || position+length > len(data) {
			return nil, errors.New("truncated MIDI track")
		}
		if kind == "MTrk" {
			if err := parsed.track(data[position:position+length], trackIndex, parts); err != nil {
				return nil, fmt.Errorf("track %d: %w", trackIndex+1, err)
			}
			trackIndex++
		}
		position += length
	}
	for _, entry := range parts {
		if len(entry.notes) > 0 {
			if name := parsed.names[entry.track]; name != "" {
				entry.name = name
			}
			parsed.parts = append(parsed.parts, entry)
		}
	}
	slices.SortFunc(parsed.parts, func(a, b *part) int {
		return cmp.Or(cmp.Compare(a.track, b.track), cmp.Compare(a.channel, b.channel))
	})
	return parsed, nil
}

func (parsed *file) track(data []byte, index int, parts map[[2]int]*part) error {
	tick, position := 0, 0
	var status byte
	open := map[[2]int][]note{} // (channel, pitch) → pending note-ons
	programs := map[int]int{}
	partOf := func(channel int) *part {
		key := [2]int{index, channel}
		if parts[key] == nil {
			parts[key] = &part{track: index, channel: channel, program: -1}
		}
		return parts[key]
	}
	readVar := func() (int, error) {
		value := 0
		for range 4 {
			if position >= len(data) {
				return 0, errors.New("truncated variable-length number")
			}
			b := data[position]
			position++
			value = value<<7 | int(b&0x7f)
			if b&0x80 == 0 {
				return value, nil
			}
		}
		return 0, errors.New("variable-length number too long")
	}
	closeNote := func(channel, pitch int) {
		key := [2]int{channel, pitch}
		if pending := open[key]; len(pending) > 0 {
			started := pending[0]
			open[key] = pending[1:]
			started.end = tick
			if started.end > started.start {
				entry := partOf(channel)
				entry.notes = append(entry.notes, started)
			}
		}
	}
	for position < len(data) {
		delta, err := readVar()
		if err != nil {
			return err
		}
		tick += delta
		if position >= len(data) {
			return errors.New("truncated event")
		}
		b := data[position]
		if b&0x80 != 0 {
			status = b
			position++
		} else if status == 0 {
			return errors.New("running status without a status byte")
		}
		switch {
		case status == 0xff:
			if position >= len(data) {
				return errors.New("truncated meta event")
			}
			kind := data[position]
			position++
			length, err := readVar()
			if err != nil || position+length > len(data) {
				return errors.New("truncated meta event")
			}
			body := data[position : position+length]
			position += length
			switch {
			case kind == 0x03 && parsed.names[index] == "":
				parsed.names[index] = text(body)
			case kind == 0x51 && length == 3:
				micros := int(body[0])<<16 | int(body[1])<<8 | int(body[2])
				if micros > 0 {
					parsed.tempos = append(parsed.tempos, tempoEvent{tick, micros})
				}
			case kind == 0x58 && length >= 2:
				parsed.meters = append(parsed.meters, meterEvent{tick, int(body[0]), 1 << body[1]})
			case kind == 0x59 && length == 2:
				parsed.keys = append(parsed.keys, keyEvent{tick, int(int8(body[0])), int(body[1])})
			case kind == 0x2f:
				position = len(data)
			}
			status = 0
		case status == 0xf0 || status == 0xf7:
			length, err := readVar()
			if err != nil || position+length > len(data) {
				return errors.New("truncated SysEx")
			}
			position += length
			status = 0
		default:
			channel := int(status & 0x0f)
			need := 2
			if kind := status & 0xf0; kind == 0xc0 || kind == 0xd0 {
				need = 1
			}
			if position+need > len(data) {
				return errors.New("truncated channel event")
			}
			first, second := int(data[position]), 0
			if need == 2 {
				second = int(data[position+1])
			}
			position += need
			switch status & 0xf0 {
			case 0x90:
				if second > 0 {
					closeNote(channel, first) // a re-strike ends the ringing note
					key := [2]int{channel, first}
					open[key] = append(open[key], note{start: tick, pitch: first, vel: second})
					if entry := partOf(channel); entry.program < 0 {
						entry.program = programs[channel] // the sound at its first note
					}
					break
				}
				closeNote(channel, first)
			case 0x80:
				closeNote(channel, first)
			case 0xc0:
				programs[channel] = first
			}
		}
	}
	for key, pending := range open { // notes never released end with the track
		for range pending {
			closeNote(key[0], key[1])
		}
	}
	return nil
}

func text(body []byte) string {
	if utf8.Valid(body) {
		return strings.TrimSpace(string(body))
	}
	runes := make([]rune, len(body)) // Latin-1, as most MIDI writers use
	for index, b := range body {
		runes[index] = rune(b)
	}
	return strings.TrimSpace(string(runes))
}

func build(parsed *file, title string) (*score.Score, error) {
	if len(parsed.parts) == 0 {
		return nil, errors.New("the MIDI file has no notes")
	}
	if len(parsed.parts) > maxTracks {
		return nil, fmt.Errorf("the MIDI file has %d parts; at most %d can be imported", len(parsed.parts), maxTracks)
	}
	ppq := parsed.ppq
	slices.SortStableFunc(parsed.tempos, func(a, b tempoEvent) int { return cmp.Compare(a.tick, b.tick) })
	slices.SortStableFunc(parsed.meters, func(a, b meterEvent) int { return cmp.Compare(a.tick, b.tick) })
	slices.SortStableFunc(parsed.keys, func(a, b keyEvent) int { return cmp.Compare(a.tick, b.tick) })

	grid := quantizer(parsed)
	toUnits := func(tick int) int { return int(math.Round(float64(tick) * units / float64(ppq))) }
	last := 0
	for _, entry := range parsed.parts {
		for index := range entry.notes {
			current := &entry.notes[index]
			current.start, current.end = grid.snap(current.start), grid.snap(current.end)
			if current.end <= current.start {
				current.end = current.start + grid.step()
			}
			last = max(last, current.end)
		}
	}

	sheet := &score.Score{Title: title, Meta: map[string]any{"source": "midi"}}
	seconds := func(unit int) float64 { return secondsAt(parsed.tempos, ppq, float64(unit)*float64(ppq)/units) }
	bpm := func(unit int) float64 { return bpmAt(parsed.tempos, int(float64(unit)*float64(ppq)/units)) }
	meter := meterEvent{0, 4, 4}
	meterIndex, keyIndex := 0, 0
	var lastKey *score.KeySignature
	for unit := 0; unit < last || len(sheet.Bars) == 0; {
		for meterIndex < len(parsed.meters) && toUnits(parsed.meters[meterIndex].tick) <= unit {
			meter = parsed.meters[meterIndex]
			meterIndex++
		}
		if !slices.Contains([]int{1, 2, 4, 8, 16, 32}, meter.den) || meter.num < 1 || meter.num > 32 {
			return nil, fmt.Errorf("time signature %d/%d at bar %d is not supported", meter.num, meter.den, len(sheet.Bars)+1)
		}
		length := meter.num * units * 4 / meter.den
		if len(sheet.Bars) == maxBars {
			return nil, fmt.Errorf("the MIDI file is longer than %d bars", maxBars)
		}
		bar := score.Bar{Index: len(sheet.Bars), Numerator: meter.num, Denominator: meter.den,
			StartQ: rat.New(int64(unit), units), BPM: bpm(unit),
			StartTime: seconds(unit), EndTime: seconds(unit + length), Confident: true}
		if len(sheet.Bars) > 0 {
			previous := sheet.Bars[len(sheet.Bars)-1]
			bar.StartBeat = previous.StartBeat + previous.Numerator
			bar.WrittenTempo = previous.BPM != bar.BPM
		}
		beat := length / meter.num
		for index := range meter.num {
			bar.BeatTimes = append(bar.BeatTimes, seconds(unit+index*beat))
		}
		var key *score.KeySignature
		for keyIndex < len(parsed.keys) && toUnits(parsed.keys[keyIndex].tick) < unit+length {
			event := parsed.keys[keyIndex]
			if event.fifths >= -7 && event.fifths <= 7 {
				mode := "major"
				if event.minor == 1 {
					mode = "minor"
				}
				key = &score.KeySignature{Fifths: event.fifths, Mode: mode}
			}
			keyIndex++
		}
		if key != nil {
			if lastKey == nil {
				sheet.Key = map[string]any{"fifths": float64(key.Fifths), "mode": key.Mode}
			} else if *lastKey != *key {
				bar.Key = key
			}
			lastKey = key
		}
		sheet.Bars = append(sheet.Bars, bar)
		unit += length
	}

	names := map[string]bool{}
	for _, entry := range parsed.parts {
		track, err := buildTrack(entry, sheet.Bars)
		if err != nil {
			return nil, err
		}
		base := track.Name
		for suffix := 2; names[strings.ToLower(track.Name)]; suffix++ {
			track.Name = base + " " + strconv.Itoa(suffix)
		}
		names[strings.ToLower(track.Name)] = true
		sheet.Tracks = append(sheet.Tracks, track)
	}
	return sheet, nil
}

func buildTrack(entry *part, bars []score.Bar) (score.Track, error) {
	track := score.Track{ID: fmt.Sprintf("midi-%d-%d", entry.track+1, entry.channel+1), Info: map[string]any{"midi_channel": entry.channel + 1}}
	drums := entry.channel == drumChan
	program := max(0, entry.program)
	if drums {
		track.Name, track.Family, track.Kind = "Drums", "drums", "drums"
	} else {
		instrument := arrange.ForProgram(program)
		instrument.Apply(&track, 0)
		track.MidiProgram = program // keep the file's exact GM sound
	}
	if entry.name != "" {
		track.Name = entry.name
	}
	if utf8.RuneCountInString(track.Name) > 60 {
		track.Name = string([]rune(track.Name)[:60])
	}
	slices.SortStableFunc(entry.notes, func(a, b note) int { return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(a.pitch, b.pitch)) })
	// One note per pitch at a time: a later start ends the earlier one, an equal start merges.
	kept := entry.notes[:0]
	lastOf := map[int]int{}
	for _, current := range entry.notes {
		if previous, ok := lastOf[current.pitch]; ok && kept[previous].end > current.start {
			if kept[previous].start == current.start {
				kept[previous].end = max(kept[previous].end, current.end)
				continue
			}
			kept[previous].end = current.start
		}
		lastOf[current.pitch] = len(kept)
		kept = append(kept, current)
	}
	barIndex := 0
	for _, current := range kept {
		start := rat.New(int64(current.start), units)
		for barIndex+1 < len(bars) && !start.Less(bars[barIndex+1].StartQ) {
			barIndex++
		}
		bar := bars[barIndex]
		position := start.Sub(bar.StartQ)
		duration := rat.New(int64(current.end-current.start), units)
		perQuarter := (bar.EndTime - bar.StartTime) / bar.LengthQ().Float()
		onset := bar.StartTime + position.Float()*perQuarter
		track.Notes = append(track.Notes, score.Note{Bar: barIndex, PosQ: position, DurQ: duration, Pitch: current.pitch,
			Velocity: current.vel, Conf: 1, Sources: []string{"import"}, Voice: 1, Onset: onset,
			Offset: onset + duration.Float()*perQuarter})
	}
	if track.Kind == "tab" && !fingerAll(&track, bars) {
		// A guitar or bass part with notes no hand can finger stays on a staff, losslessly.
		track.Kind, track.Tuning, track.TuningKey = "staff", nil, nil
		delete(track.Info, "tuning_name")
		track.Info["grand_staff"] = false
		for index := range track.Notes {
			track.Notes[index].String, track.Notes[index].Fret = nil, nil
		}
	}
	return track, nil
}

// fingerAll fingers every note on the track's strings, or reports false.
func fingerAll(track *score.Track, bars []score.Bar) bool {
	notes := make([]transcription.Note, len(track.Notes))
	for index, current := range track.Notes {
		onset := bars[current.Bar].StartQ.Add(current.PosQ).Float()
		notes[index] = transcription.Note{Onset: onset, Offset: onset + current.DurQ.Float(), Pitch: current.Pitch,
			Confidence: float64(index)} // unique, to map results back
	}
	options := tab.DefaultOptions()
	options.ExactOnsets = true
	options.MaxSpan = options.MaxFret
	result := tab.Assign(notes, tab.Tuning{Strings: track.Tuning}, options)
	if len(result.Unplaced) > 0 || len(result.Notes) != len(notes) {
		return false
	}
	for _, placed := range result.Notes {
		index := int(placed.Confidence)
		track.Notes[index].String, track.Notes[index].Fret = placed.String, placed.Fret
	}
	return true
}

// grid snaps ticks to units: to every 1/24 quarter when the file is already on that grid
// (anything a notation program or a DAW grid writes), else per beat to 16ths or 8th triplets.
type grid struct {
	ppq   int
	exact bool
}

func quantizer(parsed *file) grid {
	on, total := 0, 0
	tickUnit := float64(parsed.ppq) / 24
	for _, entry := range parsed.parts {
		for _, current := range entry.notes {
			total++
			steps := float64(current.start) / tickUnit
			if math.Abs(steps-math.Round(steps))*tickUnit <= 1 {
				on++
			}
		}
	}
	return grid{parsed.ppq, total == 0 || float64(on) >= 0.95*float64(total)}
}

// snap returns the tick's position in units.
func (g grid) snap(tick int) int {
	exact := float64(tick) * units / float64(g.ppq)
	if g.exact {
		return 2 * int(math.Round(exact/2))
	}
	beat := int(exact) / units * units
	offset := exact - float64(beat)
	straight := math.Round(offset/12) * 12
	triplet := math.Round(offset/16) * 16
	if math.Abs(offset-triplet)*2 < math.Abs(offset-straight) { // triplets only when clearly closer
		return beat + int(triplet)
	}
	return beat + int(straight)
}

func (g grid) step() int {
	if g.exact {
		return 2
	}
	return 12
}

func abs(value int) int {
	if value < 0 {
		return -value
	}
	return value
}

func bpmAt(tempos []tempoEvent, tick int) float64 {
	micros := 500000
	for _, event := range tempos {
		if event.tick > tick {
			break
		}
		micros = event.micros
	}
	return math.Round(60e6/float64(micros)*1000) / 1000
}

// secondsAt integrates the tempo map up to tick.
func secondsAt(tempos []tempoEvent, ppq int, tick float64) float64 {
	seconds, at, micros := 0.0, 0.0, 500000
	for _, event := range tempos {
		if float64(event.tick) >= tick {
			break
		}
		seconds += (float64(event.tick) - at) * float64(micros) / 1e6 / float64(ppq)
		at, micros = float64(event.tick), event.micros
	}
	return seconds + (tick-at)*float64(micros)/1e6/float64(ppq)
}
