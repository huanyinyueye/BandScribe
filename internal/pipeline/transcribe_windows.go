package pipeline

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"bandscribe/internal/audio"
	"bandscribe/internal/audiocpp"
	"bandscribe/internal/dsp"
	"bandscribe/internal/models"
	"bandscribe/internal/symbolic"
	"bandscribe/internal/transcription"
)

func (run *run) transcribe(mix audio.Samples, stems map[string]audio.Samples, activity map[string]transcription.Activity) (symbolic.Input, error) {
	cfg := run.config
	input := symbolic.Input{Raw: map[string]map[string][]transcription.Note{}, Pitched: []string{}}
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
	for _, id := range backends {
		share := cost(id) / total
		start := before
		before += share
		if err := run.ctx.Err(); err != nil {
			return input, err
		}
		jobs := []audiocpp.TranscriptionJob{}
		if slices.Contains(cfg.PitchedBackends, id) {
			for _, family := range input.Pitched {
				jobs = append(jobs, audiocpp.TranscriptionJob{Audio: stems[family], Family: family})
			}
		}
		if input.Drums && slices.Contains(cfg.DrumBackends, id) {
			jobs = append(jobs, audiocpp.TranscriptionJob{Audio: stems["drums"], Family: "drums"})
		}
		if cfg.MixVote != nil && id == *cfg.MixVote {
			jobs = append(jobs, audiocpp.TranscriptionJob{Audio: mix, Family: "mix"})
		}
		if len(jobs) == 0 {
			continue
		}
		progress := func(fraction float64, message string) {
			run.report(start+fraction*share, message)
		}
		progress(0, "transcribing with "+id)
		started := time.Now()
		results, last, err := run.transcribeBackend(id, jobs, progress)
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
		for job, notes := range results {
			family := jobs[job].Family
			prefix := "raw_" + id + "_" + family
			if family == "mix" {
				prefix = "mix_" + id
				input.MixNotes = append([]transcription.Note{}, notes...)
			} else {
				raw[family], counts[family] = notes, len(notes)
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

func (run *run) transcribeBackend(id string, jobs []audiocpp.TranscriptionJob, progress func(float64, string)) ([][]transcription.Note, map[string]any, error) {
	weights, err := run.ensureReporting(id, progress)
	if err != nil {
		return nil, nil, err
	}
	if id == audiocpp.MuScriptor {
		weight := weights["model.safetensors"]
		notes, last, err := run.transcribeMuScriptor(filepath.Dir(weight.Path), jobs, progress)
		if err == nil {
			run.model(id, weight.SHA256, hashes(weights))
		}
		return notes, last, err
	}

	var weight models.Weight
	switch id {
	case "basic_pitch":
		weight = weights["nmp.onnx"]
	case "adtof":
		weight = weights["adtof_frame_rnn.onnx"]
	default:
		return nil, nil, fmt.Errorf("unsupported transcriber %q", id)
	}
	session, err := run.onnx.Session(weight.Path, false)
	if err != nil {
		return nil, nil, err
	}
	defer session.Close()
	results := make([][]transcription.Note, len(jobs))
	started := time.Now()
	for index, job := range jobs {
		progress(float64(index)/float64(len(jobs)), id+": "+job.Family)
		mono := job.Audio.Mono()
		if id == "basic_pitch" {
			const rate = 22050
			samples, err := run.dsp.Resample(mono, 1, job.Audio.Rate, rate, dsp.ResampleHQ)
			if err != nil {
				return nil, nil, err
			}
			length := int((int64(len(mono))*rate + int64(job.Audio.Rate) - 1) / int64(job.Audio.Rate))
			results[index], err = session.BasicPitch(run.ctx, samples, length, job.Family)
			if err != nil {
				return nil, nil, err
			}
		} else {
			results[index], err = session.ADTOF(run.ctx, mono)
			if err != nil {
				return nil, nil, err
			}
		}
	}
	run.model(id, weight.SHA256, nil)
	return results, map[string]any{"device": "cpu (onnxruntime)", "peak_vram_gb": 0, "oom_retries": 0, "seconds": elapsed(started)}, nil
}

func (run *run) transcribeMuScriptor(dir string, jobs []audiocpp.TranscriptionJob, progress func(float64, string)) ([][]transcription.Note, map[string]any, error) {
	ensemble := run.config.PitchEnsemble
	type shiftedJob struct{ original, shift int }
	shifted := []shiftedJob{}
	all := slices.Clone(jobs)
	for index, job := range jobs {
		if !slices.Contains(ensemble.Families, job.Family) {
			continue
		}
		for _, semitones := range ensemble.Shifts {
			signal, err := run.shift(job.Audio, semitones)
			if err != nil {
				return nil, nil, err
			}
			shifted = append(shifted, shiftedJob{index, semitones})
			all = append(all, audiocpp.TranscriptionJob{Audio: signal, Family: job.Family})
		}
	}
	started := time.Now()
	notes, metrics, err := run.audioCPP.TranscribeMuScriptor(run.ctx, dir,
		filepath.Join(run.out, "logs", audiocpp.MuScriptor+".log"), all, func(done int) {
			progress(float64(done)/float64(len(all)), "transcribing with MuScriptor")
		})
	if err != nil {
		return nil, nil, err
	}
	runs := make([][]transcription.PitchRun, len(jobs))
	for index, job := range shifted {
		family := jobs[job.original].Family
		unshifted := transcription.Unshift(notes[len(jobs)+index], job.shift)
		if err := run.writeNotes(fmt.Sprintf("raw_%s_%s_shift%+d", audiocpp.MuScriptor, family, job.shift), unshifted); err != nil {
			return nil, nil, err
		}
		runs[job.original] = append(runs[job.original], transcription.PitchRun{Shift: job.shift, Notes: unshifted})
	}
	for index, job := range jobs {
		if len(runs[index]) != 0 {
			inputs := append([]transcription.PitchRun{{Notes: notes[index]}}, runs[index]...)
			notes[index] = transcription.VotePitchRuns(inputs, ensemble.MinVotes, 0.04)
		}
		if slices.Contains(run.config.PowerChordFamilies, job.Family) {
			var removed []transcription.Note
			notes[index], removed = transcription.DropRootOctaves(notes[index], 0.035)
			if err := run.writeNotes("dropped_power_chord_octave_"+job.Family, removed); err != nil {
				return nil, nil, err
			}
		}
	}
	last := map[string]any{"device": metrics["backend"] + " (audio.cpp)", "seconds": elapsed(started),
		"peak_vram_gb": 0, "oom_retries": 0, "jobs": len(all), "includes_model_load": true}
	return notes[:len(jobs)], last, nil
}

func (run *run) shift(samples audio.Samples, semitones int) (audio.Samples, error) {
	output := audio.Samples{Rate: samples.Rate, Channels: samples.Channels, Data: make([]float32, len(samples.Data))}
	channel := make([]float32, samples.Frames())
	for index := range samples.Channels {
		if err := run.ctx.Err(); err != nil {
			return audio.Samples{}, err
		}
		for frame := range channel {
			channel[frame] = samples.Data[frame*samples.Channels+index]
		}
		shifted, err := run.dsp.PitchShift(channel, samples.Rate, semitones)
		if err != nil {
			return audio.Samples{}, err
		}
		for frame, value := range shifted {
			output.Data[frame*samples.Channels+index] = value
		}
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
