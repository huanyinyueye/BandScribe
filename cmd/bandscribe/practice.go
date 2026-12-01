package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"bandscribe/internal/pipeline"
	"bandscribe/internal/practice"
)

const practiceUsage = "usage: bandscribe-cli practice <export|stems> <project-dir> [options] | practice soundfont [--status]"

type stemList []string

func (list *stemList) String() string { return strings.Join(*list, ",") }

func (list *stemList) Set(value string) error {
	for _, stem := range strings.Split(value, ",") {
		if stem = strings.TrimSpace(stem); stem != "" {
			*list = append(*list, stem)
		}
	}
	return nil
}

func practiceCommand(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New(practiceUsage)
	}
	switch args[0] {
	case "soundfont":
		return practiceSoundFont(ctx, args[1:])
	case "stems":
		if len(args) != 2 {
			return errors.New(practiceUsage)
		}
		stems, err := practice.Stems(args[1])
		if err != nil {
			return err
		}
		return printJSON(map[string]any{"stems": stems})
	case "export":
		if len(args) < 2 {
			return errors.New(practiceUsage)
		}
		return practiceExport(ctx, args[1], args[2:])
	}
	return errors.New(practiceUsage)
}

func practiceExport(ctx context.Context, project string, args []string) error {
	flags := flag.NewFlagSet("practice export", flag.ContinueOnError)
	var without stemList
	flags.Var(&without, "without", "stem to leave out (repeat or comma-separate: guitar,bass)")
	speed := flags.Float64("speed", 1, "playback speed from 0.5 to 1, pitch unchanged")
	semitones := flags.Int("semitones", 0, "transpose by -12 to 12 semitones")
	format := flags.String("format", "wav", "wav or mp3")
	output := flags.String("output", "", "destination file (default: <project-dir>/exports/practice/<name>)")
	root := flags.String("root", pipeline.AppRoot(), "runtime directory (for the bundled FFmpeg)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	options := practice.Options{Omit: without, Speed: speed, Semitones: *semitones, Format: strings.ToLower(*format)}
	target := *output
	if target == "" {
		target = filepath.Join(project, "exports", "practice", practice.FileName(options))
	}
	target, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	result, err := practice.Export(ctx, project, target, *root, options)
	if err != nil {
		return err
	}
	return printJSON(result)
}

func practiceSoundFont(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("practice soundfont", flag.ContinueOnError)
	statusOnly := flags.Bool("status", false, "report whether the SoundFont is downloaded without downloading it")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	if !*statusOnly {
		lastTenth := -1
		_, err := practice.DownloadSoundFont(ctx, func(received, total int64) {
			if tenth := int(received * 10 / total); tenth != lastTenth {
				fmt.Fprintf(os.Stderr, "[soundfont] %3d%% %.1f / %.1f MB\n", tenth*10, float64(received)/1e6, float64(total)/1e6)
				lastTenth = tenth
			}
		})
		if err != nil {
			return err
		}
	}
	status, err := practice.SoundFontState()
	if err != nil {
		return err
	}
	path, err := practice.SoundFontFile()
	if err != nil {
		return err
	}
	return printJSON(map[string]any{"ready": status.Ready, "path": path, "size": status.Total})
}

func printJSON(value any) error {
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}
