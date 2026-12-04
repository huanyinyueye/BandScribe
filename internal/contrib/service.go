package contrib

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// UploadURL is the receiving Worker (tools/contrib/worker), which stores
	// the sealed bundles in R2. Empty would keep bundles queued, export only.
	UploadURL = "https://bandscribe-contrib.kidneyweakx.workers.dev/v1/contributions"
	// PublicKey is the X25519 key bundles are sealed for; its private half
	// lives only on the receiving server.
	PublicKey = "Cgn8wi3TmkTgMRg/6uTB5HRRlST1wSmLvhB06NgJvQM="
	// ConsentVersion bumps whenever the consent text changes; users are asked again.
	ConsentVersion = 1

	DirEnv       = "BANDSCRIBE_CONTRIBUTION_DIR"
	URLEnv       = "BANDSCRIBE_CONTRIBUTION_URL"
	PublicKeyEnv = "BANDSCRIBE_CONTRIBUTION_PUBLIC_KEY"

	dailyUploads = 20
	idleBefore   = 10 * time.Minute
	minBackoff   = time.Minute
	maxBackoff   = 6 * time.Hour
)

var (
	ErrNoConsent = errors.New("contribution consent not given")
	ErrOptedOut  = errors.New("this song is excluded from contribution")
)

type Consent string

const (
	ConsentUnset    Consent = "unset"
	ConsentGranted  Consent = "granted"
	ConsentDeclined Consent = "declined"
)

// Record is one song's contribution as this machine remembers it. Title and
// Project stay local; they are never part of a bundle.
type Record struct {
	ContributionID string    `json:"contribution_id"`
	Project        string    `json:"project"`
	Title          string    `json:"title"`
	BaseHash       string    `json:"base_score_sha256"`
	Revision       int       `json:"revision"`
	BarsChanged    int       `json:"bars_changed"`
	FeatureBars    int       `json:"feature_bars"`
	Tracks         []string  `json:"tracks"`
	SealedBytes    int       `json:"sealed_bytes"`
	Built          time.Time `json:"built"`
	Sent           time.Time `json:"sent,omitzero"`
	Status         string    `json:"status"` // queued | sent | rejected | delete_pending
	Error          string    `json:"error,omitempty"`
}

type state struct {
	Consent        Consent   `json:"consent"`
	ConsentVersion int       `json:"consent_version"`
	DecidedAt      time.Time `json:"decided_at,omitzero"`
	InstallSecret  string    `json:"install_secret,omitempty"`
	OptOut         []string  `json:"opt_out,omitempty"`
	Records        []Record  `json:"records"`
	Uploads        []string  `json:"uploads,omitempty"` // UTC days of recent uploads, for the daily cap
	Failures       int       `json:"failures,omitempty"`
	NextAttempt    time.Time `json:"next_attempt,omitzero"`
	LastError      string    `json:"last_error,omitempty"`
}

// Project is what the service needs to know about one local song.
type Project struct{ ID, Dir, Title string }

type Service struct {
	dir        string
	uploadURL  string
	public     *ecdh.PublicKey
	appVersion string
	client     *http.Client
	now        func() time.Time
	projects   func() ([]Project, error)

	mu       sync.Mutex
	flushing sync.Mutex // one flush at a time, so a bundle is never sent twice
	state    state
	kick     chan struct{}
}

// DefaultDir is %APPDATA%\BandScribe\contribution unless DirEnv overrides it.
func DefaultDir() (string, error) {
	if dir := os.Getenv(DirEnv); dir != "" {
		return filepath.Abs(dir)
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "BandScribe", "contribution"), nil
}

