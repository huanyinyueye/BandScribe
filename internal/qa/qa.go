package qa

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"bandscribe/internal/pyfmt"
	"bandscribe/internal/score"
	"bandscribe/internal/transcription"
)

type Model struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Version     string            `json:"version"`
	SHA256      string            `json:"sha256"`
	FilesSHA256 map[string]string `json:"files_sha256"`
	License     string            `json:"license_weights"`
}

type Context struct {
	Notes         map[string][]transcription.Note
	Activity      map[string]transcription.Activity
	Confidence    map[string]transcription.Confidence
	Attribution   transcription.Attribution
	Models        []Model
	Strict        bool
	LowConfidence float64
	MaxSpan       int
}

type Issue struct {
	Rule       string   `json:"rule"`
	Severity   string   `json:"severity"`
	Message    string   `json:"message"`
	Track      string   `json:"track,omitempty"`
	Bar        *int     `json:"bar,omitempty"`
	Onset      *float64 `json:"onset,omitempty"`
	Pitch      *int     `json:"pitch,omitempty"`
	Removed    bool     `json:"removed,omitempty"`
	Pitches    []int    `json:"pitches,omitempty"`
	Pieces     []int    `json:"pieces,omitempty"`
	Confidence *float64 `json:"stem_conf,omitempty"`
	Model      string   `json:"model,omitempty"`
}

type RuleCounts struct {
	Errors   int `json:"errors"`
	Warnings int `json:"warnings"`
}

type TrackCounts struct {
	Name        string         `json:"name"`
	Family      string         `json:"family"`
	Kind        string         `json:"kind"`
	Notes       int            `json:"notes"`
	Low         int            `json:"low_conf"`
	Ratio       float64        `json:"low_conf_ratio"`
	Flags       map[string]int `json:"flags"`
	RemovedByQA int            `json:"removed_by_qa"`
}

type StemActivity struct {
	Present        bool    `json:"present"`
	RMSDB          float64 `json:"rms_db"`
	RelativeDB     float64 `json:"relative_db"`
	ActiveFraction float64 `json:"active_fraction"`
}

type Result struct {
	Status          string                  `json:"status"`
	Rules           map[string]RuleCounts   `json:"rules"`
	Tracks          map[string]TrackCounts  `json:"tracks"`
	Stems           map[string]StemActivity `json:"stems"`
	Issues          []Issue                 `json:"issues"`
	Removed         int                     `json:"removed"`
	IssuesTruncated int                     `json:"issues_truncated"`
	Report          string                  `json:"report,omitempty"`
}

type noteKey struct {
	track string
	onset float64
	pitch int
}

type noteIssue struct {
	Issue
	key noteKey
}

func checkNote(rule, severity, message string, track score.Track, note score.Note, remove bool) noteIssue {
	return noteIssue{Issue: Issue{
		Rule: rule, Severity: severity, Message: message, Track: track.ID,
		Bar: new(note.Bar), Onset: new(pyfmt.Round(note.Onset, 3)), Pitch: new(note.Pitch), Removed: remove,
	}, key: noteKey{track.ID, note.Onset, note.Pitch}}
}

