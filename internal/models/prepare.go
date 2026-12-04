package models

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type copyPlan struct {
	SourceSHA256 string     `json:"source_sha256"`
	Target       string     `json:"target"`
	TargetSHA256 string     `json:"target_sha256"`
	Prefix       []byte     `json:"prefix"`
	Ranges       [][2]int64 `json:"ranges"`
}

func (registry *Registry) PrepareRoformer(ctx context.Context, assets, id string) (string, map[string]Weight, error) {
	checkpoint := "BS-Rofo-SW-Fixed.ckpt"
	if id == "mvsep_mega53" {
		checkpoint = "mvsep_mega_model_bs_roformer_53_stems_v1.ckpt"
	}
	weights, err := registry.Ensure(ctx, id)
	if err != nil {
		return "", nil, err
	}
	source := weights[checkpoint]
	dir := filepath.Join(filepath.Dir(source.Path), "go-audiocpp")
	spec := filepath.Join(assets, "audiocpp")
	if err := materialize(ctx, source, filepath.Join(spec, id+".copy.json"), dir); err != nil {
		return "", nil, fmt.Errorf("prepare %s tensors: %w", id, err)
	}
	if err := installAsset(ctx, filepath.Join(spec, id+".json"), filepath.Join(dir, "config.json")); err != nil {
		return "", nil, err
	}
	return dir, weights, nil
}

func (registry *Registry) PrepareHTDemucs(ctx context.Context, assets string) (string, map[string]Weight, error) {
	weights, err := registry.Ensure(ctx, "htdemucs_6s")
	if err != nil {
		return "", nil, err
	}
	source := weights["5c90dfd2-34c22ccb.th"]
	dir := filepath.Join(filepath.Dir(source.Path), "go-audiocpp")
	spec := filepath.Join(assets, "audiocpp")
	submodel := filepath.Join(dir, "5c90dfd2")
	if err := materialize(ctx, source, filepath.Join(spec, "htdemucs_6s.copy.json"), submodel); err != nil {
		return "", nil, fmt.Errorf("prepare HTDemucs tensors: %w", err)
	}
	if err := installAsset(ctx, filepath.Join(spec, "htdemucs_6s.json"), filepath.Join(submodel, "config.json")); err != nil {
		return "", nil, err
	}
	if err := installAsset(ctx, filepath.Join(spec, "htdemucs_6s.manifest.json"), filepath.Join(dir, "manifest.json")); err != nil {
		return "", nil, err
	}
	return dir, weights, nil
}

func (registry *Registry) PrepareBeatThis(ctx context.Context, assets string) (string, Weight, error) {
	weights, err := registry.Ensure(ctx, "beat_this")
	if err != nil {
		return "", Weight{}, err
	}
	source := weights["final0.ckpt"]
	dir := filepath.Join(filepath.Dir(source.Path), "go-onnx")
	spec := filepath.Join(assets, "onnx")
	if err := materialize(ctx, source, filepath.Join(spec, "beat_this_final0.copy.json"), dir); err != nil {
		return "", Weight{}, fmt.Errorf("prepare Beat This! tensors: %w", err)
	}
	const graph = "beat_this_final0.onnx"
	path := filepath.Join(dir, graph)
	if err := installAsset(ctx, filepath.Join(spec, graph), path); err != nil {
		return "", Weight{}, err
	}
	return path, source, nil
}

func (registry *Registry) PrepareSubRoformer(ctx context.Context, assets string) (string, string, map[string]Weight, error) {
	weights, err := registry.Ensure(ctx, "subroformer")
	if err != nil {
		return "", "", nil, err
	}
	source := weights["sub_roformer_base_4stem.ckpt"]
	dir := filepath.Join(filepath.Dir(source.Path), "go-onnx")
	spec := filepath.Join(assets, "onnx")
	if err := materialize(ctx, source, filepath.Join(spec, "subroformer_filters.copy.json"), dir); err != nil {
		return "", "", nil, fmt.Errorf("prepare SubRoformer filters: %w", err)
	}
	path, err := installONNX(ctx, source, spec, dir, "subroformer_masks")
	if err != nil {
		return "", "", nil, err
	}
	return path, filepath.Join(dir, "subroformer_filters.f16"), weights, nil
}

