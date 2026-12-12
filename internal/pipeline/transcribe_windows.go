package pipeline

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"bandscribe/internal/audio"
	"bandscribe/internal/audiocpp"
	"bandscribe/internal/dsp"
	"bandscribe/internal/infer"
	"bandscribe/internal/models"
	"bandscribe/internal/symbolic"
	"bandscribe/internal/transcription"
)

// transcribe runs every backend on the stems. guitarParts, when not empty, holds the left and right
// parts of the guitar stem (run.guitarParts): each is transcribed on its own and its notes carry
// Part 1 or 2.
func (run *run) transcribe(mix audio.Samples, stems map[string]audio.Samples, activity map[string]transcription.Activity,
	guitarParts []audio.Samples) (symbolic.Input, error) {
	cfg := run.config
	input := symbolic.Input{
		Raw:           map[string]map[string][]transcription.Note{},
		PitchRejected: map[string][]transcription.Note{},
		Pitched:       []string{},
	}
	for _, family := range cfg.Instruments {
		if !activity[family].Present || cfg.StemOverrides[family] == "absent" {
			continue
		}
		if family == "drums" {
			input.Drums = true
		} else {
			input.Pitched = append(input.Pitched, family)
		}
	}
	backends := slices.Clone(cfg.PitchedBackends)
	if input.Drums {
		backends = append(backends, cfg.DrumBackends...)
	}
	if cfg.MixVote != nil {
		backends = append(backends, *cfg.MixVote)
	}
	seen := map[string]bool{}
	backends = slices.DeleteFunc(backends, func(id string) bool {
		duplicate := seen[id]
		seen[id] = true
		return duplicate
	})
	// MuScriptor takes about 95% of this stage on an RTX 4070 (2026-12-01,
	// a 4:33 song: 385 s against a few seconds for the ONNX models), so an
	// equal share per backend left the progress bar still for minutes.
	cost := func(id string) float64 {
		if id == audiocpp.MuScriptor {
			return 20
		}
		return 1
	}
	var total, before float64
	for _, id := range backends {
		total += cost(id)
	}
	jobsFor := func(id string) []audiocpp.TranscriptionJob {
		jobs := []audiocpp.TranscriptionJob{}
		if slices.Contains(cfg.PitchedBackends, id) {
			for _, family := range input.Pitched {
				if family == "guitar" && len(guitarParts) > 0 {
					for _, part := range guitarParts {
						jobs = append(jobs, audiocpp.TranscriptionJob{Audio: part, Family: family})
					}
					continue
				}
				jobs = append(jobs, audiocpp.TranscriptionJob{Audio: stems[family], Family: family})
			}
		}
		if input.Drums && slices.Contains(cfg.DrumBackends, id) {
			jobs = append(jobs, audiocpp.TranscriptionJob{Audio: stems["drums"], Family: "drums"})
		}
		if cfg.MixVote != nil && id == *cfg.MixVote {
			jobs = append(jobs, audiocpp.TranscriptionJob{Audio: mix, Family: "mix"})
		}
		return jobs
	}
	ahead, wait := run.inferONNXAhead(backends, jobsFor)
	defer wait()
	for _, id := range backends {
		share := cost(id) / total
		start := before
		before += share
		if err := run.ctx.Err(); err != nil {
			return input, err
		}
		jobs := jobsFor(id)
		if len(jobs) == 0 {
			continue
		}
		progress := func(fraction float64, message string) {
			run.report(start+fraction*share, message)
		}
		progress(0, "transcribing with "+id)
		started := time.Now()
		var results [][]transcription.Note
		var rejected [][]transcription.Note
		var last map[string]any
		var err error
		if result, ok := ahead[id]; ok {
			outcome := <-result
			results, last, err = outcome.notes, outcome.last, outcome.err
			if err == nil {
				run.model(id, outcome.sha, nil)
			}
		} else {
			results, rejected, last, err = run.transcribeBackend(id, jobs, progress)
		}
		if err != nil {
			if run.ctx.Err() != nil {
				return input, run.ctx.Err()
			}
			run.manifest.Unavailable[id] = err.Error()
			message, _, _ := strings.Cut(err.Error(), "\n")
			run.warn(fmt.Sprintf("%s is unavailable and was skipped: %s", id, message))
			continue
		}
		raw := make(map[string][]transcription.Note, len(jobs))
		counts := make(map[string]int, len(jobs))
		part := 0
		for job, notes := range results {
			family := jobs[job].Family
			prefix := "raw_" + id + "_" + family
			if family == "guitar" && len(guitarParts) > 0 {
				part++
				prefix += fmt.Sprintf("_part%d", part)
				for index := range notes {
					notes[index].Part = part
				}
				if job < len(rejected) {
					for index := range rejected[job] {
						rejected[job][index].Part = part
					}
				}
			}
			if family == "mix" {
				prefix = "mix_" + id
				input.MixNotes = append([]transcription.Note{}, notes...)
			} else {
				raw[family] = append(raw[family], notes...)
				counts[family] += len(notes)
				if job < len(rejected) && len(rejected[job]) > 0 {
					input.PitchRejected[family] = append(input.PitchRejected[family], rejected[job]...)
				}
			}
			if err := run.writeNotes(prefix, notes); err != nil {
				return input, err
			}
		}
		input.Raw[id] = raw
		run.manifest.Transcription[id] = map[string]any{"seconds": elapsed(started), "last_run": last, "notes": counts}
	}
	return input, nil
}