// ResolveURL returns the upload endpoint: the override must be HTTPS, or
// plain HTTP to this machine for a test server.
func ResolveURL() (string, error) {
	value := os.Getenv(URLEnv)
	if value == "" {
		return UploadURL, nil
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

func NewService(dir, appVersion string, projects func() ([]Project, error)) (*Service, error) {
	endpoint, err := ResolveURL()
	if err != nil {
		return nil, err
	}
	key := PublicKey
	if override := os.Getenv(PublicKeyEnv); override != "" {
		key = override
	}
	public, err := ParsePublicKey(key)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(dir, "queue"), 0o700); err != nil {
		return nil, err
	}
	service := &Service{dir: dir, uploadURL: endpoint, public: public, appVersion: appVersion,
		client: &http.Client{Timeout: 30 * time.Second}, now: time.Now, projects: projects,
		state: state{Consent: ConsentUnset}, kick: make(chan struct{}, 1)}
	data, err := os.ReadFile(service.statePath())
	if err == nil {
		err = json.Unmarshal(data, &service.state)
	} else if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	return service, err
}

func (service *Service) statePath() string { return filepath.Join(service.dir, "state.json") }
func (service *Service) queuePath(id string) string {
	return filepath.Join(service.dir, "queue", id+".bsc")
}

func (service *Service) saveLocked() error {
	data, err := json.MarshalIndent(service.state, "", "  ")
	if err != nil {
		return err
	}
	temp := service.statePath() + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(temp, service.statePath())
}

func (service *Service) grantedLocked() bool {
	return service.state.Consent == ConsentGranted && service.state.ConsentVersion == ConsentVersion
}

// Status is what the consent dialog and settings show.
type Status struct {
	Consent        Consent  `json:"consent"`
	ConsentVersion int      `json:"consent_version"`
	CurrentVersion int      `json:"current_version"`
	AskNow         bool     `json:"ask"`
	ServerReady    bool     `json:"server_ready"`
	KeyID          string   `json:"key_id"`
	OptOut         []string `json:"opt_out"`
	Records        []Record `json:"records"`
	Queued         int      `json:"queued"`
	UploadsToday   int      `json:"uploads_today"`
	DailyLimit     int      `json:"daily_limit"`
	NextAttempt    string   `json:"next_attempt,omitempty"`
	LastError      string   `json:"last_error,omitempty"`
}

func (service *Service) Status() Status {
	service.mu.Lock()
	defer service.mu.Unlock()
	return service.statusLocked()
}

func (service *Service) statusLocked() Status {
	s := service.state
	status := Status{Consent: s.Consent, ConsentVersion: s.ConsentVersion, CurrentVersion: ConsentVersion,
		AskNow:      s.Consent == ConsentUnset || (s.Consent == ConsentGranted && s.ConsentVersion != ConsentVersion),
		ServerReady: service.uploadURL != "", KeyID: KeyID(service.public),
		OptOut: append([]string{}, s.OptOut...), Records: append([]Record{}, s.Records...),
		UploadsToday: service.uploadsTodayLocked(), DailyLimit: dailyUploads, LastError: s.LastError}
	for _, record := range s.Records {
		if record.Status == "queued" {
			status.Queued++
		}
	}
	if !s.NextAttempt.IsZero() && s.NextAttempt.After(service.now()) {
		status.NextAttempt = s.NextAttempt.UTC().Format(time.RFC3339)
	}
	return status
}

func (service *Service) uploadsTodayLocked() int {
	today := service.now().UTC().Format("2006-01-02")
	count := 0
	for _, day := range service.state.Uploads {
		if day == today {
			count++
		}
	}
	return count
}

// SetConsent records the user's answer. Revoking drops everything not yet sent.
func (service *Service) SetConsent(granted bool) (Status, error) {
	service.mu.Lock()
	defer service.mu.Unlock()
	service.state.DecidedAt = service.now().UTC()
	service.state.ConsentVersion = ConsentVersion
	if granted {
		service.state.Consent = ConsentGranted
		if service.state.InstallSecret == "" {
			secret := make([]byte, 32)
			if _, err := rand.Read(secret); err != nil {
				return Status{}, err
			}
			service.state.InstallSecret = base64.RawURLEncoding.EncodeToString(secret)
		}
	} else {
		service.state.Consent = ConsentDeclined
		service.state.Records = slices.DeleteFunc(service.state.Records, func(record Record) bool {
			if record.Status == "queued" || record.Status == "rejected" {
				_ = os.Remove(service.queuePath(record.ContributionID))
				return true
			}
			return false
		})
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
	list := slices.DeleteFunc(service.state.OptOut, func(id string) bool { return id == project })
	if out {
		list = append(list, project)
		service.state.Records = slices.DeleteFunc(service.state.Records, func(record Record) bool {
			if record.Project == project && record.Status == "queued" {
				_ = os.Remove(service.queuePath(record.ContributionID))
				return true
			}
			return false
		})
	}
	service.state.OptOut = list
	return service.statusLocked(), service.saveLocked()
}

func (service *Service) secretLocked() ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(service.state.InstallSecret)
}

// Contribute builds, seals and queues one song's corrections. With force
// false it skips songs already contributed at this revision.
func (service *Service) Contribute(ctx context.Context, project Project, force bool) (Record, error) {
	service.mu.Lock()
	if !service.grantedLocked() {
		service.mu.Unlock()
		return Record{}, ErrNoConsent
	}
	if slices.Contains(service.state.OptOut, project.ID) {
		service.mu.Unlock()
		return Record{}, ErrOptedOut
	}
	secret, err := service.secretLocked()
	service.mu.Unlock()
	if err != nil {
		return Record{}, err
	}

	compressed, summary, err := Build(ctx, project.Dir, BuildOptions{AppVersion: service.appVersion,
		ConsentVersion: ConsentVersion, InstallSecret: secret, Now: service.now()})
	if err != nil {
		return Record{}, err
	}
	envelope, err := Seal(service.public, compressed)
	if err != nil {
		return Record{}, err
	}
	if len(envelope) > MaxSealedBytes {
		return Record{}, fmt.Errorf("contribution is %d bytes, over the %d limit", len(envelope), MaxSealedBytes)
	}

	service.mu.Lock()
	defer service.mu.Unlock()
	if !service.grantedLocked() { // revoked while building
		return Record{}, ErrNoConsent
	}
	index := slices.IndexFunc(service.state.Records, func(record Record) bool { return record.ContributionID == summary.ContributionID })
	if index >= 0 && !force && service.state.Records[index].Revision >= summary.Revision && service.state.Records[index].Status != "delete_pending" {
		return service.state.Records[index], nil
	}
	if err := os.WriteFile(service.queuePath(summary.ContributionID), envelope, 0o600); err != nil {
		return Record{}, err
	}
	record := Record{ContributionID: summary.ContributionID, Project: project.ID, Title: project.Title,
		BaseHash: summary.BaseHash, Revision: summary.Revision, BarsChanged: summary.BarsChanged,
		FeatureBars: summary.FeatureBars, Tracks: summary.Tracks, SealedBytes: len(envelope),
		Built: service.now().UTC(), Status: "queued"}
	if index >= 0 {
		record.Sent = service.state.Records[index].Sent
		service.state.Records[index] = record
	} else {
		service.state.Records = append(service.state.Records, record)
	}
	if err := service.saveLocked(); err != nil {
		return Record{}, err
	}
	service.wake()
	return record, nil
}

// Preview builds the bundle JSON exactly as Contribute would seal it (with
// this install's ids once consent exists), for the user to read.
func (service *Service) Preview(ctx context.Context, project Project) ([]byte, Summary, error) {
	service.mu.Lock()
	secret, err := service.secretLocked()
	service.mu.Unlock()
	if err != nil || len(secret) == 0 {
		secret = []byte("not-consented-yet")
	}
	compressed, summary, err := Build(ctx, project.Dir, BuildOptions{AppVersion: service.appVersion,
		ConsentVersion: ConsentVersion, InstallSecret: secret, Now: service.now()})
	if err != nil {
		return nil, Summary{}, err
	}
	plain, err := DecodeBundle(compressed)
	summary.SealedBytes = len(compressed) + len(magic) + 1 + 16 + 32 + 16 // header, key id, HPKE enc, GCM tag
	return plain, summary, err
}

// Envelope returns a queued or sent bundle for "export the encrypted bundle".
func (service *Service) Envelope(id string) ([]byte, error) {
	service.mu.Lock()
	defer service.mu.Unlock()
	if !slices.ContainsFunc(service.state.Records, func(record Record) bool { return record.ContributionID == id }) {
		return nil, os.ErrNotExist
	}
	return os.ReadFile(service.queuePath(id))
}

// Delete forgets one contribution (or all with id ""), asking the server to
// delete what it already received, and excludes those songs from now on.
func (service *Service) Delete(ctx context.Context, id string) (Status, error) {
	service.mu.Lock()
	anySent := false
	for index := range service.state.Records {
		record := &service.state.Records[index]
		if id != "" && record.ContributionID != id {
			continue
		}
		_ = os.Remove(service.queuePath(record.ContributionID))
		if !slices.Contains(service.state.OptOut, record.Project) {
			service.state.OptOut = append(service.state.OptOut, record.Project) // deleted songs are not shared again
		}
		if record.Sent.IsZero() {
			record.Status = "forget"
		} else {
			record.Status, anySent = "delete_pending", true
		}
	}
	service.state.Records = slices.DeleteFunc(service.state.Records, func(record Record) bool { return record.Status == "forget" })
	err := service.saveLocked()
	service.mu.Unlock()
	if err == nil && anySent {
		service.Flush(ctx, true)
	}
	return service.Status(), err
}

func (service *Service) wake() {
	select {
	case service.kick <- struct{}{}:
	default:
	}
}

// Run scans and flushes every interval, and whenever consent or the queue changes.
func (service *Service) Run(ctx context.Context, interval time.Duration) {
	timer := time.NewTicker(interval)
	defer timer.Stop()
	for {
		service.Scan(ctx)
		service.Flush(ctx, false)
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-service.kick:
		}
	}
}

