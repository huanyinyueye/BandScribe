// Package score reads and writes the version 1 score.json format.
package score

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"

	"bandscribe/internal/pyfmt"
	"bandscribe/internal/rat"
)

const SchemaVersion = 1
const EditedTiming = "edited_timing"
const TabUnplaced = "tab-unplaced"

type Bar struct {
	Index        int
	Numerator    int
	Denominator  int
	StartBeat    int
	StartQ       rat.Q
	BPM          float64
	StartTime    float64
	EndTime      float64
	Section      *string
	Confident    bool
	Confidence   *float64
	BeatTimes    []float64
	Key          *KeySignature
	RepeatStart  bool
	RepeatCount  int
	Endings      EndingMask
	WrittenTempo bool
	Marks        *BarMarks
}

type KeySignature struct {
	Fifths int    `json:"fifths"`
	Mode   string `json:"mode"`
}

type EndingMask uint8

func (endings EndingMask) Labels() []string {
	var labels []string
	for bit := range 8 {
		if endings&(1<<bit) != 0 {
			labels = append(labels, strconv.Itoa(bit+1))
		}
	}
	return labels
}

// BeatQ is the length of one tracked beat in quarter notes.
func (b Bar) BeatQ() rat.Q   { return rat.New(4, int64(b.Denominator)) }
func (b Bar) LengthQ() rat.Q { return b.BeatQ().Mul(rat.Int(int64(b.Numerator))) }
func (b Bar) EndQ() rat.Q    { return b.StartQ.Add(b.LengthQ()) }

type Note struct {
	Bar                 int
	PosQ                rat.Q
	DurQ                rat.Q
	Pitch               int
	Velocity            int
	Conf                float64
	LowConf             bool
	Sources             []string
	String              *int // 1 = highest string
	Fret                *int
	Flags               []string
	Onset               float64
	Offset              float64
	Voice               int
	Lyric               *Lyric
	Techniques          []Technique
	TechniqueCandidates []TechniqueCandidate
	Marks               *NoteMarks
}

// NeedsReview reports the notes the score marks with "?": low confidence, or kept off the TAB.
func (n Note) NeedsReview() bool {
	return n.LowConf || slices.Contains(n.Flags, TabUnplaced)
}

func (n Note) VoiceNumber() int {
	return max(1, n.Voice)
}

type Accent string

const (
	NoAccent      Accent = ""
	AccentNormal  Accent = "accent"
	AccentMarcato Accent = "marcato"
)

const staccatoFlag = "staccato"
const tenutoFlag = "tenuto"

type Articulations struct {
	Staccato bool
	Accent   Accent
	Tenuto   bool
}

func (n Note) Articulations() Articulations {
	marks := Articulations{Staccato: slices.Contains(n.Flags, staccatoFlag), Tenuto: slices.Contains(n.Flags, tenutoFlag)}
	switch {
	case slices.Contains(n.Flags, string(AccentMarcato)):
		marks.Accent = AccentMarcato
	case slices.Contains(n.Flags, string(AccentNormal)):
		marks.Accent = AccentNormal
	}
	return marks
}

func (n *Note) SetArticulations(marks Articulations) {
	n.Flags = slices.DeleteFunc(slices.Clone(n.Flags), func(flag string) bool {
		return flag == staccatoFlag || flag == tenutoFlag || flag == string(AccentNormal) || flag == string(AccentMarcato)
	})
	if marks.Staccato {
		n.Flags = append(n.Flags, staccatoFlag)
	}
	if marks.Tenuto {
		n.Flags = append(n.Flags, tenutoFlag)
	}
	if marks.Accent != NoAccent {
		n.Flags = append(n.Flags, string(marks.Accent))
	}
}

type Track struct {
	ID          string
	Name        string
	Family      string
	Kind        string // tab | staff | drums
	MidiProgram int
	TuningKey   *string
	Tuning      []int // open strings, string 1 (highest) first
	Notes       []Note
	Grid        map[[2]int]int // (bar, beat) -> subdivisions per beat
	Info        map[string]any
	Capo        int
	Chords      []Chord
}

