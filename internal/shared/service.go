package shared

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"bandscribe/internal/appdata"
	"bandscribe/internal/contrib"
	"bandscribe/internal/score"
	"bandscribe/internal/scoreops"
)

const (
	// BaseURL is the contribution Worker's shared-corrections API (tools/contrib/worker/src/shared.ts).
	BaseURL = "https://bandscribe-contrib.kidneyweakx.workers.dev/v1/shared"
	// ConsentVersion bumps whenever the sharing consent text changes; users are asked again.
	ConsentVersion = 1

	DirEnv = "BANDSCRIBE_SHARED_DIR"
	URLEnv = "BANDSCRIBE_SHARED_URL"

	idleBefore  = 10 * time.Minute // same rule as contributions: upload once edits rest
	queryEvery  = 24 * time.Hour   // automatic lookups per song, unless refreshed by hand
	minBackoff  = time.Minute
	maxBackoff  = 6 * time.Hour
	communityID = "community"
)

var (
	ErrNoConsent = errors.New("sharing corrections is not agreed to")
	ErrOptedOut  = errors.New("this song is not shared")
)

type Consent = contrib.Consent

// Project is one local transcribed song; Title never leaves the machine.
type Project struct{ ID, Dir, Title, Audio string }

// Record is one song this install shared, as this machine remembers it.
type Record struct {
	Project  string    `json:"project"`
	Title    string    `json:"title"`
	SongID   string    `json:"song_id"`
	Revision int       `json:"revision"`
	Segments int       `json:"segments"`
	Sent     time.Time `json:"sent,omitzero"`
	Status   string    `json:"status"` // sent | delete_pending
	Error    string    `json:"error,omitempty"`
}

type state struct {
	Consent        Consent   `json:"consent"`
	ConsentVersion int       `json:"share_consent_version"`
	DecidedAt      time.Time `json:"decided_at,omitzero"`
	InstallSecret  string    `json:"install_secret,omitempty"` // its own, so sharing and contributions cannot be linked
	OptOut         []string  `json:"opt_out,omitempty"`
	Records        []Record  `json:"records"`
	Failures       int       `json:"failures,omitempty"`
	NextAttempt    time.Time `json:"next_attempt,omitzero"`
	LastError      string    `json:"last_error,omitempty"`
}

// local is <project>/community/state.json: which shared song this recording is.
type local struct {
	SongID  string            `json:"song_id,omitempty"`
	Offset  float64           `json:"offset"` // reference seconds = local seconds + Offset
	BER     float64           `json:"ber,omitempty"`
	Checked time.Time         `json:"checked,omitzero"`
	Batch   map[string]string `json:"batch,omitempty"` // "track/bar" -> variant applied in one go
}

// cache is <project>/community/segments.json: the last answer from the server.
type cache struct {
	SongID  string    `json:"song_id"`
	Fetched time.Time `json:"fetched"`
	Groups  []Group   `json:"groups"`
}

type Service struct {
	dir        string
	base       string
	appVersion string
	ffmpeg     string
	http       *http.Client
	now        func() time.Time
	projects   func() ([]Project, error)

	mu      sync.Mutex
	working sync.Mutex // one network pass at a time
	state   state
	kick    chan struct{}
}

// DefaultDir is %LOCALAPPDATA%\BandScribe\shared unless DirEnv overrides it.
func DefaultDir() (string, error) {
	if dir := os.Getenv(DirEnv); dir != "" {
		return filepath.Abs(dir)
	}
	return appdata.Path("shared")
}

// ResolveURL returns the API base: the override must be HTTPS, or plain HTTP to this machine.
func ResolveURL() (string, error) {
	value := os.Getenv(URLEnv)
	if value == "" {
		return BaseURL, nil
	}
	parsed, err := url.Parse(value)
	if err != nil {
		return "", err
	}
	host := parsed.Hostname()
	if parsed.Scheme == "https" || (parsed.Scheme == "http" && (host == "127.0.0.1" || host == "localhost" || host == "::1")) {
		return strings.TrimRight(value, "/"), nil
	}
	return "", fmt.Errorf("%s must be https (or http to this machine)", URLEnv)
}

