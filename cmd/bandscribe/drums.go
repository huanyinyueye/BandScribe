package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	"bandscribe/internal/score"
	"bandscribe/internal/scoreops"
)

const drumsUsage = "usage: bandscribe-cli drums <kit|set> <project-dir> [options]"

// runDrums lists the kit with per-piece hit counts, or changes drum hits through the shared
// "set-drum-note" score operation (the same one the GUI uses).
func runDrums(args []string) error {
	if len(args) < 2 {
		return errors.New(drumsUsage)
	}
	action, project := args[0], args[1]
	flags := flag.NewFlagSet("drums "+action, flag.ContinueOnError)
	track := flags.String("track", "", "drum track ID")
	versionHash := flags.String("score-hash", "", "expected original score hash (default: current)")
	revision := flags.Int("revision", -1, "expected score revision (default: current)")
	notes := flags.String("notes", "", "comma-separated zero-based note indexes")
	first := flags.Int("first", -1, "first bar index (zero-based, inclusive)")
	last := flags.Int("last", -1, "last bar index (zero-based, inclusive)")
	from := flags.String("from-piece", "", "only hits of this piece inside the bar range")
	piece := flags.String("piece", "", "new kit piece ID, for example ride or hihat_open")
	ghost := flags.String("ghost", "", "true or false")
	accent := flags.String("accent", "", "none, accent or marcato")
	flam := flags.String("flam", "", "true or false")
	choke := flags.String("choke", "", "true or false")
	dryRun := flags.Bool("dry-run", false, "preview changes without saving")
	if err := flags.Parse(args[2:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	var result any
	switch action {
	case "kit":
		summary, err := scoreops.Drums(project, *track)
		if err != nil {
			return err
		}
		result = summary
	case "set":
		options := map[string]any{"track": *track}
		if *notes != "" {
			var indexes []int
			for _, text := range strings.Split(*notes, ",") {
				index, err := strconv.Atoi(strings.TrimSpace(text))
				if err != nil {
					return fmt.Errorf("invalid note index %q", text)
				}
				indexes = append(indexes, index)
			}
			options["note_indexes"] = indexes
		}
		if *first >= 0 {
			options["first_bar"] = *first
		}
		if *last >= 0 {
			options["last_bar"] = *last
		}
		if *from != "" {
			options["from_piece"] = *from
		}
		if *piece != "" {
			options["piece"] = *piece
		}
		for name, text := range map[string]string{"ghost": *ghost, "flam": *flam, "choke": *choke} {
			if text == "" {
				continue
			}
			value, err := strconv.ParseBool(text)
			if err != nil {
				return fmt.Errorf("--%s must be true or false", name)
			}
			options[name] = value
		}
		switch *accent {
		case "":
		case "none":
			options["accent"] = score.NoAccent
		case "accent", "marcato":
			options["accent"] = *accent
		default:
			return errors.New("--accent must be none, accent or marcato")
		}
		raw, err := json.Marshal(options)
		if err != nil {
			return err
		}
		version := scoreops.Version{Hash: *versionHash, Revision: *revision}
		if version.Hash == "" || version.Revision < 0 {
			current, hash, err := scoreops.Load(project)
			if err != nil {
				return err
			}
			if version.Hash == "" {
				version.Hash = hash
			}
			if version.Revision < 0 {
				version.Revision = current.Revision
			}
		}
		edited, err := scoreops.Edit(project, scoreops.EditRequest{Version: version, Operation: "set-drum-note",
			Options: raw, DryRun: *dryRun})
		if err != nil {
			return err
		}
		result = edited
	default:
		return errors.New(drumsUsage)
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(result)
}
