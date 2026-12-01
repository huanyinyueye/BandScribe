package scoreops

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"bandscribe/internal/score"
)

func init() {
	register("set-hand-split", setHandSplit)
	register("set-sustain-pedal", setSustainPedal)
	register("set-transposition", setTransposition)
}

// TranspositionPresets maps instrument keys to written→concert semitones.
var TranspositionPresets = map[string]int{
	"c": 0, "bb": -2, "a": -3, "f": -7, "eb": -9, "g": -5,
	"bb_tenor": -14, "eb_baritone": -21, "octave_down": -12, "octave_up": 12,
}

type handOverride struct {
	NoteIndex int    `json:"note_index"`
	Hand      string `json:"hand"` // left, right or auto
}

func keyboardTrack(sheet *score.Score, id string) (*score.Track, error) {
	track, err := songTrack(sheet, id)
	if err != nil {
		return nil, err
	}
	if track.Kind != "staff" {
		return nil, fmt.Errorf("track %q is not a staff track", id)
	}
	if track.Info == nil {
		track.Info = map[string]any{}
	}
	return track, nil
}

func setHandSplit(sheet *score.Score, data json.RawMessage) error {
	var options struct {
		TrackID    string         `json:"track_id"`
		SplitPitch *int           `json:"split_pitch"`
		GrandStaff *bool          `json:"grand_staff"`
		Overrides  []handOverride `json:"overrides"`
	}
	if err := decodeOptions(data, &options); err != nil {
		return err
	}
	if options.SplitPitch == nil && options.GrandStaff == nil && len(options.Overrides) == 0 {
		return fmt.Errorf("give split_pitch, grand_staff or overrides")
	}
	track, err := keyboardTrack(sheet, options.TrackID)
	if err != nil {
		return err
	}
	if options.GrandStaff != nil {
		track.Info["grand_staff"] = *options.GrandStaff
	}
	if options.SplitPitch != nil {
		if *options.SplitPitch < 21 || *options.SplitPitch > 108 {
			return fmt.Errorf("split_pitch must be a piano key (21–108)")
		}
		track.Info["keyboard_split_point"] = float64(*options.SplitPitch)
	}
	for _, override := range options.Overrides {
		if override.NoteIndex < 0 || override.NoteIndex >= len(track.Notes) {
			return fmt.Errorf("note_index %d is out of range", override.NoteIndex)
		}
		note := &track.Notes[override.NoteIndex]
		note.Flags = slices.DeleteFunc(slices.Clone(note.Flags), func(flag string) bool {
			return flag == score.HandLeftFlag || flag == score.HandRightFlag
		})
		switch override.Hand {
		case "left":
			note.Flags = append(note.Flags, score.HandLeftFlag)
		case "right":
			note.Flags = append(note.Flags, score.HandRightFlag)
		case "auto":
		default:
			return fmt.Errorf("hand must be left, right or auto")
		}
	}
	return nil
}

func setSustainPedal(sheet *score.Score, data json.RawMessage) error {
	var options struct {
		TrackID string             `json:"track_id"`
		Pedals  *[]score.PedalSpan `json:"pedals"`
		Add     *score.PedalSpan   `json:"add"`
		Remove  *int               `json:"remove"`
	}
	if err := decodeOptions(data, &options); err != nil {
		return err
	}
	track, err := keyboardTrack(sheet, options.TrackID)
	if err != nil {
		return err
	}
	spans, err := track.SustainPedals(sheet.Bars)
	if err != nil {
		return err
	}
	switch {
	case options.Pedals != nil && options.Add == nil && options.Remove == nil:
		spans = slices.Clone(*options.Pedals)
	case options.Add != nil && options.Pedals == nil && options.Remove == nil:
		start, _, err := options.Add.Range(sheet.Bars)
		if err != nil {
			return err
		}
		at := slices.IndexFunc(spans, func(span score.PedalSpan) bool {
			other, _, _ := span.Range(sheet.Bars)
			return start.Less(other)
		})
		if at < 0 {
			at = len(spans)
		}
		spans = slices.Insert(spans, at, *options.Add)
	case options.Remove != nil && options.Pedals == nil && options.Add == nil:
		if *options.Remove < 0 || *options.Remove >= len(spans) {
			return fmt.Errorf("pedal %d does not exist", *options.Remove)
		}
		spans = slices.Delete(spans, *options.Remove, *options.Remove+1)
	default:
		return fmt.Errorf("give exactly one of pedals, add or remove")
	}
	if err := score.ValidatePedals(spans, sheet.Bars); err != nil {
		return err
	}
	if len(spans) == 0 {
		delete(track.Info, "sustain_pedal")
		return nil
	}
	// Store the JSON shape score.Parse produces so revisions compare equal after a reload.
	encoded, err := json.Marshal(spans)
	if err != nil {
		return err
	}
	var stored any
	if err := json.Unmarshal(encoded, &stored); err != nil {
		return err
	}
	track.Info["sustain_pedal"] = stored
	return nil
}