func NewService(dir, appVersion, ffmpeg string, projects func() ([]Project, error)) (*Service, error) {
	base, err := ResolveURL()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	service := &Service{dir: dir, base: base, appVersion: appVersion, ffmpeg: ffmpeg,
		http: &http.Client{Timeout: 30 * time.Second}, now: time.Now, projects: projects,
		state: state{Consent: contrib.ConsentUnset}, kick: make(chan struct{}, 1)}
	data, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err == nil {
		err = json.Unmarshal(data, &service.state)
	} else if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	return service, err
}

func (service *Service) saveLocked() error {
	return writeJSON(filepath.Join(service.dir, "state.json"), service.state)
}

func writeJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	temp := path + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(temp, path)
}

func readJSON(path string, value any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, value)
}

func (service *Service) grantedLocked() bool {
	return service.state.Consent == contrib.ConsentGranted && service.state.ConsentVersion == ConsentVersion
}

func (service *Service) client() *Client {
	service.mu.Lock()
	defer service.mu.Unlock()
	return &Client{Base: service.base, Secret: service.state.InstallSecret, HTTP: service.http, UserAgent: "BandScribe/" + service.appVersion}
}

// Status is what the consent dialog and settings show.
type Status struct {
	Consent        Consent  `json:"consent"`
	ConsentVersion int      `json:"share_consent_version"`
	CurrentVersion int      `json:"current_version"`
	AskNow         bool     `json:"ask"`
	OptOut         []string `json:"opt_out"`
	Records        []Record `json:"records"`
	LastError      string   `json:"last_error,omitempty"`
	NextAttempt    string   `json:"next_attempt,omitempty"`
}

func (service *Service) Status() Status {
	service.mu.Lock()
	defer service.mu.Unlock()
	return service.statusLocked()
}

func (service *Service) statusLocked() Status {
	s := service.state
	status := Status{Consent: s.Consent, ConsentVersion: s.ConsentVersion, CurrentVersion: ConsentVersion,
		AskNow: s.Consent == contrib.ConsentUnset || (s.Consent == contrib.ConsentGranted && s.ConsentVersion != ConsentVersion),
		OptOut: append([]string{}, s.OptOut...), Records: append([]Record{}, s.Records...), LastError: s.LastError}
	if !s.NextAttempt.IsZero() && s.NextAttempt.After(service.now()) {
		status.NextAttempt = s.NextAttempt.UTC().Format(time.RFC3339)
	}
	return status
}

// SetConsent records the answer. Turning sharing off keeps what the server
// has until the user asks to delete it (the UI asks right away).
func (service *Service) SetConsent(granted bool) (Status, error) {
	service.mu.Lock()
	defer service.mu.Unlock()
	service.state.DecidedAt = service.now().UTC()
	service.state.ConsentVersion = ConsentVersion
	service.state.Consent = contrib.ConsentDeclined
	if granted {
		service.state.Consent = contrib.ConsentGranted
		if service.state.InstallSecret == "" {
			secret := make([]byte, 32)
			if _, err := rand.Read(secret); err != nil {
				return Status{}, err
			}
			service.state.InstallSecret = base64.RawURLEncoding.EncodeToString(secret)
		}
	}
	if err := service.saveLocked(); err != nil {
		return Status{}, err
	}
	service.wake()
	return service.statusLocked(), nil
}

func (service *Service) SetOptOut(project string, out bool) (Status, error) {
	service.mu.Lock()
	defer service.mu.Unlock()
	service.state.OptOut = slices.DeleteFunc(service.state.OptOut, func(id string) bool { return id == project })
	if out {
		service.state.OptOut = append(service.state.OptOut, project)
	}
	return service.statusLocked(), service.saveLocked()
}

