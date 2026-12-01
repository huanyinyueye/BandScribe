// Package instrumentsettings owns the shared, persistent transcription preferences.
package instrumentsettings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"bandscribe/internal/tab"
)

// Settings is a complete versioned document. String pitches are MIDI notes, highest string first.
type Settings struct {
	Version     int          `json:"version"`
	Instruments []Instrument `json:"instruments"`
}
type Instrument struct {
	Family        string               `json:"family"`
	Enabled       bool                 `json:"enabled"`
	Tuning        string               `json:"tuning,omitempty"`
	Strings       []int                `json:"strings,omitempty"`
	Capo          int                  `json:"capo,omitempty"`
	Notation      string               `json:"notation"`
	LowConfidence float64              `json:"low_confidence"`
	Quantization  Quantization         `json:"quantization"`
	Techniques    map[string]Technique `json:"techniques,omitempty"`
	DrumMap       map[string]int       `json:"drum_map,omitempty"`
	SplitPoint    *int                 `json:"split_point,omitempty"`
}
type Quantization struct {
	Grid     string `json:"grid"`     // auto, 1/4, 1/8, 1/16, 1/32
	Triplets string `json:"triplets"` // auto, prefer, avoid
}
type Technique struct {
	Enabled    bool    `json:"enabled"`
	Confidence float64 `json:"confidence"`
}

func Defaults() Settings {
	families := []string{"vocals", "guitar", "piano", "other", "bass", "drums"}
	out := Settings{Version: 1, Instruments: make([]Instrument, 0, len(families))}
	for _, family := range families {
		item := Instrument{Family: family, Enabled: true, Notation: "staff", LowConfidence: 0.5, Quantization: Quantization{Grid: "auto", Triplets: "auto"}}
		item.Techniques = map[string]Technique{}
		for _, name := range TechniqueNames(family) {
			// Detection stays off by default: detected techniques are only ever
			// review suggestions, and the current detector is not accurate yet.
			item.Techniques[name] = Technique{Enabled: false, Confidence: 0.8}
		}
		switch family {
		case "guitar":
			item.Tuning, item.Notation = "auto", "tab"
		case "bass":
			item.Tuning, item.Notation = "auto", "tab"
		case "drums":
			item.Notation = "drums"
			item.DrumMap = map[string]int{}
			for _, voice := range DrumVoices {
				item.DrumMap[strconv.Itoa(voice.Pitch)] = voice.Pitch
			}
		case "piano":
			item.Notation = "grand_staff"
			split := 60
			item.SplitPoint = &split
		}
		out.Instruments = append(out.Instruments, item)
	}
	return out
}

// PathEnv overrides the settings file location (tests, portable installs and agents).
const PathEnv = "BANDSCRIBE_INSTRUMENT_SETTINGS"

// DefaultPath returns the per-user settings location; callers decide when to load it.
func DefaultPath() (string, error) {
	if path := os.Getenv(PathEnv); path != "" {
		return filepath.Abs(path)
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "BandScribe", "instrument-settings.json"), nil
}

// Load requires a complete document and rejects unknown fields and trailing JSON.
func Load(path string) (Settings, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Settings{}, err
	}
	return Decode(bytes.NewReader(data))
}

// LoadOrDefaults returns the saved document, or the defaults when none is saved.
func LoadOrDefaults(path string) (Settings, bool, error) {
	s, err := Load(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Defaults(), false, nil
	}
	return s, err == nil, err
}

// Reset removes the saved document so every reader falls back to the defaults.
func Reset(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Decode parses one complete, valid document, as Load does for a file.
func Decode(r io.Reader) (Settings, error) {
	var s Settings
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return Settings{}, fmt.Errorf("decode instrument settings: %w", err)
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		if err == nil {
			err = fmt.Errorf("unexpected trailing JSON")
		}
		return Settings{}, err
	}
	if err := s.Validate(); err != nil {
		return Settings{}, err
	}
	return s, nil
}

// Save validates and atomically replaces the document in the destination directory.
func Save(path string, s Settings) error {
	if err := s.Validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".instrument-settings-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(append(data, '\n')); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (s Settings) Validate() error {
	if s.Version != 1 {
		return fmt.Errorf("unsupported instrument settings version %d", s.Version)
	}
	families := []string{"vocals", "guitar", "piano", "other", "bass", "drums"}
	seen := map[string]bool{}
	for _, item := range s.Instruments {
		if !slices.Contains(families, item.Family) || seen[item.Family] {
			return fmt.Errorf("unknown or duplicate instrument %q", item.Family)
		}
		seen[item.Family] = true
		if math.IsNaN(item.LowConfidence) || math.IsInf(item.LowConfidence, 0) || item.LowConfidence < 0 || item.LowConfidence > 1 {
			return fmt.Errorf("%s: low_confidence must be in [0,1]", item.Family)
		}
		if !slices.Contains([]string{"auto", "1/4", "1/8", "1/16", "1/32"}, item.Quantization.Grid) || !slices.Contains([]string{"auto", "prefer", "avoid"}, item.Quantization.Triplets) {
			return fmt.Errorf("%s: invalid quantization", item.Family)
		}
		if !slices.Contains([]string{"staff", "tab", "drums", "numbered", "grand_staff"}, item.Notation) {
			return fmt.Errorf("%s: invalid notation %q", item.Family, item.Notation)
		}
		if item.Capo < 0 || item.Capo > 24 {
			return fmt.Errorf("%s: capo must be 0..24", item.Family)
		}
		if item.Family == "guitar" || item.Family == "bass" {
			if item.Tuning != "auto" && item.Tuning != "custom" {
				if _, err := tab.Lookup(item.Tuning, item.Family); err != nil {
					return err
				}
			}
			if item.Tuning == "custom" {
				if counts := StringCounts(item.Family); !slices.Contains(counts, len(item.Strings)) {
					return fmt.Errorf("%s: custom tuning needs %d to %d strings", item.Family, counts[0], counts[len(counts)-1])
				}
				for i, p := range item.Strings {
					if p < 0 || p > 127 || (i > 0 && p >= item.Strings[i-1]) {
						return fmt.Errorf("%s: strings must be descending MIDI pitches", item.Family)
					}
				}
			} else if len(item.Strings) != 0 {
				return fmt.Errorf("%s: strings require custom tuning", item.Family)
			}
		} else if item.Tuning != "" || len(item.Strings) > 0 || item.Capo != 0 {
			return fmt.Errorf("%s: tuning and capo only apply to strings", item.Family)
		}
		if item.SplitPoint != nil && (item.Family != "piano" || *item.SplitPoint < 0 || *item.SplitPoint > 127) {
			return fmt.Errorf("%s: invalid split point", item.Family)
		}
		if item.Family != "drums" && len(item.DrumMap) > 0 {
			return fmt.Errorf("%s: drum map requires drums", item.Family)
		}
		for from, to := range item.DrumMap {
			n, err := strconv.Atoi(from)
			if err != nil || strconv.Itoa(n) != from || n < 0 || n > 127 || to < 0 || to > 127 {
				return fmt.Errorf("invalid drum mapping %q: %d", from, to)
			}
		}
		for name, technique := range item.Techniques {
			if !slices.Contains(TechniqueNames(item.Family), name) || math.IsNaN(technique.Confidence) || math.IsInf(technique.Confidence, 0) || technique.Confidence < 0 || technique.Confidence > 1 {
				return fmt.Errorf("%s: invalid technique %q", item.Family, name)
			}
		}
	}
	if len(seen) != len(families) {
		return fmt.Errorf("instrument settings must contain all six families")
	}
	return nil
}
