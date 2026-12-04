package gui

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"time"

	"bandscribe/internal/audio"
	"bandscribe/internal/layout"
	"bandscribe/internal/pipeline"
	"bandscribe/internal/rat"
	"bandscribe/internal/score"
	"bandscribe/internal/scoreops"
	"bandscribe/internal/tab"
	"bandscribe/internal/transcription"
)

const regionPreviewTTL = 5 * time.Minute
const regionPreviewLimit = 16

type regionRequest struct {
	Hash       string     `json:"score_hash"`
	Revision   *int       `json:"revision"`
	Operation  string     `json:"operation"`
	TrackID    string     `json:"track_id"`
	First      *int       `json:"first_bar"`
	Last       *int       `json:"last_bar"`
	TargetID   string     `json:"target_track_id"`
	Stem       string     `json:"stem"`
	Boundaries []*float64 `json:"boundaries"`
	Semitones  *int       `json:"semitones"`
	Grid       *int       `json:"grid"`
	FromVoice  int        `json:"from_voice"`
	ToVoice    int        `json:"to_voice"`
	// Engines and Sensitivity redo a region with other transcribers or
	// another low-confidence threshold than the whole-song run used.
	Engines     []string `json:"engines"`
	Sensitivity *float64 `json:"sensitivity"`
}

type regionBarCount struct {
	Bar         int              `json:"bar"`
	TrackID     string           `json:"track_id"`
	Before      int              `json:"before"`
	After       int              `json:"after"`
	Removed     int              `json:"removed"`
	Added       int              `json:"added"`
	BeforeNotes []regionNoteView `json:"before_notes"`
	AfterNotes  []regionNoteView `json:"after_notes"`
}

type regionNoteView struct {
	Pitch  int     `json:"pitch"`
	Pos    float64 `json:"pos_q"`
	Dur    float64 `json:"dur_q"`
	String *int    `json:"string,omitempty"`
	Fret   *int    `json:"fret,omitempty"`
	Voice  int     `json:"voice"`
}

type regionResult struct {
	Hash         string           `json:"score_hash"`
	Revision     int              `json:"revision"`
	Operation    string           `json:"operation"`
	Token        string           `json:"token,omitempty"`
	UndoToken    string           `json:"undo_token,omitempty"`
	Bars         []regionBarCount `json:"bars"`
	ChangedNotes *int             `json:"changed_notes,omitempty"`
	SkippedNotes int              `json:"skipped_notes,omitempty"`
	KeptManual   int              `json:"kept_manual,omitempty"`
}

type regionDraft struct {
	server  *Server
	project string
	expires time.Time
	undo    bool
	result  regionResult
	notes   map[string][]score.Note
}

var regionPreviews = struct {
	sync.Mutex
	drafts map[string]regionDraft
}{drafts: make(map[string]regionDraft)}

func (server *Server) previewRegion(r *http.Request) (any, error) {
	id := r.PathValue("project")
	dir, err := server.projectDir(id)
	if err != nil {
		return nil, err
	}
	var request regionRequest
	if err := decode(r, &request); err != nil {
		return nil, err
	}
	if err := request.validate(); err != nil {
		return nil, err
	}
	server.edits.Lock()
	record, err := server.regionSource(id, dir, request.Hash, *request.Revision)
	server.edits.Unlock()
	if err != nil {
		return nil, err
	}
	draft, err := server.buildRegionDraft(r.Context(), dir, record.Score, request)
	if err != nil {
		return nil, err
	}
	token, err := newRegionToken()
	if err != nil {
		return nil, err
	}
	server.edits.Lock()
	defer server.edits.Unlock()
	if _, err := server.regionSource(id, dir, request.Hash, *request.Revision); err != nil {
		return nil, err
	}
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	draft.server, draft.project = server, id
	draft.result.Token = token
	storeRegionDraft(token, draft)
	return draft.result, nil
}

func newRegionToken() (string, error) {
	var random [24]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(random[:]), nil
}

