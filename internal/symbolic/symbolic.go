package symbolic

import (
	"cmp"
	"fmt"
	"maps"
	"slices"

	"bandscribe/internal/analysis"
	"bandscribe/internal/notation"
	"bandscribe/internal/pyfmt"
	"bandscribe/internal/score"
	"bandscribe/internal/tab"
	"bandscribe/internal/transcription"
)

type Config struct {
	Title              string             `json:"title"`
	Instruments        []string           `json:"instruments"`
	PitchedBackends    []string           `json:"pitched_transcribers"`
	DrumBackends       []string           `json:"drum_transcribers"`
	PowerChordFamilies []string           `json:"power_chord_families,omitempty"`
	MonophonicFamilies []string           `json:"monophonic_families,omitempty"`
	OnsetTolerance     float64            `json:"onset_tolerance"`
	DrumOnsetTolerance float64            `json:"drum_onset_tolerance"`
	Strict             bool               `json:"strict"`
	LowConfidence      float64            `json:"low_confidence"`
	GuitarTuning       string             `json:"guitar_tuning"`
	BassTuning         string             `json:"bass_tuning"`
	MaxSpan            int                `json:"max_span"`
	GuitarDP           map[string]float64 `json:"guitar_dp"`
	// SplitGuitars writes the guitar as a rhythm and a lead track split by
	// register (score.SplitRegister) instead of one combined track. Off by
	// default: it cannot tell whether a song really has two guitars.
	SplitGuitars bool `json:"split_guitars,omitempty"`
	// GuitarParts says how a stereo guitar stem becomes parts: "" reads the
	// stereo layout (internal/stereo) and transcribes the left and right parts
	// separately only when they hold different guitars; "combined" never splits;
	// "pan" always splits a stereo stem by its sides.
	GuitarParts string `json:"guitar_parts,omitempty"`
	// Per-family preferences from the instrument settings. CustomStrings is
	// read when a family's tuning key is "custom" (MIDI, highest first).
	CustomStrings map[string][]int               `json:"custom_strings,omitempty"`
	Capo          map[string]int                 `json:"capo,omitempty"`
	Quantization  map[string]notation.Preference `json:"quantization,omitempty"`
}

type Input struct {
	Config        Config                                         `json:"config"`
	Raw           map[string]map[string][]transcription.Note     `json:"raw"`
	PitchRejected map[string][]transcription.Note                `json:"pitch_rejected,omitempty"`
	Pitched       []string                                       `json:"pitched"`
	Drums         bool                                           `json:"drums"`
	MixNotes      []transcription.Note                           `json:"mix_notes"`
	Activity      map[string]transcription.Activity              `json:"activity"`
	Confidence    map[string]transcription.Confidence            `json:"confidence"`
	LocalPower    func(string, float64) float64                  `json:"-"`
	SourceAudio   string                                         `json:"source_audio"`
	AudioTitle    string                                         `json:"audio_title"`
	Beats         []float64                                      `json:"beats"`
	Downbeats     []float64                                      `json:"downbeats"`
	BarFeatures   func([]analysis.MeterBar) ([][]float64, error) `json:"-"`
	Stage         func(string, string) error                     `json:"-"`
	// GuitarLayout is the stereo layout of the guitar stem (stereo.Centered,
	// Doubled or Split); "" when it was not read.
	GuitarLayout string `json:"guitar_layout,omitempty"`
}

// Guitar part modes (Config.GuitarParts).
const (
	GuitarPartsAuto     = ""
	GuitarPartsCombined = "combined"
	GuitarPartsPan      = "pan"
)

type Result struct {
	Score          *score.Score                    `json:"score"`
	Analysis       map[string]any                  `json:"analysis"`
	Consensus      map[string][]transcription.Note `json:"consensus"`
	Notes          map[string][]transcription.Note `json:"notes"`
	GuitarOverflow []transcription.Note            `json:"-"`
	Stats          map[string]any                  `json:"stats"`
	Attribution    transcription.Attribution       `json:"attribution"`
	Warnings       []string                        `json:"warnings"`
}

func Build(input Input) (*Result, error) {
	result := &Result{
		Consensus:   map[string][]transcription.Note{},
		Notes:       map[string][]transcription.Note{},
		Stats:       map[string]any{},
		Attribution: transcription.NewAttribution(),
		Warnings:    []string{},
	}
	if err := result.vote(input); err != nil {
		return nil, err
	}
	if input.Stage != nil {
		if err := input.Stage("tab", "assigning strings and frets"); err != nil {
			return nil, err
		}
	}
	tabInfo, err := result.assignTab(input.Config)
	if err != nil {
		return nil, err
	}
	if input.Stage != nil {
		if err := input.Stage("notation", "quantising and building the score"); err != nil {
			return nil, err
		}
	}
	if err := result.buildScore(input, tabInfo); err != nil {
		return nil, err
	}
	return result, nil
}