func Check(sheet *score.Score, ctx Context) Result {
	rules := []func(*score.Score, Context) []noteIssue{
		otherToGuitar, traceable, confidence, noteRange, playability,
		bassPolyphony, drumLimbs, separationConfidence, provenance,
	}
	result := Result{
		Status: "pass", Rules: make(map[string]RuleCounts, len(rules)),
		Tracks: map[string]TrackCounts{}, Stems: map[string]StemActivity{}, Issues: []Issue{},
	}
	remove := map[noteKey]bool{}
	for index, rule := range rules {
		id := fmt.Sprintf("R%d", index+1)
		counts := RuleCounts{}
		for _, issue := range rule(sheet, ctx) {
			if issue.Severity == "error" {
				counts.Errors++
				result.Status = "fail"
			} else if issue.Severity == "warning" {
				counts.Warnings++
				if result.Status == "pass" {
					result.Status = "warn"
				}
			}
			if issue.Removed {
				remove[issue.key] = true
			}
			if len(result.Issues) < 500 {
				result.Issues = append(result.Issues, issue.Issue)
			} else {
				result.IssuesTruncated++
			}
		}
		result.Rules[id] = counts
	}
	for index := range sheet.Tracks {
		track := &sheet.Tracks[index]
		counts := TrackCounts{Name: track.Name, Family: track.Family, Kind: track.Kind, Flags: map[string]int{}}
		if len(remove) > 0 {
			track.Notes = slices.DeleteFunc(track.Notes, func(note score.Note) bool {
				if !remove[noteKey{track.ID, note.Onset, note.Pitch}] {
					return false
				}
				counts.RemovedByQA++
				return true
			})
		}
		for _, note := range track.Notes {
			if note.LowConf {
				counts.Low++
			}
			for _, flag := range note.Flags {
				prefix, _, _ := strings.Cut(flag, ":")
				counts.Flags[prefix]++
			}
		}
		counts.Notes = len(track.Notes)
		if counts.Notes > 0 {
			counts.Ratio = pyfmt.Round(float64(counts.Low)/float64(counts.Notes), 3)
		}
		result.Removed += counts.RemovedByQA
		result.Tracks[track.ID] = counts
	}
	for name, stem := range ctx.Activity {
		result.Stems[name] = StemActivity{stem.Present, pyfmt.Round(stem.RMSDB, 2),
			pyfmt.Round(stem.RelativeDB, 2), pyfmt.Round(stem.ActiveFraction, 3)}
	}
	return result
}

func otherToGuitar(sheet *score.Score, ctx Context) []noteIssue {
	promoted := map[noteKey]bool{}
	for _, item := range ctx.Attribution.Promoted {
		promoted[noteKey{item.To, item.Onset, item.Pitch}] = true
	}
	var issues []noteIssue
	for _, track := range sheet.Tracks {
		if track.Family != "guitar" {
			continue
		}
		for _, note := range track.Notes {
			if !slices.Contains(note.Flags, "from-other-stem") {
				continue
			}
			if !promoted[noteKey{"guitar", pyfmt.Round(note.Onset, 3), note.Pitch}] {
				issues = append(issues, checkNote("R1", "error", "guitar note from the other stem that the mix-confirmed promotion did not produce", track, note, true))
			} else if note.Conf > 0.5+1e-9 {
				message := fmt.Sprintf("note promoted from the other stem has conf %.2f > 0.5", note.Conf)
				issues = append(issues, checkNote("R1", "error", message, track, note, true))
			}
		}
	}
	return issues
}

func traceable(sheet *score.Score, ctx Context) []noteIssue {
	if len(ctx.Notes) == 0 {
		return []noteIssue{{Issue: Issue{Rule: "R2", Severity: "warning", Message: "final notes not available; traceability not checked"}}}
	}
	type familyPitch struct {
		family string
		pitch  int
	}
	index := map[familyPitch][]float64{}
	for family, notes := range ctx.Notes {
		for _, note := range notes {
			key := familyPitch{family, note.Pitch}
			index[key] = append(index[key], note.Onset)
		}
	}
	for _, onsets := range index {
		slices.Sort(onsets)
	}
	var issues []noteIssue
	var order []familyPitch
	used := map[familyPitch]int{}
	for _, track := range sheet.Tracks {
		for _, note := range track.Notes {
			key := familyPitch{track.Family, note.Pitch}
			onsets := index[key]
			pos, _ := slices.BinarySearch(onsets, note.Onset)
			if (pos == len(onsets) || onsets[pos]-note.Onset > 0.002) &&
				(pos == 0 || note.Onset-onsets[pos-1] > 0.002) {
				issues = append(issues, checkNote("R2", "error", "score note has no source transcription note (created after transcription)", track, note, true))
				continue
			}
			if used[key] == 0 {
				order = append(order, key)
			}
			used[key]++
		}
	}
	for _, key := range order {
		if used[key] > len(index[key]) {
			message := fmt.Sprintf("%d score notes but only %d transcribed notes", used[key], len(index[key]))
			issues = append(issues, noteIssue{Issue: Issue{Rule: "R2", Severity: "error", Message: message, Track: key.family, Pitch: new(key.pitch)}})
		}
	}
	return issues
}