func storeRegionDraft(token string, draft regionDraft) {
	now := time.Now()
	draft.expires = now.Add(regionPreviewTTL)
	regionPreviews.Lock()
	defer regionPreviews.Unlock()
	var oldestToken string
	var oldest time.Time
	sameKind := 0
	for token, candidate := range regionPreviews.drafts {
		if !now.Before(candidate.expires) ||
			(draft.undo && candidate.undo && candidate.server == draft.server && candidate.project == draft.project) {
			delete(regionPreviews.drafts, token)
		} else if candidate.undo == draft.undo {
			sameKind++
			if oldestToken == "" || candidate.expires.Before(oldest) {
				oldestToken, oldest = token, candidate.expires
			}
		}
	}
	if sameKind >= regionPreviewLimit {
		delete(regionPreviews.drafts, oldestToken)
	}
	regionPreviews.drafts[token] = draft
}

func (server *Server) saveRegion(r *http.Request) (any, error) {
	return server.commitRegion(r, false)
}

func (server *Server) undoRegion(r *http.Request) (any, error) {
	return server.commitRegion(r, true)
}

func (server *Server) commitRegion(r *http.Request, undo bool) (any, error) {
	id := r.PathValue("project")
	dir, err := server.projectDir(id)
	if err != nil {
		return nil, err
	}
	var request struct {
		Token string `json:"token"`
	}
	if err := decode(r, &request); err != nil {
		return nil, err
	}
	if len(request.Token) != 48 {
		return nil, apiError(http.StatusBadRequest, "api.regionTokenMissing")
	}
	server.edits.Lock()
	defer server.edits.Unlock()
	regionPreviews.Lock()
	draft, found := regionPreviews.drafts[request.Token]
	regionPreviews.Unlock()
	if !found || draft.server != server || draft.project != id || draft.undo != undo || !time.Now().Before(draft.expires) {
		return nil, &requestError{status: http.StatusConflict, detail: "api.regionTokenExpired", code: "region_token_expired"}
	}
	result := draft.result
	record, err := server.regionSource(id, dir, result.Hash, result.Revision)
	if err != nil {
		return nil, err
	}
	var reverseToken string
	var reverse regionDraft
	if !undo {
		reverseToken, err = newRegionToken()
		if err != nil {
			return nil, err
		}
		reverse = regionDraft{server: server, project: id, undo: true, notes: make(map[string][]score.Note, len(draft.notes))}
	}
	for trackIndex := range record.Score.Tracks {
		track := &record.Score.Tracks[trackIndex]
		if notes, changed := draft.notes[track.ID]; changed {
			if !undo {
				reverse.notes[track.ID] = track.Notes
			}
			track.Notes = notes
		}
	}
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	operation := "region-" + string(result.Operation)
	if undo {
		operation = "undo-region"
	}
	saved, err := scoreops.Save(dir, scoreops.Version{Hash: result.Hash, Revision: result.Revision}, record.Score, operation)
	if err != nil {
		return nil, scoreOperationError(err)
	}
	regionPreviews.Lock()
	delete(regionPreviews.drafts, request.Token)
	regionPreviews.Unlock()
	result.Revision, result.Token = saved.Revision, ""
	if !undo {
		reverse.result = result
		reverse.result.Bars = slices.Clone(result.Bars)
		for index := range reverse.result.Bars {
			bar := &reverse.result.Bars[index]
			bar.Before, bar.After = bar.After, bar.Before
			bar.Removed, bar.Added = bar.Added, bar.Removed
			bar.BeforeNotes, bar.AfterNotes = bar.AfterNotes, bar.BeforeNotes
		}
		storeRegionDraft(reverseToken, reverse)
		result.UndoToken = reverseToken
	}
	return result, nil
}

func (server *Server) regionSource(id, dir, hash string, revision int) (editedScore, error) {
	if server.jobs.active(id) != nil {
		return editedScore{}, apiError(http.StatusConflict, "api.regionWaitJob")
	}
	record, currentHash, err := corrections(dir)
	if err != nil {
		return editedScore{}, err
	}
	if hash != currentHash || revision != record.Revision {
		return editedScore{}, &requestError{status: http.StatusConflict, detail: "api.regionScoreChanged", code: "review_version_changed"}
	}
	return record, nil
}

