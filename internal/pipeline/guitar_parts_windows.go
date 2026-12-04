package pipeline

import (
	"slices"
	"time"

	"bandscribe/internal/audio"
	"bandscribe/internal/pyfmt"
	"bandscribe/internal/stereo"
	"bandscribe/internal/symbolic"
	"bandscribe/internal/transcription"
)

// guitarParts reads the stereo layout of the guitar stem and returns its left
// and right parts when they hold different guitars (or the user asked to split
// by pan), so each is transcribed on its own. Otherwise it returns nil and the
// stem is transcribed whole, as before. The layout goes into the manifest.
func (run *run) guitarParts(stems map[string]audio.Samples, activity map[string]transcription.Activity) (string, []audio.Samples) {
	guitar, exists := stems["guitar"]
	if run.config.GuitarParts == symbolic.GuitarPartsCombined || !exists || !activity["guitar"].Present ||
		!slices.Contains(run.config.Instruments, "guitar") || run.config.StemOverrides["guitar"] == "absent" {
		return "", nil
	}
	started := time.Now()
	layout := stereo.Analyze(guitar)
	split := layout.Kind == stereo.Split || run.config.GuitarParts == symbolic.GuitarPartsPan && guitar.Channels == 2
	record := map[string]any{"kind": layout.Kind, "left": pyfmt.Round(layout.Left, 3), "right": pyfmt.Round(layout.Right, 3),
		"onset_correlation": pyfmt.Round(layout.Onsets, 3), "split": split}
	var parts []audio.Samples
	if split {
		both := stereo.Parts(guitar)
		parts = both[:]
	}
	record["seconds"] = elapsed(started)
	run.manifest.GuitarLayout = record
	return layout.Kind, parts
}