func (run *run) transcribeBackend(id string, jobs []audiocpp.TranscriptionJob, progress func(float64, string)) ([][]transcription.Note, [][]transcription.Note, map[string]any, error) {
	weights, err := run.ensureReporting(id, progress)
	if err != nil {
		return nil, nil, nil, err
	}
	if id == audiocpp.MuScriptor {
		weight := weights["model.safetensors"]
		notes, rejected, last, err := run.transcribeMuScriptor(filepath.Dir(weight.Path), jobs, progress)
		if err != nil {
			return nil, nil, nil, err
		}
		// Keep the voted, octave-filtered raw files used by existing projects
		// and apply the same preprocessing when retranscribing a region.
		for index, job := range jobs {
			if slices.Contains(run.config.PowerChordFamilies, job.Family) {
				var dropped []transcription.Note
				notes[index], dropped = symbolic.DropPowerChordOctaves(notes[index])
				if err := run.writeNotes("dropped_power_chord_octave_"+job.Family, dropped); err != nil {
					return nil, nil, nil, err
				}
			}
		}
		run.model(id, weight.SHA256, hashes(weights))
		return notes, rejected, last, nil
	}

	results, last, sha, err := run.inferONNX(id, weights, jobs, progress)
	if err != nil {
		return nil, nil, nil, err
	}
	run.model(id, sha, nil)
	return results, nil, last, nil
}

type onnxOutcome struct {
	notes [][]transcription.Note
	last  map[string]any
	sha   string
	err   error
}

// inferONNXAhead starts the CPU (ONNX) transcribers while MuScriptor runs on the GPU, one after
// another in the background, so they cost no wall time. The caller takes each result in the usual
// backend order and does the manifest and file writes itself, so the output is the same as running
// them in turn. On the CPU MuScriptor already uses every core, so nothing starts early.
func (run *run) inferONNXAhead(backends []string, jobsFor func(string) []audiocpp.TranscriptionJob) (map[string]chan onnxOutcome, func()) {
	ahead := map[string]chan onnxOutcome{}
	if !slices.Contains(backends, audiocpp.MuScriptor) || run.audioCPP.PreferredDevice().Backend != "cuda" {
		return ahead, func() {}
	}
	var order []string
	for _, id := range backends {
		if id == "adtof" && len(jobsFor(id)) > 0 {
			ahead[id] = make(chan onnxOutcome, 1)
			order = append(order, id)
		}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		quiet := func(float64, string) {}
		for _, id := range order {
			var outcome onnxOutcome
			weights, err := run.registry.Ensure(run.ctx, id)
			if err == nil {
				outcome.notes, outcome.last, outcome.sha, err = run.inferONNX(id, weights, jobsFor(id), quiet)
			}
			outcome.err = err
			ahead[id] <- outcome
		}
	}()
	return ahead, func() { <-done }
}

func (run *run) inferONNX(id string, weights map[string]models.Weight, jobs []audiocpp.TranscriptionJob,
	progress func(float64, string)) ([][]transcription.Note, map[string]any, string, error) {
	var weight models.Weight
	directML := false
	switch id {
	case "dettato":
		weight = weights["transcriber.onnx"]
		directML = true
	case "adtof":
		weight = weights["adtof_frame_rnn.onnx"]
	default:
		return nil, nil, "", fmt.Errorf("unsupported transcriber %q", id)
	}
	session, err := run.onnx.Session(weight.Path, directML)
	if err != nil && directML {
		directML = false
		session, err = run.onnx.Session(weight.Path, false)
	}
	if err != nil {
		return nil, nil, "", err
	}
	defer session.Close()
	results := make([][]transcription.Note, len(jobs))
	started := time.Now()
	for index, job := range jobs {
		progress(float64(index)/float64(len(jobs)), id+": "+job.Family)
		mono := job.Audio.Mono()
		if id == "dettato" {
			samples, err := run.dsp.Resample(mono, 1, job.Audio.Rate, infer.DettatoSampleRate, dsp.ResampleHQ)
			if err != nil {
				return nil, nil, "", err
			}
			results[index], err = session.Dettato(run.ctx, samples, job.Family, 0.5)
			if err != nil {
				return nil, nil, "", err
			}
		} else {
			results[index], err = session.ADTOF(run.ctx, mono)
			if err != nil {
				return nil, nil, "", err
			}
		}
	}
	device := "cpu (onnxruntime)"
	if directML {
		device = "directml (onnxruntime)"
	}
	return results, map[string]any{"device": device, "peak_vram_gb": 0, "oom_retries": 0, "seconds": elapsed(started)}, weight.SHA256, nil
}

