package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"bandscribe/internal/scoreops"
)

// Stable exit codes and error codes for score and project commands. Agents
// branch on these; keep them fixed and document changes in docs/CLI.md.
const (
	exitInternal  = 1
	exitUsage     = 2
	exitNoScore   = 3
	exitInvalid   = 4
	exitConflict  = 5
	exitNoUndo    = 6
	exitNoChanges = 7
	exitNotFound  = 8
	exitExport    = 9
)

type cliError struct {
	code string
	exit int
	err  error
}

func (e *cliError) Error() string { return e.err.Error() }
func (e *cliError) Unwrap() error { return e.err }

func usageError(format string, args ...any) error {
	return &cliError{code: "usage", exit: exitUsage, err: fmt.Errorf(format, args...)}
}

func notFoundError(format string, args ...any) error {
	return &cliError{code: "not_found", exit: exitNotFound, err: fmt.Errorf(format, args...)}
}

func classify(err error) (string, int) {
	var known *cliError
	switch {
	case errors.As(err, &known):
		return known.code, known.exit
	case errors.Is(err, scoreops.ErrNoScore):
		return "no_score", exitNoScore
	case errors.Is(err, scoreops.ErrConflict):
		return "conflict", exitConflict
	case errors.Is(err, scoreops.ErrNoUndo):
		return "no_undo", exitNoUndo
	case errors.Is(err, scoreops.ErrNoChanges):
		return "no_changes", exitNoChanges
	case errors.Is(err, scoreops.ErrInvalid):
		return "invalid", exitInvalid
	case errors.Is(err, os.ErrNotExist):
		return "not_found", exitNotFound
	default:
		return "internal", exitInternal
	}
}

// failJSON writes {"error": {...}} to stderr and exits with the stable code.
// A conflict also reports the current version so the caller can retry.
func failJSON(stderr io.Writer, project string, err error) int {
	code, exit := classify(err)
	body := map[string]any{"code": code, "exit_code": exit, "message": err.Error()}
	if code == "conflict" && project != "" {
		if record, hash, loadErr := scoreops.Load(project); loadErr == nil {
			body["current"] = scoreops.Version{Hash: hash, Revision: record.Revision}
		}
	}
	encoder := json.NewEncoder(stderr)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(map[string]any{"error": body})
	return exit
}
