package score

import (
	"fmt"
	"strconv"
	"strings"

	"bandscribe/internal/rat"
)

type Chord struct {
	Bar        int     `json:"bar"`
	PosQ       string  `json:"pos_q"`
	Name       string  `json:"name"`
	Frets      []int   `json:"frets,omitempty"`
	Confidence float64 `json:"confidence,omitempty"`
}

func (chord Chord) Position() rat.Q {
	position, _ := ParseChordPosition(chord.PosQ)
	return position
}

func ParseChordPosition(text string) (rat.Q, error) {
	numerator, denominator, fraction := strings.Cut(text, "/")
	n, nErr := strconv.ParseInt(strings.TrimSpace(numerator), 10, 32)
	d, dErr := strconv.ParseInt(strings.TrimSpace(denominator), 10, 32)
	if !fraction || nErr != nil || dErr != nil || n < 0 || d <= 0 {
		return rat.Int(0), fmt.Errorf("invalid chord position %q", text)
	}
	return rat.New(n, d), nil
}

func (track Track) SoundingTuning() []int {
	tuning := append([]int(nil), track.Tuning...)
	for index := range tuning {
		tuning[index] += track.Capo
	}
	return tuning
}

func (track *Track) RemapChords(remap func(bar int, position rat.Q) (int, rat.Q, bool)) {
	mapped := track.Chords[:0]
	for _, chord := range track.Chords {
		bar, position, keep := remap(chord.Bar, chord.Position())
		if keep {
			chord.Bar, chord.PosQ = bar, position.String()
			mapped = append(mapped, chord)
		}
	}
	track.Chords = mapped
}

func (chord Chord) Validate(track Track, bars []Bar) error {
	if chord.Bar < 0 || chord.Bar >= len(bars) {
		return fmt.Errorf("chord bar %d is out of range", chord.Bar)
	}
	position, err := ParseChordPosition(chord.PosQ)
	if err != nil || !position.Less(bars[chord.Bar].LengthQ()) {
		return fmt.Errorf("chord position %q is out of range in bar %d", chord.PosQ, chord.Bar)
	}
	if strings.TrimSpace(chord.Name) == "" {
		return fmt.Errorf("chord name is required")
	}
	if chord.Confidence < 0 || chord.Confidence > 1 {
		return fmt.Errorf("chord confidence must be between 0 and 1")
	}
	if len(chord.Frets) > 0 && (track.Kind != "tab" || len(chord.Frets) != len(track.Tuning)) {
		return fmt.Errorf("chord diagrams need one fret per string")
	}
	for _, fret := range chord.Frets {
		if fret < -1 || fret > 24-track.Capo {
			return fmt.Errorf("chord diagram fret %d is out of range", fret)
		}
	}
	return nil
}

type Lyric struct {
	Text     string `json:"text"`
	Syllabic string `json:"syllabic,omitempty"`
}

func (lyric Lyric) Validate() error {
	if strings.TrimSpace(lyric.Text) == "" {
		return fmt.Errorf("lyric text is required")
	}
	switch lyric.Syllabic {
	case "", "single", "begin", "middle", "end":
		return nil
	default:
		return fmt.Errorf("invalid lyric syllable type %q", lyric.Syllabic)
	}
}

type ChordQuality struct {
	Suffix       string
	MusicXMLKind string
	Intervals    []int
}

var ChordQualities = []ChordQuality{
	{"", "major", []int{0, 4, 7}},
	{"m", "minor", []int{0, 3, 7}},
	{"dim", "diminished", []int{0, 3, 6}},
	{"aug", "augmented", []int{0, 4, 8}},
	{"sus2", "suspended-second", []int{0, 2, 7}},
	{"sus4", "suspended-fourth", []int{0, 5, 7}},
	{"5", "power", []int{0, 7}},
	{"6", "major-sixth", []int{0, 4, 7, 9}},
	{"m6", "minor-sixth", []int{0, 3, 7, 9}},
	{"7", "dominant", []int{0, 4, 7, 10}},
	{"maj7", "major-seventh", []int{0, 4, 7, 11}},
	{"m7", "minor-seventh", []int{0, 3, 7, 10}},
	{"m(maj7)", "major-minor", []int{0, 3, 7, 11}},
	{"m7b5", "half-diminished", []int{0, 3, 6, 10}},
	{"dim7", "diminished-seventh", []int{0, 3, 6, 9}},
	{"9", "dominant-ninth", []int{0, 2, 4, 7, 10}},
	{"maj9", "major-ninth", []int{0, 2, 4, 7, 11}},
	{"m9", "minor-ninth", []int{0, 2, 3, 7, 10}},
	{"7sus4", "suspended-fourth", []int{0, 5, 7, 10}},
	{"add9", "major", []int{0, 2, 4, 7}},
	{"madd9", "minor", []int{0, 2, 3, 7}},
	{"11", "dominant-11th", []int{0, 2, 4, 5, 7, 10}},
	{"m11", "minor-11th", []int{0, 2, 3, 5, 7, 10}},
	{"13", "dominant-13th", []int{0, 2, 4, 7, 9, 10}},
	{"maj13", "major-13th", []int{0, 2, 4, 7, 9, 11}},
}

var pitchClasses = [...]string{"C", "C#", "D", "D#", "E", "F", "F#", "G", "G#", "A", "A#", "B"}
var flatPitchClasses = [...]string{"C", "Db", "D", "Eb", "E", "F", "Gb", "G", "Ab", "A", "Bb", "B"}

func PitchClassName(pitch int, flats bool) string {
	pc := (pitch%12 + 12) % 12
	if flats {
		return flatPitchClasses[pc]
	}
	return pitchClasses[pc]
}

func SplitChordName(name string) (root, quality, bass string) {
	name = strings.NewReplacer("♭", "b", "♯", "#").Replace(strings.TrimSpace(name))
	if name == "" || name[0] < 'A' || name[0] > 'G' {
		return "", name, ""
	}
	rootLength := 1
	if len(name) > 1 && (name[1] == '#' || name[1] == 'b') {
		rootLength++
	}
	root, quality = name[:rootLength], name[rootLength:]
	if index := strings.LastIndexByte(quality, '/'); index >= 0 {
		bassRoot, remainder, _ := SplitChordName(quality[index+1:])
		if bassRoot != "" && remainder == "" && !strings.Contains(quality[index+1:], "/") {
			return root, quality[:index], bassRoot
		}
	}
	return root, quality, ""
}

func PitchClass(pitchName string) int {
	base := [...]int{9, 11, 0, 2, 4, 5, 7}
	pitch := base[pitchName[0]-'A']
	if len(pitchName) > 1 {
		if pitchName[1] == 'b' {
			pitch--
		} else {
			pitch++
		}
	}
	return (pitch + 12) % 12
}
