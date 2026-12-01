package pipeline

import (
	"fmt"
	"slices"
	"strconv"

	"bandscribe/internal/instrumentsettings"
	"bandscribe/internal/score"
	"bandscribe/internal/symbolic"
	"bandscribe/internal/transcription"
)

// WithInstrumentSettings applies a validated preferences document to a pipeline
// configuration. Adapters should call this after loading their normal profile.
func (config Config) WithInstrumentSettings(settings instrumentsettings.Settings) (Config, error) {
	if err := settings.Validate(); err != nil {
		return Config{}, err
	}
	config.Instruments = nil
	for _, item := range settings.Instruments {
		if item.Enabled && (item.Tuning == "custom" || item.Capo != 0) {
			return Config{}, fmt.Errorf("%s: custom tuning and capo are not yet supported by the transcription pipeline", item.Family)
		}
		if item.Enabled {
			config.Instruments = append(config.Instruments, item.Family)
		}
		if item.Enabled {
			switch item.Family {
			case "guitar":
				config.GuitarTuning = item.Tuning
			case "bass":
				config.BassTuning = item.Tuning
			}
		}
	}
	// Copy via JSON-independent value cloning so subsequent adapter edits cannot alter a run.
	copied := settings
	copied.Instruments = slices.Clone(settings.Instruments)
	for i := range copied.Instruments {
		src, dst := settings.Instruments[i], &copied.Instruments[i]
		dst.Strings = slices.Clone(src.Strings)
		if src.SplitPoint != nil {
			v := *src.SplitPoint
			dst.SplitPoint = &v
		}
		if src.DrumMap != nil {
			dst.DrumMap = make(map[string]int, len(src.DrumMap))
			for k, v := range src.DrumMap {
				dst.DrumMap[k] = v
			}
		}
		if src.Techniques != nil {
			dst.Techniques = make(map[string]instrumentsettings.Technique, len(src.Techniques))
			for k, v := range src.Techniques {
				dst.Techniques[k] = v
			}
		}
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
		if item.Quantization.Grid != "auto" || item.Quantization.Triplets != "auto" {
			result.Warnings = append(result.Warnings, fmt.Sprintf("%s: quantization preferences are saved but not yet applied", item.Family))
		}
		if len(item.Techniques) > 0 {
			result.Warnings = append(result.Warnings, fmt.Sprintf("%s: technique preferences are saved but not yet applied", item.Family))
		}
		if config.Strict && item.LowConfidence != config.LowConfidence {
			result.Warnings = append(result.Warnings, fmt.Sprintf("%s: strict mode filters using the global confidence threshold before the per-instrument marker is applied", item.Family))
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
