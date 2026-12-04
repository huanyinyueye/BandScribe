// Package arrange moves a part to another instrument with rule-based re-arranging (換成…):
// octave and range fitting, voicing reduction, TAB fingering for the new tuning and hand
// split for keys. Check is the playability test every converted part has to pass.
package arrange

import "slices"

// Instrument is one target of 換成…. Ranges are sounding MIDI pitches; Transposition is
// written → concert in semitones (B♭ clarinet −2), as score.Track.Transposition reads it.
type Instrument struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Group         string `json:"group"`  // guitar | bass | keys | strings | woodwind | brass | voice
	Family        string `json:"family"` // score.Track.Family
	Kind          string `json:"kind"`   // tab | staff
	Program       int    `json:"program"`
	Clef          string `json:"clef"` // G2 | F4 | C3 | C4
	Low           int    `json:"low"`
	High          int    `json:"high"`
	Transposition int    `json:"transposition,omitempty"`
	Tuning        string `json:"tuning,omitempty"`   // tab.Tunings key
	MaxFret       int    `json:"max_fret,omitempty"` // tab only
	// Voices is the most notes sounding at once: 1 for winds, 2 for bowed double stops,
	// the string count for TAB. Keys use Hands instead.
	Voices int  `json:"voices,omitempty"`
	Hands  bool `json:"hands,omitempty"` // grand staff, each hand ≤ 5 notes within HandSpan
	Bass   bool `json:"bass,omitempty"`  // takes the lowest line by default instead of the top one
}

// HandSpan is the widest chord one hand plays: an octave and a major third.
const HandSpan = 16

// HandNotes is the most notes one hand holds at once.
const HandNotes = 5

// MaxSpan is the widest fretted stretch (in frets) of one TAB chord, as tab.DefaultOptions.
const MaxSpan = 5

// DoubleStop is the widest interval of a bowed double stop on adjacent strings.
const DoubleStop = 12

var Groups = []struct{ ID, Name string }{
	{"guitar", "吉他類"}, {"bass", "貝斯"}, {"keys", "鍵盤"}, {"strings", "弦樂"},
	{"woodwind", "木管"}, {"brass", "銅管"}, {"voice", "人聲與合成"},
}

