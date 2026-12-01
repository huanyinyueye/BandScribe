package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"

	"bandscribe/internal/scoreops"
)

// runKeys reads the keyboard layout of a staff track. Changes go through
// `bandscribe-cli score edit` with set-hand-split, set-sustain-pedal or set-transposition.
func runKeys(args []string) error {
	if len(args) < 2 || args[0] != "show" {
		return errors.New("usage: bandscribe-cli keys show <project-dir> --track <track-id> [--hands]")
	}
	flags := flag.NewFlagSet("keys show", flag.ContinueOnError)
	track := flags.String("track", "", "staff track ID, for example piano")
	hands := flags.Bool("hands", false, "include the per-note L/R hand string and bar lengths")
	if err := flags.Parse(args[2:]); err != nil {
		return err
	}
	if flags.NArg() != 0 || *track == "" {
		return fmt.Errorf("--track is required")
	}
	report, err := scoreops.Keyboard(args[1], *track)
	if err != nil {
		return err
	}
	if !*hands {
		report.Hands, report.BarLengths = "", nil
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(report)
}