// Scan queues songs whose corrections grew and have rested for idleBefore.
func (service *Service) Scan(ctx context.Context) {
	service.mu.Lock()
	granted := service.grantedLocked()
	service.mu.Unlock()
	if !granted || service.projects == nil {
		return
	}
	projects, err := service.projects()
	if err != nil {
		return
	}
	for _, project := range projects {
		if ctx.Err() != nil {
			return
		}
		hash, revision, edited, err := EditState(project.Dir)
		if err != nil || revision <= 0 || service.now().Sub(edited) < idleBefore {
			continue
		}
		service.mu.Lock()
		secret, _ := service.secretLocked()
		id := ContributionID(secret, hash)
		skip := slices.Contains(service.state.OptOut, project.ID) || slices.ContainsFunc(service.state.Records, func(record Record) bool {
			return record.ContributionID == id && (record.Revision >= revision || record.Status == "delete_pending")
		})
		service.mu.Unlock()
		if !skip {
			_, _ = service.Contribute(ctx, project, false)
		}
	}
}

// Flush sends queued bundles and pending deletes, respecting backoff and the
// daily cap; now (the user pressed send or delete) skips the backoff wait.
func (service *Service) Flush(ctx context.Context, now bool) {
	service.flushing.Lock()
	defer service.flushing.Unlock()
	service.mu.Lock()
	if now {
		service.state.NextAttempt = time.Time{}
	}
	if service.uploadURL == "" || service.state.NextAttempt.After(service.now()) {
		service.mu.Unlock()
		return
	}
	secret := service.state.InstallSecret
	granted := service.grantedLocked()
	var work []Record
	for _, record := range service.state.Records {
		if record.Status == "delete_pending" || (granted && record.Status == "queued") {
			work = append(work, record)
		}
	}
	service.mu.Unlock()

	for _, record := range work {
		var err error
		var permanent bool
		if record.Status == "delete_pending" {
			permanent, err = service.request(ctx, http.MethodDelete, service.uploadURL+"/"+record.ContributionID, secret, nil, "")
		} else {
			service.mu.Lock()
			capped := service.uploadsTodayLocked() >= dailyUploads
			current := service.grantedLocked() && slices.ContainsFunc(service.state.Records, func(r Record) bool {
				return r.ContributionID == record.ContributionID && r.Status == "queued" && r.Revision == record.Revision
			})
			service.mu.Unlock()
			if capped || !current { // revoked, deleted or rebuilt since this flush started
				continue
			}
			var envelope []byte
			envelope, err = os.ReadFile(service.queuePath(record.ContributionID))
			if errors.Is(err, os.ErrNotExist) {
				continue // revoked or deleted meanwhile
			}
			if err == nil {
				permanent, err = service.request(ctx, http.MethodPost, service.uploadURL, secret, envelope, record.ContributionID)
			}
		}
		if !service.settle(record, err, permanent) {
			return
		}
	}
}

