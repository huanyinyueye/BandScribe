package practice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

var ErrOptions = errors.New("invalid accompaniment options")
var ErrNoStems = errors.New("project has no separated audio")

type Options struct {
	Omit      []string `json:"omit"`
	Speed     *float64 `json:"speed,omitempty"`
	Semitones int      `json:"semitones"`
	Format    string   `json:"format"`
}

type Result struct {
	Path      string   `json:"path"`
	Stems     []string `json:"stems"`
	Speed     float64  `json:"speed"`
	Semitones int      `json:"semitones"`
	Format    string   `json:"format"`
}

func Export(ctx context.Context, project, output, appRoot string, options Options) (Result, error) {
	if options.Format != "wav" && options.Format != "mp3" {
		return Result{}, fmt.Errorf("%w: format must be wav or mp3", ErrOptions)
	}
	speed := 1.0
	if options.Speed != nil {
		speed = *options.Speed
	}
	if math.IsNaN(speed) || speed < 0.5 || speed > 1 {
		return Result{}, fmt.Errorf("%w: speed must be between 0.5 and 1", ErrOptions)
	}
	if options.Semitones < -12 || options.Semitones > 12 {
		return Result{}, fmt.Errorf("%w: transposition must be between -12 and 12 semitones", ErrOptions)
	}
	stemsDir := filepath.Join(project, "run", "stems")
	stems, err := projectStems(stemsDir)
	if err != nil {
		return Result{}, err
	}
	for _, stem := range options.Omit {
		if !slices.Contains(stems, stem) {
			return Result{}, fmt.Errorf("%w: stem %q is unavailable", ErrOptions, stem)
		}
	}
	stems = slices.DeleteFunc(stems, func(stem string) bool { return slices.Contains(options.Omit, stem) })
	if len(stems) == 0 {
		return Result{}, fmt.Errorf("%w: keep at least one stem", ErrOptions)
	}
	ffmpeg, err := findFFmpeg(appRoot)
	if err != nil {
		return Result{}, err
	}
	temporary, err := os.CreateTemp(filepath.Dir(output), ".accompaniment-*")
	if err != nil {
		return Result{}, err
	}
	tempPath := temporary.Name()
	defer os.Remove(tempPath)
	if err := temporary.Close(); err != nil {
		return Result{}, err
	}
	args := []string{"-v", "error", "-nostdin", "-y"}
	for _, stem := range stems {
		args = append(args, "-i", filepath.Join(stemsDir, stem+".wav"))
	}
	args = append(args, "-filter_complex", mixFilter(len(stems), speed, options.Semitones), "-map", "[backing]")
	if options.Format == "mp3" {
		args = append(args, "-c:a", "libmp3lame", "-q:a", "2")
	} else {
		args = append(args, "-c:a", "pcm_s24le")
	}
	args = append(args, "-f", options.Format, tempPath)
	command := exec.CommandContext(ctx, ffmpeg, args...)
	hideConsole(command)
	if details, err := command.CombinedOutput(); err != nil {
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		return Result{}, fmt.Errorf("render accompaniment: %w: %s", err, strings.TrimSpace(string(details)))
	}
	if err := os.Rename(tempPath, output); err != nil {
		return Result{}, err
	}
	return Result{output, stems, speed, options.Semitones, options.Format}, nil
}

func projectStems(dir string) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(dir, "stems.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNoStems
	}
	if err != nil {
		return nil, err
	}
	var manifest struct {
		Stems map[string]json.RawMessage `json:"stems"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("read stem manifest: %w", err)
	}
	stems := make([]string, 0, len(manifest.Stems))
	for stem := range manifest.Stems {
		if stem != "" && !strings.ContainsAny(stem, `/\:`) && stem != "." && stem != ".." {
			info, err := os.Lstat(filepath.Join(dir, stem+".wav"))
			if err == nil && info.Mode().IsRegular() {
				stems = append(stems, stem)
			}
		}
	}
	if len(stems) == 0 {
		return nil, ErrNoStems
	}
	slices.Sort(stems)
	return stems, nil
}

func findFFmpeg(appRoot string) (string, error) {
	if configured := os.Getenv("BANDSCRIBE_FFMPEG"); configured != "" {
		return exec.LookPath(configured)
	}
	bundled := filepath.Join(appRoot, "ffmpeg", "ffmpeg.exe")
	if info, err := os.Stat(bundled); err == nil && info.Mode().IsRegular() {
		return filepath.Abs(bundled)
	}
	return exec.LookPath("ffmpeg")
}

func mixFilter(stems int, speed float64, semitones int) string {
	var graph strings.Builder
	for index := range stems {
		fmt.Fprintf(&graph, "[%d:a]aformat=sample_rates=48000:channel_layouts=stereo[stem%d];", index, index)
	}
	for index := range stems {
		fmt.Fprintf(&graph, "[stem%d]", index)
	}
	fmt.Fprintf(&graph, "amix=inputs=%d:normalize=0:duration=longest", stems)
	ratio := math.Pow(2, float64(semitones)/12)
	if semitones != 0 {
		fmt.Fprintf(&graph, ",asetrate=%d,aresample=48000", int(math.Round(48000*ratio)))
	}
	tempo := speed / ratio
	if tempo < 0.5 {
		graph.WriteString(",atempo=0.5")
		tempo *= 2
	}
	if tempo != 1 {
		graph.WriteString(",atempo=")
		graph.WriteString(strconv.FormatFloat(tempo, 'f', 8, 64))
	}
	graph.WriteString(",alimiter=limit=0.99:level=0:latency=1[backing]")
	return graph.String()
}

// Stems lists the separated stems Export can mix for a project.
func Stems(project string) ([]string, error) {
	return projectStems(filepath.Join(project, "run", "stems"))
}

// FileName names an export after its settings, e.g. backing-no-guitar-80pct-down2.mp3.
func FileName(options Options) string {
	parts := []string{"backing"}
	omit := slices.Clone(options.Omit)
	slices.Sort(omit)
	for _, stem := range omit {
		if stem != "" && !strings.ContainsAny(stem, `/\:.`) {
			parts = append(parts, "no-"+stem)
		}
	}
	if options.Speed != nil && *options.Speed != 1 && !math.IsNaN(*options.Speed) {
		parts = append(parts, fmt.Sprintf("%dpct", int(math.Round(*options.Speed*100))))
	}
	if options.Semitones > 0 {
		parts = append(parts, fmt.Sprintf("up%d", options.Semitones))
	} else if options.Semitones < 0 {
		parts = append(parts, fmt.Sprintf("down%d", -options.Semitones))
	}
	extension := "wav"
	if options.Format == "mp3" {
		extension = "mp3"
	}
	return strings.Join(parts, "-") + "." + extension
}