// TuningName is info["tuning_name"], or "" when absent.
func (t Track) TuningName() string {
	if s, ok := t.Info["tuning_name"].(string); ok {
		return s
	}
	return ""
}

type Score struct {
	Title  string
	Bars   []Bar
	Tracks []Track
	Key    map[string]any // nil when the score has no key
	Meta   map[string]any
}

// KeyFifths returns key["fifths"] when present and not null.
func (s Score) KeyFifths() (int, bool) {
	if s.Key == nil {
		return 0, false
	}
	f, ok := s.Key["fifths"].(float64)
	return int(f), ok
}

// KeyMode returns key["mode"], or "" when absent.
func (s Score) KeyMode() string {
	if s.Key == nil {
		return ""
	}
	m, _ := s.Key["mode"].(string)
	return m
}

type rawBar struct {
	Index        int           `json:"index"`
	Numerator    int           `json:"numerator"`
	Denominator  int           `json:"denominator"`
	StartBeat    int           `json:"start_beat"`
	StartQ       string        `json:"start_q"`
	BPM          float64       `json:"bpm"`
	StartTime    float64       `json:"start_time"`
	EndTime      float64       `json:"end_time"`
	Section      *string       `json:"section"`
	Confident    *bool         `json:"confident"`
	Confidence   *float64      `json:"confidence,omitempty"`
	BeatTimes    []float64     `json:"beat_times"`
	Key          *KeySignature `json:"key,omitempty"`
	RepeatStart  bool          `json:"repeat_start,omitempty"`
	RepeatCount  int           `json:"repeat_count,omitempty"`
	Endings      EndingMask    `json:"alternate_endings,omitempty"`
	WrittenTempo bool          `json:"written_tempo,omitempty"`
	Marks        *BarMarks     `json:"marks,omitempty"`
}

type rawNote struct {
	Bar                 int                  `json:"bar"`
	PosQ                string               `json:"pos_q"`
	DurQ                string               `json:"dur_q"`
	Pitch               int                  `json:"pitch"`
	Velocity            int                  `json:"velocity"`
	Conf                float64              `json:"conf"`
	LowConf             bool                 `json:"low_conf"`
	Sources             []string             `json:"sources"`
	String              *int                 `json:"string"`
	Fret                *int                 `json:"fret"`
	Flags               []string             `json:"flags"`
	Onset               float64              `json:"onset"`
	Offset              float64              `json:"offset"`
	Voice               int                  `json:"voice,omitempty"`
	Lyric               *Lyric               `json:"lyric,omitempty"`
	Techniques          []Technique          `json:"techniques,omitempty"`
	TechniqueCandidates []TechniqueCandidate `json:"technique_candidates,omitempty"`
	Marks               *NoteMarks           `json:"marks,omitempty"`
}

type rawTrack struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Family      string         `json:"family"`
	Kind        string         `json:"kind"`
	MidiProgram int            `json:"midi_program"`
	TuningKey   *string        `json:"tuning_key"`
	Tuning      []int          `json:"tuning"`
	Info        map[string]any `json:"info"`
	Grid        [][3]int       `json:"grid"`
	Notes       []rawNote      `json:"notes"`
	Capo        int            `json:"capo,omitempty"`
	Chords      []Chord        `json:"chords,omitempty"`
}

type rawScore struct {
	SchemaVersion *int           `json:"schema_version"`
	Title         string         `json:"title"`
	Key           map[string]any `json:"key"`
	Meta          map[string]any `json:"meta"`
	Bars          []rawBar       `json:"bars"`
	Tracks        []rawTrack     `json:"tracks"`
}

var kinds = map[string]bool{"tab": true, "staff": true, "drums": true}

