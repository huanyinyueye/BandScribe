package score

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"bandscribe/internal/rat"
)

// Keyboard and transposing-instrument properties live in Track.Info so score.json stays at
// schema version 1:
//
//	info.grand_staff           bool   explicit on/off; otherwise notation_preference, then family "piano"
//	info.keyboard_split_point  int    MIDI pitch; notes at or above it go to the right hand (default 60)
//	info.sustain_pedal         [{bar, pos_q, end_bar, end_pos_q}] pedal down → up, sorted, not overlapping
//	info.transposition         int    written → concert semitones (B♭ clarinet −2, E♭ alto sax −9)
//
// A note flag "hand:left" or "hand:right" pins that note to one staff.
const (
	HandLeftFlag     = "hand:left"
	HandRightFlag    = "hand:right"
	DefaultHandSplit = 60
	LeftHandSuffix   = ":lh"
)

// GrandStaff reports whether a staff track is written on two staves.
func (t Track) GrandStaff() bool {
	if t.Kind != "staff" {
		return false
	}
	if value, ok := t.Info["grand_staff"].(bool); ok {
		return value
	}
	if preference, ok := t.Info["notation_preference"].(string); ok {
		return preference == "grand_staff"
	}
	return t.Family == "piano"
}

// HandSplit is the lowest MIDI pitch played by the right hand unless voice leading says otherwise.
func (t Track) HandSplit() int {
	if value, ok := infoInt(t.Info["keyboard_split_point"]); ok && value >= 0 && value <= 127 {
		return value
	}
	return DefaultHandSplit
}

// Transposition is the written-to-concert interval in semitones (0 for concert-pitch tracks).
func (t Track) Transposition() int {
	if value, ok := infoInt(t.Info["transposition"]); ok && t.Kind == "staff" && value >= -36 && value <= 36 {
		return value
	}
	return 0
}

func infoInt(value any) (int, bool) {
	switch number := value.(type) {
	case float64:
		if number == math.Trunc(number) {
			return int(number), true
		}
	case int:
		return number, true
	}
	return 0, false
}

type PedalSpan struct {
	Bar     int    `json:"bar"`
	PosQ    string `json:"pos_q"`
	EndBar  int    `json:"end_bar"`
	EndPosQ string `json:"end_pos_q"`
}

// PedalMark is one pedal event: Down at the span start, Up at its end, both bar-relative.
type PedalMark struct {
	Bar  int
	PosQ rat.Q
	Down bool
}