func (result *Result) vote(input Input) error {
	cfg, log := input.Config, &result.Attribution
	var available []string
	for _, backend := range cfg.PitchedBackends {
		if _, exists := input.Raw[backend]; exists {
			available = append(available, backend)
		}
	}
	if len(input.Pitched) > 0 {
		switch len(available) {
		case 0:
			return fmt.Errorf("no pitched transcriber is available; see manifest.json 'unavailable'")
		case 1:
			result.Warnings = append(result.Warnings,
				fmt.Sprintf("only %s is available: pitched notes have no second opinion", available[0]))
		}
	}
	for _, family := range input.Pitched {
		primary := input.Raw[available[0]][family]
		var secondary []transcription.Note
		if len(available) > 1 {
			secondary = append([]transcription.Note{}, input.Raw[available[1]][family]...)
		}
		monophonicDropped := 0
		if slices.Contains(cfg.MonophonicFamilies, family) {
			var dropped []transcription.Note
			primary, dropped = transcription.KeepLowestSimultaneous(primary, cfg.OnsetTolerance)
			for _, note := range dropped {
				log.Remove(note, "monophonic harmonic filter: higher simultaneous note")
			}
			monophonicDropped = len(dropped)
			if secondary != nil {
				secondary, _ = transcription.KeepLowestSimultaneous(secondary, cfg.OnsetTolerance)
			}
		}
		var options transcription.ConsensusOptions
		if len(available) > 1 && available[0] == "muscriptor_medium" && available[1] == "dettato" {
			options = transcription.ConsensusOptions{
				Family:                  family,
				Rejected:                input.PitchRejected[family],
				PowerChordOctaveFilter:  slices.Contains(cfg.PowerChordFamilies, family),
				SecondaryOnlyThreshold:  0.80,
				SecondaryOnlyMinDur:     0.08,
				SecondaryOnlyMonophonic: slices.Contains(cfg.MonophonicFamilies, family),
			}
		}
		notes, stats := consensusByPart(primary, secondary, cfg.OnsetTolerance, options)
		counts := map[string]any{"matched": stats.Matched, "primary_only": stats.PrimaryOnly,
			"secondary_only": stats.SecondaryOnly, "agreement": pyfmt.Round(stats.Agreement(), 3)}
		if stats.Rescued > 0 {
			counts["rescued"] = stats.Rescued
		}
		if stats.SecondaryAdded > 0 {
			counts["secondary_added"] = stats.SecondaryAdded
		}
		if monophonicDropped > 0 {
			counts["monophonic_dropped"] = monophonicDropped
		}
		result.Consensus[family] = append([]transcription.Note{}, notes...)
		result.Stats[family] = counts
		if family == "guitar" && len(available) == 1 && available[0] != "muscriptor_medium" &&
			slices.Contains(cfg.PowerChordFamilies, family) {
			var err error
			notes, err = FilterSingleBackendOctaves(notes, cfg, log)
			if err != nil {
				return err
			}
		}
		notes = transcription.FilterStem(notes, family, input.Activity[family], input.Confidence[family], true, log)
		transcription.VoteWithMix(notes, family, input.MixNotes, cfg.OnsetTolerance)
		result.Notes[family] = notes
	}
	if input.LocalPower != nil {
		transcription.ResolveLeakage(result.Notes, input.Pitched, input.LocalPower, cfg.OnsetTolerance, log)
	}
	added, err := transcription.PromoteFromOther(result.Notes, input.MixNotes, input.Activity["other"],
		cfg.Instruments, cfg.OnsetTolerance, log)
	if err != nil {
		return err
	}
	order := append(slices.Clone(input.Pitched), added...)
	if input.Drums {
		result.voteDrums(input)
		order = append(order, "drums")
	}
	if cfg.Strict {
		for _, family := range order {
			result.Notes[family] = slices.DeleteFunc(result.Notes[family], func(note transcription.Note) bool {
				if note.Confidence >= cfg.LowConfidence {
					return false
				}
				log.Remove(note, "strict mode: below the confidence threshold")
				return true
			})
		}
	}
	return nil
}

