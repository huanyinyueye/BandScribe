package score

import (
	"fmt"
	"slices"
	"strings"

	"bandscribe/internal/rat"
)

// Dynamic is a written dynamic mark. It holds until the next mark on the same track.
type Dynamic string

// Dynamics lists the marks from softest to loudest.
var Dynamics = []Dynamic{"ppp", "pp", "p", "mp", "mf", "f", "ff", "fff"}

// Level is the 0-based position in Dynamics, or -1 for an unknown mark.
func (dynamic Dynamic) Level() int { return slices.Index(Dynamics, dynamic) }

type Hairpin string

const (
	Crescendo   Hairpin = "crescendo"
	Decrescendo Hairpin = "decrescendo"
)

// Finger names the finger of either hand; guitar left-hand 1–4 are index–little, piano 1–5 are
// thumb–little, and the right hand of a plucked string uses p i m a c.
type Finger string

var Fingers = []Finger{"thumb", "index", "middle", "ring", "little"}

// GraceNote is an ornamental note played before (or on) the beat of the note that carries it.
// It is stored as an interval from that note, so transposing and retuning carry it along.
type GraceNote struct {
	Interval int  `json:"interval"` // semitones from the main note; 0 on drums is a flam
	OnBeat   bool `json:"on_beat,omitempty"`
}

func (grace GraceNote) Pitch(note Note) int { return note.Pitch + grace.Interval }

// GracePosition places a grace note on a tab track: on the main note's string when the pitch
// fits there, otherwise on the string with the lowest fret. String 1 is the highest.
func GracePosition(track *Track, note Note, pitch int) (stringNumber, fret int, ok bool) {
	tuning := track.SoundingTuning()
	if note.String != nil && *note.String >= 1 && *note.String <= len(tuning) {
		if fret := pitch - tuning[*note.String-1]; fret >= 0 && fret <= 24 {
			return *note.String, fret, true
		}
	}
	fret = 99
	for index, open := range tuning {
		if candidate := pitch - open; candidate >= 0 && candidate <= 24 && candidate < fret {
			stringNumber, fret = index+1, candidate
		}
	}
	return stringNumber, fret, stringNumber > 0
}

// NoteMarks are the notation marks that belong to one note (and through it to its beat).
type NoteMarks struct {
	Dynamic     Dynamic    `json:"dynamic,omitempty"`
	Hairpin     Hairpin    `json:"hairpin,omitempty"`
	Text        string     `json:"text,omitempty"`
	LeftFinger  Finger     `json:"left_finger,omitempty"`
	RightFinger Finger     `json:"right_finger,omitempty"`
	Grace       *GraceNote `json:"grace,omitempty"`
}

func (marks *NoteMarks) Empty() bool {
	return marks == nil || *marks == NoteMarks{}
}

// Validate checks the marks against the track that holds the note.
func (marks *NoteMarks) Validate(track *Track, note Note) error {
	if marks == nil {
		return nil
	}
	if marks.Dynamic != "" && marks.Dynamic.Level() < 0 {
		return fmt.Errorf("unknown dynamic %q", marks.Dynamic)
	}
	if marks.Hairpin != "" && marks.Hairpin != Crescendo && marks.Hairpin != Decrescendo {
		return fmt.Errorf("unknown hairpin %q", marks.Hairpin)
	}
	if len([]rune(marks.Text)) > 200 {
		return fmt.Errorf("note text is longer than 200 characters")
	}
	for _, finger := range []Finger{marks.LeftFinger, marks.RightFinger} {
		if finger != "" && !slices.Contains(Fingers, finger) {
			return fmt.Errorf("unknown finger %q", finger)
		}
	}
	if (marks.LeftFinger != "" || marks.RightFinger != "") && track.Kind == "drums" {
		return fmt.Errorf("fingering is not used on drum tracks")
	}
	if grace := marks.Grace; grace != nil && (grace.Interval < -24 || grace.Interval > 24) {
		return fmt.Errorf("grace interval %d is more than two octaves", grace.Interval)
	}
	return nil
}

// Playable reports why the grace note cannot be written for this note, or nil. Exporters skip a
// grace note that a later transposition or retuning made unplayable.
func (grace GraceNote) Playable(track *Track, note Note) error {
	pitch := grace.Pitch(note)
	if pitch < 0 || pitch > 127 {
		return fmt.Errorf("grace pitch %d is outside MIDI range", pitch)
	}
	if track.Kind == "tab" {
		if _, _, ok := GracePosition(track, note, pitch); !ok {
			return fmt.Errorf("grace pitch %d cannot be played on this tuning", pitch)
		}
	}
	return nil
}

// Direction is a navigation mark: a target (segno, coda, fine) or a jump (D.C., D.S., to coda).
type Direction string