func (run *run) transcribeMuScriptor(dir string, jobs []audiocpp.TranscriptionJob, progress func(float64, string)) ([][]transcription.Note, [][]transcription.Note, map[string]any, error) {
	ensemble := run.config.PitchEnsemble
	type shiftedJob struct{ original, shift int }
	shifted := []shiftedJob{}
	all := slices.Clone(jobs)
	for index, job := range jobs {
		if !slices.Contains(ensemble.Families, job.Family) {
			continue
		}
		for _, semitones := range ensemble.Shifts {
			shifted = append(shifted, shiftedJob{index, semitones})
		}
	}
	// Each shift of each channel is independent (about 3 s for a 5-minute stem), so they run together.
	signals := make([]audio.Samples, len(shifted))
	errs := make([]error, len(shifted))
	var group sync.WaitGroup
	for index, job := range shifted {
		group.Go(func() { signals[index], errs[index] = run.shift(jobs[job.original].Audio, job.shift) })
	}
	group.Wait()
	if err := errors.Join(errs...); err != nil {
		return nil, nil, nil, err
	}
	for index, job := range shifted {
		all = append(all, audiocpp.TranscriptionJob{Audio: signals[index], Family: jobs[job.original].Family})
	}
	started := time.Now()
	notes, metrics, err := run.audioCPP.TranscribeMuScriptor(run.ctx, dir,
		filepath.Join(run.out, "logs", audiocpp.MuScriptor+".log"), all, func(done int) {
			progress(float64(done)/float64(len(all)), "transcribing with MuScriptor")
		})
	if err != nil {
		return nil, nil, nil, err
	}
	runs := make([][]transcription.PitchRun, len(jobs))
	for index, job := range shifted {
		family := jobs[job.original].Family
		unshifted := transcription.Unshift(notes[len(jobs)+index], job.shift)
		if err := run.writeNotes(fmt.Sprintf("raw_%s_%s_shift%+d", audiocpp.MuScriptor, family, job.shift), unshifted); err != nil {
			return nil, nil, nil, err
		}
		runs[job.original] = append(runs[job.original], transcription.PitchRun{Shift: job.shift, Notes: unshifted})
	}
	rejected := make([][]transcription.Note, len(jobs))
	for index := range jobs {
		if len(runs[index]) != 0 {
			inputs := append([]transcription.PitchRun{{Notes: notes[index]}}, runs[index]...)
			notes[index], rejected[index] = transcription.VotePitchRunsWithRejected(inputs, ensemble.MinVotes, 0.04)
		}
	}
	last := map[string]any{"device": metrics["backend"] + " (audio.cpp)", "seconds": elapsed(started),
		"peak_vram_gb": 0, "oom_retries": 0, "jobs": len(all), "includes_model_load": true}
	return notes[:len(jobs)], rejected, last, nil
}

func (run *run) shift(samples audio.Samples, semitones int) (audio.Samples, error) {
	output := audio.Samples{Rate: samples.Rate, Channels: samples.Channels, Data: make([]float32, len(samples.Data))}
	errs := make([]error, samples.Channels)
	var group sync.WaitGroup
	for index := range samples.Channels {
		group.Go(func() {
			if errs[index] = run.ctx.Err(); errs[index] != nil {
				return
			}
			channel := make([]float32, samples.Frames())
			for frame := range channel {
				channel[frame] = samples.Data[frame*samples.Channels+index]
			}
			shifted, err := run.dsp.PitchShift(channel, samples.Rate, semitones)
			if errs[index] = err; err != nil {
				return
			}
			for frame, value := range shifted {
				output.Data[frame*samples.Channels+index] = value
			}
		})
	}
	group.Wait()
	if err := errors.Join(errs...); err != nil {
		return audio.Samples{}, err
	}
	return output, nil
}

// ensureReporting prepares the weights of model id; while its largest file
// downloads (a gated model the first run could not fetch ahead), it reports
// "downloading <id> <received>/<total>" bytes every half second.
func (run *run) ensureReporting(id string, progress func(float64, string)) (map[string]models.Weight, error) {
	var total int64
	for _, file := range run.registry.Models[id].Files {
		total = max(total, file.Size)
	}
	done := make(chan struct{})
	defer close(done)
	if total > 0 {
		go func() {
			ticker := time.NewTicker(500 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-done:
					return
				case <-ticker.C:
					if received := models.Receiving(id); received > 0 {
						progress(0, fmt.Sprintf("downloading %s %d/%d", id, received, total))
					}
				}
			}
		}()
	}
	return run.registry.Ensure(run.ctx, id)
}