func (result *Result) voteDrums(input Input) {
	var detailed []transcription.Note
	for _, backend := range input.Config.DrumBackends {
		if notes, exists := input.Raw[backend]; exists && backend != "adtof" {
			detailed = notes["drums"]
			break
		}
	}
	coarse := input.Raw["adtof"]["drums"]
	if detailed == nil || coarse == nil {
		result.Warnings = append(result.Warnings, "drums: only one drum transcriber is available (no second opinion)")
	}
	notes, stats, discarded := transcription.VoteDrums(detailed, coarse, input.Config.DrumOnsetTolerance, false)
	result.Stats["drums"] = map[string]any{"matched": stats.Matched, "primary_only": stats.PrimaryOnly,
		"secondary_only": stats.SecondaryOnly, "non_kit_discarded": discarded}
	result.Consensus["drums"] = append([]transcription.Note{}, notes...)
	notes = transcription.FilterStem(notes, "drums", input.Activity["drums"], input.Confidence["drums"],
		false, &result.Attribution)
	result.Notes["drums"] = transcription.FlagLimbOverload(notes, 0.02)
}

type tabDetails struct {
	Tuning        string    `json:"tuning"`
	Name          string    `json:"name"`
	Auto          bool      `json:"auto"`
	Reason        *string   `json:"reason,omitempty"`
	AmbiguousWith *[]string `json:"ambiguous_with,omitempty"`
	Weights       any       `json:"dp_weights"`
	Unplaced      int       `json:"unplaced"`
	Strings       []int     `json:"strings"`
	Capo          int       `json:"capo,omitempty"`
}

func configuredTuning(cfg Config, family, key string) (tab.Tuning, error) {
	if key == "custom" {
		strings := cfg.CustomStrings[family]
		if len(strings) == 0 {
			return tab.Tuning{}, fmt.Errorf("%s: custom tuning has no strings", family)
		}
		return tab.Tuning{Key: "custom", Name: "Custom", Instrument: family, Strings: slices.Clone(strings)}, nil
	}
	return tab.Lookup(key, family)
}

func (result *Result) assignTab(cfg Config) (map[string]tabDetails, error) {
	info := map[string]tabDetails{}
	for _, setting := range []struct{ family, key string }{{"guitar", cfg.GuitarTuning}, {"bass", cfg.BassTuning}} {
		notes, exists := result.Notes[setting.family]
		if !exists {
			continue
		}
		details := tabDetails{Auto: setting.key == "auto", Weights: "code defaults"}
		var tuning tab.Tuning
		if details.Auto {
			suggestion, err := tab.Suggest(notes, setting.family)
			if err != nil {
				return nil, err
			}
			tuning = suggestion.Tuning
			details.Reason = &suggestion.Reason
			details.AmbiguousWith = &suggestion.AmbiguousWith
		} else {
			var err error
			tuning, err = configuredTuning(cfg, setting.family, setting.key)
			if err != nil {
				return nil, err
			}
		}
		options := tab.DefaultOptions()
		options.MaxSpan = cfg.MaxSpan
		openStrings := tuning.Strings
		if capo := cfg.Capo[setting.family]; capo > 0 {
			// Frets count from the capo, as in Guitar Pro: assign against the
			// sounding strings with the neck shortened by the capo.
			tuning.Strings = make([]int, len(openStrings))
			for index, pitch := range openStrings {
				tuning.Strings[index] = pitch + capo
			}
			options.MaxFret -= capo
			details.Capo = capo
		}
		if setting.family == "guitar" && len(cfg.GuitarDP) > 0 {
			details.Weights = cfg.GuitarDP
			weights := map[string]*float64{
				"open_bonus": &options.OpenBonus, "high_fret_weight": &options.HighFretWeight,
				"span_weight": &options.SpanWeight, "move_weight": &options.MoveWeight,
				"string_jump_weight": &options.StringJumpWeight, "pause_reset": &options.PauseReset,
			}
			for key, value := range cfg.GuitarDP {
				weight, exists := weights[key]
				if !exists {
					return nil, fmt.Errorf("unknown guitar_dp weight %q", key)
				}
				*weight = value
			}
		}
		var placed []transcription.Note
		unplaced := 0
		parts := byPart(notes)
		for part, partNotes := range parts {
			assigned := tab.Assign(partNotes, tuning, options)
			for _, note := range assigned.Unplaced {
				if setting.family == "guitar" && !cfg.SplitGuitars && len(parts) == 1 && part == 0 &&
					note.Confidence >= cfg.LowConfidence && slices.Contains(note.Flags, tab.ChordOverflow) {
					note.String, note.Fret = nil, nil
					result.GuitarOverflow = append(result.GuitarOverflow, note.Flagged(score.TabUnplaced))
					continue
				}
				result.Attribution.Remove(note, fmt.Sprintf("unplayable in %s (no string/fret position)", tuning.Name))
			}
			for _, note := range assigned.Notes {
				note.Part = part
				placed = append(placed, note)
			}
			unplaced += len(assigned.Unplaced)
		}
		if len(parts) > 1 {
			sortNotes(placed)
		}
		result.Notes[setting.family] = placed
		details.Tuning, details.Name, details.Strings = tuning.Key, tuning.Name, openStrings
		details.Unplaced = unplaced
		info[setting.family] = details
	}
	return info, nil
}

