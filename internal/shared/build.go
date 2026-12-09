package shared

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"bandscribe/internal/score"
	"bandscribe/internal/scoreops"
)

// ErrNothingToShare means the song has no saved note corrections to share.
var ErrNothingToShare = errors.New("no corrected bars to share")

type BuildOptions struct {
	SongID     string
	Offset     float64 // reference seconds = local seconds + Offset
	AppVersion string
	Now        time.Time
	// Skip holds bars applied in one go from other people ("track/bar" →
	// variant); they are not this user's vote unless edited again.
	Skip map[string]string
}

func barKey(track string, bar int) string { return track + "/" + strconv.Itoa(bar) }

// Build lists every (bar, track) whose saved notes differ from the model's.
func Build(project string, options BuildOptions) ([]Segment, error) {
	data, hash, err := scoreops.Original(project)
	if err != nil {
		return nil, err
	}
	model, err := score.Parse(data)
	if err != nil {
		return nil, err
	}
	record, editedHash, err := scoreops.Load(project)
	if err != nil {
		return nil, err
	}
	if editedHash != hash || record.Revision <= 0 {
		return nil, ErrNothingToShare
	}
	edited := record.Score
	models := modelVersions(project)
	var segments []Segment
	for index := range edited.Tracks {
		track := &edited.Tracks[index]
		original := findTrack(model, track.ID)
		if original == nil {
			continue
		}
		info := TrackInfo{Family: track.Family, Kind: track.Kind, Tuning: track.Tuning, Capo: track.Capo}
		for bar := range edited.Bars {
			before, after := barNotes(original, bar), barNotes(track, bar)
			if notesEqual(before, after) || bar >= len(model.Bars) {
				continue
			}
			spec := edited.Bars[bar]
			if spec.EndTime <= spec.StartTime || spec.EndTime-spec.StartTime > maxBarSeconds || len(after) > maxNotes {
				continue
			}
			variant := Variant(info, after)
			if options.Skip[barKey(track.ID, bar)] == variant {
				continue
			}
			segment := Segment{Schema: Schema, SongID: options.SongID, Created: options.Now.UTC().Format("2006-01-02"),
				AppVersion: options.AppVersion, Models: models,
				OffsetRef: [2]float64{round(spec.StartTime+options.Offset, 1000), round(spec.EndTime+options.Offset, 1000)},
				Numerator: spec.Numerator, Denominator: spec.Denominator, BPM: round(spec.BPM, 100),
				Seconds: round(spec.EndTime-spec.StartTime, 1000), Track: info, Variant: variant, Model: before, Corrected: after}
			for _, beat := range spec.BeatTimes {
				segment.BeatTimes = append(segment.BeatTimes, round(beat-spec.StartTime, 1000))
			}
			segments = append(segments, segment)
		}
	}
	if len(segments) == 0 {
		return nil, ErrNothingToShare
	}
	return segments, nil
}

func findTrack(sheet *score.Score, id string) *score.Track {
	for index := range sheet.Tracks {
		if sheet.Tracks[index].ID == id {
			return &sheet.Tracks[index]
		}
	}
	return nil
}

func barNotes(track *score.Track, bar int) []Note {
	notes := []Note{}
	for _, note := range track.Notes {
		if note.Bar == bar {
			notes = append(notes, fromScore(note))
		}
	}
	sortNotes(notes)
	return notes
}

func notesEqual(a, b []Note) bool {
	return slices.EqualFunc(a, b, func(x, y Note) bool {
		left, _ := x.MarshalJSON()
		right, _ := y.MarshalJSON()
		return string(left) == string(right)
	})
}

func modelVersions(project string) map[string]string {
	var manifest struct {
		Models map[string]struct {
			Version string `json:"version"`
		} `json:"models"`
	}
	versions := map[string]string{}
	if data, err := os.ReadFile(filepath.Join(project, "run", "manifest.json")); err == nil && json.Unmarshal(data, &manifest) == nil {
		for id, model := range manifest.Models {
			versions[id] = model.Version
		}
	}
	return versions
}

func round(value, scale float64) float64 { return math.Round(value*scale) / scale }
