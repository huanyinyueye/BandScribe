package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"bandscribe/internal/render"
	"bandscribe/internal/scoreops"
)

const scoreUsage = "usage: bandscribe-cli score <command> <project-dir> [options]\n" +
	"commands: summary query low-confidence sections techniques song chords ops edit undo history export render"

type scoreCommandInput struct {
	scoreops.EditRequest
	scoreops.Query
	Format string `json:"format"`
	Output string `json:"output"`
	Bar    *int   `json:"bar,omitempty"`
}

type scoreFlags struct {
	input, versionHash, operation, options, track, first, last, format, output, bar, sort, kind *string
	revision, limit                                                                             *int
	maxConf                                                                                     *float64
	dryRun, lowConfidence, latest                                                               *bool
}

// scoreCommand never returns an error to main: failures are written to stderr
// as {"error": {code, exit_code, message}} and exit with a stable code.
func scoreCommand(args []string) error {
	project, err := runScore(args, os.Stdout)
	if err != nil {
		os.Exit(failJSON(os.Stderr, project, err))
	}
	return nil
}

func runScore(args []string, stdout io.Writer) (string, error) {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(stdout, scoreUsage)
		return "", nil
	}
	action := args[0]
	flags := flag.NewFlagSet("score "+action, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	f := scoreFlags{
		input:         flags.String("input", "", "JSON input file, or - for stdin"),
		versionHash:   flags.String("score-hash", "", "expected original score hash"),
		revision:      flags.Int("revision", -1, "expected score revision"),
		latest:        flags.Bool("latest", false, "edit or undo whatever revision is current (skips the conflict check)"),
		operation:     flags.String("operation", "", "operation name"),
		options:       flags.String("options", "", "operation options as JSON"),
		dryRun:        flags.Bool("dry-run", false, "preview changes and a readable diff without saving"),
		track:         flags.String("track", "", "track ID (comma-separated where a command accepts several)"),
		first:         flags.String("first", "", "first bar index (zero-based, inclusive)"),
		last:          flags.String("last", "", "last bar index (zero-based, inclusive)"),
		bar:           flags.String("bar", "", "bar index (zero-based)"),
		lowConfidence: flags.Bool("low-confidence", false, "query: include only low-confidence notes"),
		maxConf:       flags.Float64("max-conf", -1, "low-confidence: list notes with confidence below this instead of the transcription flag"),
		limit:         flags.Int("limit", 200, "low-confidence, techniques: maximum notes listed (0 = all)"),
		sort:          flags.String("sort", "position", "low-confidence: position or confidence"),
		kind:          flags.String("kind", "all", "low-confidence: all, notes or bars"),
		format:        flags.String("format", "", "export: gp, gp5, midi or musicxml (default from --output extension)"),
	}
	f.output = flags.String("output", "", "export, render: destination file")
	flags.StringVar(f.output, "out", "", "alias of --output")
	flags.Bool("json", true, "JSON output (always on for score commands)")

	// The project may come before or after the flags.
	project, rest := "", args[1:]
	for {
		if err := flags.Parse(rest); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				fmt.Fprintln(stdout, scoreUsage)
				flags.SetOutput(stdout)
				flags.PrintDefaults()
				return "", nil
			}
			return project, usageError("%v", err)
		}
		if flags.NArg() == 0 {
			break
		}
		if project != "" {
			return project, usageError("unexpected argument %q", flags.Arg(0))
		}
		project, rest = flags.Arg(0), flags.Args()[1:]
	}
	if action == "ops" {
		return "", writeJSON(stdout, map[string]any{"operations": operationCatalog()})
	}
	if project == "" {
		return "", usageError("%s", scoreUsage)
	}
	if info, err := os.Stat(project); err != nil || !info.IsDir() {
		return project, notFoundError("project directory %q does not exist", project)
	}
	input, err := f.collect()
	if err != nil {
		return project, err
	}
	result, err := runScoreCommand(action, project, input, f)
	if err != nil {
		return project, err
	}
	return project, writeJSON(stdout, result)
}

