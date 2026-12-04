package scoreops

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"bandscribe/internal/arrange"
	"bandscribe/internal/score"
)

// switch-instrument (換成…) re-arranges a track for another instrument with the rules of
// package arrange. It replaces the track in place unless keep_original asks for a new
// track next to it. Ctrl+Z takes it back like any revision.
type InstrumentSwitch struct {
	TrackID      string `json:"track_id"`
	Instrument   string `json:"instrument"`
	KeepOriginal bool   `json:"keep_original"`
	// Name is the new track's name in the reader's language; the catalog name when empty.
	Name string `json:"name"`
	arrange.Options
}

func init() {
	register("switch-instrument", func(sheet *score.Score, raw json.RawMessage) error {
		var request InstrumentSwitch
		if err := decodeOptions(raw, &request); err != nil {
			return err
		}
		_, err := SwitchInstrument(sheet, request)
		return err
	})
}

// SwitchInstrument applies 換成… to sheet and returns what the re-arranging changed.
func SwitchInstrument(sheet *score.Score, request InstrumentSwitch) (arrange.Report, error) {
	trackID, instrumentID, keepOriginal, options := request.TrackID, request.Instrument, request.KeepOriginal, request.Options
	index := slices.IndexFunc(sheet.Tracks, func(track score.Track) bool { return track.ID == trackID })
	if index < 0 {
		return arrange.Report{}, fmt.Errorf("%w: unknown track", ErrInvalid)
	}
	target, ok := arrange.Lookup(instrumentID)
	if !ok {
		return arrange.Report{}, fmt.Errorf("%w: unknown instrument %q", ErrInvalid, instrumentID)
	}
	if options.Line != "" && options.Line != "auto" && options.Line != "top" && options.Line != "bottom" {
		return arrange.Report{}, fmt.Errorf("%w: line must be auto, top or bottom", ErrInvalid)
	}
	if options.Octave != nil && (*options.Octave < -4 || *options.Octave > 4) {
		return arrange.Report{}, fmt.Errorf("%w: octave must be between -4 and 4", ErrInvalid)
	}
	if options.Split != 0 && (options.Split < 36 || options.Split > 84) {
		return arrange.Report{}, fmt.Errorf("%w: split must be between 36 and 84", ErrInvalid)
	}
	if keepOriginal && len(sheet.Tracks) >= 16 {
		return arrange.Report{}, fmt.Errorf("%w: the score already has the most tracks it can hold", ErrInvalid)
	}
	source := sheet.Tracks[index]
	converted, report, err := arrange.Convert(source, sheet.Bars, target, options)
	if err != nil {
		return report, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if len(converted.Notes) == 0 {
		return report, fmt.Errorf("%w: no note of %s fits %s", ErrInvalid, source.Name, target.Name)
	}
	if problems := arrange.Check(converted, sheet.Bars, target); len(problems) > 0 {
		return report, fmt.Errorf("re-arranged part is not playable at bar %d: %s", problems[0].Bar, problems[0].Reason)
	}
	converted.Grid = maps.Clone(source.Grid)
	taken := func(name string) bool {
		return slices.ContainsFunc(sheet.Tracks, func(track score.Track) bool {
			return (keepOriginal || track.ID != trackID) && strings.EqualFold(track.Name, name)
		})
	}
	base := strings.TrimSpace(request.Name)
	if base == "" || utf8.RuneCountInString(base) > 60 {
		base = target.Name
	}
	name := base
	for suffix := 2; taken(name); suffix++ {
		name = base + " " + strconv.Itoa(suffix)
	}
	converted.Name = name
	if keepOriginal {
		converted.ID = uniqueTrackID(sheet, source.ID+"-"+target.ID)
		sheet.Tracks = slices.Insert(sheet.Tracks, index+1, converted)
	} else {
		sheet.Tracks[index] = converted
	}
	return report, nil
}
