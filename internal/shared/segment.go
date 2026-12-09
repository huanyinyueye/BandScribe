package shared

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"bandscribe/internal/rat"
	"bandscribe/internal/score"
)

const (
	Schema         = 1
	maxNotes       = 256 // per segment
	maxBarSeconds  = 30.0
	MaxUploadBytes = 512 << 10
)

// Segment is one corrected (bar, track), shared as plain JSON. Times are on
// the song's reference timeline (the fingerprint the server keeps for it),
// so other recordings of the same song can map them onto their own bars. It
// holds no title, file name, path, audio or stem.
type Segment struct {
	Schema      int               `json:"schema"`
	ID          string            `json:"id,omitempty"`         // set by the server when serving
	OwnerHash   string            `json:"owner_hash,omitempty"` // set by the server from the bearer
	SongID      string            `json:"song_id"`
	Created     string            `json:"created"` // UTC day
	AppVersion  string            `json:"app_version"`
	Models      map[string]string `json:"models"`
	OffsetRef   [2]float64        `json:"offset_ref"` // bar start and end, reference seconds
	Numerator   int               `json:"numerator"`
	Denominator int               `json:"denominator"`
	BPM         float64           `json:"bpm"`
	Seconds     float64           `json:"seconds"`
	BeatTimes   []float64         `json:"beat_times,omitempty"` // from the bar start
	Track       TrackInfo         `json:"track"`
	Variant     string            `json:"variant"` // hash of Track.Family, Track.Kind and Corrected
	Model       []Note            `json:"model"`
	Corrected   []Note            `json:"corrected"`
}

type TrackInfo struct {
	Family string `json:"family"`
	Kind   string `json:"kind"`
	Tuning []int  `json:"tuning,omitempty"`
	Capo   int    `json:"capo,omitempty"`
}

// Note travels as [pos_q, dur_q, pitch, string, fret, voice, techniques, marks]:
// bar-relative quarter notes as "n/d", string 1 the highest (null off TAB),
// techniques as "kind" or "kind:quarter_tones", marks as staccato / tenuto /
// accent / marcato.
type Note struct {
	Pos, Dur   rat.Q
	Pitch      int
	String     *int
	Fret       *int
	Voice      int
	Techniques []score.Technique
	Marks      score.Articulations
}

func (note Note) MarshalJSON() ([]byte, error) {
	techniques := []string{}
	for _, technique := range note.Techniques {
		text := string(technique.Kind)
		if technique.QuarterTones != 0 {
			text += ":" + strconv.Itoa(technique.QuarterTones)
		}
		techniques = append(techniques, text)
	}
	marks := []string{}
	if note.Marks.Staccato {
		marks = append(marks, "staccato")
	}
	if note.Marks.Tenuto {
		marks = append(marks, "tenuto")
	}
	if note.Marks.Accent != score.NoAccent {
		marks = append(marks, string(note.Marks.Accent))
	}
	return json.Marshal([]any{note.Pos.String(), note.Dur.String(), note.Pitch, note.String, note.Fret,
		max(1, note.Voice), techniques, marks})
}

var knownTechniques = []score.TechniqueKind{score.Bend, score.BendRelease, score.PreBend, score.PreBendRelease,
	score.SlideUp, score.SlideDown, score.SlideInBelow, score.SlideInAbove, score.SlideOutUp, score.SlideOutDown,
	score.HammerOn, score.PullOff, score.NaturalHarmonic, score.ArtificialHarmonic, score.Vibrato, score.WideVibrato,
	score.PalmMute, score.GhostNote, score.LetRing, score.DeadNote, score.Tap}