func (f scoreFlags) collect() (scoreCommandInput, error) {
	input := scoreCommandInput{EditRequest: scoreops.EditRequest{Version: scoreops.Version{Revision: -1}}}
	if *f.input != "" {
		if err := readScoreInput(*f.input, &input); err != nil {
			return input, &cliError{code: "invalid", exit: exitInvalid, err: err}
		}
	}
	if *f.options != "" {
		if !json.Valid([]byte(*f.options)) {
			return input, usageError("--options is not valid JSON")
		}
		input.Options = json.RawMessage(*f.options)
	}
	for _, entry := range []struct {
		name, value string
		target      **int
	}{{"first", *f.first, &input.First}, {"last", *f.last, &input.Last}, {"bar", *f.bar, &input.Bar}} {
		if entry.value != "" {
			index, err := strconv.Atoi(entry.value)
			if err != nil {
				return input, usageError("invalid --%s bar index %q", entry.name, entry.value)
			}
			*entry.target = &index
		}
	}
	for _, entry := range []struct {
		value  string
		target *string
	}{{*f.versionHash, &input.Hash}, {*f.operation, &input.Operation}, {*f.track, &input.TrackID},
		{*f.format, &input.Format}, {*f.output, &input.Output}} {
		if entry.value != "" {
			*entry.target = entry.value
		}
	}
	if *f.revision >= 0 {
		input.Revision = *f.revision
	}
	input.DryRun = input.DryRun || *f.dryRun
	input.LowConfidence = input.LowConfidence || *f.lowConfidence
	return input, nil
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

// currentVersion fills a missing version with the current one. Read-only
// commands and --latest use it; edits without --latest must name a version.
func currentVersion(project string, version scoreops.Version) (scoreops.Version, error) {
	if version.Hash != "" && version.Revision >= 0 {
		return version, nil
	}
	if version.Hash != "" || version.Revision >= 0 {
		return version, fmt.Errorf("%w: score_hash and revision must be provided together", scoreops.ErrInvalid)
	}
	record, hash, err := scoreops.Load(project)
	return scoreops.Version{Hash: hash, Revision: record.Revision}, err
}

func runScoreCommand(action, project string, input scoreCommandInput, f scoreFlags) (any, error) {
	if *f.latest {
		if input.Hash != "" || input.Revision >= 0 {
			return nil, usageError("--latest cannot be combined with --score-hash or --revision")
		}
		version, err := currentVersion(project, input.Version)
		if err != nil {
			return nil, err
		}
		input.Version = version
	}
	switch action {
	case "query":
		record, version, err := scoreops.Inspect(project, input.Query)
		return map[string]any{"score_hash": version.Hash, "revision": version.Revision, "score": record.Score}, err
	case "summary":
		return scoreSummary(project)
	case "low-confidence":
		return lowConfidence(project, input.Query, lowConfidenceOptions{
			maxConf: *f.maxConf, limit: *f.limit, sort: *f.sort, kind: *f.kind})
	case "techniques":
		return techniqueList(project, input.Query, *f.limit)
	case "sections":
		return sections(project)
	case "song":
		version, err := currentVersion(project, input.Version)
		if err != nil {
			return nil, err
		}
		if input.Bar == nil {
			return nil, usageError("song needs --track and --bar")
		}
		return scoreops.QuerySong(project, scoreops.SongQuery{Version: version, TrackID: input.TrackID, Bar: *input.Bar})
	case "chords":
		version, err := currentVersion(project, input.Version)
		if err != nil {
			return nil, err
		}
		if input.First == nil || input.Last == nil {
			return nil, usageError("chords needs --track, --first and --last")
		}
		return scoreops.DetectChords(project, scoreops.ChordDetectionRequest{
			Version: version, TrackID: input.TrackID, FirstBar: *input.First, LastBar: *input.Last})
	case "edit":
		if input.Operation == "" {
			return nil, usageError("edit needs --operation (see 'score ops')")
		}
		if input.DryRun {
			result, diff, err := scoreops.Preview(project, input.EditRequest)
			if err != nil {
				return nil, err
			}
			return map[string]any{"dry_run": true, "score_hash": result.Hash, "revision": result.Revision,
				"operation": result.Operation, "changes": result.Changes, "can_undo": result.CanUndo, "diff": diff}, nil
		}
		return scoreops.Edit(project, input.EditRequest)
	case "undo":
		return scoreops.Undo(project, input.Version)
	case "history":
		entries, version, err := scoreops.History(project)
		return map[string]any{"score_hash": version.Hash, "revision": version.Revision, "history": entries}, err
	case "export":
		return exportScore(project, input)
	case "render":
		return renderScore(project, input)
	default:
		return nil, usageError("unknown score command %q\n%s", action, scoreUsage)
	}
}

var exportExtensions = map[string]string{".gp": "gp", ".gp5": "gp5", ".mid": "midi", ".midi": "midi",
	".musicxml": "musicxml", ".xml": "musicxml"}

// exportScore writes the current (or the named) revision. With --output the
// file goes exactly there and the format defaults to the file extension;
// without it the file goes to corrections/<score_hash>/ like the GUI export.
func exportScore(project string, input scoreCommandInput) (any, error) {
	version, err := currentVersion(project, input.Version)
	if err != nil {
		return nil, err
	}
	format := input.Format
	if format == "" && input.Output != "" {
		format = exportExtensions[strings.ToLower(filepath.Ext(input.Output))]
	}
	if format == "" {
		return nil, usageError("export needs --format gp|gp5|midi|musicxml, or an --output with one of those extensions")
	}
	var path string
	if input.Output == "" {
		relative, err := scoreops.WriteReviewExport(project, version, format)
		if err != nil {
			return nil, exportFailure(err)
		}
		path = filepath.Join(project, filepath.FromSlash(relative))
	} else {
		if path, err = filepath.Abs(input.Output); err != nil {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, err
		}
		if version, err = scoreops.Export(project, version, format, path); err != nil {
			return nil, exportFailure(err)
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	return map[string]any{"score_hash": version.Hash, "revision": version.Revision, "format": format,
		"path": path, "bytes": info.Size()}, nil
}

// exportFailure gives writer and read-back verification failures their own
// code so an agent can tell them from I/O problems.
func exportFailure(err error) error {
	if code, _ := classify(err); code == "internal" {
		return &cliError{code: "export_failed", exit: exitExport, err: err}
	}
	return err
}

// renderScore draws a bar range to PNG (tablature numbers and piano roll,
// low-confidence notes in orange) so an agent can look at what it changed.
func renderScore(project string, input scoreCommandInput) (any, error) {
	record, hash, err := scoreops.Load(project)
	if err != nil {
		return nil, err
	}
	options := render.Options{First: 0, Last: min(7, len(record.Score.Bars)-1)}
	if input.First != nil {
		options.First = *input.First
		options.Last = min(options.First+7, len(record.Score.Bars)-1)
	}
	if input.Last != nil {
		options.Last = *input.Last
	}
	if input.TrackID != "" {
		options.TrackIDs = strings.Split(input.TrackID, ",")
	}
	path := input.Output
	if path == "" {
		path = filepath.Join(project, "corrections", hash, fmt.Sprintf("render-r%d-bars-%d-%d.png", record.Revision, options.First, options.Last))
	}
	if path, err = filepath.Abs(path); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	file, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	if err := errors.Join(render.PNG(record.Score, options, file), file.Close()); err != nil {
		os.Remove(path)
		return nil, fmt.Errorf("%w: %w", scoreops.ErrInvalid, err)
	}
	return map[string]any{"score_hash": hash, "revision": record.Revision, "path": path,
		"first": options.First, "last": options.Last, "tracks": options.TrackIDs}, nil
}

func writeJSON(stdout io.Writer, value any) error {
	encoder := json.NewEncoder(stdout)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)
	return encoder.Encode(value)
}