func (registry *Registry) PrepareSCNet(ctx context.Context, assets string) (string, map[string]Weight, error) {
	weights, err := registry.Ensure(ctx, "scnet_xl_ihf")
	if err != nil {
		return "", nil, err
	}
	source := weights["model_scnet_ep_36_sdr_10.0891.ckpt"]
	dir := filepath.Join(filepath.Dir(source.Path), "go-onnx")
	path, err := installONNX(ctx, source, filepath.Join(assets, "onnx"), dir, "scnet_xl")
	return path, weights, err
}

func installONNX(ctx context.Context, source Weight, spec, dir, name string) (string, error) {
	if err := materialize(ctx, source, filepath.Join(spec, name+".copy.json"), dir); err != nil {
		return "", fmt.Errorf("prepare %s tensors: %w", name, err)
	}
	graph := name + ".onnx"
	path := filepath.Join(dir, graph)
	return path, installAsset(ctx, filepath.Join(spec, graph), path)
}

func materialize(ctx context.Context, source Weight, planPath, dir string) error {
	data, err := os.ReadFile(planPath)
	if err != nil {
		return err
	}
	var plan copyPlan
	if err := json.Unmarshal(data, &plan); err != nil {
		return err
	}
	if source.SHA256 == "" || plan.SourceSHA256 != source.SHA256 {
		return fmt.Errorf("copy plan does not match the downloaded checkpoint")
	}
	if !filepath.IsLocal(plan.Target) || filepath.Base(plan.Target) != plan.Target || len(plan.Ranges) == 0 {
		return fmt.Errorf("invalid copy target or missing tensor ranges")
	}
	checkpoint, err := os.Open(source.Path)
	if err != nil {
		return err
	}
	defer checkpoint.Close()
	info, err := checkpoint.Stat()
	if err != nil {
		return err
	}
	var outputSize = int64(len(plan.Prefix))
	for _, segment := range plan.Ranges {
		offset, length := segment[0], segment[1]
		if offset < 0 || length < 0 || offset > info.Size() || length > info.Size()-offset {
			return fmt.Errorf("tensor range lies outside checkpoint")
		}
		outputSize += length
	}
	path := filepath.Join(dir, plan.Target)
	spec := File{SHA256: plan.TargetSHA256, Size: outputSize}
	return install(ctx, path, spec, func(output io.Writer) error {
		if _, err := output.Write(plan.Prefix); err != nil {
			return err
		}
		buffer := make([]byte, 1<<20)
		for _, segment := range plan.Ranges {
			if err := ctx.Err(); err != nil {
				return err
			}
			reader := io.NewSectionReader(checkpoint, segment[0], segment[1])
			if _, err := io.CopyBuffer(output, reader, buffer); err != nil {
				return err
			}
		}
		return nil
	})
}

func installAsset(ctx context.Context, source, target string) error {
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	spec := File{Size: int64(len(data)), SHA256: fmt.Sprintf("%x", sha256.Sum256(data))}
	return install(ctx, target, spec, func(output io.Writer) error {
		_, err := output.Write(data)
		return err
	})
}

func install(ctx context.Context, path string, spec File, write func(io.Writer) error) error {
	if _, ok := verifiedBefore(path, spec); ok {
		return nil
	}
	if hash, err := verify(ctx, path, spec); err == nil {
		rememberVerified(path, hash)
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	part, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*.part")
	if err != nil {
		return err
	}
	defer os.Remove(part.Name())
	err = write(part)
	if closeErr := part.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if _, err := verify(ctx, part.Name(), spec); err != nil {
		return err
	}
	if err := os.Rename(part.Name(), path); err != nil {
		if _, verifyErr := verify(ctx, path, spec); verifyErr != nil {
			return err
		}
	}
	rememberVerified(path, strings.ToLower(spec.SHA256))
	return nil
}