// Delete asks the server to forget one song's segments (or all with
// project ""), and stops sharing those songs. Unreachable servers are retried.
func (service *Service) Delete(ctx context.Context, project string) (Status, error) {
	service.mu.Lock()
	for index := range service.state.Records {
		record := &service.state.Records[index]
		if project != "" && record.Project != project {
			continue
		}
		record.Status = "delete_pending"
		if !slices.Contains(service.state.OptOut, record.Project) {
			service.state.OptOut = append(service.state.OptOut, record.Project)
		}
	}
	if project != "" && !slices.Contains(service.state.OptOut, project) {
		service.state.OptOut = append(service.state.OptOut, project)
	}
	all := project == "" && service.state.InstallSecret != ""
	err := service.saveLocked()
	service.mu.Unlock()
	if err != nil {
		return service.Status(), err
	}
	if all {
		if err := service.client().DeleteAll(ctx); err == nil {
			service.mu.Lock()
			service.state.Records = slices.DeleteFunc(service.state.Records, func(record Record) bool { return record.Status == "delete_pending" })
			_ = service.saveLocked()
			service.mu.Unlock()
		}
	}
	service.flushDeletes(ctx)
	return service.Status(), nil
}

func (service *Service) flushDeletes(ctx context.Context) {
	service.mu.Lock()
	var pending []Record
	for _, record := range service.state.Records {
		if record.Status == "delete_pending" {
			pending = append(pending, record)
		}
	}
	service.mu.Unlock()
	if len(pending) == 0 {
		return
	}
	client := service.client()
	for _, record := range pending {
		err := client.DeleteSong(ctx, record.SongID)
		service.mu.Lock()
		index := slices.IndexFunc(service.state.Records, func(r Record) bool { return r.Project == record.Project })
		if index >= 0 && service.state.Records[index].Status == "delete_pending" {
			if err == nil {
				service.state.Records = slices.Delete(service.state.Records, index, index+1)
			} else {
				service.state.Records[index].Error = err.Error()
			}
		}
		_ = service.saveLocked()
		service.mu.Unlock()
	}
}

func (service *Service) wake() {
	select {
	case service.kick <- struct{}{}:
	default:
	}
}

func (service *Service) allowed(project string) error {
	service.mu.Lock()
	defer service.mu.Unlock()
	if !service.grantedLocked() {
		return ErrNoConsent
	}
	if slices.Contains(service.state.OptOut, project) {
		return ErrOptedOut
	}
	return nil
}

func communityPath(project Project, name string) string {
	return filepath.Join(project.Dir, communityID, name)
}

func (service *Service) loadLocal(project Project) local {
	var value local
	_ = readJSON(communityPath(project, "state.json"), &value)
	return value
}

// fingerprint of the project's mix, cached in run/fingerprint.bin.
func (service *Service) fingerprint(ctx context.Context, project Project) ([]uint32, error) {
	path := filepath.Join(project.Dir, "run", "fingerprint.bin")
	if data, err := os.ReadFile(path); err == nil {
		if values, err := decodeRaw(data); err == nil && len(values) > 0 {
			return values, nil
		}
	}
	if project.Audio == "" {
		return nil, errors.New("project has no audio to recognise")
	}
	values, err := Fingerprint(ctx, service.ffmpeg, project.Audio)
	if err != nil {
		return nil, err
	}
	_ = os.WriteFile(path, encodeRaw(values), 0o644)
	return values, nil
}

