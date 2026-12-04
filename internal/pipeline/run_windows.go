package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"bandscribe/internal/arrange"
	"bandscribe/internal/models"
	"bandscribe/internal/pyfmt"
	"bandscribe/internal/qa"
	"bandscribe/internal/symbolic"
	"bandscribe/internal/transcription"
)

type Progress func(stage string, fraction float64, message string)

// MaxMinutes is the longest recording a run takes. A 90-second clip already peaks at 2.3 GB in
// this process (2026-12-04, Neo-Aspect) and every decoded stem grows with length; past this a run
// on a 16 GB machine would run out of memory and take the whole app down instead of failing.
const MaxMinutes = 15

var Stages = [...]string{"load", "beats", "separate", "attribute", "transcribe", "tab", "notation", "qa", "export"}

type modelRecord struct {
	qa.Model
	LicenseCode   *string  `json:"license_code"`
	NonCommercial bool     `json:"non_commercial"`
	SourceURLs    []string `json:"source_urls"`
}

type manifest struct {
	Version       string                 `json:"bandscribe_version"`
	Status        string                 `json:"status"`
	Config        Config                 `json:"config"`
	Audio         map[string]any         `json:"audio"`
	Models        map[string]modelRecord `json:"models"`
	Stages        map[string]float64     `json:"stages"`
	Separation    map[string]any         `json:"separation"`
	Transcription map[string]any         `json:"transcription"`
	Unavailable   map[string]string      `json:"unavailable"`
	Warnings      []string               `json:"warnings"`
	Exports       map[string]any         `json:"exports"`
	Consensus     map[string]any         `json:"consensus,omitempty"`
	BeatAgreement *float64               `json:"beat_agreement_mix_vs_drums,omitempty"`
	GuitarLayout  map[string]any         `json:"guitar_layout,omitempty"`
	QA            *qa.Result             `json:"qa,omitempty"`
	Summary       map[string]any         `json:"summary,omitempty"`
	Error         map[string]string      `json:"error,omitempty"`
}

type run struct {
	*Runtime
	ctx      context.Context
	config   Config
	out      string
	progress Progress
	current  string
	started  time.Time
	manifest manifest
}

func (rt *Runtime) Run(ctx context.Context, source, out string, config Config, progress Progress) (string, error) {
	// The settings were applied when the config was built (Runtime.Config);
	// re-applying them here would undo this run's own overrides.
	if config.InstrumentSettings != nil {
		if err := config.InstrumentSettings.Validate(); err != nil {
			return "", err
		}
	}
	if err := config.Validate(); err != nil {
		return "", err
	}
	if out == "" {
		out = filepath.Join("out", safeName(audioTitle(source)))
	}
	select {
	case rt.busy <- struct{}{}:
		defer func() { <-rt.busy }()
	case <-ctx.Done():
		return out, ctx.Err()
	}
	for _, path := range []string{out, filepath.Join(out, "notes")} {
		if err := os.MkdirAll(path, 0o755); err != nil {
			return out, err
		}
	}
	run := &run{Runtime: rt, ctx: ctx, config: config, out: out, progress: progress,
		manifest: manifest{Version: Version, Status: "running", Config: config,
			Audio: map[string]any{}, Models: map[string]modelRecord{}, Stages: map[string]float64{},
			Separation: map[string]any{}, Transcription: map[string]any{}, Unavailable: map[string]string{},
			Warnings: []string{}, Exports: map[string]any{}}}
	if err := run.writeJSON("manifest.json", run.manifest); err != nil {
		return out, err
	}
	err := run.execute(source)
	run.finishStage()
	switch {
	case err == nil && config.StemsOnly:
		run.manifest.Status = "stems"
	case err == nil:
		run.manifest.Status = "done"
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		run.manifest.Status = "cancelled"
	default:
		run.manifest.Status = "failed"
		run.manifest.Error = map[string]string{"type": "PipelineError", "message": err.Error()}
	}
	return out, errors.Join(err, run.writeJSON("manifest.json", run.manifest))
}