// Directions is Guitar Pro's direction list, in the order of the GP5 header.
var Directions = []Direction{"coda", "double_coda", "segno", "segno_segno", "fine",
	"da_capo", "da_capo_al_coda", "da_capo_al_double_coda", "da_capo_al_fine",
	"dal_segno", "dal_segno_al_coda", "dal_segno_al_double_coda", "dal_segno_al_fine",
	"dal_segno_segno", "dal_segno_segno_al_coda", "dal_segno_segno_al_double_coda", "dal_segno_segno_al_fine",
	"to_coda", "to_double_coda"}

// Label is the printed text of a direction.
func (direction Direction) Label() string {
	switch direction {
	case "coda":
		return "Coda"
	case "double_coda":
		return "Double Coda"
	case "segno":
		return "Segno"
	case "segno_segno":
		return "Segno Segno"
	case "fine":
		return "Fine"
	case "to_coda":
		return "To Coda"
	case "to_double_coda":
		return "To Double Coda"
	}
	label := strings.NewReplacer("da_capo", "D.C.", "dal_segno_segno", "D.S.S.", "dal_segno", "D.S.",
		"_al_double_coda", " al Double Coda", "_al_coda", " al Coda", "_al_fine", " al Fine").Replace(string(direction))
	return label
}

// IsJump reports whether the direction sends the player elsewhere (as opposed to a target).
func (direction Direction) IsJump() bool {
	return slices.Index(Directions, direction) >= slices.Index(Directions, "da_capo")
}

type FermataKind string

var FermataKinds = []FermataKind{"short", "medium", "long"}

// Fermata holds every track at one position of the bar.
type Fermata struct {
	PosQ string      `json:"pos_q"`
	Kind FermataKind `json:"kind,omitempty"` // "" = medium
}

func (fermata Fermata) Position() rat.Q {
	position, _ := ParseChordPosition(fermata.PosQ)
	return position
}

func (fermata Fermata) Inside(bar Bar) bool { return fermata.Position().Less(bar.LengthQ()) }

type TempoChange string

const (
	Accelerando TempoChange = "accelerando"
	Ritardando  TempoChange = "ritardando"
)

// Label is the printed abbreviation.
func (change TempoChange) Label() string {
	if change == Accelerando {
		return "accel."
	}
	return "rit."
}

// BarMarks are the notation marks that belong to a bar of every track.
type BarMarks struct {
	Directions  []Direction `json:"directions,omitempty"`
	Fermatas    []Fermata   `json:"fermatas,omitempty"`
	TempoChange TempoChange `json:"tempo_change,omitempty"`
}

func (marks *BarMarks) Empty() bool {
	return marks == nil || len(marks.Directions) == 0 && len(marks.Fermatas) == 0 && marks.TempoChange == ""
}

func (marks *BarMarks) Validate(bar Bar) error {
	if marks == nil {
		return nil
	}
	seen := map[Direction]bool{}
	for _, direction := range marks.Directions {
		if !slices.Contains(Directions, direction) {
			return fmt.Errorf("unknown direction %q", direction)
		}
		if seen[direction] {
			return fmt.Errorf("direction %q is repeated", direction)
		}
		seen[direction] = true
	}
	positions := map[string]bool{}
	for _, fermata := range marks.Fermatas {
		// A fermata that a later time-signature edit left past the bar end stays stored (so the
		// score still loads) and exporters skip it; the operation that places one checks Inside.
		position, err := ParseChordPosition(fermata.PosQ)
		if err != nil {
			return fmt.Errorf("invalid fermata position %q", fermata.PosQ)
		}
		if fermata.Kind != "" && !slices.Contains(FermataKinds, fermata.Kind) {
			return fmt.Errorf("unknown fermata kind %q", fermata.Kind)
		}
		if positions[position.String()] {
			return fmt.Errorf("two fermatas at %s", position)
		}
		positions[position.String()] = true
	}
	if marks.TempoChange != "" && marks.TempoChange != Accelerando && marks.TempoChange != Ritardando {
		return fmt.Errorf("unknown tempo change %q", marks.TempoChange)
	}
	return nil
}

// BeatMarks merges the marks of the notes that start a beat: the first note that has a mark wins.
func BeatMarks(notes []*Note) NoteMarks {
	var merged NoteMarks
	for _, note := range notes {
		if note.Marks == nil {
			continue
		}
		if merged.Dynamic == "" {
			merged.Dynamic = note.Marks.Dynamic
		}
		if merged.Hairpin == "" {
			merged.Hairpin = note.Marks.Hairpin
		}
		if merged.Text == "" {
			merged.Text = note.Marks.Text
		}
	}
	return merged
}
