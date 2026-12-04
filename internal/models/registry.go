package models

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"gopkg.in/yaml.v3"
)

type Registry struct {
	Schema int              `yaml:"schema_version"`
	Cache  string           `yaml:"cache_dir"`
	Models map[string]Entry `yaml:"models"`
}

type Entry struct {
	Name       string   `yaml:"name"`
	Task       string   `yaml:"task"`
	Status     string   `yaml:"status"`
	Version    string   `yaml:"version"`
	SourceURLs []string `yaml:"source_urls"`
	Stems      []string `yaml:"stems"`
	Gated      bool     `yaml:"gated"`
	VRAM       struct {
		Note string `yaml:"note"`
	} `yaml:"vram_gb"`
	Files   []File `yaml:"files"`
	License struct {
		Code    *string `yaml:"code"`
		Weights *string `yaml:"weights"`
		Note    string  `yaml:"note"`
	} `yaml:"license"`
}

type File struct {
	Name   string `yaml:"name"`
	URL    string `yaml:"url"`
	SHA256 string `yaml:"sha256"`
	Size   int64  `yaml:"size_bytes"`
}

type Weight struct {
	Path   string
	SHA256 string
}

var errWeightMismatch = errors.New("model file does not match the registry")

func ReadRegistry(path, cache string) (*Registry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var registry Registry
	if err := yaml.Unmarshal(data, &registry); err != nil {
		return nil, fmt.Errorf("parse model registry: %w", err)
	}
	if registry.Schema != 1 || len(registry.Models) == 0 {
		return nil, fmt.Errorf("unsupported model registry in %s", path)
	}
	if cache == "" {
		cache = registry.Cache
	}
	if relative, homePath := strings.CutPrefix(cache, "~/"); homePath {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		cache = filepath.Join(home, filepath.FromSlash(relative))
	}
	if cache == "" {
		return nil, errors.New("missing model cache directory")
	}
	registry.Cache, err = filepath.Abs(cache)
	return &registry, err
}

func (registry *Registry) Ensure(ctx context.Context, id string) (map[string]Weight, error) {
	entry, ok := registry.Models[id]
	if !ok {
		return nil, fmt.Errorf("unknown model %q", id)
	}
	if !filepath.IsLocal(id) || filepath.Base(id) != id || len(entry.Files) == 0 {
		return nil, fmt.Errorf("model %q has no usable registry files", id)
	}
	dir := filepath.Join(registry.Cache, id)
	weights := make(map[string]Weight, len(entry.Files))
	for _, file := range entry.Files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		weight, err := ensure(ctx, dir, file, entry.Gated, receiving(id))
		if err != nil {
			return nil, fmt.Errorf("%s/%s: %w", id, file.Name, err)
		}
		weights[file.Name] = weight
	}
	return weights, nil
}

var downloads sync.Map // model ID -> *atomic.Int64

func receiving(id string) *atomic.Int64 {
	counter, _ := downloads.LoadOrStore(id, new(atomic.Int64))
	return counter.(*atomic.Int64)
}

// Receiving reports how many bytes of the file of model id being downloaded
// now have arrived; 0 when none is downloading.
func Receiving(id string) int64 {
	if counter, ok := downloads.Load(id); ok {
		return counter.(*atomic.Int64).Load()
	}
	return 0
}

type countingWriter struct{ count *atomic.Int64 }

func (writer countingWriter) Write(data []byte) (int, error) {
	writer.count.Add(int64(len(data)))
	return len(data), nil
}

