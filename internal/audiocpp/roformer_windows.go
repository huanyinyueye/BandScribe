package audiocpp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"bandscribe/internal/audio"
)

type Separation struct {
	Stems     map[string]audio.Samples
	ChunkSize int
	Metrics   map[string]string
}

func (rt *Runtime) SeparateRoformer(ctx context.Context, mix audio.Samples, modelDir, log string) (Separation, error) {
	if mix.Rate != audio.Rate || mix.Channels != 2 || mix.Frames() == 0 {
		return Separation{}, fmt.Errorf("BS-RoFormer expects nonempty stereo audio at %d Hz", audio.Rate)
	}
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
	if len(config.Instruments) == 0 || config.ChunkSize <= 0 {
		return Separation{}, fmt.Errorf("invalid BS-RoFormer model config")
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
	outputs := make([]string, len(config.Instruments))
	for index, name := range config.Instruments {
		if !filepath.IsLocal(name) || filepath.Base(name) != name {
			return Separation{}, fmt.Errorf("invalid stem name %q", name)
		}
		outputs[index] = filepath.Join(dir, name+".wav")
	}
	metrics, err := rt.Run(ctx, Request{
		Task: "sep", Family: "bs_roformer", Model: modelDir, Log: log, Watch: outputs,
		Args: []string{"--audio", input, "--out-dir", dir, "--out-format", "float32"},
	})
	if err != nil {
		return Separation{}, err
	}
	stems := make(map[string]audio.Samples, len(config.Instruments))
	for index, name := range config.Instruments {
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
	return Separation{Stems: stems, ChunkSize: config.ChunkSize, Metrics: metrics}, nil
}