func (r regionRequest) validate() error {
	bad := func(message string) error { return apiError(http.StatusBadRequest, message) }
	if r.Hash == "" || r.Revision == nil || *r.Revision < 0 || r.TrackID == "" ||
		r.First == nil || r.Last == nil || *r.First < 0 || *r.Last < *r.First {
		return bad("api.regionBadRequest")
	}
	if (r.Operation != "move" && r.TargetID != "") ||
		(r.Operation != "rerun" && (r.Stem != "" || r.Boundaries != nil || r.Engines != nil || r.Sensitivity != nil)) ||
		(r.Operation != "transpose" && r.Semitones != nil) ||
		(r.Operation != "quantize" && r.Grid != nil) ||
		(r.Operation != "voice" && (r.FromVoice != 0 || r.ToVoice != 0)) {
		return bad("api.regionExtraFields")
	}
	switch r.Operation {
	case "move":
		if r.TargetID == "" || r.TargetID == r.TrackID {
			return bad("api.regionPickOtherTarget")
		}
	case "rerun":
		allowed := pipeline.RegionTranscribers(r.Stem)
		if len(allowed) == 0 {
			return bad("api.regionPickStem")
		}
		for index, engine := range r.Engines {
			if !slices.Contains(allowed, engine) || slices.Contains(r.Engines[:index], engine) {
				return bad("api.regionEngineMismatch")
			}
		}
		if s := r.Sensitivity; s != nil && (math.IsNaN(*s) || *s < 0 || *s > 1) {
			return bad("api.regionSensitivity")
		}
	case "transpose":
		if r.Semitones == nil || *r.Semitones == 0 || *r.Semitones < -12 || *r.Semitones > 12 {
			return bad("api.regionTransposeRange")
		}
	case "quantize":
		if r.Grid == nil || !slices.Contains([]int{4, 8, 16, 32}, *r.Grid) {
			return bad("api.regionQuantizeGrid")
		}
	case "voice":
		if r.FromVoice < 1 || r.FromVoice > 2 || r.ToVoice != 3-r.FromVoice {
			return bad("api.regionVoiceMove")
		}
	case "chords":
	default:
		return bad("api.regionUnknownOperation")
	}
	return nil
}

