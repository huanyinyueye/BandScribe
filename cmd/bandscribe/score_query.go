package main

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"bandscribe/internal/score"
	"bandscribe/internal/scoreops"
)

// Read-only views an agent needs to decide what to fix. They read the current
// revision through scoreops.Load, the same state the GUI shows.

type barRange struct{ first, last int }

func resolveRange(sheet *score.Score, query scoreops.Query) (barRange, error) {
	result := barRange{0, len(sheet.Bars) - 1}
	if query.First != nil {
		result.first = *query.First
	}
	if query.Last != nil {
		result.last = *query.Last
	}
	if result.first < 0 || result.last < result.first || result.last >= len(sheet.Bars) {
		return result, fmt.Errorf("%w: bar range %d to %d is outside the score (%d bars, zero-based)",
			scoreops.ErrInvalid, result.first, result.last, len(sheet.Bars))
	}
	return result, nil
}

func selectTracks(sheet *score.Score, ids string) ([]*score.Track, error) {
	var tracks []*score.Track
	wanted := map[string]bool{}
	for _, id := range strings.Split(ids, ",") {
		if id = strings.TrimSpace(id); id != "" {
			wanted[id] = true
		}
	}
	all := len(wanted) == 0
	for index := range sheet.Tracks {
		if all || wanted[sheet.Tracks[index].ID] {
			tracks = append(tracks, &sheet.Tracks[index])
			delete(wanted, sheet.Tracks[index].ID)
		}
	}
	for id := range wanted {
		return nil, fmt.Errorf("%w: unknown track %q", scoreops.ErrInvalid, id)
	}
	return tracks, nil
}

type span struct {
	First int     `json:"first"`
	Last  int     `json:"last"`
	BPM   float64 `json:"bpm,omitempty"`
	// Written is true when a tempo marking is written at First.
	Written     bool `json:"written,omitempty"`
	Numerator   int  `json:"numerator,omitempty"`
	Denominator int  `json:"denominator,omitempty"`
}

func scoreSummary(project string) (any, error) {
	record, hash, err := scoreops.Load(project)
	if err != nil {
		return nil, err
	}
	sheet := record.Score
	tracks := []map[string]any{}
	for _, track := range sheet.Tracks {
		low, techniques, candidates := 0, 0, 0
		for _, note := range track.Notes {
			if note.LowConf {
				low++
			}
			if len(note.Techniques) > 0 {
				techniques++
			}
			if len(note.TechniqueCandidates) > 0 {
				candidates++
			}
		}
		tracks = append(tracks, map[string]any{"id": track.ID, "name": track.Name, "family": track.Family,
			"kind": track.Kind, "notes": len(track.Notes), "low_confidence_notes": low,
			"notes_with_techniques": techniques, "notes_with_technique_candidates": candidates,
			"tuning": track.Tuning, "tuning_key": track.TuningKey, "capo": track.Capo, "chords": len(track.Chords)})
	}
	var tempo, meters []span
	sections, repeats := []map[string]any{}, []map[string]any{}
	lowBars := 0
	for index, bar := range sheet.Bars {
		if len(tempo) == 0 || tempo[len(tempo)-1].BPM != bar.BPM {
			tempo = append(tempo, span{First: index, Last: index, BPM: bar.BPM, Written: bar.WrittenTempo})
		} else {
			tempo[len(tempo)-1].Last = index
		}
		if n := len(meters); n == 0 || meters[n-1].Numerator != bar.Numerator || meters[n-1].Denominator != bar.Denominator {
			meters = append(meters, span{First: index, Last: index, Numerator: bar.Numerator, Denominator: bar.Denominator})
		} else {
			meters[n-1].Last = index
		}
		if bar.Section != nil && *bar.Section != "" {
			sections = append(sections, map[string]any{"bar": index, "name": *bar.Section, "start_time": bar.StartTime})
		}
		if bar.RepeatStart || bar.RepeatCount > 0 || bar.Endings != 0 {
			repeats = append(repeats, map[string]any{"bar": index, "repeat_start": bar.RepeatStart,
				"repeat_count": bar.RepeatCount, "alternate_endings": bar.Endings.Labels()})
		}
		if !bar.Confident {
			lowBars++
		}
	}
	duration := 0.0
	if len(sheet.Bars) > 0 {
		duration = sheet.Bars[len(sheet.Bars)-1].EndTime
	}
	return map[string]any{"score_hash": hash, "revision": record.Revision, "title": sheet.Title,
		"key": sheet.Key, "bar_count": len(sheet.Bars), "duration": duration, "low_confidence_bars": lowBars,
		"tracks": tracks, "tempo_map": tempo, "meters": meters, "sections": sections, "repeats": repeats}, nil
}

type lowConfidenceOptions struct {
	maxConf float64
	limit   int
	sort    string
	kind    string
}

