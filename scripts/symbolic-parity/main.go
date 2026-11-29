package main

import (
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"bandscribe/internal/analysis"
	"bandscribe/internal/audio"
	"bandscribe/internal/qa"
	"bandscribe/internal/symbolic"
)

func run() error {
	reportPath := flag.String("report", "", "write the QA report to this path")
	flag.Parse()
	var fixture struct {
		symbolic.Input
		BarFeatures [][]float64 `json:"bar_features"`
		Models      []qa.Model  `json:"models"`
		PowerInputs map[string]struct {
			Path     string `json:"path"`
			Rate     int    `json:"rate"`
			Channels int    `json:"channels"`
		} `json:"power_inputs"`
	}
	if err := json.NewDecoder(os.Stdin).Decode(&fixture); err != nil {
		return err
	}
	if len(fixture.PowerInputs) > 0 {
		stems := make(map[string]audio.Samples, len(fixture.PowerInputs))
		for family, source := range fixture.PowerInputs {
			raw, err := os.ReadFile(source.Path)
			if err != nil {
				return err
			}
			if source.Rate <= 0 || source.Channels <= 0 || len(raw)%(4*source.Channels) != 0 {
				return fmt.Errorf("invalid local-power input for %s", family)
			}
			stem := audio.Samples{Rate: source.Rate, Channels: source.Channels, Data: make([]float32, len(raw)/4)}
			if _, err := binary.Decode(raw, binary.LittleEndian, stem.Data); err != nil {
				return err
			}
			stems[family] = stem
		}
		fixture.Input.LocalPower = func(family string, onset float64) float64 {
			return stems[family].LocalPower(onset)
		}
	}
	fixture.Input.BarFeatures = func(bars []analysis.MeterBar) ([][]float64, error) {
		if len(bars) != len(fixture.BarFeatures) {
			return nil, fmt.Errorf("Go generated %d bars for %d reference feature rows", len(bars), len(fixture.BarFeatures))
		}
		return fixture.BarFeatures, nil
	}
	result, err := symbolic.Build(fixture.Input)
	if err != nil {
		return err
	}
	beforeQA, err := json.Marshal(result.Score)
	if err != nil {
		return err
	}
	checks := qa.Check(result.Score, qa.Context{
		Notes: result.Notes, Activity: fixture.Activity, Confidence: fixture.Confidence,
		Attribution: result.Attribution, Models: fixture.Models, Strict: fixture.Config.Strict,
		LowConfidence: fixture.Config.LowConfidence, MaxSpan: fixture.Config.MaxSpan,
	})
	if *reportPath != "" {
		file, err := os.Create(*reportPath)
		if err != nil {
			return err
		}
		if err := qa.WriteReport(file, result.Score, checks, fixture.Models); err != nil {
			file.Close()
			return err
		}
		if err := file.Close(); err != nil {
			return err
		}
		checks.Report = *reportPath
	}
	return json.NewEncoder(os.Stdout).Encode(struct {
		*symbolic.Result
		BeforeQA json.RawMessage `json:"score_before_qa"`
		QA       qa.Result       `json:"qa"`
	}{result, beforeQA, checks})
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
