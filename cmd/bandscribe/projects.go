package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"bandscribe/internal/pipeline"
	"bandscribe/internal/scoreops"
)

const projectsUsage = "usage: bandscribe-cli projects list [--dir <projects>]\n" +
	"       bandscribe-cli projects create <audio> [--dir <projects>] [--transcribe] [--profile quality|balanced|lightweight] [--instruments a,b]"

var projectName = regexp.MustCompile(`^[a-zA-Z0-9]+$`)

// projectsCommand lists and creates projects in the same folder the desktop
// app uses (BANDSCRIBE_PROJECTS, else ~/.cache/bandscribe/projects), so a
// project an agent creates and edits opens in the GUI with its revisions.
func projectsCommand(ctx context.Context, args []string) error {
	if err := runProjects(ctx, args, os.Stdout); err != nil {
		os.Exit(failJSON(os.Stderr, "", err))
	}
	return nil
}

func runProjects(ctx context.Context, args []string, stdout io.Writer) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(stdout, projectsUsage)
		return nil
	}
	flags := flag.NewFlagSet("projects "+args[0], flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	dir := flags.String("dir", "", "projects folder")
	transcribe := flags.Bool("transcribe", false, "create: run the full transcription into <project>/run")
	profile := flags.String("profile", "quality", "create: quality, balanced or lightweight")
	instruments := flags.String("instruments", "", "create: comma-separated instrument families")
	root := flags.String("root", pipeline.AppRoot(), "runtime directory")
	flags.Bool("json", true, "JSON output (always on)")
	var positional []string
	rest := args[1:]
	for {
		if err := flags.Parse(rest); err != nil {
			return usageError("%v", err)
		}
		if flags.NArg() == 0 {
			break
		}
		positional, rest = append(positional, flags.Arg(0)), flags.Args()[1:]
	}
	folder, err := projectsFolder(*dir)
	if err != nil {
		return err
	}
	switch args[0] {
	case "list":
		if len(positional) != 0 {
			return usageError("%s", projectsUsage)
		}
		items, err := listProjects(folder)
		if err != nil {
			return err
		}
		return writeJSON(stdout, map[string]any{"projects_dir": folder, "projects": items})
	case "create":
		if len(positional) != 1 {
			return usageError("%s", projectsUsage)
		}
		result, err := createProject(ctx, folder, positional[0], *transcribe, *root, *profile, *instruments)
		if err != nil {
			return err
		}
		return writeJSON(stdout, result)
	default:
		return usageError("unknown projects command %q\n%s", args[0], projectsUsage)
	}
}

func projectsFolder(dir string) (string, error) {
	if dir == "" {
		dir = os.Getenv("BANDSCRIBE_PROJECTS")
	}
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".cache", "bandscribe", "projects")
	}
	return filepath.Abs(dir)
}

func listProjects(folder string) ([]map[string]any, error) {
	entries, err := os.ReadDir(folder)
	if errors.Is(err, os.ErrNotExist) {
		return []map[string]any{}, nil
	}
	if err != nil {
		return nil, err
	}
	items := []map[string]any{}
	for _, entry := range entries {
		if !entry.IsDir() || !projectName.MatchString(entry.Name()) {
			continue
		}
		dir := filepath.Join(folder, entry.Name())
		var meta map[string]any
		data, err := os.ReadFile(filepath.Join(dir, "project.json"))
		if err != nil || json.Unmarshal(data, &meta) != nil || len(meta) == 0 {
			continue
		}
		item := map[string]any{"id": entry.Name(), "name": meta["name"], "path": dir, "has_score": false}
		if created, ok := meta["created"].(float64); ok {
			item["created"] = time.Unix(int64(created), 0).UTC().Format(time.RFC3339)
		}
		var manifest struct {
			Status string `json:"status"`
		}
		if data, err := os.ReadFile(filepath.Join(dir, "run", "manifest.json")); err == nil && json.Unmarshal(data, &manifest) == nil {
			item["status"] = manifest.Status
		}
		if record, hash, err := scoreops.Load(dir); err == nil {
			item["has_score"], item["score_hash"], item["revision"] = true, hash, record.Revision
			item["bar_count"], item["tracks"] = len(record.Score.Bars), len(record.Score.Tracks)
		}
		items = append(items, item)
	}
	slices.SortFunc(items, func(a, b map[string]any) int {
		return strings.Compare(fmt.Sprint(b["created"]), fmt.Sprint(a["created"]))
	})
	return items, nil
}