func confidence(sheet *score.Score, ctx Context) []noteIssue {
	var issues []noteIssue
	for _, track := range sheet.Tracks {
		for _, note := range track.Notes {
			if !(note.Conf >= 0 && note.Conf <= 1) {
				message := fmt.Sprintf("conf %s outside [0, 1]", pyfmt.Repr(note.Conf))
				issues = append(issues, checkNote("R3", "error", message, track, note, false))
			}
			if len(note.Sources) == 0 {
				issues = append(issues, checkNote("R3", "error", "note has no sources", track, note, false))
			}
			if note.Conf < ctx.LowConfidence && !note.LowConf {
				issues = append(issues, checkNote("R3", "warning", "below threshold but not marked low_conf", track, note, false))
			}
			if note.LowConf && note.Conf >= ctx.LowConfidence {
				issues = append(issues, checkNote("R3", "warning", "marked low_conf above threshold", track, note, false))
			}
			if ctx.Strict && note.Conf < ctx.LowConfidence {
				issues = append(issues, checkNote("R3", "error", "low-confidence note left in strict mode", track, note, true))
			}
		}
	}
	return issues
}

func noteRange(sheet *score.Score, _ Context) []noteIssue {
	var issues []noteIssue
	for _, track := range sheet.Tracks {
		switch track.Kind {
		case "tab":
			for _, note := range track.Notes {
				if note.String == nil || note.Fret == nil {
					issues = append(issues, checkNote("R4", "error", "tab note without string / fret", track, note, false))
					continue
				}
				stringNumber, fret := *note.String, *note.Fret
				if stringNumber < 1 || stringNumber > len(track.Tuning) {
					message := fmt.Sprintf("string %d not on a %d-string instrument", stringNumber, len(track.Tuning))
					issues = append(issues, checkNote("R4", "error", message, track, note, false))
					continue
				}
				if fret < 0 || fret > 24 {
					message := fmt.Sprintf("fret %d out of range", fret)
					issues = append(issues, checkNote("R4", "error", message, track, note, false))
				}
				if track.Tuning[stringNumber-1]+fret != note.Pitch {
					issues = append(issues, checkNote("R4", "error", "string + fret does not give the written pitch", track, note, false))
				}
			}
		case "staff":
			low, high := transcription.FamilyRange(track.Family)
			if low == 0 && high == 127 {
				continue
			}
			for _, note := range track.Notes {
				if note.Pitch < low || note.Pitch > high {
					message := fmt.Sprintf("pitch outside %s range %d-%d", track.Family, low, high)
					issues = append(issues, checkNote("R4", "warning", message, track, note, false))
				}
			}
		}
	}
	return issues
}

func groups(notes []score.Note) [][]score.Note {
	ordered := slices.Clone(notes)
	slices.SortStableFunc(ordered, func(left, right score.Note) int {
		if left.Onset < right.Onset {
			return -1
		}
		if left.Onset > right.Onset {
			return 1
		}
		return 0
	})
	var groups [][]score.Note
	for start := 0; start < len(ordered); {
		end := start + 1
		for end < len(ordered) && ordered[end].Onset-ordered[start].Onset <= 0.03 {
			end++
		}
		groups = append(groups, ordered[start:end])
		start = end
	}
	return groups
}

