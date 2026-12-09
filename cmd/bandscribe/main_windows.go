package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"bandscribe/internal/appdata"
	"bandscribe/internal/pipeline"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if len(os.Args) > 1 && os.Args[1] == "uninstall" {
		if err := runUninstall(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			if err == errDeclined {
				os.Exit(2)
			}
			os.Exit(1)
		}
		return
	}
	appdata.Migrate()
	if err := command(ctx, os.Args[1:]); err != nil && err != flag.ErrHelp {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func command(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		fmt.Println("Usage: bandscribe-cli transcribe <audio> [options]")
		fmt.Println("       bandscribe-cli score <query|sections|edit|undo|history|export> <project-dir> [options]")
		fmt.Println("       bandscribe-cli uninstall [--yes]")
		return nil
	}
	if args[0] == "score" {
		return scoreCommand(args[1:])
	}
	if args[0] == "song" {
		return songCommand(args[1:])
	}
	if args[0] == "projects" {
		return projectsCommand(ctx, args[1:])
	}
	if args[0] == "practice" {
		return practiceCommand(ctx, args[1:])
	}
	if args[0] == "config" {
		return runConfig(ctx, args[1:])
	}
	if args[0] == "keys" {
		return runKeys(args[1:])
	}
	if args[0] == "drums" {
		return runDrums(args[1:])
	}
	if args[0] == "pdf" {
		return runPdf(ctx, args[1:])
	}
	if args[0] != "transcribe" {
		return fmt.Errorf("unknown command %q", args[0])
	}
	flags := flag.NewFlagSet("transcribe", flag.ContinueOnError)
	jsonOutput := flags.Bool("json", false, "write the manifest as JSON")
	out := flags.String("out", "", "output directory")
	root := flags.String("root", pipeline.AppRoot(), "runtime directory")
	profile := flags.String("profile", "quality", "quality, balanced, or lightweight")
	strict := flags.Bool("strict", false, "remove low-confidence notes")
	guitar := flags.String("guitar-tuning", "", "guitar tuning key or auto")
	bass := flags.String("bass-tuning", "", "bass tuning key or auto")
	title := flags.String("title", "", "score title")
	noCache := flags.Bool("no-cache", false, "ignore cached stems")
	transcriber := flags.String("transcriber", "", "muscriptor_medium or basic_pitch")
	instruments := flags.String("instruments", "", "comma-separated instrument families")
	splitGuitars := flags.Bool("split-guitars", false, "write the guitar as rhythm and lead tracks split by register")
	guitarParts := flags.String("guitar-parts", "auto", "stereo guitar parts: auto (split the left and right guitars when they play different parts), combined, or pan (always split by side)")
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Usage: bandscribe transcribe <audio> [options]")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	trailing := flags.Args()
	if len(trailing) == 0 {
		return fmt.Errorf("an MP3, WAV or FLAC input file is required")
	}
	source := trailing[0]
	if err := flags.Parse(trailing[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	if *transcriber != "" && *transcriber != "muscriptor_medium" && *transcriber != "basic_pitch" {
		return fmt.Errorf("--transcriber must be muscriptor_medium or basic_pitch")
	}
	rt, err := pipeline.Open(ctx, *root)
	if err != nil {
		return err
	}
	defer rt.Close()
	config, err := rt.Config(*profile)
	if err != nil {
		return err
	}
	config.Strict, config.ReuseCache, config.Title = *strict, !*noCache, *title
	config.SplitGuitars = *splitGuitars
	if *guitarParts != "auto" {
		config.GuitarParts = *guitarParts
	}
	if *guitar != "" {
		config.GuitarTuning = *guitar
	}
	if *bass != "" {
		config.BassTuning = *bass
	}
	if *transcriber != "" {
		config.PitchedBackends = []string{*transcriber}
	}
	if *instruments != "" {
		config.Instruments = strings.Split(*instruments, ",")
	}
	var last string
	lastTenth := -1
	result, err := rt.Run(ctx, source, *out, config, func(stage string, fraction float64, message string) {
		tenth := int(fraction * 10)
		if stage != last || tenth != lastTenth {
			output := os.Stdout
			if *jsonOutput {
				output = os.Stderr
			}
			fmt.Fprintf(output, "[%-10s] %4.0f%% %s\n", stage, fraction*100, message)
			last, lastTenth = stage, tenth
		}
	})
	if err != nil {
		return err
	}
	if *jsonOutput {
		data, err := os.ReadFile(filepath.Join(result, "manifest.json"))
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(os.Stdout, string(data))
		return err
	}
	return printResult(result)
}

func printResult(dir string) error {
	data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return err
	}
	var result struct {
		Warnings []string `json:"warnings"`
		Summary  struct {
			Tracks map[string]int `json:"tracks"`
			Low    map[string]int `json:"low_confidence"`
		} `json:"summary"`
		Exports map[string]struct {
			Path  string `json:"path"`
			Error string `json:"error"`
		} `json:"exports"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return err
	}
	for _, warning := range result.Warnings {
		fmt.Println("warning:", warning)
	}
	fmt.Printf("tracks: %v\nlow-confidence notes: %v\n", result.Summary.Tracks, result.Summary.Low)
	for _, format := range []string{"gp", "gp5", "midi", "musicxml"} {
		if export, ok := result.Exports[format]; ok {
			if export.Error != "" {
				fmt.Printf("%s: FAILED: %s\n", format, export.Error)
			} else {
				fmt.Printf("%s: %s\n", format, export.Path)
			}
		}
	}
	fmt.Println("output:", dir)
	return nil
}
