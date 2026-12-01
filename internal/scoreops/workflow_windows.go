package scoreops

import (
	"context"
	"fmt"

	"bandscribe/internal/pipeline"
)

// TranscribeRequest describes a complete pipeline run. Output is a pipeline
// output directory, not a GUI project directory; callers managing projects
// must use the GUI's staging and publication mechanism.
type TranscribeRequest struct {
	Source string          `json:"source"`
	Output string          `json:"output"`
	Config pipeline.Config `json:"config"`
}

// Transcribe executes the same complete pipeline used by the desktop and CLI.
// The caller owns the runtime and must coordinate writes to Output.
func Transcribe(ctx context.Context, runtime *pipeline.Runtime, request TranscribeRequest, progress pipeline.Progress) (string, error) {
	if runtime == nil || request.Source == "" || request.Output == "" {
		return "", fmt.Errorf("%w: runtime, source and output are required", ErrInvalid)
	}
	return runtime.Run(ctx, request.Source, request.Output, request.Config, progress)
}