func playability(sheet *score.Score, ctx Context) []noteIssue {
	var issues []noteIssue
	for _, track := range sheet.Tracks {
		if track.Kind != "tab" {
			continue
		}
		placed := make([]score.Note, 0, len(track.Notes))
		for _, note := range track.Notes {
			if note.String != nil {
				placed = append(placed, note)
			}
		}
		for _, group := range groups(placed) {
			first := group[0]
			if len(group) > len(track.Tuning) {
				message := fmt.Sprintf("%d notes at once on %d strings", len(group), len(track.Tuning))
				issues = append(issues, checkNote("R5", "warning", message, track, first, false))
			}
			stringsUsed := map[int]bool{}
			low, high := math.MaxInt, math.MinInt
			for _, note := range group {
				stringsUsed[*note.String] = true
				if note.Fret != nil && *note.Fret != 0 {
					low, high = min(low, *note.Fret), max(high, *note.Fret)
				}
			}
			if len(stringsUsed) < len(group) {
				issues = append(issues, checkNote("R5", "warning", "two notes on one string at once", track, first, false))
			}
			if low <= high && high-low > ctx.MaxSpan {
				message := fmt.Sprintf("fret span %d > %d", high-low, ctx.MaxSpan)
				issues = append(issues, checkNote("R5", "warning", message, track, first, false))
			}
		}
	}
	return issues
}

func pitches(notes []score.Note) []int {
	values := make([]int, len(notes))
	for index, note := range notes {
		values[index] = note.Pitch
	}
	slices.Sort(values)
	return values
}

func bassPolyphony(sheet *score.Score, _ Context) []noteIssue {
	var issues []noteIssue
	for _, track := range sheet.Tracks {
		if track.Family != "bass" {
			continue
		}
		for _, group := range groups(track.Notes) {
			values := pitches(group)
			if values[0] != values[len(values)-1] {
				message := fmt.Sprintf("%d simultaneous bass notes", len(group))
				issue := checkNote("R6", "warning", message, track, group[0], false)
				issue.Pitches = values
				issues = append(issues, issue)
			}
		}
	}
	return issues
}

func drumLimbs(sheet *score.Score, _ Context) []noteIssue {
	var issues []noteIssue
	for _, track := range sheet.Tracks {
		if track.Kind != "drums" {
			continue
		}
		for _, group := range groups(track.Notes) {
			pieces := slices.Compact(pitches(group))
			if len(pieces) > 4 {
				message := fmt.Sprintf("%d drum pieces at once (> 4 limbs)", len(pieces))
				issue := checkNote("R7", "warning", message, track, group[0], false)
				issue.Pieces = pieces
				issues = append(issues, issue)
			}
		}
	}
	return issues
}

func separationConfidence(sheet *score.Score, ctx Context) []noteIssue {
	var issues []noteIssue
	for _, track := range sheet.Tracks {
		stem, exists := ctx.Confidence[track.Family]
		if !exists {
			continue
		}
		for _, note := range track.Notes {
			value := stem.At(note.Onset)
			if value < 0.5 && note.Conf >= 0.6 {
				issue := checkNote("R8", "warning", "high-confidence note where the separation models disagree", track, note, false)
				issue.Confidence = new(pyfmt.Round(value, 3))
				issues = append(issues, issue)
			}
		}
	}
	return issues
}

func provenance(_ *score.Score, ctx Context) []noteIssue {
	var issues []noteIssue
	if len(ctx.Models) == 0 {
		issues = append(issues, noteIssue{Issue: Issue{Rule: "R9", Severity: "warning", Message: "manifest lists no models"}})
	}
	for _, model := range ctx.Models {
		if model.Version == "" {
			issues = append(issues, noteIssue{Issue: Issue{Rule: "R9", Severity: "warning", Message: fmt.Sprintf("model %s has no version", model.ID), Model: model.ID}})
		}
		if model.SHA256 == "" && len(model.FilesSHA256) == 0 {
			issues = append(issues, noteIssue{Issue: Issue{Rule: "R9", Severity: "warning", Message: fmt.Sprintf("model %s has no weight hash", model.ID), Model: model.ID}})
		}
	}
	return issues
}
