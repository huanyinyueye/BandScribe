package shared

import (
	"cmp"
	"math"
	"slices"

	"bandscribe/internal/score"
)

const (
	// A segment lands on a local bar only when both of its ends fall within
	// this of the bar's own ends, with the same meter.
	barTolerance = 0.06
	// With several tracks of one kind (two guitars), the segment's model notes
	// must overlap the chosen track's model notes at least this much.
	minTrackOverlap = 0.3
)

// Group is what the server returns: one way of correcting a bar, with how
// many people (other than the asker) saved it.
type Group struct {
	IDs     []string `json:"ids"`
	Count   int      `json:"count"`
	Segment Segment  `json:"segment"`
}

// Option is one way other people corrected a local (track, bar).
type Option struct {
	Variant      string   `json:"variant"`
	Count        int      `json:"count"`
	IDs          []string `json:"ids"`
	Notes        []Note   `json:"notes"`
	Tuning       []int    `json:"tuning,omitempty"`
	Capo         int      `json:"capo,omitempty"`
	ModelDiffers bool     `json:"model_differs"` // their transcription of this bar was not ours
	Retune       bool     `json:"retune"`        // other tuning or capo: strings and frets get redone here
	Applied      bool     `json:"applied"`       // the bar already reads like this
}

type BarOptions struct {
	Track   string   `json:"track"`
	Bar     int      `json:"bar"`
	Options []Option `json:"options"`
}

// Align maps the server's groups onto local bars. model is this project's
// transcription, edited its current score; offset converts local seconds to
// reference seconds. It returns per-bar options (most people first) and the
// number of groups that matched no local bar or track, which stay hidden.
func Align(model, edited *score.Score, groups []Group, offset float64) ([]BarOptions, int) {
	byKey := map[string]*BarOptions{}
	unaligned := 0
	for _, group := range groups {
		segment := group.Segment
		if segment.Check() != nil {
			unaligned++
			continue
		}
		bar := findBar(edited.Bars, segment, offset)
		if bar < 0 || bar >= len(model.Bars) {
			unaligned++
			continue
		}
		track := pickTrack(model, edited, segment, bar)
		if track == nil {
			unaligned++
			continue
		}
		key := barKey(track.ID, bar)
		entry := byKey[key]
		if entry == nil {
			entry = &BarOptions{Track: track.ID, Bar: bar}
			byKey[key] = entry
		}
		index := slices.IndexFunc(entry.Options, func(option Option) bool { return option.Variant == segment.Variant })
		if index < 0 {
			local := TrackInfo{Family: track.Family, Kind: track.Kind}
			entry.Options = append(entry.Options, Option{Variant: segment.Variant, Notes: segment.Corrected,
				Tuning: segment.Track.Tuning, Capo: segment.Track.Capo,
				ModelDiffers: !sameSound(segment.Model, barNotes(findTrack(model, track.ID), bar)),
				Retune:       track.Kind == "tab" && (!slices.Equal(segment.Track.Tuning, track.Tuning) || segment.Track.Capo != track.Capo),
				Applied:      Variant(local, barNotes(track, bar)) == segment.Variant})
			index = len(entry.Options) - 1
		}
		option := &entry.Options[index]
		option.Count += max(1, group.Count)
		option.IDs = append(option.IDs, group.IDs...)
	}
	bars := make([]BarOptions, 0, len(byKey))
	for _, entry := range byKey {
		slices.SortStableFunc(entry.Options, func(a, b Option) int { return cmp.Or(b.Count-a.Count, cmp.Compare(a.Variant, b.Variant)) })
		bars = append(bars, *entry)
	}
	slices.SortFunc(bars, func(a, b BarOptions) int { return cmp.Or(cmp.Compare(a.Bar, b.Bar), cmp.Compare(a.Track, b.Track)) })
	return bars, unaligned
}

// findBar returns the local bar whose start and end both sit within
// barTolerance of the segment's (moved onto the local timeline), or -1.
func findBar(bars []score.Bar, segment Segment, offset float64) int {
	start, end := segment.OffsetRef[0]-offset, segment.OffsetRef[1]-offset
	index, _ := slices.BinarySearchFunc(bars, start, func(bar score.Bar, target float64) int {
		return cmp.Compare(bar.StartTime, target)
	})
	for _, candidate := range []int{index - 1, index} {
		if candidate < 0 || candidate >= len(bars) {
			continue
		}
		bar := bars[candidate]
		if math.Abs(bar.StartTime-start) <= barTolerance && math.Abs(bar.EndTime-end) <= barTolerance &&
			bar.Numerator == segment.Numerator && bar.Denominator == segment.Denominator {
			return candidate
		}
	}
	return -1
}

// pickTrack matches family and kind; among several such tracks it takes the
// one whose model notes in this bar overlap the segment's model notes most.
func pickTrack(model, edited *score.Score, segment Segment, bar int) *score.Track {
	var candidates []*score.Track
	for index := range edited.Tracks {
		track := &edited.Tracks[index]
		if track.Family == segment.Track.Family && track.Kind == segment.Track.Kind && findTrack(model, track.ID) != nil {
			candidates = append(candidates, track)
		}
	}
	if len(candidates) <= 1 {
		if len(candidates) == 1 {
			return candidates[0]
		}
		return nil
	}
	var best *score.Track
	bestOverlap, tie := 0.0, false
	for _, track := range candidates {
		overlap := noteOverlap(segment.Model, barNotes(findTrack(model, track.ID), bar))
		switch {
		case overlap > bestOverlap:
			best, bestOverlap, tie = track, overlap, false
		case overlap == bestOverlap:
			tie = true
		}
	}
	if tie || bestOverlap < minTrackOverlap {
		return nil
	}
	return best
}

// noteOverlap is the share of notes found in both bars at the same position and pitch.
func noteOverlap(a, b []Note) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	used := make([]bool, len(b))
	matched := 0
	for _, note := range a {
		for index, other := range b {
			if !used[index] && other.Pitch == note.Pitch && other.Pos.Equal(note.Pos) {
				used[index] = true
				matched++
				break
			}
		}
	}
	return float64(matched) / float64(max(len(a), len(b)))
}

func sameSound(a, b []Note) bool {
	return slices.EqualFunc(a, b, func(x, y Note) bool {
		return x.Pitch == y.Pitch && x.Pos.Equal(y.Pos) && x.Dur.Equal(y.Dur)
	})
}

// Majority picks, per bar, the option at least two people agree on and more
// than any other option there, skipping bars that already read that way.
func Majority(bars []BarOptions) []BarOptions {
	var picks []BarOptions
	for _, entry := range bars {
		if len(entry.Options) == 0 {
			continue
		}
		top := entry.Options[0]
		if top.Count < 2 || top.Applied || (len(entry.Options) > 1 && entry.Options[1].Count == top.Count) {
			continue
		}
		picks = append(picks, BarOptions{Track: entry.Track, Bar: entry.Bar, Options: []Option{top}})
	}
	return picks
}
