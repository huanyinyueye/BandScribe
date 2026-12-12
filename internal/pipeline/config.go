package pipeline

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strings"

	"bandscribe/internal/instrumentsettings"
	"bandscribe/internal/symbolic"
	"bandscribe/internal/tab"
	"gopkg.in/yaml.v3"
)

type Config struct {
	symbolic.Config
	Profile            string                       `json:"profile"`
	Primary            string                       `json:"separator_primary"`
	Secondary          *string                      `json:"separator_secondary"`
	BlendWeights       map[string]float64           `json:"blend_weights"`
	MixVote            *string                      `json:"mix_vote"`
	PitchEnsemble      PitchEnsemble                `json:"pitch_ensemble"`
	PowerChordFamilies []string                     `json:"power_chord_families"`
	BeatModel          string                       `json:"beat_model"`
	Exports            []string                     `json:"exports"`
	ReuseCache         bool                         `json:"reuse_cache"`
	StemsOnly          bool                         `json:"stems_only,omitempty"` // stop after separation and the stem check, to let the listener pick parts
	StemOverrides      map[string]string            `json:"stem_overrides"`
	InstrumentSettings *instrumentsettings.Settings `json:"instrument_settings,omitempty"`
}

type PitchEnsemble struct {
	Shifts   []int    `json:"shifts" yaml:"shifts"`
	MinVotes int      `json:"min_votes" yaml:"min_votes"`
	Families []string `json:"families" yaml:"families"`
}

type defaults struct {
	Schema     int `yaml:"schema_version"`
	Separation struct {
		Primary      string             `yaml:"primary"`
		Secondary    *string            `yaml:"secondary"`
		BlendWeights map[string]float64 `yaml:"blend_weights"`
	} `yaml:"separation"`
	Transcription struct {
		Pitched            []string      `yaml:"pitched"`
		Drums              []string      `yaml:"drums"`
		MixVote            *string       `yaml:"mix_vote"`
		PitchEnsemble      PitchEnsemble `yaml:"pitch_ensemble"`
		PowerChordFamilies []string      `yaml:"power_chord_families"`
		MonophonicFamilies []string      `yaml:"monophonic_families"`
	} `yaml:"transcription"`
	BeatModel  string `yaml:"beats"`
	Thresholds struct {
		LowConfidence      float64 `yaml:"low_confidence"`
		OnsetTolerance     float64 `yaml:"onset_tolerance"`
		DrumOnsetTolerance float64 `yaml:"drum_onset_tolerance"`
	} `yaml:"thresholds"`
	Tab struct {
		MaxSpan      int                `yaml:"max_span"`
		GuitarDP     map[string]float64 `yaml:"guitar_dp"`
		GuitarTuning string             `yaml:"guitar_tuning"`
		BassTuning   string             `yaml:"bass_tuning"`
	} `yaml:"tab"`
	Instruments []string             `yaml:"instruments"`
	Profiles    map[string]yaml.Node `yaml:"profiles"`
}

var families = []string{"vocals", "drums", "bass", "guitar", "piano", "other"}

func LoadConfig(path, profile string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	var base defaults
	if err := yaml.Unmarshal(data, &base); err != nil {
		return Config{}, fmt.Errorf("read %s: %w", path, err)
	}
	if base.Schema != 1 {
		return Config{}, fmt.Errorf("%s: expected schema_version 1", path)
	}
	if profile == "" {
		profile = "quality"
	}
	override, ok := base.Profiles[profile]
	if !ok {
		return Config{}, fmt.Errorf("unknown profile %q", profile)
	}
	if err := override.Decode(&base); err != nil {
		return Config{}, fmt.Errorf("read profile %s: %w", profile, err)
	}
	config := Config{
		Config: symbolic.Config{
			Instruments: base.Instruments, PitchedBackends: base.Transcription.Pitched,
			DrumBackends: base.Transcription.Drums, MonophonicFamilies: base.Transcription.MonophonicFamilies,
			LowConfidence: base.Thresholds.LowConfidence,
			OnsetTolerance: base.Thresholds.OnsetTolerance, DrumOnsetTolerance: base.Thresholds.DrumOnsetTolerance,
			GuitarTuning: base.Tab.GuitarTuning, BassTuning: base.Tab.BassTuning,
			MaxSpan: base.Tab.MaxSpan, GuitarDP: base.Tab.GuitarDP,
		},
		Profile: profile, Primary: base.Separation.Primary, Secondary: base.Separation.Secondary,
		BlendWeights: base.Separation.BlendWeights, MixVote: base.Transcription.MixVote,
		PitchEnsemble: base.Transcription.PitchEnsemble, PowerChordFamilies: base.Transcription.PowerChordFamilies,
		BeatModel: base.BeatModel, Exports: []string{"gp", "gp5", "midi", "musicxml"},
		ReuseCache: true, StemOverrides: map[string]string{},
	}
	return config, config.Validate()
}

func (config Config) Validate() error {
	for _, group := range [][]string{config.Instruments, config.PowerChordFamilies, config.MonophonicFamilies, config.PitchEnsemble.Families} {
		for _, family := range group {
			if !slices.Contains(families, family) {
				return fmt.Errorf("unknown instrument %q", family)
			}
		}
	}
	if math.IsNaN(config.LowConfidence) || config.LowConfidence < 0 || config.LowConfidence > 1 {
		return fmt.Errorf("low_confidence must be in [0, 1]")
	}
	if len(config.PitchedBackends) == 0 {
		return fmt.Errorf("at least one pitched transcriber is required")
	}
	for _, format := range config.Exports {
		switch format {
		case "gp", "gp5", "midi", "musicxml":
		default:
			return fmt.Errorf("unknown export format %q", format)
		}
	}
	switch config.GuitarParts {
	case symbolic.GuitarPartsAuto, symbolic.GuitarPartsCombined, symbolic.GuitarPartsPan:
	default:
		return fmt.Errorf("unknown guitar_parts %q (expected auto, combined or pan)", config.GuitarParts)
	}
	for key, weight := range config.GuitarDP {
		switch key {
		case "open_bonus", "high_fret_weight", "span_weight", "move_weight", "string_jump_weight", "pause_reset":
		default:
			return fmt.Errorf("unknown guitar_dp weight %q", key)
		}
		if math.IsNaN(weight) || math.IsInf(weight, 0) {
			return fmt.Errorf("guitar_dp.%s must be finite", key)
		}
	}
	ensemble := config.PitchEnsemble
	if len(ensemble.Shifts)+len(ensemble.Families)+ensemble.MinVotes != 0 {
		if len(ensemble.Shifts) == 0 || slices.Contains(ensemble.Shifts, 0) {
			return fmt.Errorf("pitch_ensemble.shifts must be non-zero semitone integers")
		}
		if ensemble.MinVotes < 1 || ensemble.MinVotes > len(ensemble.Shifts)+1 {
			return fmt.Errorf("pitch_ensemble.min_votes must be between 1 and runs")
		}
	}
	for _, tuning := range []struct{ key, family string }{{config.GuitarTuning, "guitar"}, {config.BassTuning, "bass"}} {
		if tuning.key == "custom" {
			if len(config.CustomStrings[tuning.family]) == 0 {
				return fmt.Errorf("%s: custom tuning needs strings from the instrument settings", tuning.family)
			}
		} else if tuning.key != "auto" {
			if _, err := tab.Lookup(tuning.key, tuning.family); err != nil {
				return err
			}
		}
	}
	if strings.TrimSpace(config.Primary) == "" || strings.TrimSpace(config.BeatModel) == "" {
		return fmt.Errorf("separation and beat models are required")
	}
	return nil
}