// Parse decodes score.json bytes.
func Parse(data []byte) (*Score, error) {
	var r rawScore
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, err
	}
	if r.SchemaVersion == nil || *r.SchemaVersion != SchemaVersion {
		return nil, fmt.Errorf("unsupported score schema version")
	}
	s := &Score{Title: r.Title, Key: r.Key, Meta: r.Meta}
	if s.Meta == nil {
		s.Meta = map[string]any{}
	}
	for _, b := range r.Bars {
		bar, err := b.toBar()
		if err != nil {
			return nil, fmt.Errorf("bar %d start_q: %w", b.Index, err)
		}
		if b.Numerator <= 0 || b.Denominator <= 0 {
			return nil, fmt.Errorf("bar %d: bad time signature %d/%d", b.Index, b.Numerator, b.Denominator)
		}
		if b.Key != nil && (b.Key.Fifths < -7 || b.Key.Fifths > 7 || (b.Key.Mode != "major" && b.Key.Mode != "minor")) {
			return nil, fmt.Errorf("bar %d: bad key signature %d %q", b.Index, b.Key.Fifths, b.Key.Mode)
		}
		if b.RepeatCount < 0 || int64(b.RepeatCount) > (1<<53)-1 {
			return nil, fmt.Errorf("bar %d: invalid repeat count %d", b.Index, b.RepeatCount)
		}
		if err := bar.Marks.Validate(bar); err != nil {
			return nil, fmt.Errorf("bar %d: %w", b.Index, err)
		}
		s.Bars = append(s.Bars, bar)
	}
	for _, t := range r.Tracks {
		if !kinds[t.Kind] {
			return nil, fmt.Errorf("unknown track kind %q", t.Kind)
		}
		tr := Track{ID: t.ID, Name: t.Name, Family: t.Family, Kind: t.Kind,
			MidiProgram: t.MidiProgram, TuningKey: t.TuningKey, Tuning: t.Tuning,
			Grid: map[[2]int]int{}, Info: t.Info, Capo: t.Capo, Chords: t.Chords}
		if tr.Capo < 0 || tr.Capo > 24 || (tr.Capo != 0 && tr.Kind != "tab") {
			return nil, fmt.Errorf("track %s: invalid capo %d", tr.ID, tr.Capo)
		}
		for _, chord := range tr.Chords {
			if err := chord.Validate(tr, s.Bars); err != nil {
				return nil, fmt.Errorf("track %s: %w", tr.ID, err)
			}
		}
		if tr.Info == nil {
			tr.Info = map[string]any{}
		}
		for _, g := range t.Grid {
			tr.Grid[[2]int{g[0], g[1]}] = g[2]
		}
		for i, n := range t.Notes {
			pos, err := rat.Parse(n.PosQ)
			if err != nil {
				return nil, fmt.Errorf("track %s note %d pos_q: %w", t.ID, i, err)
			}
			dur, err := rat.Parse(n.DurQ)
			if err != nil {
				return nil, fmt.Errorf("track %s note %d dur_q: %w", t.ID, i, err)
			}
			if n.Bar < 0 || n.Bar >= len(s.Bars) {
				return nil, fmt.Errorf("track %s note %d: bar %d out of range", t.ID, i, n.Bar)
			}
			if n.Voice < 0 || n.Voice > 2 {
				return nil, fmt.Errorf("track %s note %d: voice %d out of range", t.ID, i, n.Voice)
			}
			if n.Lyric != nil {
				if err := n.Lyric.Validate(); err != nil {
					return nil, fmt.Errorf("track %s note %d: %w", t.ID, i, err)
				}
			}
			if err := ValidateTechniques(n.Techniques); err != nil {
				return nil, fmt.Errorf("track %s note %d: %w", t.ID, i, err)
			}
			if err := ValidateTechniqueCandidates(n.TechniqueCandidates); err != nil {
				return nil, fmt.Errorf("track %s note %d: %w", t.ID, i, err)
			}
			note := Note{n.Bar, pos, dur, n.Pitch, n.Velocity, n.Conf,
				n.LowConf, n.Sources, n.String, n.Fret, n.Flags, n.Onset, n.Offset, n.Voice,
				n.Lyric, n.Techniques, n.TechniqueCandidates, n.Marks}
			if err := note.Marks.Validate(&tr, note); err != nil {
				return nil, fmt.Errorf("track %s note %d: %w", t.ID, i, err)
			}
			tr.Notes = append(tr.Notes, note)
		}
		s.Tracks = append(s.Tracks, tr)
	}
	return s, nil
}

