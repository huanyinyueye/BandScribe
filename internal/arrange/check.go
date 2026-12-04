package arrange

import (
	"fmt"
	"slices"

	"bandscribe/internal/score"
)

// Problem is one place a player of the instrument could not play as written.
type Problem struct {
	Bar    int    `json:"bar"`
	Reason string `json:"reason"`
}

// Check returns every playability problem of track on instrument: notes outside the
// range, more notes than the instrument (or one hand) can sound, chords wider than a
// hand or a double stop, and TAB positions that are wrong, off the neck, share a string
// or need a stretch over MaxSpan frets.
func Check(track score.Track, bars []score.Bar, target Instrument) []Problem {
	var problems []Problem
	add := func(bar int, format string, args ...any) {
		problems = append(problems, Problem{bar + 1, fmt.Sprintf(format, args...)})
	}
	var left []bool
	if target.Hands {
		left = score.AssignHands(&track) // the hands the exporters will write
	}
	items := make([]item, 0, len(track.Notes))
	for index, note := range track.Notes {
		note.Flags = slices.DeleteFunc(slices.Clone(note.Flags), func(flag string) bool {
			return flag == score.HandLeftFlag || flag == score.HandRightFlag
		})
		if left != nil && left[index] {
			note.Flags = append(note.Flags, score.HandLeftFlag)
		}
		if note.Bar < 0 || note.Bar >= len(bars) {
			add(note.Bar, "音符在樂譜之外")
			continue
		}
		start := bars[note.Bar].StartQ.Add(note.PosQ)
		items = append(items, item{note, start, start.Add(note.DurQ)})
		if note.Pitch < target.Low || note.Pitch > target.High {
			add(note.Bar, "MIDI %d 超出%s音域 %d–%d", note.Pitch, target.Name, target.Low, target.High)
		}
		if note.DurQ.Sign() <= 0 {
			add(note.Bar, "MIDI %d 沒有時值", note.Pitch)
		}
		if target.Kind == "tab" {
			sounding := track.SoundingTuning()
			if note.String == nil || note.Fret == nil || *note.String < 1 || *note.String > len(sounding) {
				add(note.Bar, "MIDI %d 沒有弦位", note.Pitch)
				continue
			}
			if *note.Fret < 0 || *note.Fret > target.MaxFret || sounding[*note.String-1]+*note.Fret != note.Pitch {
				add(note.Bar, "MIDI %d 的弦位（第 %d 弦第 %d 格）不對或超出指板", note.Pitch, *note.String, *note.Fret)
			}
		}
	}
	if target.Kind == "tab" && len(problems) > 0 {
		return problems
	}
	sortItems(items)
	lane := func(item) int { return 0 }
	limit, wide := target.Voices, pitchWide(DoubleStop)
	switch {
	case target.Hands:
		lane, limit, wide = handOf, HandNotes, pitchWide(HandSpan)
	case target.Kind == "tab":
		limit, wide = len(track.Tuning), fretWide
	case target.Voices == 0:
		return problems
	}
	for _, group := range groups(items) {
		start := items[group[0]].start
		bar := items[group[0]].note.Bar
		for _, laneID := range []int{0, 1} {
			var sounding []item
			for index := 0; index < group[1]; index++ {
				if lane(items[index]) == laneID && !start.Less(items[index].start) && start.Less(items[index].end) {
					sounding = append(sounding, items[index])
				}
			}
			if len(sounding) == 0 {
				continue
			}
			hand := ""
			if target.Hands {
				hand = [2]string{"右手", "左手"}[laneID]
			}
			if len(sounding) > limit {
				add(bar, "%s同時 %d 個音，超過%s可演奏的 %d 個", hand, len(sounding), target.Name, limit)
			} else if wide(sounding) {
				add(bar, "%s同時發聲的音太開或重複，無法用一手／一個把位演奏", hand)
			}
		}
	}
	return problems
}
