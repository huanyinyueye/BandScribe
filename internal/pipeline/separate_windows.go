package pipeline

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"bandscribe/internal/audio"
	"bandscribe/internal/audiocpp"
	"bandscribe/internal/models"
	"bandscribe/internal/pyfmt"
	"bandscribe/internal/transcription"
)

type stemKey struct {
	SHA       string             `json:"audio_sha256"`
	Primary   string             `json:"primary"`
	Secondary *string            `json:"secondary"`
	Blend     map[string]float64 `json:"blend_weights"`
	Revision  int                `json:"revision,omitempty"`
}

type stemInfo struct {
	Model      string                    `json:"model_id"`
	Weights    map[string]float64        `json:"weights"`
	Confidence *transcription.Confidence `json:"confidence"`
	Activity   map[string]any            `json:"activity,omitempty"`
}

type stemModel struct {
	Files map[string]string `json:"files_sha256"`
}

type stemMeta struct {
	Key      stemKey              `json:"key"`
	Stems    map[string]stemInfo  `json:"stems"`
	Manifest map[string]any       `json:"manifest"`
	Models   map[string]stemModel `json:"models"`
}

func (run *run) separate(mix audio.Input) (map[string]audio.Samples, stemMeta, error) {
	cfg := run.config
	key := stemKey{SHA: mix.SHA256, Primary: cfg.Primary, Secondary: cfg.Secondary, Blend: cfg.BlendWeights}
	if key.Primary == "scnet_xl_ihf" || key.Secondary != nil && *key.Secondary == "scnet_xl_ihf" {
		key.Revision = 2
	} else if key.Primary != "bs_roformer_sw" || key.Secondary != nil && *key.Secondary != "bs_roformer_sw" {
		key.Revision = 1
	}
	path := filepath.Join(run.out, "stems", "stems.json")
	if cfg.ReuseCache {
		if stems, meta := run.loadStems(path, key, mix.Samples); stems != nil {
			run.report(1, "reused cached stems")
			return stems, meta, nil
		}
	}
	ids := []string{cfg.Primary}
	if cfg.Secondary != nil {
		ids = append(ids, *cfg.Secondary)
	}
	meta := stemMeta{Key: key, Manifest: run.manifest.Separation, Models: map[string]stemModel{}}
	outputs := make([]map[string]audio.Samples, len(ids))
	for index, id := range ids {
		if err := run.ctx.Err(); err != nil {
			return nil, meta, err
		}
		run.report(float64(index)/float64(len(ids)), "separating with "+id)
		var info map[string]any
		var files map[string]string
		var err error
		switch id {
		case "bs_roformer_sw", "htdemucs_6s", "mvsep_mega53":
			outputs[index], files, info, err = run.separateNative(id, mix.Samples)
		case "subroformer":
			outputs[index], files, info, err = run.separateSubRoformer(mix.Samples, index, len(ids))
		case "scnet_xl_ihf":
			outputs[index], files, info, err = run.separateSCNet(mix.Samples, index, len(ids))
		default:
			return nil, meta, fmt.Errorf("unsupported separator %q", id)
		}
		if err != nil {
			return nil, meta, err
		}
		meta.Models[id] = stemModel{Files: files}
		run.model(id, "", files)
		run.manifest.Separation[id] = info
		if notes, ok := info["notes"].([]string); ok {
			for _, note := range notes {
				run.warn(id + ": " + note)
			}
		}
	}
	stems := outputs[0]
	meta.Stems = make(map[string]stemInfo, len(stems))
	for family := range stems {
		meta.Stems[family] = stemInfo{Model: cfg.Primary, Weights: map[string]float64{cfg.Primary: 1}}
	}
	if len(outputs) == 2 {
		if err := blendStems(stems, outputs[1], &meta); err != nil {
			return nil, meta, err
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, meta, err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return nil, meta, err
	}
	for name, stem := range stems {
		if err := run.ctx.Err(); err != nil {
			return nil, meta, err
		}
		path := filepath.Join(run.out, "stems", name+".wav")
		if err := stem.WriteWAV(path, false); err != nil {
			return nil, meta, err
		}
		stored, err := audio.ReadWAV(path)
		if err != nil {
			return nil, meta, err
		}
		stems[name] = stored
	}
	run.report(1, "stems ready")
	return stems, meta, nil
}

func (run *run) separateNative(id string, mix audio.Samples) (map[string]audio.Samples, map[string]string, map[string]any, error) {
	var dir string
	var weights map[string]models.Weight
	var result audiocpp.Separation
	var err error
	log := filepath.Join(run.out, "logs", id+".log")
	if id == "htdemucs_6s" {
		dir, weights, err = run.registry.PrepareHTDemucs(run.ctx, run.assets)
		if err == nil {
			result, err = run.audioCPP.SeparateHTDemucs(run.ctx, mix, dir, log)
		}
	} else {
		dir, weights, err = run.registry.PrepareRoformer(run.ctx, run.assets, id)
		if err == nil {
			result, err = run.audioCPP.SeparateRoformer(run.ctx, mix, dir, log, families)
		}
	}
	if err != nil {
		return nil, nil, nil, err
	}
	notes := []string{}
	if fallback := result.Metrics["fallback"]; fallback != "" {
		notes = append(notes, fallback)
	}
	seconds, _ := strconv.ParseFloat(result.Metrics["wall_seconds"], 64)
	info := map[string]any{"device": result.Metrics["backend"] + " (audio.cpp)", "batch_size": 1,
		"chunk_size": result.ChunkSize, "peak_vram_gb": 0, "seconds": seconds,
		"oom_retries": len(notes), "notes": notes}
	if id == "htdemucs_6s" {
		info["shift_padding_frames"] = result.ShiftPadding
	}
	return result.Stems, hashes(weights), info, nil
}

func (run *run) loadStems(path string, key stemKey, mix audio.Samples) (map[string]audio.Samples, stemMeta) {
	var meta stemMeta
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &meta) != nil || len(meta.Stems) == 0 ||
		meta.Key.SHA != key.SHA || meta.Key.Primary != key.Primary ||
		meta.Key.Revision != key.Revision ||
		!equalModel(meta.Key.Secondary, key.Secondary) || !maps.Equal(meta.Key.Blend, key.Blend) {
		return nil, meta
	}
	stems := make(map[string]audio.Samples, len(meta.Stems))
	for name := range meta.Stems {
		if !slices.Contains(families, name) || run.ctx.Err() != nil {
			return nil, meta
		}
		stem, err := audio.ReadWAV(filepath.Join(filepath.Dir(path), name+".wav"))
		if err != nil || stem.Rate != mix.Rate || stem.Channels != mix.Channels || stem.Frames() == 0 ||
			stem.Frames() > mix.Frames() {
			return nil, meta
		}
		stems[name] = stem
	}
	for _, name := range run.registry.Models[key.Primary].Stems {
		if _, ok := stems[name]; !ok {
			return nil, meta
		}
	}
	maps.Copy(run.manifest.Separation, meta.Manifest)
	run.manifest.Separation["cached"] = true
	for id, model := range meta.Models {
		run.model(id, "", model.Files)
	}
	return stems, meta
}

