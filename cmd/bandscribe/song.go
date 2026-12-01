package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"bandscribe/internal/scoreops"
)

const songUsage = "usage: bandscribe-cli song <query|preview> <project-dir> [--input file|-] [options]"

// songCommand is the CLI side of the song editors: `query` lists a bar's chord slots, chord
// suggestions, lyric targets and notes with their techniques; `preview` is the note-level dry run
// of a score edit. Edits, undo and export go through `bandscribe-cli score edit|undo|export`.
func songCommand(args []string) error {
	if len(args) < 2 {
		return errors.New(songUsage)
	}
	action, project := args[0], args[1]
	flags := flag.NewFlagSet("song "+action, flag.ContinueOnError)
	inputPath := flags.String("input", "", "JSON input file, or - for stdin")
	flags.Bool("json", true, "write JSON output")
	hash := flags.String("score-hash", "", "expected original score hash")
	revision := flags.Int("revision", -1, "expected score revision")
	track := flags.String("track", "", "track ID (query)")
	bar := flags.Int("bar", -1, "zero-based bar index (query)")
	operation := flags.String("operation", "", "operation name (preview)")
	options := flags.String("options", "", "operation options as JSON (preview)")
	if err := flags.Parse(args[2:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	var input struct {
		scoreops.EditRequest
		TrackID string `json:"track_id"`
		Bar     *int   `json:"bar"`
	}
	input.Revision = -1
	if *inputPath != "" {
		var stream io.Reader = os.Stdin
		if *inputPath != "-" {
			file, err := os.Open(*inputPath)
			if err != nil {
				return err
			}
			defer file.Close()
			stream = file
		}
		decoder := json.NewDecoder(stream)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil {
			return fmt.Errorf("read song command input: %w", err)
		}
	}
	if *hash != "" {
		input.Hash = *hash
	}
	if *revision >= 0 {
		input.Revision = *revision
	}
	if *track != "" {
		input.TrackID = *track
	}
	if *bar >= 0 {
		input.Bar = bar
	}
	if *operation != "" {
		input.Operation = *operation
	}
	if *options != "" {
		input.Options = json.RawMessage(*options)
	}
	if input.Hash == "" || input.Revision < 0 {
		// Default to the current revision, like an agent reading before it edits.
		record, hash, err := scoreops.Load(project)
		if err != nil {
			return err
		}
		if input.Hash == "" {
			input.Hash = hash
		}
		if input.Revision < 0 {
			input.Revision = record.Revision
		}
	}
	var result any
	var err error
	switch action {
	case "query":
		if input.Bar == nil {
			return errors.New("song query needs --bar or \"bar\"")
		}
		result, err = scoreops.QuerySong(project, scoreops.SongQuery{Version: input.Version, TrackID: input.TrackID, Bar: *input.Bar})
	case "preview":
		result, err = scoreops.PreviewEdit(project, input.EditRequest)
	default:
		return errors.New(songUsage)
	}
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(result)
}