func setTransposition(sheet *score.Score, data json.RawMessage) error {
	var options struct {
		TrackID   string  `json:"track_id"`
		Semitones *int    `json:"semitones"`
		Preset    *string `json:"preset"`
	}
	if err := decodeOptions(data, &options); err != nil {
		return err
	}
	track, err := keyboardTrack(sheet, options.TrackID)
	if err != nil {
		return err
	}
	var shift int
	switch {
	case options.Preset != nil && options.Semitones == nil:
		value, ok := TranspositionPresets[strings.ToLower(*options.Preset)]
		if !ok {
			return fmt.Errorf("unknown transposition preset %q", *options.Preset)
		}
		shift = value
	case options.Semitones != nil && options.Preset == nil:
		shift = *options.Semitones
	default:
		return fmt.Errorf("give exactly one of semitones or preset")
	}
	if shift < -36 || shift > 36 {
		return fmt.Errorf("semitones must be between -36 and 36")
	}
	if shift == 0 {
		delete(track.Info, "transposition")
	} else {
		track.Info["transposition"] = float64(shift)
	}
	return nil
}

// KeyboardReport is what the keyboard panel and `bandscribe-cli keys show` read.
type KeyboardReport struct {
	Version
	TrackID       string            `json:"track_id"`
	GrandStaff    bool              `json:"grand_staff"`
	SplitPitch    int               `json:"split_pitch"`
	Notes         int               `json:"notes"`
	Right         HandRange         `json:"right"`
	Left          HandRange         `json:"left"`
	Overrides     int               `json:"overrides"`
	Crossings     int               `json:"crossings"`
	Hands         string            `json:"hands"` // one L or R per note, in score order
	Pedals        []score.PedalSpan `json:"pedals"`
	Transposition int               `json:"transposition"`
	Presets       map[string]int    `json:"presets"`
	BarLengths    []string          `json:"bar_lengths,omitempty"` // quarter notes per bar, for pedal end positions
}

type HandRange struct {
	Notes int `json:"notes"`
	Low   int `json:"low"`
	High  int `json:"high"`
}

func (hand *HandRange) add(pitch int) {
	if hand.Notes == 0 || pitch < hand.Low {
		hand.Low = pitch
	}
	if hand.Notes == 0 || pitch > hand.High {
		hand.High = pitch
	}
	hand.Notes++
}

// Keyboard reports the current hand assignment, pedals and transposition of one staff track.
func Keyboard(project, trackID string) (KeyboardReport, error) {
	record, hash, err := Load(project)
	report := KeyboardReport{Version: Version{hash, record.Revision}, TrackID: trackID, Presets: TranspositionPresets}
	if err != nil {
		return report, err
	}
	track, err := keyboardTrack(record.Score, trackID)
	if err != nil && !errors.Is(err, ErrInvalid) {
		err = fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if err != nil {
		return report, err
	}
	report.GrandStaff, report.SplitPitch, report.Notes = track.GrandStaff(), track.HandSplit(), len(track.Notes)
	report.Transposition = track.Transposition()
	for _, bar := range record.Score.Bars {
		report.BarLengths = append(report.BarLengths, bar.LengthQ().String())
	}
	if report.Pedals, err = track.SustainPedals(record.Score.Bars); err != nil {
		return report, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if report.Pedals == nil {
		report.Pedals = []score.PedalSpan{}
	}
	left := score.AssignHands(track)
	hands := make([]byte, len(left))
	type onset struct{ bar, n, d int64 }
	extremes := map[onset][2]int{} // lowest right, highest left
	for index, note := range track.Notes {
		key := onset{int64(note.Bar), note.PosQ.N, note.PosQ.D}
		current, seen := extremes[key]
		if !seen {
			current = [2]int{128, -1}
		}
		if left[index] {
			hands[index] = 'L'
			report.Left.add(note.Pitch)
			current[1] = max(current[1], note.Pitch)
		} else {
			hands[index] = 'R'
			report.Right.add(note.Pitch)
			current[0] = min(current[0], note.Pitch)
		}
		extremes[key] = current
		if slices.Contains(note.Flags, score.HandLeftFlag) || slices.Contains(note.Flags, score.HandRightFlag) {
			report.Overrides++
		}
	}
	for _, pair := range extremes {
		if pair[1] > pair[0] {
			report.Crossings++
		}
	}
	report.Hands = string(hands)
	return report, nil
}