func (server *Server) buildRegionDraft(ctx context.Context, dir string, sheet *score.Score, request regionRequest) (regionDraft, error) {
	first, last := *request.First, *request.Last
	if last >= len(sheet.Bars) {
		return regionDraft{}, apiError(http.StatusBadRequest, "api.regionOutOfRange")
	}
	findTrack := func(id string) *score.Track {
		index := slices.IndexFunc(sheet.Tracks, func(track score.Track) bool { return track.ID == id })
		if index < 0 {
			return nil
		}
		return &sheet.Tracks[index]
	}
	source := findTrack(request.TrackID)
	if source == nil {
		return regionDraft{}, apiError(http.StatusNotFound, "api.regionNoSource")
	}
	draft := regionDraft{result: regionResult{Hash: request.Hash, Revision: *request.Revision, Operation: request.Operation},
		notes: make(map[string][]score.Note, 2)}
	putTrack := func(track *score.Track, notes []score.Note) {
		draft.notes[track.ID] = notes
		before, after := make([][]score.Note, last-first+1), make([][]score.Note, last-first+1)
		groupByBar := func(notes []score.Note, bars [][]score.Note) {
			for _, note := range notes {
				if note.Bar >= first && note.Bar <= last {
					index := note.Bar - first
					bars[index] = append(bars[index], note)
				}
			}
		}
		groupByBar(track.Notes, before)
		groupByBar(notes, after)
		for index := range before {
			removed, beforeNotes := regionDifference(before[index], after[index])
			added, afterNotes := regionDifference(after[index], before[index])
			draft.result.Bars = append(draft.result.Bars, regionBarCount{
				Bar: first + index, TrackID: track.ID, Before: len(before[index]), After: len(after[index]),
				Removed: removed, Added: added, BeforeNotes: beforeNotes, AfterNotes: afterNotes,
			})
		}
	}
	var selected, outside []score.Note
	for _, note := range source.Notes {
		if note.Bar >= first && note.Bar <= last && (request.Operation != "voice" || note.VoiceNumber() == request.FromVoice) {
			selected = append(selected, note)
		} else {
			outside = append(outside, note)
		}
	}
	switch request.Operation {
	case "voice":
		for index := range selected {
			selected[index].Voice = request.ToVoice
			selected[index].Sources = markHuman(selected[index].Sources)
			if !slices.Contains(selected[index].Flags, score.EditedTiming) {
				selected[index].Flags = append(slices.Clone(selected[index].Flags), score.EditedTiming)
			}
		}
		putTrack(source, regionMerge(outside, selected))
	case "move":
		target := findTrack(request.TargetID)
		if target == nil {
			return regionDraft{}, apiError(http.StatusNotFound, "api.regionNoTarget")
		}
		if (source.Kind == "drums") != (target.Kind == "drums") {
			return regionDraft{}, apiError(http.StatusBadRequest, "api.regionDrumsToDrums")
		}
		placed, err := regionPlaceNotes(ctx, sheet.Bars, target, selected, target.Notes, false)
		if err != nil {
			return regionDraft{}, err
		}
		for index := range placed {
			placed[index].Sources = markHuman(placed[index].Sources)
		}
		putTrack(source, outside)
		putTrack(target, regionMerge(target.Notes, placed))
	case "rerun":
		notes, err := server.rerunRegion(ctx, dir, sheet, source, request)
		if err != nil {
			return regionDraft{}, err
		}
		fixed := slices.Clone(outside)
		for _, note := range selected {
			if note.VoiceNumber() == 2 || slices.Contains(note.Sources, "human") || slices.Contains(note.Sources, "chord-review") {
				fixed = append(fixed, note)
				draft.result.KeptManual++
			}
		}
		if len(notes) == 0 {
			putTrack(source, regionMerge(fixed, nil))
			break
		}
		notes = slices.DeleteFunc(notes, func(note score.Note) bool {
			return slices.ContainsFunc(fixed[len(outside):], func(manual score.Note) bool {
				return manual.Bar == note.Bar && manual.Pitch == note.Pitch && manual.PosQ.Equal(note.PosQ)
			})
		})
		if len(notes) == 0 {
			return regionDraft{}, apiError(http.StatusConflict, "api.regionNothingNew")
		}
		placed, err := regionPlaceNotes(ctx, sheet.Bars, source, notes, fixed, true)
		if err != nil {
			return regionDraft{}, err
		}
		if len(placed) == 0 {
			return regionDraft{}, apiError(http.StatusConflict, "api.regionNoFingering")
		}
		draft.result.SkippedNotes = len(notes) - len(placed)
		putTrack(source, regionMerge(fixed, placed))
	case "transpose":
		if source.Kind == "drums" {
			return regionDraft{}, apiError(http.StatusBadRequest, "api.regionTransposePitched")
		}
		for index := range selected {
			selected[index].Pitch += *request.Semitones
			if selected[index].Pitch < 0 || selected[index].Pitch > 127 {
				return regionDraft{}, apiError(http.StatusBadRequest, "api.regionTransposeOverflow")
			}
		}
		placed, err := regionPlaceNotes(ctx, sheet.Bars, source, selected, outside, false)
		if err != nil {
			return regionDraft{}, err
		}
		for index := range placed {
			placed[index].Sources = markHuman(placed[index].Sources)
		}
		putTrack(source, regionMerge(outside, placed))
	case "quantize":
		if err := regionQuantize(sheet.Bars, source.Kind == "tab", selected, outside, *request.Grid); err != nil {
			return regionDraft{}, err
		}
		putTrack(source, regionMerge(outside, selected))
	case "chords":
		if !supportsChordReview(source) {
			return regionDraft{}, apiError(http.StatusBadRequest, "api.regionChordTracks")
		}
		track := *source
		track.Notes = slices.Clone(source.Notes)
		changed := correctRegionChords(&track, first, last)
		draft.result.ChangedNotes = &changed
		putTrack(source, track.Notes)
	}
	for index := range sheet.Tracks {
		track := sheet.Tracks[index]
		if notes, changed := draft.notes[track.ID]; changed {
			track.Notes = notes
			if err := layout.CheckEditedTiming(&track, sheet.Bars, layout.TrackVoices(&track, sheet.Bars)); err != nil {
				return regionDraft{}, err
			}
		}
	}
	return draft, ctx.Err()
}

