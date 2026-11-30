package pipeline

import (
	"context"
	"os"
	"path/filepath"

	"bandscribe/internal/audio"
	"bandscribe/internal/audiocpp"
	"bandscribe/internal/dsp"
	"bandscribe/internal/infer"
	"bandscribe/internal/models"
	"gopkg.in/yaml.v3"
)

const Version = "0.1.0"

func AppRoot() string {
	if executable, err := os.Executable(); err == nil {
		dir := filepath.Dir(executable)
		if firstPath("", filepath.Join(dir, "models", "registry.yaml")) != "" {
			return dir
		}
	}
	for _, dir := range []string{".", ".."} {
		if firstPath("", filepath.Join(dir, "bandscribe", "models", "registry.yaml")) != "" {
			return dir
		}
	}
	return "."
}

type Runtime struct {
	root           string
	assets, ffmpeg string
	registry       *models.Registry
	dsp            *dsp.Runtime
	onnx           *infer.Runtime
	audioCPP       *audiocpp.Runtime
	busy           chan struct{}
}

func Open(ctx context.Context, root string) (*Runtime, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	assets := firstPath("", filepath.Join(root, "models"), filepath.Join(root, "bandscribe", "models"))
	registry, err := models.ReadRegistry(filepath.Join(assets, "registry.yaml"), os.Getenv("BANDSCRIBE_MODEL_CACHE"))
	if err != nil {
		return nil, err
	}
	cpp, err := audiocpp.Open(ctx, filepath.Join(root, "audiocpp"), filepath.Join(root, ".cache", "audiocpp-runtime"))
	if err != nil {
		return nil, err
	}
	signal, err := dsp.Open(firstPath("BANDSCRIBE_BSDSP", filepath.Join(root, "bsdsp.dll"),
		filepath.Join(root, "bin", "bsdsp.dll")))
	if err != nil {
		return nil, err
	}
	onnx, err := infer.Open(firstPath("BANDSCRIBE_BSINFER", filepath.Join(root, "bsinfer.dll"),
		filepath.Join(root, "bin", "bsinfer.dll")))
	if err != nil {
		signal.Close()
		return nil, err
	}
	return &Runtime{root: root, assets: assets, registry: registry, dsp: signal, onnx: onnx, audioCPP: cpp,
		ffmpeg: firstPath("BANDSCRIBE_FFMPEG", filepath.Join(root, "ffmpeg", "ffmpeg.exe")),
		busy:   make(chan struct{}, 1)}, nil
}

func firstPath(env string, paths ...string) string {
	if env != "" {
		if path := os.Getenv(env); path != "" {
			return path
		}
	}
	for _, path := range paths {
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return ""
}

func (rt *Runtime) Close() {
	rt.onnx.Close()
	rt.dsp.Close()
}

func (rt *Runtime) Config(profile string) (Config, error) {
	return LoadConfig(filepath.Join(rt.assets, "defaults.yaml"), profile)
}

func (rt *Runtime) Devices() []audiocpp.Device {
	return rt.audioCPP.Devices
}

func (rt *Runtime) ModelEntries() map[string]models.Entry {
	return rt.registry.Models
}

func (rt *Runtime) RawDefaults() (map[string]any, error) {
	data, err := os.ReadFile(filepath.Join(rt.assets, "defaults.yaml"))
	if err != nil {
		return nil, err
	}
	var defaults map[string]any
	err = yaml.Unmarshal(data, &defaults)
	return defaults, err
}

func (rt *Runtime) Decode(ctx context.Context, path string, normalize bool) (audio.Input, error) {
	return audio.Load(ctx, path, normalize, func(input []float32, channels, from, to int) ([]float32, error) {
		return rt.dsp.Resample(input, channels, from, to, dsp.ResampleVHQ)
	}, rt.ffmpeg)
}
