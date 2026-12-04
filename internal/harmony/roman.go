package harmony

import (
	"strings"

	"bandscribe/internal/score"
)

// Key is a tonic pitch class and "major" or "minor".
type Key struct {
	Tonic int    `json:"tonic"`
	Mode  string `json:"mode"`
}

// KeyOf reads the score's key (tonic, or fifths and mode). ok is false when the score has none.
func KeyOf(sheet *score.Score) (Key, bool) {
	fifths, present := sheet.KeyFifths()
	if !present {
		return Key{}, false
	}
	key := Key{Tonic: ((fifths*7)%12 + 12) % 12, Mode: sheet.KeyMode()}
	if key.Mode == "minor" {
		key.Tonic = (key.Tonic + 9) % 12
	}
	if tonic, ok := sheet.Key["tonic"].(float64); ok {
		key.Tonic = (int(tonic)%12 + 12) % 12
	}
	if key.Mode != "minor" {
		key.Mode = "major"
	}
	return key, true
}

// Fifths is the key signature of the key (flats negative), preferring the spelling with fewer accidentals.
func (key Key) Fifths() int {
	major := key.Tonic
	if key.Mode == "minor" {
		major = (key.Tonic + 3) % 12
	}
	fifths := (major * 7) % 12 // 0..11 sharps
	if fifths > 6 {
		fifths -= 12
	}
	return fifths
}

func (key Key) Name() string {
	return score.PitchClassName(key.Tonic, key.Fifths() < 0) + " " + key.Mode
}

var (
	majorNumerals = [12]string{"I", "♭II", "II", "♭III", "III", "IV", "♯IV", "V", "♭VI", "VI", "♭VII", "VII"}
	minorNumerals = [12]string{"I", "♭II", "II", "III", "♯III", "IV", "♯IV", "V", "VI", "♯VI", "VII", "♯VII"}
	// Diatonic triad suffix on each scale degree; harmonic minor's major V counts as diatonic.
	majorDiatonic = map[int][]string{0: {""}, 2: {"m"}, 4: {"m"}, 5: {""}, 7: {""}, 9: {"m"}, 11: {"dim"}}
	minorDiatonic = map[int][]string{0: {"m"}, 2: {"dim"}, 3: {""}, 5: {"m"}, 7: {"m", ""}, 8: {""}, 10: {""}}
)

func minorThird(suffix string) bool {
	return strings.HasPrefix(suffix, "m") && !strings.HasPrefix(suffix, "maj") || strings.HasPrefix(suffix, "dim")
}

func triad(suffix string) string {
	switch {
	case strings.HasPrefix(suffix, "dim") || suffix == "m7b5":
		return "dim"
	case minorThird(suffix):
		return "m"
	case suffix == "aug":
		return "aug"
	case strings.HasPrefix(suffix, "sus") || suffix == "7sus4" || suffix == "5":
		return "sus"
	}
	return ""
}

func figure(suffix string) string {
	switch suffix {
	case "", "m", "5":
		return ""
	case "dim":
		return "°"
	case "dim7":
		return "°7"
	case "m7b5":
		return "ø7"
	case "aug":
		return "+"
	case "m7":
		return "7"
	case "m6", "m9", "m11":
		return suffix[1:]
	case "madd9":
		return "add9"
	case "m(maj7)":
		return "maj7"
	}
	return suffix
}

// Roman is the chord's function in the key: "V7", "ii", "♭VII", "V7/V". Unknown names give "".
func Roman(name string, key Key) string {
	rootName, suffix, _ := score.SplitChordName(name)
	if rootName == "" {
		return ""
	}
	known := false
	for _, quality := range score.ChordQualities {
		known = known || quality.Suffix == suffix
	}
	if !known {
		return ""
	}
	degree := (score.PitchClass(rootName) - key.Tonic + 12) % 12
	numerals, diatonic := majorNumerals, majorDiatonic
	if key.Mode == "minor" {
		numerals, diatonic = minorNumerals, minorDiatonic
	}
	shape := triad(suffix)
	// A major or dominant chord a fifth above a diatonic non-tonic degree, and not diatonic
	// itself, is a secondary dominant.
	dominant := shape == "" && (suffix == "" || suffix == "7" || suffix == "9" || suffix == "13")
	if dominant && !hasDiatonic(diatonic, degree, shape) {
		target := (degree + 5) % 12
		if triads, ok := diatonic[target]; ok && target != 0 && triads[0] != "dim" {
			return "V" + figure(suffix) + "/" + numeral(numerals[target], triads[len(triads)-1])
		}
	}
	return numeral(numerals[degree], shape) + figure(suffix)
}

func hasDiatonic(diatonic map[int][]string, degree int, shape string) bool {
	for _, triad := range diatonic[degree] {
		if triad == shape {
			return true
		}
	}
	return false
}

func numeral(text, shape string) string {
	if shape == "m" || shape == "dim" {
		return strings.ToLower(text)
	}
	return text
}