func regionDifference(left, right []score.Note) (int, []regionNoteView) {
	type noteKey struct {
		pitch, stringNumber, fret, voice int
		pos, dur                         rat.Q
	}
	key := func(note score.Note) noteKey {
		value := noteKey{pitch: note.Pitch, pos: note.PosQ, dur: note.DurQ, voice: note.VoiceNumber(), fret: -1}
		if note.String != nil {
			value.stringNumber = *note.String
		}
		if note.Fret != nil {
			value.fret = *note.Fret
		}
		return value
	}
	counts := make(map[noteKey]int, len(right))
	for _, note := range right {
		counts[key(note)]++
	}
	total := 0
	preview := make([]regionNoteView, 0, min(6, len(left)))
	for _, note := range left {
		value := key(note)
		if counts[value] != 0 {
			counts[value]--
			continue
		}
		total++
		if len(preview) < 6 {
			preview = append(preview, regionNoteView{note.Pitch, note.PosQ.Float(), note.DurQ.Float(), note.String, note.Fret, note.VoiceNumber()})
		}
	}
	return total, preview
}

func regionCompare(left, right score.Note) int {
	return cmp.Or(cmp.Compare(left.Bar, right.Bar), left.PosQ.Cmp(right.PosQ), cmp.Compare(left.Pitch, right.Pitch))
}

func regionMerge(fixed, changed []score.Note) []score.Note {
	notes := slices.Concat(fixed, changed)
	slices.SortStableFunc(notes, regionCompare)
	return notes
}

type regionSpan struct{ start, end rat.Q }

func regionNoteSpan(bars []score.Bar, note score.Note) regionSpan {
	start := bars[note.Bar].StartQ.Add(note.PosQ)
	return regionSpan{start, start.Add(note.DurQ)}
}

func regionPlaceNotes(ctx context.Context, bars []score.Bar, track *score.Track, notes, fixed []score.Note, allowSkipped bool) ([]score.Note, error) {
	if track.Kind != "tab" {
		for index := range notes {
			notes[index].String, notes[index].Fret = nil, nil
		}
		return notes, nil
	}
	if len(notes) == 0 {
		return notes, nil
	}
	if len(track.Tuning) == 0 {
		return nil, apiError(http.StatusBadRequest, "api.regionNoTuning")
	}
	slices.SortStableFunc(notes, regionCompare)
	locked := make([][]regionSpan, len(track.Tuning))
	for _, note := range fixed {
		if note.String != nil && *note.String >= 1 && *note.String <= len(locked) {
			index := *note.String - 1
			locked[index] = append(locked[index], regionNoteSpan(bars, note))
		}
	}
	for _, spans := range locked {
		slices.SortFunc(spans, func(left, right regionSpan) int { return left.start.Cmp(right.start) })
		for index := 1; index < len(spans); index++ {
			spans[index].end = rat.Max(spans[index-1].end, spans[index].end)
		}
	}
	assignedUntil := make(map[int]rat.Q, len(track.Tuning))
	tuning := tab.Tuning{Instrument: track.Family, Strings: slices.Clone(track.Tuning)}
	placed := make([]score.Note, 0, len(notes))
	for index := 0; index < len(notes); {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		group := regionNoteSpan(bars, notes[index])
		end := index + 1
		for end < len(notes) && notes[end].Bar == notes[index].Bar && notes[end].PosQ.Equal(notes[index].PosQ) {
			group.end = rat.Max(group.end, regionNoteSpan(bars, notes[end]).end)
			end++
		}
		copy(tuning.Strings, track.Tuning)
		for lane, spans := range locked {
			stop := sort.Search(len(spans), func(i int) bool { return spans[i].start.Cmp(group.end) >= 0 })
			held, assigned := assignedUntil[lane]
			if (stop > 0 && group.start.Less(spans[stop-1].end)) || (assigned && group.start.Less(held)) {
				tuning.Strings[lane] = 128
			}
		}
		input := make([]transcription.Note, 0, end-index)
		for _, note := range notes[index:end] {
			input = append(input, transcription.Note{Pitch: note.Pitch, Offset: note.DurQ.Float(), Confidence: note.Conf})
		}
		assigned := tab.Assign(input, tuning, tab.DefaultOptions())
		if !allowSkipped && len(assigned.Notes) != len(input) {
			return nil, apiErrorf(http.StatusConflict, "api.regionBarNoFingering", "bar", notes[index].Bar+1)
		}
		for _, placement := range assigned.Notes {
			offset := slices.IndexFunc(input, func(candidate transcription.Note) bool {
				return candidate.Pitch == placement.Pitch && candidate.Offset == placement.Offset && candidate.Confidence == placement.Confidence
			})
			note := notes[index+offset]
			input[offset].Pitch = -1
			note.String, note.Fret = placement.String, placement.Fret
			assignedUntil[*note.String-1] = regionNoteSpan(bars, note).end
			placed = append(placed, note)
		}
		index = end
	}
	return placed, nil
}

