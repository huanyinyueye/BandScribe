package scoreops

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"

	"bandscribe/internal/analysis"
	"bandscribe/internal/export/gp"
	"bandscribe/internal/export/gp5"
	"bandscribe/internal/export/midi"
	"bandscribe/internal/export/musicxml"
	"bandscribe/internal/score"
)

type SectionSuggestion struct {
	Bar        int     `json:"bar"`
	Name       string  `json:"name"`
	Confidence float64 `json:"confidence"`
}

func SectionSuggestions(project string) ([]SectionSuggestion, error) {
	record, _, err := Load(project)
	if err != nil {
		return nil, err
	}
	result := []SectionSuggestion{}
	raw, err := os.ReadFile(filepath.Join(project, "run", "analysis.json"))
	if os.IsNotExist(err) || len(record.Score.Bars) == 0 {
		return result, nil
	}
	if err != nil {
		return nil, err
	}
	var detected struct {
		Sections []analysis.Section `json:"sections"`
	}
	if err := json.Unmarshal(raw, &detected); err != nil {
		return nil, err
	}
	for _, section := range detected.Sections {
		if section.Confidence == nil {
			continue
		}
		best := 0
		for index, bar := range record.Score.Bars {
			if math.Abs(bar.StartTime-section.StartTime) < math.Abs(record.Score.Bars[best].StartTime-section.StartTime) {
				best = index
			}
		}
		result = append(result, SectionSuggestion{Bar: best, Name: section.Name, Confidence: *section.Confidence})
	}
	return result, nil
}

type Query struct {
	TrackID       string `json:"track_id,omitempty"`
	First         *int   `json:"first,omitempty"`
	Last          *int   `json:"last,omitempty"`
	LowConfidence bool   `json:"low_confidence,omitempty"`
}

func Inspect(project string, query Query) (Record, Version, error) {
	record, hash, err := Load(project)
	version := Version{Hash: hash, Revision: record.Revision}
	if err != nil {
		return record, version, err
	}
	sheet := record.Score
	first, last := 0, len(sheet.Bars)-1
	if query.First != nil {
		first = *query.First
	}
	if query.Last != nil {
		last = *query.Last
	}
	if first < 0 || last < first || last >= len(sheet.Bars) {
		return record, version, fmt.Errorf("%w: invalid bar range", ErrInvalid)
	}
	if query.TrackID != "" {
		index := slices.IndexFunc(sheet.Tracks, func(track score.Track) bool { return track.ID == query.TrackID })
		if index < 0 {
			return record, version, fmt.Errorf("%w: unknown track %q", ErrInvalid, query.TrackID)
		}
		sheet.Tracks = sheet.Tracks[index : index+1]
	}
	sheet.Bars = sheet.Bars[first : last+1]
	for index := range sheet.Tracks {
		track := &sheet.Tracks[index]
		track.Notes = slices.DeleteFunc(track.Notes, func(note score.Note) bool {
			return note.Bar < first || note.Bar > last || (query.LowConfidence && !note.LowConf)
		})
		for cell := range track.Grid {
			if cell[0] < first || cell[0] > last {
				delete(track.Grid, cell)
			}
		}
	}
	return record, version, nil
}

func Export(project string, expected Version, format, target string) (Version, error) {
	if (expected.Hash == "") != (expected.Revision < 0) {
		return Version{}, fmt.Errorf("%w: score_hash and revision must be provided together", ErrInvalid)
	}
	record, hash, err := Load(project)
	version := Version{Hash: hash, Revision: record.Revision}
	if err != nil {
		return version, err
	}
	if expected.Hash != "" && expected != version {
		return version, ErrConflict
	}
	return version, writeExport(record.Score, format, target)
}

func WriteReviewExport(project string, expected Version, format string) (string, error) {
	extension, err := exportExtension(format)
	if err != nil {
		return "", err
	}
	lock, err := revisionLock(project)
	if err != nil {
		return "", err
	}
	defer lock.Close()
	record, err := readVersion(project, expected)
	if err != nil {
		return "", err
	}
	name := fmt.Sprintf("revision-%d.%s", record.Revision, extension)
	if format == "gp" && record.Revision > 0 {
		name = "corrected.gp"
	}
	relative := filepath.Join("corrections", expected.Hash, name)
	target := filepath.Join(project, relative)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", err
	}
	if err := writeExport(record.Score, format, target); err != nil {
		return "", err
	}
	return filepath.ToSlash(relative), nil
}

func exportExtension(format string) (string, error) {
	switch format {
	case "gp", "gp5", "musicxml":
		return format, nil
	case "midi":
		return "mid", nil
	default:
		return "", fmt.Errorf("%w: unknown export format %q", ErrInvalid, format)
	}
}

func writeExport(sheet *score.Score, format, target string) error {
	extension, err := exportExtension(format)
	if err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(target), ".score-*."+extension)
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if err := temp.Close(); err != nil {
		return err
	}
	switch format {
	case "gp":
		var report *gp.Report
		report, err = gp.Write(sheet, temp.Name())
		if err == nil && !report.Verified {
			err = fmt.Errorf("exported score failed GP read-back verification")
		}
	case "gp5":
		_, err = gp5.Write(sheet, temp.Name())
	case "midi":
		err = midi.Write(sheet, temp.Name())
	case "musicxml":
		err = musicxml.Write(sheet, temp.Name())
	}
	if err != nil {
		return err
	}
	return replaceRevision(temp.Name(), target)
}
