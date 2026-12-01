package scoreops

import (
	"context"
	"fmt"

	"bandscribe/internal/layout"
	"bandscribe/internal/pipeline"
	"bandscribe/internal/score"
	"bandscribe/internal/transcription"
)

// ChordDetectionRequest selects inclusive, zero-based bars on a particular
// revision. Results are suggestions and do not modify the score.
type ChordDetectionRequest struct {
	Version
	TrackID  string `json:"track_id"`
	FirstBar int    `json:"first_bar"`
	LastBar  int    `json:"last_bar"`
}

type ChordDetectionResult struct {
	Version
	TrackID    string        `json:"track_id"`
	Candidates []score.Chord `json:"candidates"`
}

// DetectChords reuses the score editor's chord inference across the whole
// selected range. Confidence is the existing note-derived heuristic.
func DetectChords(project string, request ChordDetectionRequest) (ChordDetectionResult, error) {
	record, err := readVersion(project, request.Version)
	if err != nil {
		return ChordDetectionResult{}, err
	}
	track, err := songTrack(record.Score, request.TrackID)
	if err != nil {
		return ChordDetectionResult{}, err
	}
	if track.Kind == "drums" || request.FirstBar < 0 || request.LastBar < request.FirstBar || request.LastBar >= len(record.Score.Bars) {
		return ChordDetectionResult{}, fmt.Errorf("%w: a pitched track and valid inclusive bar range are required", ErrInvalid)
	}
	voices := layout.TrackVoices(track, record.Score.Bars)
	candidates := nonNil(inferChords(track, voices[request.FirstBar:request.LastBar+1], request.FirstBar))
	if _, err := readVersion(project, request.Version); err != nil {
		return ChordDetectionResult{}, err
	}
	return ChordDetectionResult{Version: request.Version, TrackID: request.TrackID, Candidates: candidates}, nil
}

// RegionDetectionRequest selects seconds in an existing separated WAV stem.
// The returned onsets and offsets are absolute seconds in that stem.
type RegionDetectionRequest struct {
	StemPath string          `json:"stem_path"`
	Family   string          `json:"family"`
	Start    float64         `json:"start"`
	End      float64         `json:"end"`
	Config   pipeline.Config `json:"config"`
}

type RegionDetectionResult struct {
	Candidates []transcription.Note `json:"candidates"`
}

// DetectRegion reruns the configured transcription models and their existing
// consensus. It returns candidates only and never changes a score revision.
func DetectRegion(ctx context.Context, runtime *pipeline.Runtime, request RegionDetectionRequest) (RegionDetectionResult, error) {
	if runtime == nil || request.StemPath == "" {
		return RegionDetectionResult{}, fmt.Errorf("%w: runtime and stem path are required", ErrInvalid)
	}
	notes, err := runtime.TranscribeRegion(ctx, request.StemPath, request.Config, request.Family, request.Start, request.End)
	if err != nil {
		return RegionDetectionResult{}, err
	}
	return RegionDetectionResult{Candidates: nonNil(notes)}, nil
}