var tracks = []struct {
	family, name, kind string
	program            int
}{
	{"vocals", "Vocals", "staff", 52},
	{"guitar", "Guitar (combined)", "tab", 30},
	{"piano", "Piano", "staff", 0},
	{"other", "Other (unidentified)", "staff", 80},
	{"bass", "Bass", "tab", 33},
	{"drums", "Drums", "drums", 0},
}

// gridWeight is how much each track's onsets count when the song's beat
// subdivisions are learned: drums and guitar are the steadiest.
var gridWeight = map[string]float64{"drums": 3, "guitar": 1.5, "bass": 1, "piano": 0.5, "vocals": 0.5, "other": 0.25}

func (result *Result) buildScore(input Input, tabInfo map[string]tabDetails) error {
	tempo, meter, err := analysis.AnalyzeTiming(input.Beats, input.Downbeats)
	if err != nil {
		return err
	}
	first, last := 0.0, 0.0
	if len(tempo.Beats) > 0 {
		last = tempo.Beats[len(tempo.Beats)-1]
	}
	var pitched []transcription.Note
	hasNotes := false
	for _, definition := range tracks {
		for _, note := range result.Notes[definition.family] {
			if !hasNotes {
				first, hasNotes = note.Onset, true
			}
			first, last = min(first, note.Onset), max(last, note.Offset)
			if definition.family != "drums" {
				pitched = append(pitched, note)
			}
		}
	}
	for _, note := range result.GuitarOverflow {
		first, last = min(first, note.Onset), max(last, note.Offset)
	}
	tempo, gridShift := analysis.AlignToOnsets(tempo, gridOnsets(result.Notes))
	for index := range meter.Bars {
		meter.Bars[index].StartTime += gridShift
		meter.Bars[index].EndTime += gridShift
	}
	sections := []analysis.Section{}
	if input.BarFeatures != nil {
		features, err := input.BarFeatures(meter.Bars)
		if err != nil {
			result.Warnings = append(result.Warnings, "section detection failed: "+err.Error())
		} else {
			sections = append(sections, analysis.FindSections(features, meter.Bars)...)
		}
	}
	bars := notation.BuildBars(tempo, meter, first, last, sections)
	title := input.Config.Title
	if title == "" {
		title = input.AudioTitle
	}
	key := analysis.EstimateKey(pitched)
	built := &score.Score{Title: title, Bars: bars, Key: key}
	quantization := map[string]notation.QuantizeStats{}
	var samples []notation.GridSample
	for _, definition := range tracks {
		samples = append(samples, notation.GridSample{Notes: result.Notes[definition.family], Weight: gridWeight[definition.family]})
	}
	priors := notation.LearnGridPriors(samples, bars, tempo)
	for _, definition := range tracks {
		notes := result.Notes[definition.family]
		if len(notes) == 0 {
			continue
		}
		newTrack := func(notes []transcription.Note) (score.Track, notation.QuantizeStats) {
			quantized, grid, stats := notation.QuantizeWith(notes, bars, tempo, definition.kind == "drums", input.Config.LowConfidence,
				input.Config.Quantization[definition.family], priors)
			track := score.Track{ID: definition.family, Family: definition.family, Name: definition.name,
				Kind: definition.kind, MidiProgram: definition.program, Notes: quantized, Grid: grid, Info: map[string]any{}}
			if info, exists := tabInfo[definition.family]; exists {
				track.TuningKey, track.Tuning, track.Capo = &info.Tuning, info.Strings, info.Capo
				track.Info["tuning_name"] = info.Name
			}
			return track, stats
		}
		if definition.family == "guitar" {
			if parts := byPart(notes); len(parts) == 2 {
				first, stats := newTrack(parts[1])
				second, _ := newTrack(parts[2])
				built.Tracks = append(built.Tracks, nameGuitarParts(first, second, parts[1], parts[2])...)
				quantization[definition.family] = stats
				continue
			}
		}
		track, stats := newTrack(notes)
		if definition.family == "guitar" && input.GuitarLayout != "" {
			track.Info["stereo_layout"] = input.GuitarLayout
		}
		if definition.family == "guitar" && input.Config.SplitGuitars {
			if low, high := score.SplitRegister(track.Notes); len(low) >= max(1, len(track.Notes)/20) && len(high) >= max(1, len(track.Notes)/20) {
				lead := track
				lead.ID, lead.Name, lead.Notes, lead.Info = "guitar-2", "Guitar 2 (lead)", high, maps.Clone(track.Info)
				lead.Grid = maps.Clone(track.Grid)
				track.Name, track.Notes = "Guitar 1 (rhythm)", low
				built.Tracks = append(built.Tracks, track, lead)
				quantization[definition.family] = stats
				continue
			}
		}
		built.Tracks = append(built.Tracks, track)
		quantization[definition.family] = stats
		if definition.family == "guitar" && len(result.GuitarOverflow) > 0 {
			staff, _ := newTrack(result.GuitarOverflow)
			staff.ID, staff.Name, staff.Kind = "guitar-unplaced", "Guitar (unplaced)", "staff"
			staff.TuningKey, staff.Tuning, staff.Capo = nil, nil, 0
			delete(staff.Info, "tuning_name")
			staff.Info["staff_clef"] = "G2"
			// Every overflow note needs a look, so count it with the low-confidence notes.
			for index := range staff.Notes {
				staff.Notes[index].LowConf = true
			}
			built.Tracks = append(built.Tracks, staff)
		}
	}
	built.Meta = map[string]any{"source_audio": input.SourceAudio, "low_confidence_threshold": input.Config.LowConfidence,
		"quantize": quantization, "tab": tabInfo}
	result.Score = built
	dominantNumerator, dominantDenominator := meter.Dominant()
	reportBars := make([]map[string]any, 0, len(bars))
	for _, bar := range bars {
		reportBars = append(reportBars, map[string]any{"index": bar.Index, "numerator": bar.Numerator,
			"denominator": bar.Denominator, "start_time": pyfmt.Round(bar.StartTime, 4),
			"bpm": bar.BPM, "section": bar.Section, "confident": bar.Confident})
	}
	result.Analysis = map[string]any{
		"beats": roundedTimes(input.Beats), "downbeats": roundedTimes(input.Downbeats),
		"score_beats": roundedTimes(tempo.Beats), "score_downbeats": meter.Bars,
		"global_bpm": tempo.GlobalBPM, "tempo_segments": tempo.Segments, "grid_shift_ms": pyfmt.Round(gridShift*1000, 1),
		"meter": map[string]any{"dominant": [2]int{dominantNumerator, dominantDenominator},
			"pickup_beats": meter.PickupBeats, "changes": append([]analysis.MeterChange{}, meter.Changes...)},
		"bars": reportBars, "key": key, "sections": sections,
	}
	return nil
}

