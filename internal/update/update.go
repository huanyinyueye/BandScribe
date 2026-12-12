// Package update asks GitHub whether a newer BandScribe release is out. It
// only reads the latest release's tag and page; downloading stays with the
// user.
package update

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"bandscribe/internal/appdata"
)

// Repo is where releases are published.
const Repo = "huanyinyueye/BandScribe"

const (
	latestURL = "https://api.github.com/repos/" + Repo + "/releases/latest"
	every     = 24 * time.Hour
)

// Result is what the app shows: the running and latest versions and the
// release page. Error is set when the last check failed; Latest then keeps
// the last answer that came back.
type Result struct {
	Current   string    `json:"current"`
	Latest    string    `json:"latest,omitempty"`
	Newer     bool      `json:"newer"`
	URL       string    `json:"url,omitempty"`
	CheckedAt time.Time `json:"checked_at,omitzero"`
	Error     string    `json:"error,omitempty"`
}

type cache struct {
	CheckedAt time.Time `json:"checked_at"`
	ETag      string    `json:"etag,omitempty"`
	Latest    string    `json:"latest,omitempty"`
	URL       string    `json:"url,omitempty"`
}

var (
	mu     sync.Mutex
	client = &http.Client{Timeout: 15 * time.Second}
)

// Check answers from the cache unless a day has passed or force is set.
func Check(ctx context.Context, current string, force bool) Result {
	mu.Lock()
	defer mu.Unlock()
	file, _ := appdata.Path("update.json")
	var saved cache
	if data, err := os.ReadFile(file); err == nil {
		_ = json.Unmarshal(data, &saved)
	}
	result := Result{Current: current}
	if force || time.Since(saved.CheckedAt) >= every {
		if err := fetch(ctx, current, &saved); err != nil {
			result.Error = err.Error()
		} else if file != "" {
			data, _ := json.MarshalIndent(saved, "", "  ")
			if os.MkdirAll(filepath.Dir(file), 0o755) == nil {
				_ = os.WriteFile(file, data, 0o644)
			}
		}
	}
	result.Latest, result.URL, result.CheckedAt = saved.Latest, saved.URL, saved.CheckedAt
	result.Newer = saved.Latest != "" && newer(saved.Latest, current)
	return result
}

func fetch(ctx context.Context, current string, saved *cache) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, latestURL, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	request.Header.Set("User-Agent", "BandScribe/"+current)
	if saved.ETag != "" && saved.Latest != "" {
		request.Header.Set("If-None-Match", saved.ETag)
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusNotModified:
		saved.CheckedAt = time.Now()
		return nil
	case http.StatusOK:
	default:
		return fmt.Errorf("GitHub answered %s", response.Status)
	}
	var release struct {
		Tag string `json:"tag_name"`
		URL string `json:"html_url"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&release); err != nil {
		return err
	}
	if _, ok := parse(release.Tag); !ok {
		return fmt.Errorf("unexpected release tag %q", release.Tag)
	}
	*saved = cache{CheckedAt: time.Now(), ETag: response.Header.Get("ETag"),
		Latest: strings.TrimPrefix(release.Tag, "v"), URL: release.URL}
	return nil
}

// newer reports whether version a is above b; either failing to parse means no.
func newer(a, b string) bool {
	x, ok1 := parse(a)
	y, ok2 := parse(b)
	if !ok1 || !ok2 {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return x[i] > y[i]
		}
	}
	return false
}

func parse(version string) ([3]int, bool) {
	var parts [3]int
	fields := strings.Split(strings.TrimPrefix(strings.TrimSpace(version), "v"), ".")
	if len(fields) != 3 {
		return parts, false
	}
	for i, field := range fields {
		n, err := strconv.Atoi(field)
		if err != nil || n < 0 {
			return parts, false
		}
		parts[i] = n
	}
	return parts, true
}
