package audiocpp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"bandscribe/internal/audio"
	"bandscribe/internal/transcription"
)

const MuScriptor = "muscriptor_medium"

type TranscriptionJob struct {
	Audio  audio.Samples
	Family string
}

type muscriptorRequest struct {
	ID      string            `json:"id"`
	Audio   string            `json:"audio"`
	Options map[string]string `json:"options"`
}

type muscriptorEvent struct {
	Type       string  `json:"type"`
	Index      int     `json:"index"`
	StartIndex *int    `json:"start_event_index"`
	Instrument string  `json:"instrument"`
	Pitch      int     `json:"pitch"`
	Start      float64 `json:"start_time"`
	End        float64 `json:"end_time"`
}

var muscriptorGroups = map[string]string{
	"guitar": "acoustic_guitar,clean_electric_guitar,distorted_electric_guitar",
	"bass":   "acoustic_bass,electric_bass",
	"piano":  "acoustic_piano,electric_piano",
	"vocals": "voice",
	"drums":  "drums",
}

func (rt *Runtime) TranscribeMuScriptor(ctx context.Context, modelDir, log string, jobs []TranscriptionJob, progress func(int)) ([][]transcription.Note, map[string]string, error) {
	if len(jobs) == 0 {
		return nil, nil, nil
	}
	dir, err := os.MkdirTemp("", "bandscribe-mus-")
	if err != nil {
		return nil, nil, err
	}
	defer os.RemoveAll(dir)
	requests := make([]muscriptorRequest, len(jobs))
	outputs := make([]string, len(jobs))
	for index, job := range jobs {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		id := fmt.Sprintf("job%d", index)
		options := map[string]string{"output_format": "json"}
		if groups := muscriptorGroups[job.Family]; groups != "" {
			options["instruments"] = groups
		}
		requests[index] = muscriptorRequest{ID: id, Audio: id + ".wav", Options: options}
		mono := audio.Samples{Rate: job.Audio.Rate, Channels: 1, Data: job.Audio.Mono()}
		if err := mono.WriteWAV(filepath.Join(dir, requests[index].Audio), true); err != nil {
			return nil, nil, err
		}
		outputs[index] = filepath.Join(dir, "notes_"+id+".json")
	}
	data, err := json.Marshal(struct {
		Requests []muscriptorRequest `json:"requests"`
	}{requests})
	if err != nil {
		return nil, nil, err
	}
	sequence := filepath.Join(dir, "requests.json")
	if err := os.WriteFile(sequence, data, 0o600); err != nil {
		return nil, nil, err
	}
	metrics, err := rt.Run(ctx, Request{
		Task: "midi", Family: "muscriptor", Model: modelDir, Log: log,
		Watch: outputs, Progress: progress,
		Args: []string{"--request-sequence", sequence, "--text-out", filepath.Join(dir, "notes.json")},
	})
	if err != nil {
		return nil, nil, err
	}
	notes := make([][]transcription.Note, len(jobs))
	for index, path := range outputs {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		notes[index], err = readMuScriptorNotes(path, jobs[index].Family)
		if err != nil {
			return nil, nil, err
		}
	}
	return notes, metrics, nil
}

func readMuScriptorNotes(path, family string) ([]transcription.Note, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var events []muscriptorEvent
	if err := json.Unmarshal(data, &events); err != nil {
		return nil, fmt.Errorf("decode MuScriptor events: %w", err)
	}
	starts := make(map[int]muscriptorEvent)
	for _, event := range events {
		if event.Type == "start" {
			starts[event.Index] = event
		}
	}
	notes := []transcription.Note{}
	for _, event := range events {
		if event.Type != "end" || event.StartIndex == nil {
			continue
		}
		start, ok := starts[*event.StartIndex]
		if !ok {
			continue
		}
		instrument := muscriptorFamily(start.Instrument)
		if family != "mix" && family != "other" && family != instrument {
			continue
		}
		onset, offset := start.Start, max(event.End, start.Start)
		if instrument == "drums" {
			offset = onset + 0.05
		} else {
			onset = max(0, onset-0.03)
			offset = max(onset, offset-0.03)
		}
		notes = append(notes, transcription.Note{
			Onset: onset, Offset: offset, Pitch: start.Pitch, Velocity: 80, Confidence: 1,
			Sources: []string{MuScriptor}, Instrument: instrument, Flags: []string{"mus:" + start.Instrument},
		})
	}
	transcription.Sort(notes)
	return notes, nil
}

func muscriptorFamily(group string) string {
	switch group {
	case "acoustic_guitar", "clean_electric_guitar", "distorted_electric_guitar":
		return "guitar"
	case "acoustic_bass", "electric_bass":
		return "bass"
	case "acoustic_piano", "electric_piano":
		return "piano"
	case "voice":
		return "vocals"
	case "drums":
		return "drums"
	default:
		return "other"
	}
}