func Load(path string) (*Score, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(data)
}

func (s Score) MarshalJSON() ([]byte, error) {
	data := rawScore{SchemaVersion: new(SchemaVersion), Title: s.Title, Key: s.Key,
		Meta: object(s.Meta), Bars: make([]rawBar, 0, len(s.Bars)), Tracks: make([]rawTrack, 0, len(s.Tracks))}
	for _, bar := range s.Bars {
		data.Bars = append(data.Bars, bar.raw())
	}
	for _, track := range s.Tracks {
		grid := make([][3]int, 0, len(track.Grid))
		for cell, subdivisions := range track.Grid {
			grid = append(grid, [3]int{cell[0], cell[1], subdivisions})
		}
		slices.SortFunc(grid, func(first, second [3]int) int {
			return slices.Compare(first[:], second[:])
		})
		raw := rawTrack{track.ID, track.Name, track.Family, track.Kind, track.MidiProgram,
			track.TuningKey, array(track.Tuning), object(track.Info), grid, make([]rawNote, 0, len(track.Notes)),
			track.Capo, track.Chords}
		for _, note := range track.Notes {
			raw.Notes = append(raw.Notes, rawNote{note.Bar, note.PosQ.String(), note.DurQ.String(), note.Pitch,
				note.Velocity, pyfmt.Round(note.Conf, 4), note.LowConf, array(note.Sources), note.String,
				note.Fret, array(note.Flags), pyfmt.Round(note.Onset, 4), pyfmt.Round(note.Offset, 4), note.Voice,
				note.Lyric, note.Techniques, note.TechniqueCandidates, note.Marks})
		}
		data.Tracks = append(data.Tracks, raw)
	}
	return json.Marshal(data)
}

func (bar Bar) MarshalJSON() ([]byte, error) {
	return json.Marshal(bar.raw())
}

func (bar *Bar) UnmarshalJSON(data []byte) error {
	var raw rawBar
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	decoded, err := raw.toBar()
	if err != nil {
		return err
	}
	*bar = decoded
	return nil
}

func (raw rawBar) toBar() (Bar, error) {
	position, err := rat.Parse(raw.StartQ)
	if err != nil {
		return Bar{}, err
	}
	return Bar{
		Index: raw.Index, Numerator: raw.Numerator, Denominator: raw.Denominator,
		StartBeat: raw.StartBeat, StartQ: position, BPM: raw.BPM,
		StartTime: raw.StartTime, EndTime: raw.EndTime, Section: raw.Section,
		Confident: raw.Confident == nil || *raw.Confident, Confidence: raw.Confidence,
		BeatTimes: raw.BeatTimes, Key: raw.Key, RepeatStart: raw.RepeatStart,
		RepeatCount: raw.RepeatCount, Endings: raw.Endings, WrittenTempo: raw.WrittenTempo, Marks: raw.Marks,
	}, nil
}

func (bar Bar) raw() rawBar {
	beatTimes := make([]float64, len(bar.BeatTimes))
	for index, beat := range bar.BeatTimes {
		beatTimes[index] = pyfmt.Round(beat, 4)
	}
	return rawBar{bar.Index, bar.Numerator, bar.Denominator, bar.StartBeat,
		bar.StartQ.String(), bar.BPM, bar.StartTime, bar.EndTime, bar.Section, new(bar.Confident), bar.Confidence, beatTimes, bar.Key,
		bar.RepeatStart, bar.RepeatCount, bar.Endings, bar.WrittenTempo, bar.Marks}
}

func object(values map[string]any) map[string]any {
	if values == nil {
		return map[string]any{}
	}
	return values
}

func array[Value any](values []Value) []Value {
	if values == nil {
		return []Value{}
	}
	return values
}

func (s Score) Save(path string) error {
	data, err := json.MarshalIndent(s, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}
