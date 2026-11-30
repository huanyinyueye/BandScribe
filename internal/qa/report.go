package qa

import (
	_ "embed"
	"fmt"
	"html/template"
	"io"
	"maps"
	"slices"
	"strings"

	"bandscribe/internal/pyfmt"
	"bandscribe/internal/score"
)

//go:embed report.html
var reportHTML string

type cell struct {
	Bar        int
	Low, Total int
	Hue        int
}

type reportTrack struct {
	TrackCounts
	Timeline []cell
}

var reportTemplate = template.Must(template.New("qa").Funcs(template.FuncMap{
	"percentage": func(value float64) string { return fmt.Sprintf("%.0f%%", value*100) },
	"number":     func(value float64) string { return pyfmt.Repr(value) },
	"uppercase":  strings.ToUpper,
	"visibleBar": func(bar int) int { return bar + 1 },
	"flags": func(counts map[string]int) string {
		var flags []string
		for _, flag := range slices.Sorted(maps.Keys(counts)) {
			flags = append(flags, fmt.Sprintf("%s %d", flag, counts[flag]))
		}
		if len(flags) == 0 {
			return "—"
		}
		return strings.Join(flags, ", ")
	},
	"modelName": func(model Model) string {
		if model.Name != "" {
			return model.Name
		}
		return model.ID
	},
	"hash": func(model Model) string {
		if model.SHA256 != "" {
			return model.SHA256
		}
		var hashes []string
		for _, file := range slices.Sorted(maps.Keys(model.FilesSHA256)) {
			hash := model.FilesSHA256[file]
			hashes = append(hashes, fmt.Sprintf("%s: %s…", file, hash[:min(12, len(hash))]))
		}
		if len(hashes) == 0 {
			return "missing"
		}
		return strings.Join(hashes, ", ")
	},
}).Parse(reportHTML))

func WriteReport(output io.Writer, sheet *score.Score, result Result, models []Model) error {
	data := struct {
		Result
		Title      string
		Tracks     []reportTrack
		Models     []Model
		NoteCount  int
		MoreIssues bool
	}{Result: result, Title: sheet.Title, Models: models}
	data.MoreIssues = len(result.Issues) > 300 || result.IssuesTruncated > 0
	data.Issues = result.Issues[:min(len(result.Issues), 300)]
	for _, track := range sheet.Tracks {
		counts := result.Tracks[track.ID]
		data.NoteCount += counts.Notes
		timeline := make([]cell, len(sheet.Bars))
		for index := range timeline {
			timeline[index].Bar = index + 1
		}
		for _, note := range track.Notes {
			if note.Bar < 0 || note.Bar >= len(timeline) {
				continue
			}
			item := &timeline[note.Bar]
			item.Total++
			if note.LowConf {
				item.Low++
			}
		}
		for index := range timeline {
			item := &timeline[index]
			if item.Total > 0 {
				item.Hue = int(120 * (1 - float64(item.Low)/float64(item.Total)))
			}
		}
		data.Tracks = append(data.Tracks, reportTrack{counts, timeline})
	}
	return reportTemplate.Execute(output, data)
}
