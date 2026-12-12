package transcription

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"bandscribe/internal/pyfmt"
)

var familyRanges = map[string][2]int{
	"guitar": {26, 88}, "bass": {19, 72}, "piano": {21, 108},
	"vocals": {36, 96}, "other": {12, 120},
}

func FamilyRange(family string) (low, high int) {
	if bounds, exists := familyRanges[family]; exists {
		return bounds[0], bounds[1]
	}
	return 0, 127
}

const ActivityWindow = 0.5

type Activity struct {
	Name           string  `json:"name"`
	RMSDB          float64 `json:"rms_db"`
	RelativeDB     float64 `json:"relative_db"`
	ActiveSeconds  float64 `json:"active_seconds"`
	ActiveFraction float64 `json:"active_fraction"`
	Present        bool    `json:"present"`
	Active         []bool  `json:"active"`
}

func (activity Activity) At(seconds float64) bool {
	return len(activity.Active) > 0 &&
		activity.Active[min(len(activity.Active)-1, max(0, int(seconds/ActivityWindow)))]
}

type Confidence struct {
	Window float64   `json:"window"`
	Values []float64 `json:"values"`
	Active []bool    `json:"active"`
	Source string    `json:"source"`
}

func (confidence Confidence) At(seconds float64) float64 {
	if len(confidence.Values) == 0 || confidence.Window <= 0 {
		return 1
	}
	return confidence.Values[min(len(confidence.Values)-1, max(0, int(seconds/confidence.Window)))]
}

type Removal struct {
	Instrument string  `json:"instrument"`
	Onset      float64 `json:"onset"`
	Pitch      int     `json:"pitch"`
	Reason     string  `json:"reason"`
}

type Promotion struct {
	To    string  `json:"to"`
	Onset float64 `json:"onset"`
	Pitch int     `json:"pitch"`
}

type Attribution struct {
	Removed  []Removal   `json:"removed"`
	Promoted []Promotion `json:"promoted"`
	Notes    []string    `json:"notes"`
}

func NewAttribution() Attribution {
	return Attribution{Removed: []Removal{}, Promoted: []Promotion{}, Notes: []string{}}
}

func (log *Attribution) Remove(note Note, reason string) {
	log.Removed = append(log.Removed, Removal{note.Instrument, pyfmt.Round(note.Onset, 3), note.Pitch, reason})
}

func FilterStem(notes []Note, family string, activity Activity, confidence Confidence, checkRange bool,
	log *Attribution) []Note {
	low, high := FamilyRange(family)
	ranged := make([]Note, 0, len(notes))
	for _, note := range notes {
		if checkRange && (note.Pitch < low || note.Pitch > high) {
			log.Remove(note, fmt.Sprintf("out of range for %s (%d-%d)", family, low, high))
			continue
		}
		ranged = append(ranged, note)
	}
	kept := make([]Note, 0, len(ranged))
	for _, note := range ranged {
		if !activity.At(note.Onset) {
			log.Remove(note, "stem silent at onset")
			continue
		}
		value := confidence.At(note.Onset)
		note = note.WithConfidence(note.Confidence * (0.5 + 0.5*value))
		if value < 0.5 {
			note = note.Flagged("separation-disagreement")
		}
		kept = append(kept, note)
	}
	return kept
}

func VoteWithMix(notes []Note, family string, mix []Note, tolerance float64) {
	pitched := make([]Note, 0, len(mix))
	for _, note := range mix {
		if note.Instrument != "drums" {
			pitched = append(pitched, note)
		}
	}
	for _, pair := range MatchNotes(notes, pitched, tolerance, true) {
		other := pitched[pair.Secondary].Instrument
		note := notes[pair.Primary]
		switch other {
		case family:
			notes[pair.Primary] = note.Flagged("mix-confirmed")
		case "other":
		default:
			notes[pair.Primary] = note.WithConfidence(note.Confidence * 0.5).Flagged("mix-disagrees:" + other)
		}
	}
}

func ResolveLeakage(byStem map[string][]Note, order []string, power func(string, float64) float64,
	tolerance float64, log *Attribution) {
	names := make([]string, 0, len(order))
	for _, name := range order {
		if name != "vocals" && name != "drums" {
			names = append(names, name)
		}
	}
	if len(names) < 2 {
		return
	}
	drop := make(map[string][]bool, len(names))
	for _, name := range names {
		drop[name] = make([]bool, len(byStem[name]))
	}
	for left, first := range names {
		for _, second := range names[left+1:] {
			// Guitar and bass commonly double a riff at the same pitch.
			if first == "guitar" && second == "bass" || first == "bass" && second == "guitar" {
				continue
			}
			for _, pair := range MatchNotes(byStem[first], byStem[second], tolerance, true) {
				firstPower := power(first, byStem[first][pair.Primary].Onset)
				secondPower := power(second, byStem[second][pair.Secondary].Onset)
				if firstPower >= secondPower {
					drop[second][pair.Secondary] = true
				} else {
					drop[first][pair.Primary] = true
				}
			}
		}
	}
	for _, name := range names {
		kept := make([]Note, 0, len(byStem[name]))
		for index, note := range byStem[name] {
			if drop[name][index] {
				log.Remove(note, "leakage: same note is stronger in another stem")
			} else {
				kept = append(kept, note)
			}
		}
		byStem[name] = kept
	}
}

func PromoteFromOther(byStem map[string][]Note, mix []Note, activity Activity, instruments []string,
	tolerance float64, log *Attribution) ([]string, error) {
	other, exists := byStem["other"]
	if !exists || len(mix) == 0 {
		return nil, nil
	}
	candidates := make([]Note, 0, len(mix))
	for _, note := range mix {
		switch note.Instrument {
		case "bass", "guitar", "piano":
			candidates = append(candidates, note)
		}
	}
	pairs := make(map[int]int)
	for _, pair := range MatchNotes(other, candidates, tolerance, true) {
		pairs[pair.Primary] = pair.Secondary
	}
	var order []string
	promoted := map[string][]Note{}
	remaining := make([]Note, 0, len(other))
	for index, note := range other {
		match, found := pairs[index]
		if !found || !activity.At(note.Onset) {
			remaining = append(remaining, note)
			continue
		}
		family := candidates[match].Instrument
		log.Promoted = append(log.Promoted, Promotion{family, pyfmt.Round(note.Onset, 3), note.Pitch})
		if !slices.Contains(instruments, family) {
			continue
		}
		note.Instrument = family
		note.Confidence = min(note.Confidence, 0.5)
		note.Sources = appendUnique(note.Sources, candidates[match].Sources)
		if family == "guitar" && !slices.ContainsFunc(note.Sources, func(source string) bool {
			return strings.HasPrefix(source, "muscriptor")
		}) {
			return nil, fmt.Errorf("guitar note promoted from the other stem without mix support")
		}
		if _, exists := promoted[family]; !exists {
			order = append(order, family)
		}
		promoted[family] = append(promoted[family], note.Flagged("from-other-stem"))
	}
	byStem["other"] = remaining
	var added []string
	for _, family := range order {
		Sort(promoted[family])
		if _, exists := byStem[family]; !exists {
			added = append(added, family)
		}
		byStem[family] = append(byStem[family], promoted[family]...)
		slices.SortStableFunc(byStem[family], func(first, second Note) int {
			return cmp.Or(compareOnset(first, second), cmp.Compare(first.Pitch, second.Pitch))
		})
	}
	return added, nil
}