// identify finds which shared song this recording is. An unknown song is
// looked up again daily, or now with recheck. With create, a song nobody
// shared yet is registered with this recording as its reference.
func (service *Service) identify(ctx context.Context, project Project, create, recheck bool) (local, error) {
	state := service.loadLocal(project)
	if state.SongID != "" || (!create && !recheck && service.now().Sub(state.Checked) < queryEvery) {
		return state, nil
	}
	values, err := service.fingerprint(ctx, project)
	if err != nil {
		return state, err
	}
	keys := Keys(values)
	client := service.client()
	candidates, err := client.Lookup(ctx, keys)
	if err != nil {
		return state, err
	}
	best := Alignment{BER: 1}
	for _, candidate := range candidates {
		reference, err := Unpack(candidate.Fingerprint)
		if err != nil {
			continue
		}
		if alignment := Match(reference, values); alignment.Same() && alignment.BER < best.BER {
			best, state.SongID = alignment, candidate.SongID
		}
	}
	if state.SongID != "" {
		state.Offset, state.BER = round(best.Offset, 10000), round(best.BER, 1000)
	} else if create {
		if state.SongID, err = client.CreateSong(ctx, keys, Pack(values)); err != nil {
			return state, err
		}
		state.Offset, state.BER = 0, 0
	}
	state.Checked = service.now().UTC()
	return state, writeJSON(communityPath(project, "state.json"), state)
}

// View is what the review shows: other people's corrections placed on this
// project's bars.
type View struct {
	Consent   Consent      `json:"consent"`
	OptedOut  bool         `json:"opted_out"`
	SongKnown bool         `json:"song_known"`
	Fetched   string       `json:"fetched,omitempty"`
	Bars      []BarOptions `json:"bars"`
	Majority  int          `json:"majority"` // bars "apply what most agree on" would change
	Unaligned int          `json:"unaligned"`
	Error     string       `json:"error,omitempty"`
}

// Query asks the server for this song's segments, at most once a day unless
// forced, and returns the view. Offline, the last answer is used.
func (service *Service) Query(ctx context.Context, project Project, force bool) (View, error) {
	if err := service.allowed(project.ID); err != nil {
		return service.View(project)
	}
	var cached cache
	_ = readJSON(communityPath(project, "segments.json"), &cached)
	if !force && service.now().Sub(cached.Fetched) < queryEvery {
		return service.View(project)
	}
	service.working.Lock()
	defer service.working.Unlock()
	state, err := service.identify(ctx, project, false, force)
	if err == nil && state.SongID != "" {
		var groups []Group
		if groups, err = service.client().Segments(ctx, state.SongID); err == nil {
			err = writeJSON(communityPath(project, "segments.json"), cache{SongID: state.SongID, Fetched: service.now().UTC(), Groups: groups})
			if view, viewErr := service.View(project); viewErr == nil && view.Unaligned > 0 {
				_ = service.client().Unaligned(ctx, state.SongID, view.Unaligned)
			}
		}
	}
	view, viewErr := service.View(project)
	if err != nil {
		view.Error = err.Error()
	}
	return view, viewErr
}

// View places the cached segments on the project's current bars (no network).
func (service *Service) View(project Project) (View, error) {
	service.mu.Lock()
	view := View{Consent: service.state.Consent, OptedOut: slices.Contains(service.state.OptOut, project.ID), Bars: []BarOptions{}}
	if !service.grantedLocked() && view.Consent == contrib.ConsentGranted {
		view.Consent = contrib.ConsentUnset // agreed to an older text: ask again
	}
	service.mu.Unlock()
	state := service.loadLocal(project)
	var cached cache
	if err := readJSON(communityPath(project, "segments.json"), &cached); err != nil || cached.SongID == "" || cached.SongID != state.SongID {
		view.SongKnown = state.SongID != ""
		return view, nil
	}
	view.SongKnown, view.Fetched = true, cached.Fetched.UTC().Format(time.RFC3339)
	model, edited, err := scores(project.Dir)
	if err != nil {
		return view, err
	}
	view.Bars, view.Unaligned = Align(model, edited, cached.Groups, state.Offset)
	view.Majority = len(Majority(view.Bars))
	return view, nil
}

