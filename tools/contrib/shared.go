package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"time"

	"bandscribe/internal/shared"
)

// The /v1/shared stand-in: the same API as tools/contrib/worker/src/shared.ts,
// with <dir>/s/index.json in place of D1 and <dir>/s/<song>/… in place of R2.

const hideAfterReports = 3

var (
	songPattern    = regexp.MustCompile(`^[0-9a-f]{32}$`)
	keyPattern     = regexp.MustCompile(`^[0-9]{1,2}-[0-9a-f]{12}$`)
	variantPattern = regexp.MustCompile(`^[0-9a-f]{16}$`)
	idPattern      = regexp.MustCompile(`^[0-9a-f]{16}$`)
)

type sharedIndex struct {
	Songs   map[string]*sharedSong     `json:"songs"`   // songs table
	Keys    map[string][]string        `json:"keys"`    // song_keys: key -> songs
	Uploads map[string]map[string]int  `json:"uploads"` // song -> owner -> segment count
	Reports map[string]map[string]bool `json:"reports"` // segment id -> reporters
	Owners  map[string]string          `json:"owners"`  // reported segment id -> its owner
	Blocked []string                   `json:"blocked"`
}

type sharedSong struct {
	Created   string `json:"created"`
	Unaligned int    `json:"unaligned"`
}

type sharedStub struct {
	mu  sync.Mutex
	dir string
}

func (stub *sharedStub) load() *sharedIndex {
	index := &sharedIndex{}
	if data, err := os.ReadFile(filepath.Join(stub.dir, "index.json")); err == nil {
		check(json.Unmarshal(data, index))
	}
	if index.Songs == nil {
		index.Songs = map[string]*sharedSong{}
	}
	if index.Keys == nil {
		index.Keys = map[string][]string{}
	}
	if index.Uploads == nil {
		index.Uploads = map[string]map[string]int{}
	}
	if index.Reports == nil {
		index.Reports = map[string]map[string]bool{}
	}
	if index.Owners == nil {
		index.Owners = map[string]string{}
	}
	return index
}

func (stub *sharedStub) save(index *sharedIndex) {
	data, err := json.MarshalIndent(index, "", " ")
	check(err)
	check(os.WriteFile(filepath.Join(stub.dir, "index.json"), data, 0o644))
}