// gridOnsets lists the note starts that place the beat grid. Kick and snare
// hits mark the beat best; pitched notes count by their confidence.
func gridOnsets(notes map[string][]transcription.Note) []analysis.Onset {
	var onsets []analysis.Onset
	for _, family := range slices.Sorted(maps.Keys(notes)) {
		for _, note := range notes[family] {
			weight := note.Confidence
			if family == "drums" {
				weight = 0.5
				if note.Pitch == 35 || note.Pitch == 36 || note.Pitch == 38 || note.Pitch == 40 {
					weight = 1.5
				}
			}
			onsets = append(onsets, analysis.Onset{Time: note.Onset, Weight: weight})
		}
	}
	// A chord is one attack: keep its strongest tone so dense chords do not
	// outvote the drums.
	slices.SortFunc(onsets, func(first, second analysis.Onset) int {
		return cmp.Or(cmp.Compare(first.Time, second.Time), cmp.Compare(second.Weight, first.Weight))
	})
	merged := onsets[:0]
	for _, onset := range onsets {
		if count := len(merged); count > 0 && onset.Time-merged[count-1].Time < 0.015 {
			merged[count-1].Weight = max(merged[count-1].Weight, onset.Weight)
			continue
		}
		merged = append(merged, onset)
	}
	return merged
}

func roundedTimes(times []float64) []float64 {
	result := make([]float64, len(times))
	for index, value := range times {
		result[index] = pyfmt.Round(value, 4)
	}
	return result
}

// Rescore rebuilds the score from already voted and tab-assigned notes, as
// buildScore does in a full run. Developer tools use it to re-quantise a
// finished run without transcribing again.
func Rescore(input Input, notes map[string][]transcription.Note) (*Result, error) {
	result := &Result{Notes: notes, Stats: map[string]any{}, Attribution: transcription.NewAttribution(), Warnings: []string{}}
	if err := result.buildScore(input, map[string]tabDetails{}); err != nil {
		return nil, err
	}
	return result, nil
}
