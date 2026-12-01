package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"bandscribe/internal/instrumentsettings"
	"bandscribe/internal/pipeline"
)

const configUsage = `Usage: bandscribe-cli config <command> [options]

Per-instrument transcription settings, shared with the desktop and web app.
Every transcription started afterwards (desktop, web, 'transcribe') uses them.

  get [--defaults]          print the saved settings (or the defaults) as JSON
  set <file.json | ->       validate and save a complete settings document
  reset                     delete the saved settings so the defaults apply
  catalog                   print the allowed values (tunings, techniques, drum voices...)
  effective [--profile p]   print the transcription config a new job would use

All commands take --settings <path> to use another file than the per-user one
(or set ` + instrumentsettings.PathEnv + `).`

func runConfig(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Println(configUsage)
		return nil
	}
	flags := flag.NewFlagSet("config "+args[0], flag.ContinueOnError)
	settingsPath := flags.String("settings", "", "settings file (default: per-user settings)")
	defaults := flags.Bool("defaults", false, "get: print the defaults instead of the saved settings")
	profile := flags.String("profile", "quality", "effective: quality, balanced, or lightweight")
	root := flags.String("root", pipeline.AppRoot(), "effective: runtime directory")
	flags.Usage = func() { fmt.Fprintln(flags.Output(), configUsage) }
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if *settingsPath != "" {
		if err := os.Setenv(instrumentsettings.PathEnv, *settingsPath); err != nil {
			return err
		}
	}
	path, err := instrumentsettings.DefaultPath()
	if err != nil {
		return err
	}
	switch args[0] {
	case "get":
		if flags.NArg() != 0 {
			return fmt.Errorf("config get takes no arguments")
		}
		settings, saved := instrumentsettings.Defaults(), false
		if !*defaults {
			if settings, saved, err = instrumentsettings.LoadOrDefaults(path); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
		}
		fmt.Fprintf(os.Stderr, "settings: %s (saved: %v)\n", path, saved)
		return printConfigJSON(settings)
	case "set":
		if flags.NArg() != 1 {
			return fmt.Errorf("config set needs one JSON file, or - for stdin")
		}
		var input io.Reader = os.Stdin
		if name := flags.Arg(0); name != "-" {
			file, err := os.Open(name)
			if err != nil {
				return err
			}
			defer file.Close()
			input = file
		}
		settings, err := instrumentsettings.Decode(input)
		if err != nil {
			return err
		}
		if err := instrumentsettings.Save(path, settings); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "saved: %s\n", path)
		return printConfigJSON(settings)
	case "reset":
		if flags.NArg() != 0 {
			return fmt.Errorf("config reset takes no arguments")
		}
		if err := instrumentsettings.Reset(path); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "reset: %s\n", path)
		return printConfigJSON(instrumentsettings.Defaults())
	case "catalog":
		return printConfigJSON(instrumentsettings.Catalog())
	case "effective":
		rt, err := pipeline.Open(ctx, *root)
		if err != nil {
			return err
		}
		defer rt.Close()
		config, err := rt.Config(*profile)
		if err != nil {
			return err
		}
		return printConfigJSON(config)
	}
	return fmt.Errorf("unknown config command %q", args[0])
}

func printConfigJSON(value any) error {
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}
