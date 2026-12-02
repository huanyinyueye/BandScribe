package scoreops

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"bandscribe/internal/score"
)

// split-guitar divides a combined guitar track into a low (rhythm) and an
// upper (lead) track by register (score.SplitRegister); merge-tracks puts two
// tracks of the same kind back into one. Both are ordinary revisions, so
// Ctrl+Z takes them back.
type trackPair struct {
	TrackID      string `json:"track_id"`
	OtherTrackID string `json:"other_track_id"`
}

const splitFromKey = "split_from_name"

func init() {
	register("split-guitar", func(sheet *score.Score, raw json.RawMessage) error {
		var options trackPair
		if err := decodeOptions(raw, &options); err != nil {
			return err
		}
		return splitGuitar(sheet, options.TrackID)
	})
	register("merge-tracks", func(sheet *score.Score, raw json.RawMessage) error {
		var options trackPair
		if err := decodeOptions(raw, &options); err != nil {
			return err
		}
		return mergeTracks(sheet, options.TrackID, options.OtherTrackID)
	})
}

func splitGuitar(sheet *score.Score, id string) error {
	index := slices.IndexFunc(sheet.Tracks, func(track score.Track) bool { return track.ID == id })
	if index < 0 {
		return fmt.Errorf("unknown track")
	}
	if len(sheet.Tracks) >= 16 {
		return fmt.Errorf("the score already has the most tracks it can hold")
	}
	track := &sheet.Tracks[index]
	if track.Kind != "tab" || track.Family != "guitar" {
		return fmt.Errorf("only a guitar TAB track can be split")
	}
	low, high := score.SplitRegister(track.Notes)
	if minimum := max(1, len(track.Notes)/20); len(low) < minimum || len(high) < minimum {
		return fmt.Errorf("no second guitar part to split off: almost every note is in one register")
	}
	upper := *track
	upper.ID = uniqueTrackID(sheet, track.ID+"-2")
	upper.Notes, upper.Chords = high, nil
	upper.Grid = maps.Clone(track.Grid)
	upper.Info = maps.Clone(track.Info)
	if upper.Info == nil {
		upper.Info = map[string]any{}
	}
	upper.Info[splitFromKey] = track.Name
	upper.Name = "Guitar 2 (lead)"
	if track.Info == nil {
		track.Info = map[string]any{}
	}
	track.Info[splitFromKey] = track.Name
	track.Notes, track.Name = low, "Guitar 1 (rhythm)"
	for _, part := range []*score.Track{track, &upper} {
		if err := refinger(part, sheet.Bars); err != nil {
			return err
		}
	}
	sheet.Tracks = slices.Insert(sheet.Tracks, index+1, upper)
	return nil
}

func mergeTracks(sheet *score.Score, id, otherID string) error {
	target, other := findTrack(sheet, id), findTrack(sheet, otherID)
	if target == nil || other == nil || target == other {
		return fmt.Errorf("pick two different tracks")
	}
	if target.Kind != other.Kind || target.Family != other.Family {
		return fmt.Errorf("only tracks of the same instrument can be merged")
	}
	target.Notes = append(target.Notes, other.Notes...)
	slices.SortStableFunc(target.Notes, func(left, right score.Note) int {
		if left.Bar != right.Bar {
			return left.Bar - right.Bar
		}
		return left.PosQ.Cmp(right.PosQ)
	})
	target.Chords = append(target.Chords, other.Chords...)
	sortChords(target)
	for cell, subdivisions := range other.Grid {
		if target.Grid == nil {
			target.Grid = map[[2]int]int{}
		}
		target.Grid[cell] = max(target.Grid[cell], subdivisions)
	}
	if name, ok := target.Info[splitFromKey].(string); ok && name != "" {
		target.Name = name
		delete(target.Info, splitFromKey)
	}
	if target.Kind == "tab" {
		if err := refinger(target, sheet.Bars); err != nil {
			return err
		}
	}
	sheet.Tracks = slices.DeleteFunc(sheet.Tracks, func(track score.Track) bool { return track.ID == otherID })
	return nil
}

func uniqueTrackID(sheet *score.Score, id string) string {
	candidate := id
	for number := 3; findTrack(sheet, candidate) != nil; number++ {
		candidate = fmt.Sprintf("%s-%d", id[:len(id)-2], number)
	}
	return candidate
}