type lowNote struct {
	TrackID   string   `json:"track_id"`
	NoteIndex int      `json:"note_index"`
	Bar       int      `json:"bar"`
	PosQ      string   `json:"pos_q"`
	DurQ      string   `json:"dur_q"`
	Onset     float64  `json:"onset"`
	Pitch     int      `json:"pitch"`
	String    *int     `json:"string,omitempty"`
	Fret      *int     `json:"fret,omitempty"`
	Conf      float64  `json:"conf"`
	Sources   []string `json:"sources"`
}

type lowBar struct {
	Bar         int      `json:"bar"`
	StartTime   float64  `json:"start_time"`
	BPM         float64  `json:"bpm"`
	Numerator   int      `json:"numerator"`
	Denominator int      `json:"denominator"`
	Confidence  *float64 `json:"confidence"`
}

type barCount struct {
	Bar   int     `json:"bar"`
	Low   int     `json:"low"`
	Total int     `json:"total"`
	Ratio float64 `json:"ratio"`
}

// lowConfidence lists what a person (or agent) should review first: notes the
// two-model consensus flagged (or below --max-conf) and bars whose beat grid
// was not confident, with the note_index edits such as set_techniques expect.
func lowConfidence(project string, query scoreops.Query, options lowConfidenceOptions) (any, error) {
	if !slices.Contains([]string{"all", "notes", "bars"}, options.kind) {
		return nil, usageError("--kind must be all, notes or bars")
	}
	if options.sort != "position" && options.sort != "confidence" {
		return nil, usageError("--sort must be position or confidence")
	}
	record, hash, err := scoreops.Load(project)
	if err != nil {
		return nil, err
	}
	sheet := record.Score
	bars, err := resolveRange(sheet, query)
	if err != nil {
		return nil, err
	}
	tracks, err := selectTracks(sheet, query.TrackID)
	if err != nil {
		return nil, err
	}
	low := func(note score.Note) bool {
		if options.maxConf >= 0 {
			return note.Conf < options.maxConf
		}
		return note.LowConf
	}
	notes := []lowNote{}
	perTrack := map[string]map[string]int{}
	perBar := map[int]*barCount{}
	for _, track := range tracks {
		counts := map[string]int{"low": 0, "total": 0}
		for index, note := range track.Notes {
			if note.Bar < bars.first || note.Bar > bars.last {
				continue
			}
			counts["total"]++
			if perBar[note.Bar] == nil {
				perBar[note.Bar] = &barCount{Bar: note.Bar}
			}
			perBar[note.Bar].Total++
			if !low(note) {
				continue
			}
			counts["low"]++
			perBar[note.Bar].Low++
			notes = append(notes, lowNote{TrackID: track.ID, NoteIndex: index, Bar: note.Bar, PosQ: note.PosQ.String(),
				DurQ: note.DurQ.String(), Onset: note.Onset, Pitch: note.Pitch, String: note.String, Fret: note.Fret,
				Conf: note.Conf, Sources: note.Sources})
		}
		perTrack[track.ID] = counts
	}
	if options.sort == "confidence" {
		slices.SortStableFunc(notes, func(a, b lowNote) int {
			switch {
			case a.Conf < b.Conf:
				return -1
			case a.Conf > b.Conf:
				return 1
			}
			return 0
		})
	} else {
		slices.SortStableFunc(notes, func(a, b lowNote) int {
			if a.Onset < b.Onset {
				return -1
			} else if a.Onset > b.Onset {
				return 1
			}
			return 0
		})
	}
	lowBars := []lowBar{}
	for index := bars.first; index <= bars.last; index++ {
		bar := sheet.Bars[index]
		if !bar.Confident {
			lowBars = append(lowBars, lowBar{Bar: index, StartTime: bar.StartTime, BPM: bar.BPM,
				Numerator: bar.Numerator, Denominator: bar.Denominator, Confidence: bar.Confidence})
		}
	}
	worst := []barCount{}
	for _, count := range perBar {
		if count.Low > 0 {
			count.Ratio = math.Round(float64(count.Low)/float64(count.Total)*1000) / 1000
			worst = append(worst, *count)
		}
	}
	slices.SortFunc(worst, func(a, b barCount) int {
		if a.Low != b.Low {
			return b.Low - a.Low
		}
		return a.Bar - b.Bar
	})
	worst = worst[:min(10, len(worst))]
	total := len(notes)
	truncated := 0
	if options.limit > 0 && len(notes) > options.limit {
		truncated = len(notes) - options.limit
		notes = notes[:options.limit]
	}
	result := map[string]any{"score_hash": hash, "revision": record.Revision,
		"filter": map[string]any{"track_id": query.TrackID, "first": bars.first, "last": bars.last,
			"max_conf": options.maxConf, "uses_flag": options.maxConf < 0},
		"totals":     map[string]any{"notes": total, "bars": len(lowBars), "by_track": perTrack},
		"worst_bars": worst}
	if options.kind != "bars" {
		result["notes"] = notes
		result["notes_truncated"] = truncated
	}
	if options.kind != "notes" {
		result["bars"] = lowBars
	}
	return result, nil
}