var instruments = []Instrument{
	{ID: "clean-guitar", Name: "清音吉他", Group: "guitar", Family: "guitar", Kind: "tab", Program: 27, Clef: "G2", Low: 40, High: 88, Tuning: "guitar_standard", MaxFret: 24, Voices: 6},
	{ID: "electric-guitar", Name: "破音吉他", Group: "guitar", Family: "guitar", Kind: "tab", Program: 30, Clef: "G2", Low: 40, High: 88, Tuning: "guitar_standard", MaxFret: 24, Voices: 6},
	{ID: "acoustic-guitar", Name: "民謠吉他", Group: "guitar", Family: "guitar", Kind: "tab", Program: 25, Clef: "G2", Low: 40, High: 84, Tuning: "guitar_standard", MaxFret: 20, Voices: 6},
	{ID: "ukulele", Name: "烏克麗麗", Group: "guitar", Family: "guitar", Kind: "tab", Program: 24, Clef: "G2", Low: 60, High: 84, Tuning: "ukulele_standard", MaxFret: 15, Voices: 4},
	{ID: "bass", Name: "電貝斯", Group: "bass", Family: "bass", Kind: "tab", Program: 33, Clef: "F4", Low: 28, High: 67, Tuning: "bass_standard", MaxFret: 24, Voices: 1, Bass: true},
	{ID: "piano", Name: "鋼琴", Group: "keys", Family: "piano", Kind: "staff", Program: 0, Clef: "G2", Low: 21, High: 108, Hands: true},
	{ID: "electric-piano", Name: "電鋼琴", Group: "keys", Family: "piano", Kind: "staff", Program: 4, Clef: "G2", Low: 28, High: 103, Hands: true},
	{ID: "organ", Name: "風琴", Group: "keys", Family: "other", Kind: "staff", Program: 19, Clef: "G2", Low: 36, High: 96, Hands: true},
	{ID: "violin", Name: "小提琴", Group: "strings", Family: "other", Kind: "staff", Program: 40, Clef: "G2", Low: 55, High: 100, Voices: 2},
	{ID: "viola", Name: "中提琴", Group: "strings", Family: "other", Kind: "staff", Program: 41, Clef: "C3", Low: 48, High: 88, Voices: 2},
	{ID: "cello", Name: "大提琴", Group: "strings", Family: "other", Kind: "staff", Program: 42, Clef: "F4", Low: 36, High: 76, Voices: 2},
	{ID: "contrabass", Name: "低音提琴", Group: "strings", Family: "other", Kind: "staff", Program: 43, Clef: "F4", Low: 28, High: 67, Transposition: -12, Voices: 1, Bass: true},
	{ID: "strings", Name: "弦樂合奏", Group: "strings", Family: "other", Kind: "staff", Program: 48, Clef: "G2", Low: 28, High: 100, Hands: true},
	{ID: "flute", Name: "長笛", Group: "woodwind", Family: "other", Kind: "staff", Program: 73, Clef: "G2", Low: 60, High: 96, Voices: 1},
	{ID: "oboe", Name: "雙簧管", Group: "woodwind", Family: "other", Kind: "staff", Program: 68, Clef: "G2", Low: 58, High: 91, Voices: 1},
	{ID: "clarinet", Name: "單簧管（B♭）", Group: "woodwind", Family: "other", Kind: "staff", Program: 71, Clef: "G2", Low: 50, High: 91, Transposition: -2, Voices: 1},
	{ID: "saxophone", Name: "中音薩克斯風（E♭）", Group: "woodwind", Family: "other", Kind: "staff", Program: 65, Clef: "G2", Low: 49, High: 80, Transposition: -9, Voices: 1},
	{ID: "tenor-saxophone", Name: "次中音薩克斯風（B♭）", Group: "woodwind", Family: "other", Kind: "staff", Program: 66, Clef: "G2", Low: 44, High: 75, Transposition: -14, Voices: 1},
	{ID: "bassoon", Name: "低音管", Group: "woodwind", Family: "other", Kind: "staff", Program: 70, Clef: "F4", Low: 34, High: 75, Voices: 1, Bass: true},
	{ID: "trumpet", Name: "小號（B♭）", Group: "brass", Family: "other", Kind: "staff", Program: 56, Clef: "G2", Low: 52, High: 82, Transposition: -2, Voices: 1},
	{ID: "horn", Name: "法國號（F）", Group: "brass", Family: "other", Kind: "staff", Program: 60, Clef: "G2", Low: 34, High: 77, Transposition: -7, Voices: 1},
	{ID: "trombone", Name: "長號", Group: "brass", Family: "other", Kind: "staff", Program: 57, Clef: "F4", Low: 40, High: 72, Voices: 1},
	{ID: "tuba", Name: "低音號", Group: "brass", Family: "other", Kind: "staff", Program: 58, Clef: "F4", Low: 26, High: 58, Voices: 1, Bass: true},
	{ID: "voice", Name: "人聲", Group: "voice", Family: "vocals", Kind: "staff", Program: 53, Clef: "G2", Low: 48, High: 81, Voices: 1},
	{ID: "synth", Name: "合成器", Group: "voice", Family: "other", Kind: "staff", Program: 81, Clef: "G2", Low: 24, High: 108, Hands: true},
}

// Instruments lists every target in menu order.
func Instruments() []Instrument { return slices.Clone(instruments) }

// Lookup returns the instrument with this ID.
func Lookup(id string) (Instrument, bool) {
	index := slices.IndexFunc(instruments, func(instrument Instrument) bool { return instrument.ID == id })
	if index < 0 {
		return Instrument{}, false
	}
	return instruments[index], true
}

// ForProgram is the catalog instrument closest to a General MIDI program, for imported parts
// that carry only a program number. Unknown programs fall back by GM family.
func ForProgram(program int) Instrument {
	for _, instrument := range instruments {
		if instrument.Program == program {
			return instrument
		}
	}
	var id string
	switch {
	case program < 8:
		id = "piano"
	case program < 24:
		id = "organ"
	case program < 32:
		id = "clean-guitar"
	case program < 40:
		id = "bass"
	case program >= 52 && program <= 54: // choir, voice oohs, synth voice
		id = "voice"
	case program < 56:
		id = "strings"
	case program < 64:
		id = "trumpet"
	case program == 64: // soprano sax
		id = "saxophone"
	case program == 67: // baritone sax
		id = "tenor-saxophone"
	case program == 69: // English horn
		id = "oboe"
	case program < 72:
		id = "saxophone"
	case program < 80:
		id = "flute"
	default:
		id = "synth"
	}
	instrument, _ := Lookup(id)
	return instrument
}