// SustainPedals decodes and validates info.sustain_pedal against the bars.
func (t Track) SustainPedals(bars []Bar) ([]PedalSpan, error) {
	raw, present := t.Info["sustain_pedal"]
	if !present || raw == nil {
		return nil, nil
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	var spans []PedalSpan
	if err := json.Unmarshal(data, &spans); err != nil {
		return nil, fmt.Errorf("sustain_pedal: %w", err)
	}
	return spans, ValidatePedals(spans, bars)
}

// ValidatePedals requires each span to start inside a bar, end after it and not overlap the next.
func ValidatePedals(spans []PedalSpan, bars []Bar) error {
	var previous rat.Q
	for index, span := range spans {
		start, end, err := span.Range(bars)
		if err != nil {
			return fmt.Errorf("sustain_pedal %d: %w", index, err)
		}
		if index > 0 && start.Less(previous) {
			return fmt.Errorf("sustain_pedal %d overlaps or precedes the previous pedal", index)
		}
		previous = end
	}
	return nil
}

// Range returns the absolute start and end in quarter notes.
func (span PedalSpan) Range(bars []Bar) (rat.Q, rat.Q, error) {
	if span.Bar < 0 || span.Bar >= len(bars) || span.EndBar < 0 || span.EndBar >= len(bars) {
		return rat.Q{}, rat.Q{}, fmt.Errorf("bar out of range")
	}
	position, err := parsePosition(span.PosQ)
	if err != nil {
		return rat.Q{}, rat.Q{}, fmt.Errorf("pos_q: %w", err)
	}
	endPosition, err := parsePosition(span.EndPosQ)
	if err != nil {
		return rat.Q{}, rat.Q{}, fmt.Errorf("end_pos_q: %w", err)
	}
	if position.Sign() < 0 || !position.Less(bars[span.Bar].LengthQ()) {
		return rat.Q{}, rat.Q{}, fmt.Errorf("pos_q %s is outside bar %d", span.PosQ, span.Bar)
	}
	if endPosition.Sign() <= 0 || bars[span.EndBar].LengthQ().Less(endPosition) {
		return rat.Q{}, rat.Q{}, fmt.Errorf("end_pos_q %s is outside bar %d", span.EndPosQ, span.EndBar)
	}
	start := bars[span.Bar].StartQ.Add(position)
	end := bars[span.EndBar].StartQ.Add(endPosition)
	if !start.Less(end) {
		return rat.Q{}, rat.Q{}, fmt.Errorf("pedal must end after it starts")
	}
	return start, end, nil
}

// parsePosition reads a quarter-note position written as "n/d" or a whole number.
func parsePosition(text string) (rat.Q, error) {
	if !strings.Contains(text, "/") {
		text += "/1"
	}
	return rat.Parse(text)
}

// PedalMarks flattens spans into bar-relative down/up events in time order.
func PedalMarks(spans []PedalSpan) []PedalMark {
	marks := make([]PedalMark, 0, 2*len(spans))
	for _, span := range spans {
		start, _ := parsePosition(span.PosQ)
		end, _ := parsePosition(span.EndPosQ)
		marks = append(marks, PedalMark{span.Bar, start, true}, PedalMark{span.EndBar, end, false})
	}
	return marks
}

// AssignHands returns, per note, whether the left hand plays it. Each onset's chord is cut once
// (left below, right above) at the cut that best balances the split point, distance from where
// each hand just was, and a reach of about a tenth. Flags pin single notes afterwards.
func AssignHands(t *Track) []bool {
	split := float64(t.HandSplit())
	left := make([]bool, len(t.Notes))
	order := make([]int, len(t.Notes))
	for index := range order {
		order[index] = index
	}
	slices.SortStableFunc(order, func(a, b int) int {
		first, second := &t.Notes[a], &t.Notes[b]
		if first.Bar != second.Bar {
			return first.Bar - second.Bar
		}
		if c := first.PosQ.Cmp(second.PosQ); c != 0 {
			return c
		}
		return first.Pitch - second.Pitch
	})
	centers := [2]float64{split + 7, split - 8} // right, left
	for start := 0; start < len(order); {
		end := start + 1
		for end < len(order) && t.Notes[order[end]].Bar == t.Notes[order[start]].Bar &&
			t.Notes[order[end]].PosQ.Equal(t.Notes[order[start]].PosQ) {
			end++
		}
		chord := order[start:end]
		best, bestCost := 0, math.Inf(1)
		for cut := 0; cut <= len(chord); cut++ {
			cost := handCost(t, chord[:cut], split, centers[1], true) + handCost(t, chord[cut:], split, centers[0], false)
			if cost < bestCost {
				best, bestCost = cut, cost
			}
		}
		for position, index := range chord {
			left[index] = position < best
		}
		if best > 0 {
			centers[1] = (centers[1] + meanPitch(t, chord[:best])) / 2
		}
		if best < len(chord) {
			centers[0] = (centers[0] + meanPitch(t, chord[best:])) / 2
		}
		start = end
	}
	for index := range t.Notes {
		switch {
		case slices.Contains(t.Notes[index].Flags, HandLeftFlag):
			left[index] = true
		case slices.Contains(t.Notes[index].Flags, HandRightFlag):
			left[index] = false
		}
	}
	return left
}

func handCost(t *Track, notes []int, split, center float64, leftHand bool) float64 {
	if len(notes) == 0 {
		return 0
	}
	cost := 0.0
	for _, index := range notes {
		pitch := float64(t.Notes[index].Pitch)
		if leftHand && pitch >= split {
			cost += pitch - split + 1
		} else if !leftHand && pitch < split {
			cost += split - pitch
		}
	}
	cost += 0.5 * math.Abs(meanPitch(t, notes)-center)
	span := float64(t.Notes[notes[len(notes)-1]].Pitch - t.Notes[notes[0]].Pitch)
	return cost + 3*max(0, span-16)
}

func meanPitch(t *Track, notes []int) float64 {
	sum := 0
	for _, index := range notes {
		sum += t.Notes[index].Pitch
	}
	return float64(sum) / float64(len(notes))
}

// HandTracks splits a grand-staff track into a treble (right hand) and a bass (left hand) track.
// The left track's ID gets LeftHandSuffix and its clef is F4; chords stay with the right hand.
func HandTracks(t Track) (Track, Track) {
	hands := AssignHands(&t)
	right, left := t, t
	right.Info, left.Info = maps.Clone(t.Info), maps.Clone(t.Info)
	if right.Info == nil {
		right.Info, left.Info = map[string]any{}, map[string]any{}
	}
	right.Info["staff_clef"], left.Info["staff_clef"] = "G2", "F4"
	left.ID += LeftHandSuffix
	left.Chords = nil
	right.Notes, left.Notes = nil, nil
	for index, note := range t.Notes {
		if hands[index] {
			left.Notes = append(left.Notes, note)
		} else {
			right.Notes = append(right.Notes, note)
		}
	}
	return right, left
}

// SplitGrandStaves returns a copy of s in which every grand-staff track is followed by its left
// hand, and the indices (in the copy) of those right-hand tracks.
func SplitGrandStaves(s *Score) (*Score, []int) {
	var grand []int
	copied := *s
	copied.Tracks = make([]Track, 0, len(s.Tracks)+1)
	for _, track := range s.Tracks {
		if !track.GrandStaff() {
			copied.Tracks = append(copied.Tracks, track)
			continue
		}
		right, left := HandTracks(track)
		grand = append(grand, len(copied.Tracks))
		copied.Tracks = append(copied.Tracks, right, left)
	}
	if grand == nil {
		return s, nil
	}
	return &copied, grand
}