func techniqueList(project string, query scoreops.Query, limit int) (any, error) {
	record, hash, err := scoreops.Load(project)
	if err != nil {
		return nil, err
	}
	bars, err := resolveRange(record.Score, query)
	if err != nil {
		return nil, err
	}
	tracks, err := selectTracks(record.Score, query.TrackID)
	if err != nil {
		return nil, err
	}
	type item struct {
		TrackID    string                     `json:"track_id"`
		NoteIndex  int                        `json:"note_index"`
		Bar        int                        `json:"bar"`
		PosQ       string                     `json:"pos_q"`
		Pitch      int                        `json:"pitch"`
		String     *int                       `json:"string,omitempty"`
		Fret       *int                       `json:"fret,omitempty"`
		Techniques []score.Technique          `json:"techniques"`
		Candidates []score.TechniqueCandidate `json:"candidates,omitempty"`
	}
	items := []item{}
	total := 0
	for _, track := range tracks {
		for index, note := range track.Notes {
			if note.Bar < bars.first || note.Bar > bars.last || len(note.Techniques)+len(note.TechniqueCandidates) == 0 {
				continue
			}
			total++
			if limit > 0 && len(items) >= limit {
				continue
			}
			techniques := note.Techniques
			if techniques == nil {
				techniques = []score.Technique{}
			}
			items = append(items, item{track.ID, index, note.Bar, note.PosQ.String(), note.Pitch, note.String,
				note.Fret, techniques, note.TechniqueCandidates})
		}
	}
	return map[string]any{"score_hash": hash, "revision": record.Revision, "total": total, "notes": items,
		"notes_truncated": total - len(items)}, nil
}

// sections returns the markers in the current revision and the detector's
// suggestions (only those that carry a confidence).
func sections(project string) (any, error) {
	record, hash, err := scoreops.Load(project)
	if err != nil {
		return nil, err
	}
	current := []map[string]any{}
	for index, bar := range record.Score.Bars {
		if bar.Section != nil && *bar.Section != "" {
			current = append(current, map[string]any{"bar": index, "name": *bar.Section, "start_time": bar.StartTime})
		}
	}
	suggestions, err := scoreops.SectionSuggestions(project)
	if err != nil {
		return nil, err
	}
	return map[string]any{"score_hash": hash, "revision": record.Revision, "sections": current, "suggestions": suggestions}, nil
}

// operationHints is a short reminder of each operation's options; docs/CLI.md
// has the full reference.
var operationHints = map[string]string{
	"set-tempo":      `{"first":0,"last":3,"bpm":172}`,
	"set-meter":      `{"first":0,"last":3,"numerator":3,"denominator":4}`,
	"split-bar":      `{"first":5,"last":5,"at_beat":2}`,
	"merge-bars":     `{"first":5,"last":6}`,
	"insert-bars":    `{"first":5,"count":1}  (inserts before bar first; first may equal bar_count to append; numerator/denominator optional)`,
	"delete-bars":    `{"first":5,"last":6}`,
	"set-section":    `{"first":8,"last":8,"name":"副歌"}  (empty name clears)`,
	"set-repeat":     `{"first":8,"last":15,"repeat_start":true,"repeat_count":2,"alternate_endings":0}`,
	"clear-bars":     `{"first":8,"last":9,"track_id":"guitar"}  (track_id optional)`,
	"paste-bars":     `{"first":16,"last":17,"source_first":8,"source_last":9,"track_id":"guitar"}`,
	"set-tuplet":     `{"first":4,"last":4,"track_id":"guitar","subdivisions":3}`,
	"set_techniques": `{"track":"guitar","note_index":120,"techniques":[{"kind":"bend","quarter_tones":4}]} or {"track":"guitar","first_bar":4,"last_bar":5,"techniques":[]}`,
	"transpose-song": `{"semitones":-2}`,
	"set-tuning":     `{"track_id":"guitar","preset":"guitar_drop_d","capo":0} or {"track_id":"guitar","strings":[64,59,55,50,45,38]}`,
	"set-chord":      `{"track_id":"guitar","bar":4,"pos_q":"0/1","name":"Am"}  (add "delete":true to remove)`,
	"apply-chords":   `{"track_id":"guitar","first_bar":0,"last_bar":15}`,
	"set-lyric":      `{"track_id":"vocals","note_index":10,"lyric":{"text":"la","syllabic":"single"}}  (lyric null clears)`,
	"paste-lyrics":   `{"track_id":"vocals","first_bar":8,"last_bar":15,"voice":1,"text":"..."}`,
}

func operationCatalog() []map[string]string {
	result := []map[string]string{}
	for _, name := range scoreops.Operations() {
		result = append(result, map[string]string{"name": name, "options": operationHints[name]})
	}
	return result
}