func registerShared(dir string) {
	stub := &sharedStub{dir: filepath.Join(dir, "s")}
	check(os.MkdirAll(stub.dir, 0o755))
	handle := func(pattern string, handler func(w http.ResponseWriter, r *http.Request, owner string, index *sharedIndex) (int, any)) {
		http.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			owner, ok := ownerOf(r)
			if !ok {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"detail": "missing or malformed bearer"})
				return
			}
			stub.mu.Lock()
			defer stub.mu.Unlock()
			index := stub.load()
			status, body := handler(w, r, owner, index)
			if status < 300 {
				stub.save(index)
			}
			log.Printf("shared %s %s -> %d (owner %s…)", r.Method, r.URL.Path, status, owner[:8])
			writeJSON(w, status, body)
		})
	}
	bad := func(detail string) (int, any) { return http.StatusBadRequest, map[string]string{"detail": detail} }

	handle("POST /v1/shared/lookup", func(w http.ResponseWriter, r *http.Request, owner string, index *sharedIndex) (int, any) {
		var body struct{ Keys []string }
		if json.NewDecoder(r.Body).Decode(&body) != nil || !validKeys(body.Keys) {
			return bad("bad keys")
		}
		counts := map[string]int{}
		for _, key := range body.Keys {
			for _, song := range index.Keys[key] {
				counts[song]++
			}
		}
		songs := make([]string, 0, len(counts))
		for song := range counts {
			songs = append(songs, song)
		}
		slices.SortFunc(songs, func(a, b string) int { return counts[b] - counts[a] })
		candidates := []stubCandidate{}
		for _, song := range songs[:min(5, len(songs))] {
			fingerprint, err := os.ReadFile(filepath.Join(stub.dir, song, "fingerprint"))
			if err == nil {
				candidates = append(candidates, stubCandidate{song, counts[song], string(fingerprint)})
			}
		}
		return http.StatusOK, map[string]any{"candidates": candidates}
	})

	handle("POST /v1/shared/songs", func(w http.ResponseWriter, r *http.Request, owner string, index *sharedIndex) (int, any) {
		var body struct {
			Keys        []string
			Fingerprint string
		}
		if json.NewDecoder(io.LimitReader(r.Body, 128<<10)).Decode(&body) != nil || !validKeys(body.Keys) ||
			body.Fingerprint == "" || len(body.Fingerprint) > 96<<10 {
			return bad("bad keys or fingerprint")
		}
		if _, err := shared.Unpack(body.Fingerprint); err != nil {
			return bad("bad fingerprint")
		}
		raw := make([]byte, 16)
		_, _ = rand.Read(raw)
		song := hex.EncodeToString(raw)
		check(os.MkdirAll(filepath.Join(stub.dir, song), 0o755))
		check(os.WriteFile(filepath.Join(stub.dir, song, "fingerprint"), []byte(body.Fingerprint), 0o644))
		index.Songs[song] = &sharedSong{Created: today()}
		addKeys(index, song, body.Keys)
		return http.StatusCreated, map[string]string{"song_id": song}
	})

	handle("PUT /v1/shared/songs/{song}/segments", func(w http.ResponseWriter, r *http.Request, owner string, index *sharedIndex) (int, any) {
		song := r.PathValue("song")
		if !songPattern.MatchString(song) {
			return bad("bad song id")
		}
		data, err := io.ReadAll(io.LimitReader(r.Body, shared.MaxUploadBytes+1))
		if err != nil || len(data) > shared.MaxUploadBytes {
			return http.StatusRequestEntityTooLarge, map[string]string{"detail": "too large"}
		}
		var body struct {
			Keys     []string
			Segments []map[string]any
		}
		if json.Unmarshal(data, &body) != nil {
			return bad("not JSON")
		}
		if index.Songs[song] == nil {
			return http.StatusNotFound, map[string]string{"detail": "unknown song"}
		}
		if body.Segments == nil || len(body.Segments) > 2000 || slices.ContainsFunc(body.Segments, func(segment map[string]any) bool { return !validSegment(segment) }) {
			return bad("bad segments")
		}
		if len(body.Segments) == 0 {
			removeUpload(stub.dir, index, song, owner)
			return http.StatusNoContent, nil
		}
		for _, segment := range body.Segments {
			segment["owner_hash"], segment["song_id"] = owner, song
			delete(segment, "id")
		}
		stored, _ := json.Marshal(map[string]any{"segments": body.Segments})
		check(os.WriteFile(filepath.Join(stub.dir, song, owner+".json"), stored, 0o644))
		if index.Uploads[song] == nil {
			index.Uploads[song] = map[string]int{}
		}
		index.Uploads[song][owner] = len(body.Segments)
		if validKeys(body.Keys) {
			addKeys(index, song, body.Keys)
		}
		return http.StatusOK, map[string]int{"stored": len(body.Segments)}
	})

	handle("GET /v1/shared/songs/{song}/segments", func(w http.ResponseWriter, r *http.Request, owner string, index *sharedIndex) (int, any) {
		song := r.PathValue("song")
		if !songPattern.MatchString(song) {
			return bad("bad song id")
		}
		type group struct {
			IDs     []string       `json:"ids"`
			Count   int            `json:"count"`
			Segment map[string]any `json:"segment"`
		}
		var order []string
		groups := map[string]*group{}
		for _, item := range segmentsOf(stub.dir, index, song) {
			if item.owner == owner || slices.Contains(index.Blocked, item.owner) || len(index.Reports[item.id]) >= hideAfterReports {
				continue
			}
			track := item.segment["track"].(map[string]any)
			start := item.segment["offset_ref"].([]any)[0].(float64)
			key := fmt.Sprintf("%v/%v|%v|%d", track["family"], track["kind"], item.segment["variant"], int64(math.Floor(start*4+0.5)))
			if existing := groups[key]; existing != nil {
				existing.IDs, existing.Count = append(existing.IDs, item.id), existing.Count+1
				continue
			}
			delete(item.segment, "owner_hash")
			groups[key] = &group{IDs: []string{item.id}, Count: 1, Segment: item.segment}
			order = append(order, key)
		}
		list := []*group{}
		for _, key := range order {
			list = append(list, groups[key])
		}
		return http.StatusOK, map[string]any{"song_id": song, "groups": list}
	})

	handle("DELETE /v1/shared/songs/{song}/segments", func(w http.ResponseWriter, r *http.Request, owner string, index *sharedIndex) (int, any) {
		if !songPattern.MatchString(r.PathValue("song")) {
			return bad("bad song id")
		}
		removeUpload(stub.dir, index, r.PathValue("song"), owner)
		return http.StatusNoContent, nil
	})

	handle("DELETE /v1/shared", func(w http.ResponseWriter, r *http.Request, owner string, index *sharedIndex) (int, any) {
		for song, owners := range index.Uploads {
			if _, ok := owners[owner]; ok {
				removeUpload(stub.dir, index, song, owner)
			}
		}
		return http.StatusNoContent, nil
	})

	handle("POST /v1/shared/report", func(w http.ResponseWriter, r *http.Request, owner string, index *sharedIndex) (int, any) {
		var body struct {
			SongID string `json:"song_id"`
			IDs    []string
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || !songPattern.MatchString(body.SongID) || len(body.IDs) == 0 || len(body.IDs) > 50 ||
			slices.ContainsFunc(body.IDs, func(id string) bool { return !idPattern.MatchString(id) }) {
			return bad("bad report")
		}
		owners := map[string]string{}
		for _, item := range segmentsOf(stub.dir, index, body.SongID) {
			owners[item.id] = item.owner
		}
		reported := 0
		for _, id := range body.IDs {
			if owners[id] == "" {
				continue
			}
			if index.Reports[id] == nil {
				index.Reports[id] = map[string]bool{}
			}
			index.Reports[id][owner], index.Owners[id] = true, owners[id]
			reported++
		}
		return http.StatusOK, map[string]int{"reported": reported}
	})

	handle("POST /v1/shared/songs/{song}/unaligned", func(w http.ResponseWriter, r *http.Request, owner string, index *sharedIndex) (int, any) {
		var body struct{ Count int }
		if json.NewDecoder(r.Body).Decode(&body) != nil || body.Count < 1 || !songPattern.MatchString(r.PathValue("song")) {
			return bad("bad count")
		}
		if song := index.Songs[r.PathValue("song")]; song != nil {
			song.Unaligned += min(body.Count, 1000)
		}
		return http.StatusNoContent, nil
	})
}

