package pipeline

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"bandscribe/internal/audio"
	"bandscribe/internal/audiocpp"
	"bandscribe/internal/dsp"
	"bandscribe/internal/infer"
	"bandscribe/internal/models"
	"gopkg.in/yaml.v3"
)

const Version = "0.5.0"

var DesktopProfiles = [...]string{"lightweight", "balanced", "quality"}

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
	cpp.SetCUBLASCache(filepath.Join(registry.Cache, cublasID))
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

// FFmpeg is the bundled ffmpeg.exe (or BANDSCRIBE_FFMPEG), "" when missing.
func (rt *Runtime) FFmpeg() string { return rt.ffmpeg }

func (rt *Runtime) Close() {
	rt.onnx.Close()
	rt.dsp.Close()
}

// Config is the profile's defaults with the user's saved instrument settings applied.
func (rt *Runtime) Config(profile string) (Config, error) {
	config, err := LoadConfig(filepath.Join(rt.assets, "defaults.yaml"), profile)
	if err != nil {
		return config, err
	}
	return config.withSavedInstrumentSettings()
}

func (rt *Runtime) DefaultProfile() string {
	if rt.ModelDevice().Backend == "cuda" {
		return "balanced"
	}
	return "lightweight"
}

func (rt *Runtime) ModelDevice() audiocpp.Device {
	return rt.audioCPP.PreferredDevice()
}

func (rt *Runtime) Devices() []audiocpp.Device {
	return rt.audioCPP.Devices()
}

func (rt *Runtime) ModelEntries() map[string]models.Entry {
	return rt.registry.Models
}

type SetupModel struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Bytes         int64  `json:"bytes"`
	DownloadBytes int64  `json:"download_bytes"`
	Receiving     int64  `json:"receiving"` // bytes of the file downloading now
	Cached        bool   `json:"cached"`
	Gated         bool   `json:"gated"`
}

func (rt *Runtime) ModelCache() string {
	return rt.registry.Cache
}

func (rt *Runtime) SetupModels(profile string) ([]SetupModel, error) {
	cfg, err := rt.Config(profile)
	if err != nil {
		return nil, err
	}
	ids := []string{cfg.BeatModel, cfg.Primary}
	if cfg.Secondary != nil {
		ids = append(ids, *cfg.Secondary)
	}
	ids = append(ids, cfg.PitchedBackends...)
	ids = append(ids, cfg.DrumBackends...)
	if cfg.MixVote != nil {
		ids = append(ids, *cfg.MixVote)
	}
	var result []SetupModel
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		entry, exists := rt.registry.Models[id]
		if !exists || len(entry.Files) == 0 {
			return nil, fmt.Errorf("missing model files for %q", id)
		}
		model := SetupModel{ID: id, Name: entry.Name, Gated: entry.Gated, Cached: true}
		for _, file := range entry.Files {
			model.Bytes += file.Size
			info, err := os.Stat(filepath.Join(rt.registry.Cache, id, file.Name))
			if err != nil || !info.Mode().IsRegular() || (file.Size > 0 && info.Size() != file.Size) {
				model.Cached = false
				model.DownloadBytes += file.Size
			}
		}
		model.Receiving = models.Receiving(id)
		result = append(result, model)
	}
	if rt.audioCPP.HasCUDA() {
		model := SetupModel{ID: cublasID, Name: "NVIDIA cuBLAS " + audiocpp.CUBLASVersion,
			Bytes: audiocpp.CUBLASBytes, Cached: rt.audioCPP.CUBLASDir() != "", Receiving: audiocpp.CUBLASReceiving()}
		if !model.Cached {
			model.DownloadBytes = model.Bytes
		}
		result = append(result, model)
	}
	return result, nil
}

// cublasID names the cuBLAS download in the model setup list and the model cache;
// the API adds "(GPU acceleration)" to its name in the request's language.
const cublasID = "cuda_cublas"

// CUBLASID is cublasID for the API.
const CUBLASID = cublasID

func (rt *Runtime) PrepareSetupModel(ctx context.Context, id string) error {
	select {
	case rt.busy <- struct{}{}:
		defer func() { <-rt.busy }()
	case <-ctx.Done():
		return ctx.Err()
	}
	var err error
	switch id {
	case "beat_this":
		_, _, err = rt.registry.PrepareBeatThis(ctx, rt.assets)
	case "bs_roformer_sw", "mvsep_mega53":
		_, _, err = rt.registry.PrepareRoformer(ctx, rt.assets, id)
	case "subroformer":
		_, _, _, err = rt.registry.PrepareSubRoformer(ctx, rt.assets)
	case "scnet_xl_ihf":
		_, _, err = rt.registry.PrepareSCNet(ctx, rt.assets)
	case "htdemucs_6s":
		_, _, err = rt.registry.PrepareHTDemucs(ctx, rt.assets)
	case cublasID:
		err = rt.audioCPP.EnsureCUBLAS(ctx)
	default:
		_, err = rt.registry.Ensure(ctx, id)
	}
	return err
}

// TryIdle holds the runtime while nothing else runs on it, or returns ErrBusy.
func (rt *Runtime) TryIdle() (release func(), err error) {
	select {
	case rt.busy <- struct{}{}:
		return func() { <-rt.busy }, nil
	default:
		return nil, ErrBusy
	}
}

// RemoveSetupModel deletes a downloaded model, prepared files included; the
// models page can download it again.
func (rt *Runtime) RemoveSetupModel(id string) error {
	if _, known := rt.registry.Models[id]; !known && id != cublasID {
		return fmt.Errorf("unknown model %q", id)
	}
	release, err := rt.TryIdle()
	if err != nil {
		return err
	}
	defer release()
	return os.RemoveAll(filepath.Join(rt.registry.Cache, id))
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