// UnmarshalJSON accepts only what a BandScribe bar can hold: segments come
// from other people through the server.
func (note *Note) UnmarshalJSON(data []byte) error {
	var row []json.RawMessage
	if err := json.Unmarshal(data, &row); err != nil {
		return err
	}
	if len(row) != 8 {
		return fmt.Errorf("note has %d fields, want 8", len(row))
	}
	var pos, dur string
	var techniques, marks []string
	*note = Note{}
	if err := errors.Join(json.Unmarshal(row[0], &pos), json.Unmarshal(row[1], &dur), json.Unmarshal(row[2], &note.Pitch),
		json.Unmarshal(row[3], &note.String), json.Unmarshal(row[4], &note.Fret), json.Unmarshal(row[5], &note.Voice),
		json.Unmarshal(row[6], &techniques), json.Unmarshal(row[7], &marks)); err != nil {
		return err
	}
	var err error
	if note.Pos, err = parseTime(pos, false); err != nil {
		return err
	}
	if note.Dur, err = parseTime(dur, true); err != nil {
		return err
	}
	switch {
	case note.Pitch < 0 || note.Pitch > 127:
		return fmt.Errorf("pitch %d out of range", note.Pitch)
	case (note.String == nil) != (note.Fret == nil):
		return errors.New("string and fret go together")
	case note.String != nil && (*note.String < 1 || *note.String > 12 || *note.Fret < 0 || *note.Fret > 36):
		return errors.New("string or fret out of range")
	case note.Voice < 1 || note.Voice > 2:
		return fmt.Errorf("voice %d out of range", note.Voice)
	case len(techniques) > 8 || len(marks) > 4:
		return errors.New("too many techniques or marks")
	}
	for _, text := range techniques {
		kind, amount, hasAmount := strings.Cut(text, ":")
		technique := score.Technique{Kind: score.TechniqueKind(kind)}
		if !slices.Contains(knownTechniques, technique.Kind) {
			return fmt.Errorf("unknown technique %q", kind)
		}
		if hasAmount {
			if technique.QuarterTones, err = strconv.Atoi(amount); err != nil || technique.QuarterTones < -12 || technique.QuarterTones > 12 {
				return fmt.Errorf("bad technique amount %q", text)
			}
		}
		note.Techniques = append(note.Techniques, technique)
	}
	if err := score.ValidateTechniques(note.Techniques); err != nil {
		return err
	}
	for _, mark := range marks {
		switch mark {
		case "staccato":
			note.Marks.Staccato = true
		case "tenuto":
			note.Marks.Tenuto = true
		case string(score.AccentNormal), string(score.AccentMarcato):
			note.Marks.Accent = score.Accent(mark)
		default:
			return fmt.Errorf("unknown mark %q", mark)
		}
	}
	return nil
}

// parseTime reads "n/d" with a denominator a bar grid can hold (≤ 960 per quarter).
func parseTime(text string, positive bool) (rat.Q, error) {
	top, bottom, ok := strings.Cut(text, "/")
	n, errN := strconv.ParseInt(top, 10, 32)
	d, errD := strconv.ParseInt(bottom, 10, 32)
	if !ok || errN != nil || errD != nil || d <= 0 || d > 3840 || n < 0 || n > 64*d || (positive && n == 0) {
		return rat.Q{}, fmt.Errorf("bad time %q", text)
	}
	return rat.New(n, d), nil
}

// fromScore copies a score note into the shared form.
func fromScore(note score.Note) Note {
	return Note{Pos: note.PosQ, Dur: note.DurQ, Pitch: note.Pitch, String: note.String, Fret: note.Fret,
		Voice: note.VoiceNumber(), Techniques: note.Techniques, Marks: note.Articulations()}
}

// sortNotes orders notes by position, pitch and string, so equal bars encode equally.
func sortNotes(notes []Note) {
	slices.SortStableFunc(notes, func(a, b Note) int {
		if order := a.Pos.Cmp(b.Pos); order != 0 {
			return order
		}
		if a.Pitch != b.Pitch {
			return a.Pitch - b.Pitch
		}
		return intValue(a.String) - intValue(b.String)
	})
}

func intValue(value *int) int {
	if value == nil {
		return 0
	}
	return *value
}

// Variant identifies a correction: the same notes on the same kind of track
// from different people count together. Strings and frets are left out, since
// a retuned guitar plays the same notes on other frets.
func Variant(track TrackInfo, notes []Note) string {
	sorted := slices.Clone(notes)
	sortNotes(sorted)
	hash := sha256.New()
	fmt.Fprintf(hash, "%s/%s", track.Family, track.Kind)
	for _, note := range sorted {
		plain := note
		plain.String, plain.Fret = nil, nil
		data, _ := plain.MarshalJSON()
		hash.Write(data)
	}
	return hex.EncodeToString(hash.Sum(nil)[:8])
}

// Check validates a segment received from the server.
func (segment Segment) Check() error {
	switch {
	case segment.Schema != Schema:
		return fmt.Errorf("segment schema %d", segment.Schema)
	case segment.Numerator < 1 || segment.Numerator > 32 || !slices.Contains([]int{1, 2, 4, 8, 16, 32}, segment.Denominator):
		return errors.New("bad meter")
	case math.IsNaN(segment.OffsetRef[0]) || segment.OffsetRef[1] <= segment.OffsetRef[0] ||
		segment.OffsetRef[1]-segment.OffsetRef[0] > maxBarSeconds:
		return errors.New("bad bar time")
	case segment.Track.Kind != "tab" && segment.Track.Kind != "staff" && segment.Track.Kind != "drums":
		return fmt.Errorf("bad track kind %q", segment.Track.Kind)
	case len(segment.Corrected) > maxNotes || len(segment.Model) > maxNotes:
		return errors.New("too many notes")
	case segment.Variant != Variant(segment.Track, segment.Corrected):
		return errors.New("variant does not match the notes")
	}
	return nil
}
