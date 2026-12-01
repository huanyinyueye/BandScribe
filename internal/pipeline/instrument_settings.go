package pipeline

import (
	"errors"
	"io/fs"
	"maps"
	"slices"
	"strconv"

	"bandscribe/internal/instrumentsettings"
	"bandscribe/internal/notation"
	"bandscribe/internal/score"
	"bandscribe/internal/symbolic"
	"bandscribe/internal/transcription"
)

// withSavedInstrumentSettings applies the user's saved instrument settings,
// if any, to a freshly loaded profile. Every adapter (desktop, web, CLI)
// builds its job config through Runtime.Config, so they all start from the
// saved settings and may still override fields for one run.
func (config Config) withSavedInstrumentSettings() (Config, error) {
	path, err := instrumentsettings.DefaultPath()
	if err != nil {
		return config, nil
	}
	settings, err := instrumentsettings.Load(path)
	if errors.Is(err, fs.ErrNotExist) {
		return config, nil
	}
	if err != nil {
		return Config{}, err
	}
	return config.WithInstrumentSettings(settings)
}

// WithInstrumentSettings applies a validated preferences document to a pipeline
// configuration: enabled families in their order, tunings, capo and
// quantization. The document rides along for the post-recognition arrangement.
func (config Config) WithInstrumentSettings(settings instrumentsettings.Settings) (Config, error) {
	if err := settings.Validate(); err != nil {
		return Config{}, err
	}
	config.Instruments = nil
	config.CustomStrings, config.Capo, config.Quantization = nil, nil, nil
	for _, item := range settings.Instruments {
		if !item.Enabled {
			continue
		}
		config.Instruments = append(config.Instruments, item.Family)
		switch item.Family {
		case "guitar":
			config.GuitarTuning = item.Tuning
		case "bass":
			config.BassTuning = item.Tuning
		}
		if item.Tuning == "custom" {
			if config.CustomStrings == nil {
				config.CustomStrings = map[string][]int{}
			}
			config.CustomStrings[item.Family] = slices.Clone(item.Strings)
		}
		if item.Capo > 0 {
			if config.Capo == nil {
				config.Capo = map[string]int{}
			}
			config.Capo[item.Family] = item.Capo
		}
		if item.Quantization.Grid != "auto" || item.Quantization.Triplets != "auto" {
			if config.Quantization == nil {
				config.Quantization = map[string]notation.Preference{}
			}
			config.Quantization[item.Family] = notation.Preference{Grid: item.Quantization.Grid, Triplets: item.Quantization.Triplets}
		}
	}
	// Clone so later adapter edits cannot alter a queued run.
	copied := settings
	copied.Instruments = slices.Clone(settings.Instruments)
	for i := range copied.Instruments {
		src, dst := settings.Instruments[i], &copied.Instruments[i]
		dst.Strings = slices.Clone(src.Strings)
		if src.SplitPoint != nil {
			v := *src.SplitPoint
			dst.SplitPoint = &v
		}
		dst.DrumMap = maps.Clone(src.DrumMap)
		dst.Techniques = maps.Clone(src.Techniques)
	}
	config.InstrumentSettings = &copied
	return config, config.Validate()
}

func (config Config) instrumentSetting(family string) *instrumentsettings.Instrument {
	if config.InstrumentSettings != nil {
		for i := range config.InstrumentSettings.Instruments {
			if config.InstrumentSettings.Instruments[i].Family == family {
				return &config.InstrumentSettings.Instruments[i]
			}
		}
	}
	return nil
}

func mapDrumNotes(notes []transcription.Note, mapping map[string]int) {
	for i := range notes {
		if pitch, ok := mapping[strconv.Itoa(notes[i].Pitch)]; ok {
			notes[i].Pitch = pitch
		}
	}
}

// applyInstrumentArrangement runs after recognition and before score persistence/export.
func (config Config) applyInstrumentArrangement(result *symbolic.Result) {
	if config.InstrumentSettings == nil {
		return
	}
	if drums := config.instrumentSetting("drums"); drums != nil {
		mapDrumNotes(result.Notes["drums"], drums.DrumMap)
	}
	for i := range result.Score.Tracks {
		track := &result.Score.Tracks[i]
		item := config.instrumentSetting(track.Family)
		if item == nil {
			continue
		}
		if track.Info == nil {
			track.Info = map[string]any{}
		}
		track.Info["notation_preference"] = item.Notation
		if item.SplitPoint != nil {
			track.Info["keyboard_split_point"] = *item.SplitPoint
		}
		// Technique detection only proposes marks for review; the settings
		// say which kinds to propose and from what confidence. Nothing here
		// writes a technique onto a note.
		suggest := map[string]float64{}
		for name, technique := range item.Techniques {
			if technique.Enabled {
				suggest[name] = technique.Confidence
			}
		}
		if len(suggest) > 0 {
			track.Info["technique_suggestions"] = suggest
		}
		if config.Strict && item.LowConfidence != config.LowConfidence {
			result.Warnings = append(result.Warnings, track.Family+": strict mode filters using the global confidence threshold before the per-instrument marker is applied")
		}
		for n := range track.Notes {
			note := &track.Notes[n]
			note.LowConf = note.Conf < item.LowConfidence
			if track.Family == "drums" {
				if pitch, ok := item.DrumMap[strconv.Itoa(note.Pitch)]; ok {
					note.Pitch = pitch
				}
			}
		}
	}
	order := map[string]int{}
	for i, item := range config.InstrumentSettings.Instruments {
		order[item.Family] = i
	}
	slices.SortStableFunc(result.Score.Tracks, func(a, b score.Track) int { return order[a.Family] - order[b.Family] })
}
