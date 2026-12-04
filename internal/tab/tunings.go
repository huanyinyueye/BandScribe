package tab

import (
	"fmt"
	"slices"

	"bandscribe/internal/transcription"
)

const MaxFret = 24

type Tuning struct {
	Key        string `json:"key"`
	Name       string `json:"name"`
	Instrument string `json:"instrument"`
	Strings    []int  `json:"strings"`
}

func (tuning Tuning) Lowest() int {
	return slices.Min(tuning.Strings)
}

var tunings = []Tuning{
	{"guitar_standard", "Standard (E A D G B E)", "guitar", []int{64, 59, 55, 50, 45, 40}},
	{"guitar_eb", "Half step down (Eb)", "guitar", []int{63, 58, 54, 49, 44, 39}},
	{"guitar_drop_d", "Drop D", "guitar", []int{64, 59, 55, 50, 45, 38}},
	{"guitar_d", "D standard", "guitar", []int{62, 57, 53, 48, 43, 38}},
	{"guitar_drop_db", "Drop C# / Db", "guitar", []int{63, 58, 54, 49, 44, 37}},
	{"guitar_drop_c", "Drop C", "guitar", []int{62, 57, 53, 48, 43, 36}},
	{"guitar_c", "C standard", "guitar", []int{60, 55, 51, 46, 41, 36}},
	{"guitar_drop_b", "Drop B", "guitar", []int{61, 56, 52, 47, 42, 35}},
	{"guitar7_standard", "7-string standard (B)", "guitar", []int{64, 59, 55, 50, 45, 40, 35}},
	{"guitar7_drop_a", "7-string drop A", "guitar", []int{64, 59, 55, 50, 45, 40, 33}},
	{"guitar8_standard", "8-string standard (F#)", "guitar", []int{64, 59, 55, 50, 45, 40, 35, 30}},
	{"guitar8_drop_e", "8-string drop E", "guitar", []int{64, 59, 55, 50, 45, 40, 35, 28}},
	{"bass_standard", "Bass standard (E A D G)", "bass", []int{43, 38, 33, 28}},
	{"bass_eb", "Bass half step down", "bass", []int{42, 37, 32, 27}},
	{"bass_drop_d", "Bass drop D", "bass", []int{43, 38, 33, 26}},
	{"bass_d", "Bass D standard", "bass", []int{41, 36, 31, 26}},
	{"bass_drop_c", "Bass drop C", "bass", []int{41, 36, 31, 24}},
	{"bass5_standard", "5-string bass (B E A D G)", "bass", []int{43, 38, 33, 28, 23}},
	{"bass6_standard", "6-string bass (B E A D G C)", "bass", []int{48, 43, 38, 33, 28, 23}},
	{"ukulele_standard", "Ukulele (G C E A)", "ukulele", []int{69, 64, 60, 67}},
}

func Tunings() []Tuning {
	result := make([]Tuning, len(tunings))
	for index, tuning := range tunings {
		tuning.Strings = slices.Clone(tuning.Strings)
		result[index] = tuning
	}
	return result
}

func Lookup(key, instrument string) (Tuning, error) {
	for _, tuning := range tunings {
		if tuning.Key == key && tuning.Instrument == instrument {
			tuning.Strings = slices.Clone(tuning.Strings)
			return tuning, nil
		}
	}
	return Tuning{}, fmt.Errorf("unknown %s tuning %q", instrument, key)
}

type Suggestion struct {
	Tuning        Tuning
	LowestPitch   *int
	Reason        string
	AmbiguousWith []string
}

func robustLowest(notes []transcription.Note) (int, bool) {
	counts := make(map[int]int)
	for _, note := range notes {
		if note.Confidence >= 0.3 {
			counts[note.Pitch]++
		}
	}
	lowest, frequent := 128, 128
	for pitch, count := range counts {
		lowest = min(lowest, pitch)
		if count >= 3 {
			frequent = min(frequent, pitch)
		}
	}
	if frequent < 128 {
		return frequent, true
	}
	return lowest, len(counts) > 0 && len(notes) < 6
}

func Suggest(notes []transcription.Note, instrument string) (Suggestion, error) {
	var available []Tuning
	for _, tuning := range Tunings() {
		if tuning.Instrument == instrument {
			available = append(available, tuning)
		}
	}
	if len(available) == 0 {
		return Suggestion{}, fmt.Errorf("no tunings for %q", instrument)
	}
	result := Suggestion{Tuning: available[0], AmbiguousWith: []string{}}
	low, found := robustLowest(notes)
	if !found {
		result.Reason = "no reliable low notes; assuming the default"
		return result, nil
	}
	result.LowestPitch = &low
	if low >= result.Tuning.Lowest() {
		result.Reason = fmt.Sprintf("lowest note %d is within %s", low, result.Tuning.Name)
		return result, nil
	}
	deepest, bestLow := result.Tuning, -1
	for _, tuning := range available {
		open := tuning.Lowest()
		if open < deepest.Lowest() {
			deepest = tuning
		}
		if open <= low && open > bestLow {
			result.Tuning = tuning
			bestLow = open
			result.AmbiguousWith = result.AmbiguousWith[:0]
		} else if open == bestLow {
			result.AmbiguousWith = append(result.AmbiguousWith, tuning.Key)
		}
	}
	if bestLow < 0 {
		result.Tuning = deepest
		result.Reason = fmt.Sprintf("lowest note %d is below every known tuning; notes under the lowest string will be flagged", low)
	} else {
		result.Reason = fmt.Sprintf("lowest note %d needs a string tuned to %d or lower", low, bestLow)
	}
	return result, nil
}