func scores(dir string) (*score.Score, *score.Score, error) {
	data, _, err := scoreops.Original(dir)
	if err != nil {
		return nil, nil, err
	}
	model, err := score.Parse(data)
	if err != nil {
		return nil, nil, err
	}
	record, _, err := scoreops.Load(dir)
	return model, record.Score, err
}

// Choice names one option of one bar, as the review sends it back.
type Choice struct {
	Track   string `json:"track"`
	Bar     int    `json:"bar"`
	Variant string `json:"variant"`
}

// Replacements turns choices (or, with majority, every bar most people agree
// on) into the replace_bar_notes operation, from the cached segments.
func (service *Service) Replacements(project Project, choices []Choice, majority bool) (scoreops.BarReplacements, []Choice, error) {
	view, err := service.View(project)
	if err != nil {
		return scoreops.BarReplacements{}, nil, err
	}
	bars := view.Bars
	if majority {
		bars = Majority(bars)
		choices = choices[:0]
		for _, entry := range bars {
			choices = append(choices, Choice{Track: entry.Track, Bar: entry.Bar, Variant: entry.Options[0].Variant})
		}
	}
	var request scoreops.BarReplacements
	for _, choice := range choices {
		index := slices.IndexFunc(bars, func(entry BarOptions) bool { return entry.Track == choice.Track && entry.Bar == choice.Bar })
		if index < 0 {
			return request, nil, fmt.Errorf("bar %d has no shared correction", choice.Bar+1)
		}
		option := slices.IndexFunc(bars[index].Options, func(option Option) bool { return option.Variant == choice.Variant })
		if option < 0 {
			return request, nil, fmt.Errorf("bar %d has no such shared correction", choice.Bar+1)
		}
		picked := bars[index].Options[option]
		replacement := scoreops.BarNotes{Track: choice.Track, Bar: choice.Bar, Refinger: picked.Retune}
		for _, note := range picked.Notes {
			replacement.Notes = append(replacement.Notes, scoreops.ReplacementNote{PosQ: note.Pos.String(), DurQ: note.Dur.String(),
				Pitch: note.Pitch, String: note.String, Fret: note.Fret, Voice: note.Voice, Techniques: note.Techniques, Marks: note.Marks})
		}
		request.Bars = append(request.Bars, replacement)
	}
	return request, choices, nil
}

// Applied remembers how bars were applied: one by one they become this
// user's own correction (a vote once uploaded); in one go they do not.
func (service *Service) Applied(project Project, choices []Choice, batch bool) error {
	state := service.loadLocal(project)
	if state.Batch == nil {
		state.Batch = map[string]string{}
	}
	for _, choice := range choices {
		if batch {
			state.Batch[barKey(choice.Track, choice.Bar)] = choice.Variant
		} else {
			delete(state.Batch, barKey(choice.Track, choice.Bar))
		}
	}
	return writeJSON(communityPath(project, "state.json"), state)
}

// Report flags other people's segments (by server ids) as wrong or abusive.
func (service *Service) Report(ctx context.Context, project Project, ids []string) error {
	if err := service.allowed(project.ID); err != nil {
		return err
	}
	state := service.loadLocal(project)
	if state.SongID == "" {
		return errors.New("song not identified")
	}
	return service.client().Report(ctx, state.SongID, ids)
}