type stubCandidate struct {
	SongID      string `json:"song_id"`
	Shared      int    `json:"shared"`
	Fingerprint string `json:"fingerprint"`
}

type storedSegment struct {
	owner, id string
	segment   map[string]any
}

func segmentsOf(dir string, index *sharedIndex, song string) []storedSegment {
	var out []storedSegment
	owners := make([]string, 0, len(index.Uploads[song]))
	for owner := range index.Uploads[song] {
		owners = append(owners, owner)
	}
	slices.Sort(owners)
	for _, owner := range owners {
		data, err := os.ReadFile(filepath.Join(dir, song, owner+".json"))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		check(err)
		var stored struct{ Segments []map[string]any }
		check(json.Unmarshal(data, &stored))
		for _, segment := range stored.Segments {
			start := segment["offset_ref"].([]any)[0].(float64)
			id := shared.SegmentID(owner, segment["variant"].(string), start)
			segment["id"] = id
			out = append(out, storedSegment{owner, id, segment})
		}
	}
	return out
}

func removeUpload(dir string, index *sharedIndex, song, owner string) {
	_ = os.Remove(filepath.Join(dir, song, owner+".json"))
	delete(index.Uploads[song], owner)
}

func addKeys(index *sharedIndex, song string, keys []string) {
	for _, key := range keys {
		if !slices.Contains(index.Keys[key], song) {
			index.Keys[key] = append(index.Keys[key], song)
		}
	}
}

func validKeys(keys []string) bool {
	return len(keys) > 0 && len(keys) <= 16 && !slices.ContainsFunc(keys, func(key string) bool { return !keyPattern.MatchString(key) })
}

func validSegment(segment map[string]any) bool {
	variant, _ := segment["variant"].(string)
	offsets, _ := segment["offset_ref"].([]any)
	track, _ := segment["track"].(map[string]any)
	if segment["schema"] != 1.0 || !variantPattern.MatchString(variant) || len(offsets) != 2 || track == nil {
		return false
	}
	for _, value := range offsets {
		if number, ok := value.(float64); !ok || math.IsInf(number, 0) || math.IsNaN(number) {
			return false
		}
	}
	family, _ := track["family"].(string)
	kind, _ := track["kind"].(string)
	return len(family) <= 32 && slices.Contains([]string{"tab", "staff", "drums"}, kind)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	if body == nil {
		w.WriteHeader(status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func today() string { return time.Now().UTC().Format("2006-01-02") }
