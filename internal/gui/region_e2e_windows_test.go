package gui

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"bandscribe/internal/audio"
	"bandscribe/internal/audiocpp"
	"bandscribe/internal/models"
	"bandscribe/internal/pipeline"
	"bandscribe/internal/rat"
	"bandscribe/internal/score"
)

func TestRegionHTTPIsolated(t *testing.T) {
	root := filepath.Clean("../..")
	fixtures := filepath.Join(root, ".cache")
	repositoryRun := filepath.Join(fixtures, "e2e-2026-12-01-integrated", "cpu-song")
	chordRun := filepath.Join(fixtures, "e2e-2026-12-01-chord-suggestions", "projects", "d1818e61c5338e67", "run")
	for _, path := range []string{filepath.Join(repositoryRun, "manifest.json"), filepath.Join(chordRun, "score.json")} {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			t.Skipf("Windows model integration fixture unavailable: %s", path)
		}
	}
	projects := t.TempDir()
	copyFixture := func(source, destination string) {
		t.Helper()
		data, err := os.ReadFile(source)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(destination, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"manifest.json", "stems/stems.json", "stems/guitar.wav"} {
		copyFixture(filepath.Join(repositoryRun, name), filepath.Join(projects, "sample", "run", name))
	}
	copyFixture(filepath.Join(chordRun, "score.json"), filepath.Join(projects, "chords", "run", "score.json"))

	note := func(bar, pitch int, pos, dur rat.Q) score.Note {
		return score.Note{Bar: bar, Pitch: pitch, PosQ: pos, DurQ: dur, Conf: 1, Velocity: 80, Sources: []string{"basic_pitch"}}
	}
	bars := []score.Bar{
		{Index: 0, StartQ: rat.Int(0), StartTime: 0, EndTime: .82, BPM: 150, Numerator: 4, Denominator: 4},
		{Index: 1, StartQ: rat.Int(4), StartTime: .82, EndTime: 2.04, BPM: 150, Numerator: 4, Denominator: 4},
		{Index: 2, StartQ: rat.Int(8), StartTime: 2.04, EndTime: 3.28, BPM: 150, Numerator: 4, Denominator: 4},
	}
	pos, dur := rat.New(3, 8), rat.New(1, 4)
	held := note(1, 64, pos, dur)
	held.String, held.Fret = new(1), new(0)
	unplaceableOld := note(1, 100, pos, dur)
	unplaceableOld.String, unplaceableOld.Fret = new(1), new(0)
	manual := note(1, 67, rat.New(1, 2), dur)
	manual.Sources = []string{"human"}
	secondVoice := note(1, 71, rat.New(3, 4), dur)
	secondVoice.Voice = 2
	sheet := &score.Score{Title: "Region verification", Bars: bars, Tracks: []score.Track{
		{ID: "piano", Name: "Piano", Kind: "staff", Family: "piano", Notes: []score.Note{note(0, 48, pos, dur), note(1, 64, pos, dur), note(2, 1, pos, dur)}},
		{ID: "guitar", Name: "Guitar", Kind: "tab", Family: "guitar", Tuning: []int{64, 59, 55, 50, 45, 40}, Notes: []score.Note{held}},
		{ID: "drums", Name: "Drums", Kind: "drums", Family: "drums", Notes: []score.Note{note(1, 36, pos, dur)}},
		{ID: "busy", Name: "Synth", Kind: "staff", Family: "other", Notes: []score.Note{note(1, 64, rat.New(3, 8), rat.New(1, 8)), note(1, 64, rat.New(5, 8), rat.New(1, 8))}},
		{ID: "cross", Name: "Organ", Kind: "staff", Family: "other", Notes: []score.Note{note(1, 64, rat.New(15, 4), rat.New(1, 4))}},
		{ID: "blocked", Name: "High TAB", Kind: "tab", Family: "guitar", Tuning: []int{100, 99, 98, 97, 96, 95}, Notes: []score.Note{unplaceableOld}},
		{ID: "silent", Name: "Silent selection", Kind: "staff", Family: "piano", Notes: []score.Note{note(0, 48, pos, dur), note(1, 64, pos, dur), manual, secondVoice}},
	}}
	if err := sheet.Save(filepath.Join(projects, "sample", "run", "score.json")); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	registry, err := models.ReadRegistry(filepath.Join(root, "bandscribe", "models", "registry.yaml"), os.Getenv("BANDSCRIBE_MODEL_CACHE"))
	if err != nil {
		t.Fatal(err)
	}
	weights, err := registry.Ensure(ctx, "basic_pitch")
	if err != nil {
		t.Fatal(err)
	}
	cache := t.TempDir()
	copyFixture(weights["nmp.onnx"].Path, filepath.Join(cache, "basic_pitch", "nmp.onnx"))
	t.Setenv("BANDSCRIBE_MODEL_CACHE", cache)
	t.Setenv("HF_TOKEN", "")
	t.Setenv("HUGGING_FACE_HUB_TOKEN", "")
	t.Setenv("HF_TOKEN_PATH", filepath.Join(cache, "no-token"))
	manifestPath := filepath.Join(projects, "sample", "run", "manifest.json")
	var manifest struct {
		Config pipeline.Config `json:"config"`
	}
	if _, err := readJSON(manifestPath, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest.Config.PitchedBackends = []string{audiocpp.MuScriptor, "basic_pitch"}
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifestPath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	runtime, err := pipeline.Open(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()
	server, err := Open(runtime, projects, root, "region.local")
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("cancel-model") {
			cancelled, cancel := context.WithTimeout(r.Context(), 40*time.Millisecond)
			defer cancel()
			r = r.WithContext(cancelled)
		}
		server.ServeHTTP(w, r)
	}))
	defer httpServer.Close()

	hit := func(method, project, route string, body object, status int) []byte {
		t.Helper()
		payload, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(ctx, method, httpServer.URL+"/api/projects/"+project+"/"+route, bytes.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		req.Host = "region.local"
		res, err := httpServer.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != status {
			t.Fatalf("%s %s got %d, want %d: %s (%v)", method, route, res.StatusCode, status, data, err)
		}
		return data
	}
	parse := func(data []byte, result any) {
		t.Helper()
		if err := json.Unmarshal(data, result); err != nil {
			t.Fatal(err)
		}
	}
	region := func(project, phase string, body object, status int) regionResult {
		t.Helper()
		var result regionResult
		parse(hit("POST", project, "review/region/"+phase, body, status), &result)
		return result
	}
	readTrack := func(project, track string, bar int) []regionNoteView {
		t.Helper()
		var correction struct{ Notes []regionNoteView }
		parse(hit("GET", project, "corrections/"+track+"/"+string(rune('0'+bar)), nil, 200), &correction)
		return correction.Notes
	}
	hash := func(project string) string {
		t.Helper()
		var review struct {
			Hash string `json:"score_hash"`
		}
		parse(hit("GET", project, "review", nil, 200), &review)
		return review.Hash
	}
	sampleHash := hash("sample")
	request := func(revision int, track, operation string, first, last int, options object) object {
		payload := object{"score_hash": sampleHash, "revision": revision, "track_id": track, "operation": operation, "first_bar": first, "last_bar": last}
		for key, value := range options {
			payload[key] = value
		}
		return payload
	}
	var added struct {
		TrackID string `json:"track_id"`
	}
	parse(hit("POST", "sample", "review/tracks", object{"score_hash": sampleHash, "revision": 0, "instrument": "clean-guitar", "tuning": "guitar_standard"}, 200), &added)
	preview := region("sample", "preview", request(1, "piano", "move", 1, 1, object{"target_track_id": "guitar"}), 200)
	if len(preview.Bars) != 2 || preview.Bars[0].Removed != 1 || preview.Bars[1].Added != 1 ||
		*preview.Bars[1].AfterNotes[0].String == 1 || len(readTrack("sample", "guitar", 1)) != 1 {
		t.Fatalf("invalid move preview: %+v", preview.Bars)
	}
	region("chords", "apply", object{"token": preview.Token}, 409)
	applied := region("sample", "apply", object{"token": preview.Token}, 200)
	if applied.Revision != 2 || applied.UndoToken == "" || len(readTrack("sample", "piano", 1)) != 0 ||
		len(readTrack("sample", "piano", 0)) != 1 || len(readTrack("sample", "guitar", 1)) != 2 {
		t.Fatalf("move not applied as previewed: %+v", applied)
	}
	region("sample", "apply", object{"token": preview.Token}, 409)
	undone := region("sample", "undo", object{"token": applied.UndoToken}, 200)
	if undone.Revision != 3 || len(readTrack("sample", "piano", 1)) != 1 || len(readTrack("sample", "guitar", 1)) != 1 {
		t.Fatalf("move not undone: %+v", undone)
	}
	region("sample", "undo", object{"token": applied.UndoToken}, 409)
	t.Log("move kept existing TAB fingering and out-of-range notes; undo restored both tracks; replay and cross-project apply rejected")

	region("sample", "preview", request(3, "piano", "move", 2, 2, object{"target_track_id": added.TrackID}), 409)
	region("sample", "preview", request(3, "drums", "move", 1, 1, object{"target_track_id": added.TrackID}), 400)
	preview = region("sample", "preview", request(3, "piano", "move", 1, 1, object{"target_track_id": added.TrackID}), 200)
	applied = region("sample", "apply", object{"token": preview.Token}, 200)
	staleUndo := applied.UndoToken
	preview = region("sample", "preview", request(4, added.TrackID, "transpose", 1, 1, object{"semitones": 2}), 200)
	if preview.Bars[0].BeforeNotes[0].Pitch != 64 || preview.Bars[0].AfterNotes[0].Pitch != 66 {
		t.Fatalf("transpose diff missing pitches: %+v", preview.Bars)
	}
	region("sample", "apply", object{"token": preview.Token}, 200)
	region("sample", "undo", object{"token": staleUndo}, 409)
	region("sample", "preview", request(4, added.TrackID, "transpose", 1, 1, object{"semitones": 2}), 409)
	t.Log("move to a newly added track and TAB transpose applied, impossible fingering and incompatible tracks rejected, and intervening save invalidated undo")

	region("sample", "preview", request(5, "busy", "quantize", 1, 1, object{"grid": 8}), 409)
	region("sample", "preview", request(5, "cross", "quantize", 1, 1, object{"grid": 4}), 409)
	preview = region("sample", "preview", request(5, added.TrackID, "quantize", 1, 1, object{"grid": 8}), 200)
	if preview.Bars[0].AfterNotes[0].Pos != .5 || preview.Bars[0].AfterNotes[0].Dur != .25 {
		t.Fatalf("quantize did not preserve duration: %+v", preview.Bars)
	}
	region("sample", "apply", object{"token": preview.Token}, 200)
	t.Log("quantize preserved duration and rejected colliding notes")

	region("sample", "preview", request(6, "piano", "rerun", 1, 2, object{"stem": "guitar", "boundaries": []any{.82, nil, 3.28}}), 400)
	region("sample", "preview", request(6, "piano", "rerun", 1, 2, object{"stem": "guitar", "boundaries": []float64{.82, 2.04, 999}}), 400)
	region("sample", "preview", request(6, "piano", "rerun", 1, 2, object{"stem": "bass", "boundaries": []float64{.82, 2.04, 3.28}}), 404)
	rerunRequest := request(6, "piano", "rerun", 1, 2, object{"stem": "guitar", "boundaries": []float64{.82, 2.04, 3.28}})
	blocked := request(6, "blocked", "rerun", 1, 2, object{"stem": "guitar", "boundaries": []float64{.82, 2.04, 3.28}})
	rejected := region("sample", "preview", blocked, 409)
	if rejected.Token != "" || len(readTrack("sample", "blocked", 1)) != 1 {
		t.Fatalf("placement failure offered a draft or changed the saved score: %+v", rejected)
	}
	region("sample", "preview?cancel-model", rerunRequest, 500)
	preview = region("sample", "preview", rerunRequest, 200)
	if len(preview.Bars) != 2 || preview.Bars[0].After+preview.Bars[1].After == 0 || len(readTrack("sample", "piano", 1)) != 0 {
		t.Fatalf("expected non-empty, read-only inference: %+v", preview.Bars)
	}
	stemPath := filepath.Join(projects, "sample", "run", "stems", "guitar.wav")
	if err := os.Remove(stemPath); err != nil {
		t.Fatal(err)
	}
	server.jobs.mutex.Lock()
	server.jobs.projects["sample"] = &job{view: jobView{Status: "running"}}
	server.jobs.mutex.Unlock()
	region("sample", "apply", object{"token": preview.Token}, 409)
	region("sample", "preview", rerunRequest, 409)
	server.jobs.mutex.Lock()
	delete(server.jobs.projects, "sample")
	server.jobs.mutex.Unlock()
	applied = region("sample", "apply", object{"token": preview.Token}, 200)
	if applied.Revision != 7 || len(readTrack("sample", "piano", 0)) != 1 {
		t.Fatalf("rerun save changed untouched material: %+v", applied)
	}
	export := hit("POST", "sample", "corrections/export", nil, 200)
	t.Logf("with MuScriptor unavailable, Basic Pitch produced %d + %d notes after a cancelled request; active job blocked preview/apply; apply used cached candidates after stem removal; %s", preview.Bars[0].After, preview.Bars[1].After, export)

	silent := request(7, "silent", "rerun", 1, 1, object{"stem": "guitar", "boundaries": []float64{.82, 2.04}})
	silence := audio.Samples{Rate: audio.Rate, Channels: 1}
	if err := silence.WriteWAV(stemPath, true); err != nil {
		t.Fatal(err)
	}
	if rejected := region("sample", "preview", silent, 400); rejected.Token != "" {
		t.Fatalf("empty WAV offered a draft: %+v", rejected)
	}
	silence.Data = make([]float32, 3*audio.Rate)
	if err := silence.WriteWAV(stemPath, true); err != nil {
		t.Fatal(err)
	}
	preview = region("sample", "preview", silent, 200)
	if preview.Token == "" || preview.KeptManual != 2 || len(preview.Bars) != 1 ||
		preview.Bars[0].Removed != 1 || preview.Bars[0].Added != 0 || len(readTrack("sample", "silent", 1)) != 3 {
		t.Fatalf("zero-note preview did not propose deletion of just the unedited note: %+v", preview)
	}
	applied = region("sample", "apply", object{"token": preview.Token}, 200)
	remaining := readTrack("sample", "silent", 1)
	if applied.Revision != 8 || len(remaining) != 2 || remaining[0].Pitch != 67 ||
		remaining[1].Pitch != 71 || remaining[1].Voice != 2 || len(readTrack("sample", "silent", 0)) != 1 {
		t.Fatalf("zero-note apply did not preserve protected and out-of-range notes: %+v", remaining)
	}
	undone = region("sample", "undo", object{"token": applied.UndoToken}, 200)
	if restored := readTrack("sample", "silent", 1); undone.Revision != 9 || len(restored) != 3 || restored[0].Pitch != 64 {
		t.Fatalf("zero-note undo did not restore the deleted note: %+v", restored)
	}
	transpose := region("sample", "preview", request(9, "silent", "transpose", 1, 1, object{"semitones": 2}), 200)
	applied = region("sample", "apply", object{"token": transpose.Token}, 200)
	transposed := readTrack("sample", "silent", 1)
	if applied.Revision != 10 || len(transposed) != 3 || transposed[0].Pitch != 66 {
		t.Fatalf("expected saved transposed pitch 66: %+v, %+v", applied, transposed)
	}
	silent["revision"] = 10
	rerecognized := region("sample", "preview", silent, 200)
	applied = region("sample", "apply", object{"token": rerecognized.Token}, 200)
	afterRerun := readTrack("sample", "silent", 1)
	if rerecognized.KeptManual != 3 || applied.Revision != 11 || len(afterRerun) != 3 ||
		afterRerun[0].Pitch != 66 || afterRerun[1].Pitch != 69 || afterRerun[2].Pitch != 73 {
		t.Fatalf("re-recognition lost manually transposed notes: kept %d, notes %+v", rerecognized.KeptManual, afterRerun)
	}
	t.Log("re-recognition of silent audio kept the three manually transposed pitches 66, 69, and 73")

	chordPreview := region("chords", "preview", object{"score_hash": hash("chords"), "revision": 0, "operation": "chords",
		"track_id": "guitar", "first_bar": 0, "last_bar": 1}, 200)
	if chordPreview.ChangedNotes == nil || *chordPreview.ChangedNotes != 1 ||
		chordPreview.Bars[0].BeforeNotes[0].Pitch != 56 || chordPreview.Bars[0].AfterNotes[0].Pitch != 57 || chordPreview.Bars[1].Added != 0 {
		t.Fatalf("unexpected chord suggestion: %+v", chordPreview.Bars)
	}
	applied = region("chords", "apply", object{"token": chordPreview.Token}, 200)
	region("chords", "undo", object{"token": applied.UndoToken}, 200)
	t.Log("chords reported G#3 → A3, skipped the second bar, and shared version-bound apply and undo")
}
