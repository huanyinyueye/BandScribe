package pipeline

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"

	"bandscribe/internal/audio"
	"bandscribe/internal/audiocpp"
	"bandscribe/internal/dsp"
	"bandscribe/internal/symbolic"
	"bandscribe/internal/transcription"
)

const regionContextSeconds = 2
const regionMinimumAudioSeconds = 3

var ErrInvalidRegion = errors.New("invalid transcription region")

func RegionTranscribers(family string) []string {
	switch {
	case family == "drums":
		return []string{audiocpp.MuScriptor, "adtof"}
	case slices.Contains(families, family):
		return []string{audiocpp.MuScriptor, "dettato"}
	default:
		return nil
	}
}

func (rt *Runtime) TranscribeRegion(ctx context.Context, stemPath string, config Config, family string, start, end float64) ([]transcription.Note, error) {
	if config.InstrumentSettings != nil {
		if err := config.InstrumentSettings.Validate(); err != nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if math.IsNaN(start) || math.IsNaN(end) || math.IsInf(end, 0) || start < 0 || end <= start {
		return nil, fmt.Errorf("%w: expected finite seconds with 0 <= start < end", ErrInvalidRegion)
	}
	allowed := RegionTranscribers(family)
	if len(allowed) == 0 {
		return nil, fmt.Errorf("%w: unknown stem family %q", ErrInvalidRegion, family)
	}
	ids := config.PitchedBackends
	if family == "drums" {
		ids = config.DrumBackends
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("%w: no transcriber configured for %s", ErrInvalidRegion, family)
	}
	for _, id := range ids {
		if !slices.Contains(allowed, id) {
			return nil, fmt.Errorf("%w: transcriber %q cannot transcribe %s", ErrInvalidRegion, id, family)
		}
	}
	select {
	case rt.busy <- struct{}{}:
		defer func() { <-rt.busy }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	clip, firstFrame, err := audio.ReadWAVSection(ctx, stemPath, max(0, start-regionContextSeconds), end+regionContextSeconds)
	if err != nil {
		return nil, fmt.Errorf("read %s stem region: %w", family, err)
	}
	origin := float64(firstFrame) / float64(clip.Rate)
	clipEnd := float64(firstFrame+int64(clip.Frames())) / float64(clip.Rate)
	regionEnd := min(end, clipEnd)
	if clip.Frames() == 0 || start >= regionEnd {
		return nil, fmt.Errorf("%w: the selected region has no audio in the %s stem", ErrInvalidRegion, family)
	}
	if clip.Rate != audio.Rate {
		clip.Data, err = rt.dsp.Resample(clip.Data, clip.Channels, clip.Rate, audio.Rate, dsp.ResampleVHQ)
		if err != nil {
			return nil, fmt.Errorf("resample %s stem region: %w", family, err)
		}
		clip.Rate = audio.Rate
	}
	if missing := regionMinimumAudioSeconds*clip.Rate - clip.Frames(); missing > 0 {
		clip.Data = append(clip.Data, make([]float32, missing*clip.Channels)...)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	workDir, err := os.MkdirTemp("", "bandscribe-region-")
	if err != nil {
		return nil, fmt.Errorf("create region inference workspace: %w", err)
	}
	defer os.RemoveAll(workDir)
	if err := os.Mkdir(filepath.Join(workDir, "notes"), 0o700); err != nil {
		return nil, fmt.Errorf("create region inference notes directory: %w", err)
	}
	task := &run{Runtime: rt, ctx: ctx, config: config, out: workDir,
		manifest: manifest{Models: map[string]modelRecord{}}}
	jobs := []audiocpp.TranscriptionJob{{Audio: clip, Family: family}}
	results := make(map[string][]transcription.Note, len(allowed))
	attempted := make(map[string]bool, len(allowed))
	var order []string
	var failures []error
	for _, id := range ids {
		if attempted[id] {
			continue
		}
		attempted[id] = true
		batch, _, _, err := task.transcribeBackend(id, jobs, func(float64, string) {})
		if cancelled := ctx.Err(); cancelled != nil {
			return nil, cancelled
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", id, err))
			continue
		}
		order = append(order, id)
		results[id] = batch[0]
	}
	if len(order) == 0 {
		return nil, fmt.Errorf("transcribe %s region: %w", family, errors.Join(failures...))
	}
	var notes []transcription.Note
	if family == "drums" {
		notes, _, _ = transcription.VoteDrums(results[audiocpp.MuScriptor], results["adtof"], config.DrumOnsetTolerance, false)
	} else {
		primary := results[order[0]]
		var secondary []transcription.Note
		if len(order) > 1 {
			secondary = results[order[1]]
		}
		if slices.Contains(config.MonophonicFamilies, family) {
			primary, _ = transcription.KeepLowestSimultaneous(primary, config.OnsetTolerance)
			if secondary != nil {
				secondary, _ = transcription.KeepLowestSimultaneous(secondary, config.OnsetTolerance)
			}
		}
		notes, _ = transcription.Consensus(primary, secondary, config.OnsetTolerance, false)
		if family == "guitar" && secondary == nil && order[0] != audiocpp.MuScriptor &&
			slices.Contains(config.PowerChordFamilies, family) {
			var err error
			if notes, err = symbolic.FilterSingleBackendOctaves(notes, config.Config, &transcription.Attribution{}); err != nil {
				return nil, err
			}
		}
	}
	low, high := transcription.FamilyRange(family)
	candidates := make([]transcription.Note, 0, len(notes))
	for _, note := range notes {
		note.Onset += origin
		note.Offset = min(clipEnd, note.Offset+origin)
		if note.Onset >= start && note.Onset < regionEnd && note.Offset > note.Onset &&
			note.Pitch >= low && note.Pitch <= high && (family == "drums" || note.Instrument != "drums") {
			candidates = append(candidates, note)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if item := config.instrumentSetting(family); family == "drums" && item != nil {
		mapDrumNotes(candidates, item.DrumMap)
	}
	return candidates, nil
}