func (run *run) execute(source string) error {
	if err := run.stage("load", "decoding audio"); err != nil {
		return err
	}
	mix, err := run.Decode(run.ctx, source, true)
	if err != nil {
		return err
	}
	if minutes := mix.Duration() / 60; minutes > MaxMinutes {
		return fmt.Errorf("the recording is %.0f minutes long; BandScribe transcribes up to %d minutes at a time, so cut it into songs first", minutes, MaxMinutes)
	}
	run.manifest.Audio = map[string]any{"path": source, "sha256": mix.SHA256,
		"duration": pyfmt.Round(mix.Duration(), 3), "orig_sr": mix.OriginalRate,
		"orig_channels": mix.OriginalChannels, "gain": mix.Gain}
	if err := run.stage("beats", "tracking beats"); err != nil {
		return err
	}
	beatSession, err := run.openBeats()
	if err != nil {
		return err
	}
	defer beatSession.close()
	// Beat tracking runs on the CPU; while audio.cpp separates and transcribes on the GPU it
	// runs beside them. Its warnings go where they would have been, so the manifest is the same.
	var background sync.WaitGroup
	defer background.Wait() // before the session closes
	overlap := run.audioCPP.PreferredDevice().Backend == "cuda"
	mono := mix.Mono()
	var beats, downbeats []float64
	var beatErr error
	beatWarning := len(run.manifest.Warnings)
	trackMix := func() { beats, downbeats, beatErr = beatSession.track(mono, mix.Rate) }
	if overlap {
		background.Go(trackMix)
	} else if trackMix(); beatErr != nil {
		return beatErr
	}
	if err := run.stage("separate", "separating stems"); err != nil {
		return err
	}
	stems, meta, err := run.separate(mix)
	background.Wait()
	if beatErr != nil {
		return beatErr
	}
	if len(beats) < 2 {
		run.manifest.Warnings = slices.Insert(run.manifest.Warnings, beatWarning,
			"fewer than two beats were tracked: the score uses a fallback tempo")
	}
	if err != nil {
		return err
	}
	if err := run.stage("attribute", "checking which stems contain an instrument"); err != nil {
		return err
	}
	activity := analyzeStems(stems, mix.Samples)
	confidence := map[string]transcription.Confidence{}
	for name, status := range activity {
		info := meta.Stems[name]
		if info.Confidence != nil {
			confidence[name] = *info.Confidence
		}
		info.Activity = map[string]any{"present": status.Present, "rms_db": pyfmt.Round(status.RMSDB, 2),
			"relative_db": pyfmt.Round(status.RelativeDB, 2), "active_seconds": status.ActiveSeconds,
			"active_fraction": pyfmt.Round(status.ActiveFraction, 4)}
		meta.Stems[name] = info
	}
	if err := run.writeJSON("stems/stems.json", meta.cacheRecord()); err != nil {
		return err
	}
	if run.config.StemsOnly {
		return nil
	}
	var drumBeats []float64
	var drumErr error
	drumWarning := len(run.manifest.Warnings)
	checkDrums := func() {
		if activity["drums"].Present {
			drumBeats, _, drumErr = beatSession.track(stems["drums"].Mono(), stems["drums"].Rate)
		}
	}
	if overlap {
		background.Go(checkDrums)
	} else {
		checkDrums()
	}
	if err := run.stage("transcribe", "transcribing"); err != nil {
		return err
	}
	guitarLayout, guitarParts := run.guitarParts(stems, activity)
	input, err := run.transcribe(mix.Samples, stems, activity, guitarParts)
	background.Wait()
	beatSession.close()
	if err != nil {
		return err
	}
	if activity["drums"].Present {
		var warning string
		if drumErr != nil {
			warning = "drum-stem beat cross-check failed: " + drumErr.Error()
		} else {
			agreement := beatAgreement(beats, drumBeats)
			run.manifest.BeatAgreement = new(pyfmt.Round(agreement, 3))
			if agreement < 0.8 {
				warning = fmt.Sprintf("beats tracked on the mix and on the drum stem agree only %.0f%%", 100*agreement)
			}
		}
		if warning != "" {
			run.manifest.Warnings = slices.Insert(run.manifest.Warnings, drumWarning, warning)
		}
	}
	input.Config, input.Activity, input.Confidence = run.config.Config, activity, confidence
	input.AudioTitle, input.SourceAudio = audioTitle(source), filepath.Base(source)
	input.Beats, input.Downbeats = beats, downbeats
	input.GuitarLayout = guitarLayout
	input.Stage = run.stage
	input.BarFeatures = run.barFeatures(mono, mix.Rate)
	input.LocalPower = func(family string, onset float64) float64 {
		return stems[family].LocalPower(onset)
	}
	result, err := symbolic.Build(input)
	if err != nil {
		return err
	}
	run.config.applyInstrumentArrangement(result)
	arrange.FitStems(result.Score)
	return run.finishScore(result, input)
}