// settle stores one request's outcome; false stops this flush (backing off).
func (service *Service) settle(done Record, err error, permanent bool) bool {
	service.mu.Lock()
	defer service.mu.Unlock()
	index := slices.IndexFunc(service.state.Records, func(record Record) bool { return record.ContributionID == done.ContributionID })
	if index < 0 || service.state.Records[index].Status != done.Status || service.state.Records[index].Revision != done.Revision {
		return true // changed while the request ran; the next flush picks it up
	}
	record := &service.state.Records[index]
	switch {
	case err == nil && done.Status == "delete_pending":
		service.state.Records = slices.Delete(service.state.Records, index, index+1)
	case err == nil:
		record.Status, record.Sent, record.Error = "sent", service.now().UTC(), ""
		service.state.Uploads = append(service.state.Uploads, service.now().UTC().Format("2006-01-02"))
		if len(service.state.Uploads) > 4*dailyUploads {
			service.state.Uploads = service.state.Uploads[len(service.state.Uploads)-4*dailyUploads:]
		}
	case permanent && done.Status == "delete_pending":
		record.Error = err.Error() // keep asking; the user sees why
	case permanent:
		record.Status, record.Error = "rejected", err.Error()
	}
	if err == nil || permanent {
		service.state.Failures, service.state.NextAttempt, service.state.LastError = 0, time.Time{}, ""
		_ = service.saveLocked()
		return true
	}
	service.state.Failures++
	backoff := min(maxBackoff, minBackoff<<min(service.state.Failures-1, 10))
	service.state.NextAttempt = service.now().Add(backoff)
	service.state.LastError = err.Error()
	_ = service.saveLocked()
	return false
}

// request returns permanent=true for 4xx answers other than 408/429. The
// bearer (install secret) proves ownership; the server keys storage by its hash.
func (service *Service) request(ctx context.Context, method, target, bearer string, body []byte, id string) (bool, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	request, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return true, err
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/octet-stream")
	}
	if bearer != "" {
		request.Header.Set("Authorization", "Bearer "+bearer)
	}
	if id != "" {
		request.Header.Set("X-Contribution-Id", id)
	}
	request.Header.Set("User-Agent", "BandScribe/"+service.appVersion)
	response, err := service.client.Do(request)
	if err != nil {
		return false, err
	}
	defer response.Body.Close()
	detail, _ := io.ReadAll(io.LimitReader(response.Body, 512))
	if response.StatusCode >= 200 && response.StatusCode < 300 || (method == http.MethodDelete && response.StatusCode == http.StatusNotFound) {
		return false, nil
	}
	err = fmt.Errorf("server answered %s: %s", response.Status, strings.TrimSpace(string(detail)))
	code := response.StatusCode
	return code >= 400 && code < 500 && code != http.StatusRequestTimeout && code != http.StatusTooManyRequests, err
}