// Upload shares this song's corrected bars, replacing what was shared before.
func (service *Service) Upload(ctx context.Context, project Project) (Record, error) {
	if err := service.allowed(project.ID); err != nil {
		return Record{}, err
	}
	service.working.Lock()
	defer service.working.Unlock()
	_, revision, _, err := contrib.EditState(project.Dir)
	if err != nil {
		return Record{}, err
	}
	segments, err := Build(project.Dir, BuildOptions{AppVersion: service.appVersion, Now: service.now(),
		Skip: service.loadLocal(project).Batch})
	if errors.Is(err, ErrNothingToShare) {
		service.mu.Lock()
		shared := slices.ContainsFunc(service.state.Records, func(r Record) bool { return r.Project == project.ID })
		service.mu.Unlock()
		if !shared {
			return Record{}, err
		}
		segments, err = []Segment{}, nil // nothing left to share: an empty upload retracts the old one
	}
	if err != nil {
		return Record{}, err
	}
	state, err := service.identify(ctx, project, true, false)
	if err != nil {
		return service.failed(project, err)
	}
	for index := range segments { // onto the song's reference timeline
		segment := &segments[index]
		segment.SongID = state.SongID
		segment.OffsetRef = [2]float64{round(segment.OffsetRef[0]+state.Offset, 1000), round(segment.OffsetRef[1]+state.Offset, 1000)}
	}
	values, err := service.fingerprint(ctx, project)
	if err != nil {
		return service.failed(project, err)
	}
	if err := service.client().PutSegments(ctx, state.SongID, Keys(values), segments); err != nil {
		return service.failed(project, err)
	}
	service.mu.Lock()
	defer service.mu.Unlock()
	if !service.grantedLocked() || slices.Contains(service.state.OptOut, project.ID) {
		return Record{}, ErrNoConsent // turned off while uploading; the delete path cleans up
	}
	record := Record{Project: project.ID, Title: project.Title, SongID: state.SongID, Revision: revision,
		Segments: len(segments), Sent: service.now().UTC(), Status: "sent"}
	index := slices.IndexFunc(service.state.Records, func(r Record) bool { return r.Project == project.ID })
	switch {
	case index >= 0 && len(segments) == 0:
		service.state.Records = slices.Delete(service.state.Records, index, index+1)
	case index >= 0:
		service.state.Records[index] = record
	case len(segments) > 0:
		service.state.Records = append(service.state.Records, record)
	}
	service.state.Failures, service.state.NextAttempt, service.state.LastError = 0, time.Time{}, ""
	return record, service.saveLocked()
}

func (service *Service) failed(project Project, err error) (Record, error) {
	service.mu.Lock()
	defer service.mu.Unlock()
	var httpErr *HTTPError
	if !errors.As(err, &httpErr) || !httpErr.Permanent() {
		service.state.Failures++
		service.state.NextAttempt = service.now().Add(min(maxBackoff, minBackoff<<min(service.state.Failures-1, 10)))
	}
	service.state.LastError = err.Error()
	_ = service.saveLocked()
	return Record{}, err
}

// Run uploads rested corrections and fetches other people's for songs not
// looked up yet, every interval and whenever consent changes.
func (service *Service) Run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		service.Scan(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-service.kick:
		}
	}
}

func (service *Service) Scan(ctx context.Context) {
	service.flushDeletes(ctx)
	service.mu.Lock()
	ready := service.grantedLocked() && !service.state.NextAttempt.After(service.now())
	records := append([]Record{}, service.state.Records...)
	service.mu.Unlock()
	if !ready || service.projects == nil {
		return
	}
	projects, err := service.projects()
	if err != nil {
		return
	}
	for _, project := range projects {
		if ctx.Err() != nil || service.allowed(project.ID) != nil {
			continue
		}
		if _, err := os.Stat(communityPath(project, "segments.json")); errors.Is(err, os.ErrNotExist) {
			_, _ = service.Query(ctx, project, false) // just transcribed: see what others shared
		}
		_, revision, edited, err := contrib.EditState(project.Dir)
		if err != nil || revision <= 0 || service.now().Sub(edited) < idleBefore {
			continue
		}
		index := slices.IndexFunc(records, func(record Record) bool { return record.Project == project.ID })
		if index >= 0 && records[index].Revision >= revision {
			continue
		}
		if _, err := service.Upload(ctx, project); err != nil && !errors.Is(err, ErrNoConsent) && !errors.Is(err, ErrNothingToShare) {
			var httpErr *HTTPError
			if !errors.As(err, &httpErr) || !httpErr.Permanent() {
				return // offline or busy: back off
			}
		}
	}
}