// createProject mirrors the desktop upload: the ID is the first 16 hex digits
// of the audio's SHA-256, the audio is stored as input<ext>, and project.json
// holds id, name, filename and created. Transcription writes <project>/run
// and config.json directly, so do not run it while the GUI transcribes the
// same project.
func createProject(ctx context.Context, folder, source string, transcribe bool, root, profile, instruments string) (map[string]any, error) {
	suffix := strings.ToLower(filepath.Ext(source))
	if !slices.Contains([]string{".mp3", ".wav", ".flac"}, suffix) {
		return nil, &cliError{code: "invalid", exit: exitInvalid, err: errors.New("unsupported format; use MP3, WAV or FLAC")}
	}
	input, err := os.Open(source)
	if err != nil {
		return nil, notFoundError("cannot open %q: %v", source, err)
	}
	defer input.Close()
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return nil, err
	}
	pending, err := os.MkdirTemp(folder, ".upload-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(pending)
	output, err := os.Create(filepath.Join(pending, "input"+suffix))
	if err != nil {
		return nil, err
	}
	digest := sha256.New()
	written, err := io.Copy(io.MultiWriter(output, digest), input)
	if err := errors.Join(err, output.Close()); err != nil {
		return nil, err
	}
	if written == 0 {
		return nil, &cliError{code: "invalid", exit: exitInvalid, err: errors.New("empty audio file")}
	}
	id := hex.EncodeToString(digest.Sum(nil))[:16]
	dir := filepath.Join(folder, id)
	name := filepath.Base(source)
	result := map[string]any{"id": id, "path": dir, "created": true}
	if _, err := os.Stat(filepath.Join(dir, "project.json")); err == nil {
		result["created"] = false
	} else {
		meta, err := json.Marshal(map[string]any{"id": id, "name": strings.TrimSuffix(name, filepath.Ext(name)),
			"filename": name, "created": float64(time.Now().UnixMilli()) / 1000})
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(pending, "project.json"), meta, 0o644); err != nil {
			return nil, err
		}
		if err := os.Rename(pending, dir); err != nil {
			return nil, err
		}
	}
	if !transcribe {
		return result, nil
	}
	audio := filepath.Join(dir, "input"+suffix)
	rt, err := pipeline.Open(ctx, root)
	if err != nil {
		return nil, err
	}
	defer rt.Close()
	config, err := rt.Config(profile)
	if err != nil {
		return nil, &cliError{code: "invalid", exit: exitInvalid, err: err}
	}
	if instruments != "" {
		config.Instruments = strings.Split(instruments, ",")
	}
	data, err := json.Marshal(config)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), data, 0o644); err != nil {
		return nil, err
	}
	last := ""
	started := time.Now()
	if _, err := rt.Run(ctx, audio, filepath.Join(dir, "run"), config, func(stage string, fraction float64, message string) {
		if stage != last {
			fmt.Fprintf(os.Stderr, "[%-10s] %4.0f%% %s\n", stage, fraction*100, message)
			last = stage
		}
	}); err != nil {
		return nil, err
	}
	record, hash, err := scoreops.Load(dir)
	if err != nil {
		return nil, err
	}
	result["transcribed"] = true
	result["seconds"] = int(time.Since(started).Seconds())
	result["score_hash"], result["revision"] = hash, record.Revision
	result["bar_count"], result["tracks"] = len(record.Score.Bars), len(record.Score.Tracks)
	return result, nil
}