func ensure(ctx context.Context, dir string, spec File, gated bool, received *atomic.Int64) (Weight, error) {
	if !filepath.IsLocal(spec.Name) || filepath.Base(spec.Name) != spec.Name {
		return Weight{}, errors.New("invalid model filename")
	}
	if decoded, err := hex.DecodeString(spec.SHA256); err != nil || len(decoded) != sha256.Size {
		return Weight{}, errors.New("model file is missing a valid SHA-256 pin")
	}
	path := filepath.Join(dir, spec.Name)
	if hash, ok := verifiedBefore(path, spec); ok {
		return Weight{Path: path, SHA256: hash}, nil
	}
	hash, err := verify(ctx, path, spec)
	if err == nil {
		rememberVerified(path, hash)
		return Weight{Path: path, SHA256: hash}, nil
	}
	if !errors.Is(err, os.ErrNotExist) && !errors.Is(err, errWeightMismatch) {
		return Weight{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, spec.URL, nil)
	if err != nil || req.URL.Scheme != "https" || req.URL.Host == "" {
		return Weight{}, errors.New("model registry requires an HTTPS URL")
	}
	req.Header.Set("User-Agent", "bandscribe-model-fetch")
	if gated {
		if req.URL.Hostname() != "huggingface.co" {
			return Weight{}, errors.New("gated model URL must use huggingface.co")
		}
		token := hfToken()
		if token == "" {
			return Weight{}, gatedAccessError()
		}
		req.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		return Weight{}, err
	}
	defer response.Body.Close()
	if gated && (response.StatusCode == http.StatusForbidden || response.StatusCode == http.StatusUnauthorized) {
		return Weight{}, gatedAccessError()
	}
	if response.StatusCode != http.StatusOK {
		return Weight{}, fmt.Errorf("model download returned HTTP %d", response.StatusCode)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Weight{}, err
	}
	part, err := os.CreateTemp(dir, "."+spec.Name+"-*.part")
	if err != nil {
		return Weight{}, err
	}
	defer os.Remove(part.Name())
	digest := sha256.New()
	var body io.Reader = response.Body
	if spec.Size > 0 {
		body = io.LimitReader(body, spec.Size+1)
	}
	received.Store(0)
	defer received.Store(0)
	written, err := io.Copy(io.MultiWriter(part, digest, countingWriter{received}), body)
	if closeErr := part.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return Weight{}, err
	}
	hash, err = checkWeight(spec, written, digest.Sum(nil))
	if err != nil {
		return Weight{}, err
	}
	if err := os.Rename(part.Name(), path); err != nil {
		if _, verifyErr := verify(ctx, path, spec); verifyErr != nil {
			return Weight{}, err
		}
	}
	rememberVerified(path, hash)
	return Weight{Path: path, SHA256: hash}, nil
}

// A verified weight records its size and modification time next to it, so the next run
// (and every region re-run) skips hashing 2 GB of weights again. Any change to the file,
// or a record for another pin, hashes it in full as before.
type verifiedRecord struct {
	Size    int64  `json:"size"`
	ModTime int64  `json:"mod_time_ns"`
	SHA256  string `json:"sha256"`
}

func verifiedPath(path string) string {
	return filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".verified.json")
}

func verifiedBefore(path string, spec File) (string, bool) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	data, err := os.ReadFile(verifiedPath(path))
	if err != nil {
		return "", false
	}
	var record verifiedRecord
	if json.Unmarshal(data, &record) != nil || record.Size != info.Size() || record.ModTime != info.ModTime().UnixNano() ||
		!strings.EqualFold(record.SHA256, spec.SHA256) || (spec.Size > 0 && spec.Size != record.Size) {
		return "", false
	}
	return strings.ToLower(record.SHA256), true
}

func rememberVerified(path, hash string) {
	info, err := os.Stat(path)
	if err != nil {
		return
	}
	data, err := json.Marshal(verifiedRecord{Size: info.Size(), ModTime: info.ModTime().UnixNano(), SHA256: hash})
	if err != nil {
		return
	}
	record := verifiedPath(path)
	temp := fmt.Sprintf("%s.%d.tmp", record, os.Getpid())
	if os.WriteFile(temp, data, 0o644) != nil || os.Rename(temp, record) != nil {
		os.Remove(temp)
	}
}

func verify(ctx context.Context, path string, spec File) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	digest := sha256.New()
	buffer := make([]byte, 1<<20)
	var length int64
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		count, err := file.Read(buffer)
		if count != 0 {
			length += int64(count)
			digest.Write(buffer[:count])
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", err
		}
	}
	return checkWeight(spec, length, digest.Sum(nil))
}

func checkWeight(spec File, size int64, digest []byte) (string, error) {
	if spec.Size > 0 && spec.Size != size {
		return "", fmt.Errorf("%w: expected %d bytes, got %d", errWeightMismatch, spec.Size, size)
	}
	actual := hex.EncodeToString(digest)
	if !strings.EqualFold(actual, spec.SHA256) {
		return "", fmt.Errorf("%w: SHA-256 expected %s, got %s", errWeightMismatch, spec.SHA256, actual)
	}
	return actual, nil
}

func hfToken() string {
	for _, name := range []string{"HF_TOKEN", "HUGGING_FACE_HUB_TOKEN"} {
		if token := strings.TrimSpace(os.Getenv(name)); token != "" {
			return token
		}
	}
	path := os.Getenv("HF_TOKEN_PATH")
	if path == "" {
		root := os.Getenv("HF_HOME")
		if root == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return ""
			}
			root = os.Getenv("XDG_CACHE_HOME")
			if root == "" {
				root = filepath.Join(home, ".cache")
			}
			root = filepath.Join(root, "huggingface")
		}
		path = filepath.Join(root, "token")
	}
	token, _ := os.ReadFile(path)
	return strings.TrimSpace(string(token))
}

func gatedAccessError() error {
	return errors.New("accept the model licence on Hugging Face and provide a read token through HF_TOKEN")
}