func equalModel(left, right *string) bool {
	return left == nil && right == nil || left != nil && right != nil && *left == *right
}

func blendStems(primary, secondary map[string]audio.Samples, meta *stemMeta) error {
	group := []string{}
	for _, name := range families {
		stem, ok := primary[name]
		if !ok {
			continue
		}
		other, matches := secondary[name]
		if !matches || name == "other" {
			group = append(group, name)
			continue
		}
		weight, specified := meta.Key.Blend[name]
		if !specified {
			weight = 0.5
		}
		if !(weight >= 0 && weight <= 1) {
			return fmt.Errorf("weight for %s must be in [0, 1]", name)
		}
		length := min(len(stem.Data), len(other.Data))
		conf := agreement(stem.Data[:length], other.Data[:length], stem.Rate*stem.Channels)
		mixed := make([]float32, length)
		for index := range mixed {
			mixed[index] = float32(1-weight)*stem.Data[index] + float32(weight)*other.Data[index]
		}
		stem.Data = mixed
		primary[name] = stem
		meta.Stems[name] = stemInfo{
			Model:      "ensemble:" + meta.Key.Primary + "+" + *meta.Key.Secondary,
			Weights:    map[string]float64{meta.Key.Primary: 1 - weight, *meta.Key.Secondary: weight},
			Confidence: &conf,
		}
	}
	if residual, ok := secondary["other"]; ok && len(group) > 1 {
		length := len(residual.Data)
		for _, name := range group {
			length = min(length, len(primary[name].Data))
		}
		total := make([]float32, length)
		for _, name := range group {
			for index, sample := range primary[name].Data[:length] {
				total[index] += sample
			}
		}
		size := residual.Rate * residual.Channels
		conf := agreement(total, residual.Data[:length], size)
		for _, name := range group {
			local := conf
			local.Source = "group agreement (guitar+piano+other vs 4-stem other)"
			local.Active = make([]bool, len(conf.Active))
			for index := range local.Active {
				local.Active[index] = averagePower(primary[name].Data[index*size:min((index+1)*size, length)]) > 1e-6
			}
			info := meta.Stems[name]
			info.Confidence = &local
			meta.Stems[name] = info
		}
	}
	return nil
}

func agreement(left, right []float32, size int) transcription.Confidence {
	result := transcription.Confidence{Window: 1, Source: "model agreement", Active: []bool{}, Values: []float64{}}
	for start := 0; start < len(left); start += size {
		end := min(start+size, len(left))
		active := max(averagePower(left[start:end]), averagePower(right[start:end])) > 1e-6
		confidence := 1.0
		if active {
			var sumMean, sumDiff float64
			for index := start; index < end; index++ {
				mean := float64((left[index] + right[index]) / 2)
				diff := float64(left[index] - right[index])
				sumMean += mean * mean
				sumDiff += diff * diff
			}
			count := float64(end - start)
			confidence = min(1, max(0, (decibels(sumMean/count)-decibels(sumDiff/count))/15))
		}
		result.Active = append(result.Active, active)
		result.Values = append(result.Values, confidence)
	}
	return result
}

func (meta stemMeta) cacheRecord() stemMeta {
	meta.Stems = maps.Clone(meta.Stems)
	for name, info := range meta.Stems {
		if info.Confidence != nil {
			confidence := *info.Confidence
			confidence.Values = slices.Clone(confidence.Values)
			for index, value := range confidence.Values {
				confidence.Values[index] = pyfmt.Round(value, 4)
			}
			info.Confidence = &confidence
			meta.Stems[name] = info
		}
	}
	return meta
}