func (run *run) stage(name, message string) error {
	if err := run.ctx.Err(); err != nil {
		return err
	}
	run.finishStage()
	run.current, run.started = name, time.Now()
	run.report(0, message)
	return nil
}

func (run *run) finishStage() {
	if run.current != "" {
		run.manifest.Stages[run.current] = elapsed(run.started)
		run.current = ""
	}
}

func elapsed(started time.Time) float64 {
	return pyfmt.Round(time.Since(started).Seconds(), 2)
}

func (run *run) report(fraction float64, message string) {
	if run.progress != nil {
		run.progress(run.current, min(1, max(0, fraction)), message)
	}
}

func (run *run) warn(message string) {
	run.manifest.Warnings = append(run.manifest.Warnings, message)
}

func (run *run) model(id, sha string, files map[string]string) {
	entry := run.registry.Models[id]
	model := qa.Model{ID: id, Name: entry.Name, Version: entry.Version, SHA256: sha, FilesSHA256: files}
	if entry.License.Weights != nil {
		model.License = *entry.License.Weights
	}
	run.manifest.Models[id] = modelRecord{Model: model, SourceURLs: entry.SourceURLs, LicenseCode: entry.License.Code,
		NonCommercial: strings.Contains(strings.ToUpper(model.License), "-NC")}
}

func hashes(weights map[string]models.Weight) map[string]string {
	hashes := make(map[string]string, len(weights))
	for name, weight := range weights {
		hashes[name] = weight.SHA256
	}
	return hashes
}

func (run *run) writeJSON(name string, value any) error {
	data, err := json.MarshalIndent(value, "", " ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", name, err)
	}
	target := filepath.Join(run.out, name)
	temp, err := os.CreateTemp(filepath.Dir(target), "."+filepath.Base(target)+"-*.part")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, writeErr := temp.Write(data)
	if err := errors.Join(writeErr, temp.Close()); err != nil {
		return err
	}
	return os.Rename(temp.Name(), target)
}

func (run *run) writeNotes(name string, notes []transcription.Note) error {
	saved := make([]transcription.Note, len(notes))
	for index, note := range notes {
		note.Onset = pyfmt.Round(note.Onset, 4)
		note.Offset = pyfmt.Round(note.Offset, 4)
		note.Confidence = pyfmt.Round(note.Confidence, 4)
		if note.Flags == nil {
			note.Flags = []string{}
		}
		if note.Sources == nil {
			note.Sources = []string{}
		}
		saved[index] = note
	}
	return run.writeJSON(filepath.Join("notes", name+".json"), saved)
}

var illegalFilename = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]+`)

func safeName(title string) string {
	name := strings.Trim(illegalFilename.ReplaceAllString(title, "_"), " .")
	if name == "" {
		return "song"
	}
	if !filepath.IsLocal(name) {
		return "_" + name
	}
	return name
}

func audioTitle(source string) string {
	return strings.TrimSuffix(filepath.Base(source), filepath.Ext(source))
}
