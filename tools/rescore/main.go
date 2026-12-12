// Command rescore re-quantises a finished run from its cached notes and
// reports the timing and low-confidence numbers used in
// docs/e2e/2026-12-04-beat-snap. Developer-only, never packaged.
//
//	go run ./tools/rescore [-recalibrate] <run dir> [out dir]
//
// -recalibrate replays this change's confidence calibration on notes written
// by an older build (see recalibrate), so old runs can be compared.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"bandscribe/internal/layout"
	"bandscribe/internal/score"
	"bandscribe/internal/symbolic"
	"bandscribe/internal/transcription"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func readJSON(path string, value any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, value)
}

func run(args []string) error {
	replay := len(args) > 0 && args[0] == "-recalibrate"
	if replay {
		args = args[1:]
	}
	if len(args) < 1 {
		return fmt.Errorf("usage: rescore [-recalibrate] <run dir> [out dir]")
	}
	dir := args[0]
	old, err := score.Load(filepath.Join(dir, "score.json"))
	if err != nil {
		return err
	}
	if len(args) == 1 {
		fmt.Println(summary("as run", old))
		return nil
	}
	var analysis struct {
		Beats     []float64 `json:"beats"`
		Downbeats []float64 `json:"downbeats"`
	}
	if err := readJSON(filepath.Join(dir, "analysis.json"), &analysis); err != nil {
		return err
	}
	notes := map[string][]transcription.Note{}
	files, _ := filepath.Glob(filepath.Join(dir, "notes", "final_*.json"))
	for _, path := range files {
		var list []transcription.Note
		if err := readJSON(path, &list); err != nil {
			return err
		}
		family := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(path), "final_"), ".json")
		if replay && family != "drums" {
			recalibrate(list)
		}
		notes[family] = list
	}
	threshold := 0.5
	if value, ok := old.Meta["low_confidence_threshold"].(float64); ok {
		threshold = value
	}
	input := symbolic.Input{Beats: analysis.Beats, Downbeats: analysis.Downbeats,
		Config: symbolic.Config{LowConfidence: threshold, Title: old.Title}}
	result, err := symbolic.Rescore(input, notes)
	if err != nil {
		return err
	}
	built := result.Score
	for index := range built.Tracks {
		for _, previous := range old.Tracks {
			if previous.Family == built.Tracks[index].Family {
				built.Tracks[index].TuningKey, built.Tracks[index].Tuning = previous.TuningKey, previous.Tuning
				built.Tracks[index].Capo = previous.Capo
				break
			}
		}
	}
	fmt.Println(summary("before", old))
	fmt.Println(summary("after ", built))
	out := args[1]
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	for name, value := range map[string]any{"score.json": built, "analysis.json": result.Analysis} {
		data, err := json.MarshalIndent(value, "", " ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(out, name), data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// recalibrate approximates the new confidence of a pitched note from an
// older build: the pitch vote now scales MuScriptor's 1.0 by votes/3, and a
// MuScriptor-only note is scaled by 0.7 instead of 0.45. Later stages that
// scale confidence again are assumed multiplicative.
func recalibrate(notes []transcription.Note) {
	for index, note := range notes {
		if !slices.Contains(note.Sources, "muscriptor_medium") {
			continue
		}
		share := 1.0
		for _, flag := range note.Flags {
			var votes int
			if _, err := fmt.Sscanf(flag, "pitch-votes:%d", &votes); err == nil {
				share = float64(votes) / 3
			}
		}
		if slices.Contains(note.Sources, "dettato") || slices.Contains(note.Sources, "basic_pitch") {
			notes[index] = note.WithConfidence(note.Confidence - 0.2*(1-share))
		} else {
			notes[index] = note.WithConfidence(note.Confidence * 0.7 / 0.45 * share)
		}
	}
}

// summary counts what the review shows: beats carrying the "?" mark per
// track, bars, and the distinct written tempo marks.
func summary(label string, sheet *score.Score) string {
	var parts []string
	total := 0
	for index := range sheet.Tracks {
		track := &sheet.Tracks[index]
		marks := 0
		for _, voices := range layout.TrackVoices(track, sheet.Bars) {
			for _, voice := range voices {
				for _, beat := range voice {
					if beat.Text == layout.LowConfText {
						marks++
					}
				}
			}
		}
		total += marks
		parts = append(parts, fmt.Sprintf("%s=%d", track.ID, marks))
	}
	tempos, meters, previous, previousMeter := 0, 0, 0.0, ""
	var wild []float64
	for _, bar := range sheet.Bars {
		if bar.BPM != previous {
			tempos++
			previous = bar.BPM
			if bar.BPM > 300 || bar.BPM < 40 {
				wild = append(wild, bar.BPM)
			}
		}
		if meter := fmt.Sprintf("%d/%d", bar.Numerator, bar.Denominator); meter != previousMeter {
			meters++
			previousMeter = meter
		}
	}
	return fmt.Sprintf("%s: marks=%d (%s) bars=%d tempo_marks=%d meter_marks=%d wild_tempi=%v",
		label, total, strings.Join(parts, " "), len(sheet.Bars), tempos, meters, wild)
}
