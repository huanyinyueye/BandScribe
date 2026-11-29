package audiocpp

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"bandscribe/internal/audio"
)

type Separation struct {
	Stems        map[string]audio.Samples
	ChunkSize    int
	Metrics      map[string]string
	ShiftPadding int
}

func (rt *Runtime) SeparateRoformer(ctx context.Context, mix audio.Samples, modelDir, log string, families []string) (Separation, error) {
	data, err := os.ReadFile(filepath.Join(modelDir, "config.json"))
	if err != nil {
		return Separation{}, err
	}
	var config struct {
		Instruments []string `json:"instruments"`
		ChunkSize   int      `json:"chunk_size"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return Separation{}, err
	}
	config.Instruments = slices.DeleteFunc(config.Instruments, func(name string) bool {
		return !slices.Contains(families, name)
	})
	if len(config.Instruments) == 0 || config.ChunkSize <= 0 {
		return Separation{}, fmt.Errorf("invalid BS-RoFormer model config")
	}
	return rt.separate(ctx, mix, "bs_roformer", modelDir, log, config.Instruments, config.ChunkSize, nil)
}

func (rt *Runtime) SeparateHTDemucs(ctx context.Context, mix audio.Samples, modelDir, log string) (Separation, error) {
	instruments := []string{"drums", "bass", "other", "vocals", "guitar", "piano"}
	padding := rand.IntN(audio.Rate/2 + 1)
	result, err := rt.separate(ctx, mix, "htdemucs_6stems", modelDir, log, instruments, 343980,
		[]string{"--request-option", "shift_padding_frames=" + strconv.Itoa(padding)})
	result.ShiftPadding = padding
	return result, err
}

func (rt *Runtime) separate(ctx context.Context, mix audio.Samples, family, modelDir, log string, instruments []string, chunkSize int, options []string) (Separation, error) {
	if mix.Rate != audio.Rate || mix.Channels != 2 || mix.Frames() == 0 {
		return Separation{}, fmt.Errorf("%s expects nonempty stereo audio at %d Hz", family, audio.Rate)
	}
	dir, err := os.MkdirTemp("", "bandscribe-sep-")
	if err != nil {
		return Separation{}, err
	}
	defer os.RemoveAll(dir)
	input := filepath.Join(dir, "mix.wav")
	if err := mix.WriteWAV(input, true); err != nil {
		return Separation{}, err
	}
	outputs := make([]string, len(instruments))
	for index, name := range instruments {
		if !filepath.IsLocal(name) || filepath.Base(name) != name {
			return Separation{}, fmt.Errorf("invalid stem name %q", name)
		}
		outputs[index] = filepath.Join(dir, name+".wav")
	}
	metrics, err := rt.Run(ctx, Request{
		Task: "sep", Family: family, Model: modelDir, Log: log, Watch: outputs,
		Args: append([]string{"--audio", input, "--out-dir", dir, "--out-format", "float32"}, options...),
	})
	if err != nil {
		return Separation{}, err
	}
	stems := make(map[string]audio.Samples, len(instruments))
	for index, name := range instruments {
		if err := ctx.Err(); err != nil {
			return Separation{}, err
		}
		stem, err := audio.ReadWAV(outputs[index])
		if err != nil {
			return Separation{}, err
		}
		if stem.Rate != mix.Rate || stem.Frames() != mix.Frames() || stem.Channels != mix.Channels {
			return Separation{}, fmt.Errorf("audio.cpp returned a malformed %s stem", name)
		}
		stems[name] = stem
	}
	return Separation{Stems: stems, ChunkSize: chunkSize, Metrics: metrics}, nil
}
