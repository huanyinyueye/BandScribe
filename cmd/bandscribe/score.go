package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"

	"bandscribe/internal/scoreops"
)

type scoreCommandInput struct {
	scoreops.EditRequest
	scoreops.Query
	Format string `json:"format"`
	Output string `json:"output"`
}

func scoreCommand(args []string) error {
	if len(args) < 2 {
		return errors.New("usage: bandscribe-cli score <query|sections|edit|undo|history|export> <project-dir> [options]")
	}
	action, project := args[0], args[1]
	flags := flag.NewFlagSet("score "+action, flag.ContinueOnError)
	inputPath := flags.String("input", "", "JSON input file, or - for stdin")
	flags.Bool("json", true, "write JSON output")
	versionHash := flags.String("score-hash", "", "expected original score hash")
	revision := flags.Int("revision", -1, "expected score revision")
	operation := flags.String("operation", "", "operation name")
	options := flags.String("options", "", "operation options as JSON")
	dryRun := flags.Bool("dry-run", false, "preview changes without saving")
	track := flags.String("track", "", "track ID")
	first := flags.String("first", "", "first bar index (zero-based, inclusive)")
	last := flags.String("last", "", "last bar index (zero-based, inclusive)")
	lowConfidence := flags.Bool("low-confidence", false, "include only low-confidence notes")
	format := flags.String("format", "", "gp, gp5, midi, or musicxml")
	output := flags.String("out", "", "export destination")
	if err := flags.Parse(args[2:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	input := scoreCommandInput{EditRequest: scoreops.EditRequest{Version: scoreops.Version{Revision: -1}}}
	if *inputPath != "" {
		if err := readScoreInput(*inputPath, &input); err != nil {
			return err
		}
	}
	if *options != "" {
		input.Options = json.RawMessage(*options)
	}
	for _, entry := range []struct {
		value  string
		target **int
	}{{*first, &input.First}, {*last, &input.Last}} {
		if entry.value != "" {
			index, err := strconv.Atoi(entry.value)
			if err != nil {
				return fmt.Errorf("invalid bar index %q", entry.value)
			}
			*entry.target = &index
		}
	}
	for _, entry := range []struct {
		value  string
		target *string
	}{{*versionHash, &input.Hash}, {*operation, &input.Operation}, {*track, &input.TrackID},
		{*format, &input.Format}, {*output, &input.Output}} {
		if entry.value != "" {
			*entry.target = entry.value
		}
	}
	if *revision >= 0 {
		input.Revision = *revision
	}
	input.DryRun = input.DryRun || *dryRun
	input.LowConfidence = input.LowConfidence || *lowConfidence
	result, err := runScoreCommand(action, project, input)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(result)
}

func readScoreInput(path string, input *scoreCommandInput) error {
	var stream io.Reader = os.Stdin
	if path != "-" {
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		defer file.Close()
		stream = file
	}
	decoder := json.NewDecoder(stream)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(input); err != nil {
		return fmt.Errorf("read score command input: %w", err)
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
		return errors.New("score command input must contain one JSON object")
	}
	return nil
}

func runScoreCommand(action, project string, input scoreCommandInput) (any, error) {
	switch action {
	case "query":
		record, version, err := scoreops.Inspect(project, input.Query)
		return map[string]any{"score_hash": version.Hash, "revision": version.Revision, "score": record.Score}, err
	case "sections":
		suggestions, err := scoreops.SectionSuggestions(project)
		return map[string]any{"suggestions": suggestions}, err
	case "edit":
		return scoreops.Edit(project, input.EditRequest)
	case "undo":
		return scoreops.Undo(project, input.Version)
	case "history":
		entries, version, err := scoreops.History(project)
		return map[string]any{"score_hash": version.Hash, "revision": version.Revision, "history": entries}, err
	case "export":
		if input.Output == "" {
			path, err := scoreops.WriteReviewExport(project, input.Version, input.Format)
			return map[string]any{"path": path}, err
		}
		version, err := scoreops.Export(project, input.Version, input.Format, input.Output)
		return map[string]any{"score_hash": version.Hash, "revision": version.Revision, "path": input.Output}, err
	default:
		return nil, fmt.Errorf("unknown score command %q", action)
	}
}