func regionQuantize(bars []score.Bar, tabbed bool, notes, fixed []score.Note, grid int) error {
	step := rat.New(4, int64(grid))
	for index := range notes {
		note := &notes[index]
		bar := bars[note.Bar]
		position := step.Mul(rat.Int(note.PosQ.Div(step).RoundHalfEven()))
		if position.Sign() < 0 || position.Add(note.DurQ).Cmp(bar.LengthQ()) > 0 {
			return apiErrorf(http.StatusConflict, "api.quantizeCrossesBar", "bar", note.Bar+1)
		}
		if !position.Equal(note.PosQ) {
			note.PosQ = position
			note.Sources = markHuman(note.Sources)
			if !slices.Contains(note.Flags, score.EditedTiming) {
				note.Flags = append(slices.Clone(note.Flags), score.EditedTiming)
			}
			if bar.EndTime > bar.StartTime {
				seconds := (bar.EndTime - bar.StartTime) / bar.LengthQ().Float()
				note.Onset = bar.StartTime + position.Float()*seconds
				note.Offset = note.Onset + note.DurQ.Float()*seconds
			}
		}
	}
	type event struct {
		span    regionSpan
		lane    int
		bar     int
		changed bool
	}
	events := make([]event, 0, len(notes)+len(fixed))
	add := func(group []score.Note, changed bool) {
		for _, note := range group {
			lane := -1 - note.Pitch - 128*(note.VoiceNumber()-1)
			if tabbed && note.String != nil {
				lane = *note.String
			}
			events = append(events, event{regionNoteSpan(bars, note), lane, note.Bar, changed})
		}
	}
	add(notes, true)
	add(fixed, false)
	slices.SortFunc(events, func(left, right event) int { return left.span.start.Cmp(right.span.start) })
	allEnds, changedEnds := make(map[int]rat.Q), make(map[int]rat.Q)
	for _, event := range events {
		ends := changedEnds
		if event.changed {
			ends = allEnds
		}
		if end, found := ends[event.lane]; found && event.span.start.Less(end) {
			return apiErrorf(http.StatusConflict, "api.quantizeOverlap", "bar", event.bar+1)
		}
		if end, found := allEnds[event.lane]; !found || end.Less(event.span.end) {
			allEnds[event.lane] = event.span.end
		}
		if event.changed {
			changedEnds[event.lane] = event.span.end
		}
	}
	return nil
}

