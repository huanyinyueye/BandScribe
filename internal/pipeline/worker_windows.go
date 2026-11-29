package pipeline

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"syscall"

	"bandscribe/internal/audio"
)

func (run *run) separateWorker(id string, mix audio.Samples) (map[string]audio.Samples, map[string]string, map[string]any, error) {
	python := firstPath("BANDSCRIBE_MODEL_PYTHON", filepath.Join(run.root, ".venv", "Scripts", "python.exe"))
	worker := filepath.Join(run.root, "scripts", "model_worker.py")
	if python == "" {
		return nil, nil, nil, fmt.Errorf("%s requires the transitional model worker; set BANDSCRIBE_MODEL_PYTHON", id)
	}
	dir, err := os.MkdirTemp("", "bandscribe-separation-")
	if err != nil {
		return nil, nil, nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "mix.wav")
	if err := mix.WriteWAV(path, true); err != nil {
		return nil, nil, nil, err
	}
	logPath := filepath.Join(run.out, "logs", id+".log")
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return nil, nil, nil, err
	}
	log, err := os.Create(logPath)
	if err != nil {
		return nil, nil, nil, err
	}
	defer log.Close()
	cmd := exec.CommandContext(run.ctx, python, worker, id, path, dir)
	cmd.Dir, cmd.Stdout, cmd.Stderr = run.root, log, log
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	if err := cmd.Run(); err != nil {
		if run.ctx.Err() != nil {
			return nil, nil, nil, run.ctx.Err()
		}
		return nil, nil, nil, fmt.Errorf("%s model worker: %w (see %s)", id, err, logPath)
	}
	data, err := os.ReadFile(filepath.Join(dir, "result.json"))
	if err != nil {
		return nil, nil, nil, err
	}
	var result struct {
		Stems []string          `json:"stems"`
		Files map[string]string `json:"files_sha256"`
		Info  map[string]any    `json:"info"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, nil, nil, err
	}
	stems := make(map[string]audio.Samples, len(result.Stems))
	for _, name := range result.Stems {
		if !slices.Contains(families, name) {
			continue
		}
		stem, err := audio.ReadWAV(filepath.Join(dir, name+".wav"))
		if err != nil {
			return nil, nil, nil, err
		}
		if stem.Rate != mix.Rate || stem.Channels != mix.Channels || stem.Frames() != mix.Frames() {
			return nil, nil, nil, fmt.Errorf("%s returned incompatible %s stem dimensions", id, name)
		}
		stems[name] = stem
	}
	if len(stems) == 0 {
		return nil, nil, nil, fmt.Errorf("%s returned no supported stems", id)
	}
	if notes, ok := result.Info["notes"].([]any); ok {
		text := make([]string, 0, len(notes))
		for _, note := range notes {
			if message, ok := note.(string); ok {
				text = append(text, message)
			}
		}
		result.Info["notes"] = text
	}
	return stems, result.Files, result.Info, nil
}
