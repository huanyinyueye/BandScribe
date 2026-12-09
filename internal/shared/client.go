package shared

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
)

// Client speaks /v1/shared of the contribution Worker (tools/contrib/worker/src/shared.ts).
// The bearer is this install's sharing secret; the server keys ownership by its SHA-256.
type Client struct {
	Base      string // …/v1/shared
	Secret    string
	HTTP      *http.Client
	UserAgent string
}

// HTTPError carries the server's status; 4xx other than 408/429 will not get better by retrying.
type HTTPError struct {
	Status int
	Detail string
}

func (err *HTTPError) Error() string {
	return fmt.Sprintf("server answered %d: %s", err.Status, err.Detail)
}

func (err *HTTPError) Permanent() bool {
	return err.Status >= 400 && err.Status < 500 && err.Status != http.StatusRequestTimeout && err.Status != http.StatusTooManyRequests
}

type Candidate struct {
	SongID      string `json:"song_id"`
	Shared      int    `json:"shared"`
	Fingerprint string `json:"fingerprint"`
}

func (client *Client) Lookup(ctx context.Context, keys []string) ([]Candidate, error) {
	var answer struct {
		Candidates []Candidate `json:"candidates"`
	}
	err := client.call(ctx, http.MethodPost, "/lookup", map[string]any{"keys": keys}, &answer)
	return answer.Candidates, err
}

func (client *Client) CreateSong(ctx context.Context, keys []string, fingerprint string) (string, error) {
	var answer struct {
		SongID string `json:"song_id"`
	}
	err := client.call(ctx, http.MethodPost, "/songs", map[string]any{"keys": keys, "fingerprint": fingerprint}, &answer)
	return answer.SongID, err
}

func (client *Client) PutSegments(ctx context.Context, song string, keys []string, segments []Segment) error {
	return client.call(ctx, http.MethodPut, "/songs/"+url.PathEscape(song)+"/segments",
		map[string]any{"keys": keys, "segments": segments}, nil)
}

func (client *Client) Segments(ctx context.Context, song string) ([]Group, error) {
	var answer struct {
		Groups []Group `json:"groups"`
	}
	err := client.call(ctx, http.MethodGet, "/songs/"+url.PathEscape(song)+"/segments", nil, &answer)
	return answer.Groups, err
}

func (client *Client) DeleteSong(ctx context.Context, song string) error {
	return client.call(ctx, http.MethodDelete, "/songs/"+url.PathEscape(song)+"/segments", nil, nil)
}

func (client *Client) DeleteAll(ctx context.Context) error {
	return client.call(ctx, http.MethodDelete, "", nil, nil)
}

func (client *Client) Report(ctx context.Context, song string, ids []string) error {
	return client.call(ctx, http.MethodPost, "/report", map[string]any{"song_id": song, "ids": ids}, nil)
}

func (client *Client) Unaligned(ctx context.Context, song string, count int) error {
	return client.call(ctx, http.MethodPost, "/songs/"+url.PathEscape(song)+"/unaligned", map[string]int{"count": count}, nil)
}

func (client *Client) call(ctx context.Context, method, path string, body, answer any) error {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		if len(data) > MaxUploadBytes {
			return &HTTPError{Status: http.StatusRequestEntityTooLarge, Detail: "upload too large"}
		}
		reader = bytes.NewReader(data)
	}
	request, err := http.NewRequestWithContext(ctx, method, client.Base+path, reader)
	if err != nil {
		return err
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	request.Header.Set("Authorization", "Bearer "+client.Secret)
	if client.UserAgent != "" {
		request.Header.Set("User-Agent", client.UserAgent)
	}
	httpClient := client.HTTP
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	response, err := httpClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		if method == http.MethodDelete && response.StatusCode == http.StatusNotFound {
			return nil
		}
		detail, _ := io.ReadAll(io.LimitReader(response.Body, 512))
		return &HTTPError{Status: response.StatusCode, Detail: strings.TrimSpace(string(detail))}
	}
	if answer == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(response.Body, 8<<20)).Decode(answer)
}

// SegmentID is how the server names one owner's segment for reports:
// sha256(owner|variant|start ms)[:16], as segmentId in the Worker.
func SegmentID(owner, variant string, start float64) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s|%s|%d", owner, variant, int64(math.Floor(start*1000+0.5))))
	return hex.EncodeToString(sum[:8])
}