func (server *Server) rerunRegion(ctx context.Context, dir string, sheet *score.Score, track *score.Track, request regionRequest) ([]score.Note, error) {
	first, last := *request.First, *request.Last
	if len(request.Boundaries) != last-first+2 {
		return nil, apiError(http.StatusBadRequest, "api.alignBoundaryCount")
	}
	times := make([]float64, len(request.Boundaries))
	for index, boundary := range request.Boundaries {
		if boundary == nil || math.IsNaN(*boundary) || math.IsInf(*boundary, 0) || *boundary < 0 ||
			(index > 0 && *boundary <= times[index-1]) {
			return nil, apiError(http.StatusBadRequest, "api.alignBoundaryOrder")
		}
		times[index] = *boundary
	}
	runDir := filepath.Join(dir, "run")
	stemDir := filepath.Join(runDir, "stems")
	stemPath := filepath.Join(stemDir, request.Stem+".wav")
	var stems struct {
		Stems map[string]any `json:"stems"`
	}
	if _, err := readJSON(filepath.Join(stemDir, "stems.json"), &stems); err != nil {
		return nil, err
	}
	info, statErr := os.Lstat(stemPath)
	if _, exists := stems.Stems[request.Stem]; !exists || statErr != nil || !info.Mode().IsRegular() {
		return nil, apiError(http.StatusNotFound, "api.regionStemMissing")
	}
	var manifest struct {
		Config *pipeline.Config `json:"config"`
	}
	if _, err := readJSON(filepath.Join(runDir, "manifest.json"), &manifest); err != nil {
		return nil, err
	}
	start, end := times[0], times[len(times)-1]
	tail, firstFrame, err := audio.ReadWAVSection(ctx, stemPath, max(0, end-0.002), end)
	if err != nil {
		return nil, err
	}
	readThrough := float64(firstFrame+int64(tail.Frames())) / float64(tail.Rate)
	if tail.Frames() == 0 || start >= readThrough || end > readThrough+0.001 {
		return nil, apiError(http.StatusBadRequest, "api.alignBeyondRecording")
	}
	if manifest.Config == nil {
		var saved pipeline.Config
		found, err := readJSON(filepath.Join(dir, "config.json"), &saved)
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, apiError(http.StatusConflict, "api.regionNoModelConfig")
		}
		manifest.Config = &saved
	}
	config := *manifest.Config
	if len(request.Engines) > 0 {
		if request.Stem == "drums" {
			config.DrumBackends = request.Engines
		} else {
			config.PitchedBackends = request.Engines
		}
	}
	if request.Sensitivity != nil {
		config.LowConfidence = *request.Sensitivity
	}
	candidates, err := server.runtime.TranscribeRegion(ctx, stemPath, config, track.Family, start, end)
	if err != nil {
		switch {
		case errors.Is(err, pipeline.ErrInvalidRegion):
			return nil, apiError(http.StatusBadRequest, err.Error())
		case errors.Is(err, pipeline.ErrBusy):
			return nil, apiError(http.StatusConflict, err.Error())
		default:
			return nil, err
		}
	}
	return regionCandidateNotes(sheet.Bars[first:last+1], first, times, candidates, config.LowConfidence), nil
}

func regionCandidateNotes(bars []score.Bar, first int, times []float64, candidates []transcription.Note, lowConfidence float64) []score.Note {
	notes := make([]score.Note, 0, len(candidates))
	step := rat.New(1, 8)
	locate := func(seconds float64) (index int, position rat.Q) {
		index = sort.Search(len(bars), func(index int) bool { return times[index+1] > seconds })
		if index == len(bars) {
			return index - 1, bars[index-1].LengthQ()
		}
		length := bars[index].LengthQ()
		fraction := (seconds - times[index]) / (times[index+1] - times[index])
		ticks := math.Round(fraction * length.Float() / step.Float())
		return index, rat.Min(length, step.Mul(rat.Int(int64(ticks))))
	}
	end := times[len(times)-1]
	for _, candidate := range candidates {
		index, position := locate(candidate.Onset)
		bar := bars[index]
		position = rat.Min(position, rat.Max(rat.Int(0), bar.LengthQ().Sub(step)))
		last, stop := locate(min(candidate.Offset, end))
		duration := bars[last].StartQ.Add(stop).Sub(bar.StartQ.Add(position))
		duration = rat.Min(rat.Max(duration, step), bars[len(bars)-1].EndQ().Sub(bar.StartQ.Add(position)))
		notes = append(notes, score.Note{Bar: first + index, PosQ: position, DurQ: duration, Pitch: candidate.Pitch,
			Velocity: candidate.Velocity, Conf: candidate.Confidence, LowConf: candidate.Confidence < lowConfidence,
			Sources: candidate.Sources, Flags: candidate.Flags, Onset: candidate.Onset, Offset: min(candidate.Offset, end)})
	}
	return notes
}
