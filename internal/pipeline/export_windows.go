package pipeline

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"bandscribe/internal/export/gp"
	"bandscribe/internal/export/gp5"
	"bandscribe/internal/export/midi"
	"bandscribe/internal/export/musicxml"
	"bandscribe/internal/qa"
	"bandscribe/internal/score"
	"bandscribe/internal/symbolic"
)

func (run *run) finishScore(result *symbolic.Result, input symbolic.Input) error {
	run.manifest.Consensus = result.Stats
	run.manifest.Warnings = append(run.manifest.Warnings, result.Warnings...)
	for family, notes := range result.Consensus {
		if err := run.writeNotes("consensus_"+family, notes); err != nil {
			return err
		}
	}
	for family, notes := range result.Notes {
		if err := run.writeNotes("final_"+family, notes); err != nil {
			return err
		}
	}
	for _, artifact := range []struct {
		path string
		data any
	}{{"notes/attribution.json", result.Attribution}, {"analysis.json", result.Analysis}, {"score.json", result.Score}} {
		if err := run.writeJSON(artifact.path, artifact.data); err != nil {
			return err
		}
	}
	if err := run.stage("qa", "running quality checks"); err != nil {
		return err
	}
	modelIDs := make([]string, 0, len(run.manifest.Models))
	for id := range run.manifest.Models {
		modelIDs = append(modelIDs, id)
	}
	slices.Sort(modelIDs)
	models := make([]qa.Model, 0, len(modelIDs))
	for _, id := range modelIDs {
		models = append(models, run.manifest.Models[id].Model)
	}
	sheet := result.Score
	notes := result.Notes
	if len(result.GuitarOverflow) > 0 {
		notes = maps.Clone(notes)
		notes["guitar"] = slices.Concat(notes["guitar"], result.GuitarOverflow)
	}
	checks := qa.Check(sheet, qa.Context{Notes: notes, Activity: input.Activity,
		Confidence: input.Confidence, Attribution: result.Attribution, Models: models,
		Strict: input.Config.Strict, LowConfidence: input.Config.LowConfidence, MaxSpan: input.Config.MaxSpan})
	checks.Report = filepath.Join(run.out, "report.html")
	file, err := os.Create(checks.Report)
	if err != nil {
		return err
	}
	err = qa.WriteReport(file, sheet, checks, models)
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	run.manifest.QA = &checks
	if err := run.writeJSON("qa.json", checks); err != nil {
		return err
	}
	if checks.Removed > 0 {
		if err := run.writeJSON("score.json", sheet); err != nil {
			return err
		}
	}
	if err := run.stage("export", "writing files"); err != nil {
		return err
	}
	if err := run.export(sheet); err != nil {
		return err
	}
	tracks, low := map[string]int{}, map[string]int{}
	for _, track := range sheet.Tracks {
		tracks[track.Family] += len(track.Notes)
		count := 0
		for _, note := range track.Notes {
			if note.NeedsReview() {
				count++
			}
		}
		low[track.Family] += count
	}
	run.manifest.Summary = map[string]any{"bars": len(sheet.Bars), "tracks": tracks, "low_confidence": low}
	return nil
}

func (run *run) export(sheet *score.Score) error {
	dir := filepath.Join(run.out, "exports")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	base := filepath.Join(dir, safeName(sheet.Title))
	formats := run.config.Exports
	var failures []error
	written := false
	record := func(id string, report any, err error) {
		if err == nil {
			written = true
			run.manifest.Exports[id] = report
			return
		}
		failures = append(failures, fmt.Errorf("%s: %w", id, err))
		run.manifest.Exports[id] = map[string]string{"error": err.Error()}
		message, _, _ := strings.Cut(err.Error(), "\n")
		run.warn(id + " export failed: " + message)
	}
	fallback := false
	if slices.Contains(formats, "gp") {
		report, err := gp.Write(sheet, base+".gp")
		if err == nil && !report.Verified {
			run.warn("the .gp file differs from the score when read back: " +
				strings.Join(report.Mismatches[:min(3, len(report.Mismatches))], "; "))
		}
		fallback = err != nil || !report.Verified
		record("gp", report, err)
	}
	run.report(0.4, "writing files")
	if err := run.ctx.Err(); err != nil {
		return err
	}
	if fallback || slices.Contains(formats, "gp5") {
		report, err := gp5.Write(sheet, base+".gp5")
		record("gp5", report, err)
	}
	run.report(0.6, "writing files")
	for _, format := range []struct {
		id, ext string
		write   func(*score.Score, string) error
	}{{"midi", ".mid", midi.Write}, {"musicxml", ".musicxml", musicxml.Write}} {
		if err := run.ctx.Err(); err != nil {
			return err
		}
		if slices.Contains(formats, format.id) {
			path := base + format.ext
			record(format.id, map[string]string{"path": path}, format.write(sheet, path))
		}
	}
	if err := run.ctx.Err(); err != nil {
		return err
	}
	if !written && len(failures) != 0 {
		return fmt.Errorf("all score exports failed: %w", errors.Join(failures...))
	}
	run.report(1, "files written")
	return run.ctx.Err()
}
