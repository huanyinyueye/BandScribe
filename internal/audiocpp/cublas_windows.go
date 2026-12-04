package audiocpp

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sync"
	"sync/atomic"
)

// The GPU release leaves NVIDIA cuBLAS (about 500 MB) out of the package: audiocpp_cli
// delay-loads it, and EnsureCUBLAS fetches NVIDIA's redistributable archive the first time
// a CUDA run needs it, like the model weights. Same cuBLAS version the CLI is built against.
const (
	CUBLASVersion = "13.2.1.1"
	cublasURL     = "https://developer.download.nvidia.com/compute/cuda/redist/libcublas/windows-x86_64/libcublas-windows-x86_64-13.2.1.1-archive.zip"
	cublasSHA256  = "b00be5cda504da494a5f6b72a24f53254f97d4d47e8933ecc3993ad58b6b2ad2"
	CUBLASBytes   = 384768814
)

var cublasDLLs = []string{"cublas64_13.dll", "cublasLt64_13.dll"}

var (
	cublasMu       sync.Mutex
	cublasReceived atomic.Int64
)

// CUBLASReceiving reports the bytes of the cuBLAS archive downloaded so far; 0 when idle.
func CUBLASReceiving() int64 { return cublasReceived.Load() }

// SetCUBLASCache sets the folder cuBLAS is downloaded into (normally inside the model cache).
func (rt *Runtime) SetCUBLASCache(dir string) { rt.cublasCache = dir }

// HasCUDA reports whether audio.cpp found a CUDA device.
func (rt *Runtime) HasCUDA() bool {
	for _, device := range rt.Devices() {
		if device.Backend == "cuda" {
			return true
		}
	}
	return false
}

// CUBLASDir is the folder holding cuBLAS: next to the CLI (development runtime) or the
// download cache. Empty when cuBLAS is not installed.
func (rt *Runtime) CUBLASDir() string {
	for _, dir := range []string{rt.dir, rt.cublasCache} {
		if dir != "" && hasFiles(dir, cublasDLLs) {
			return dir
		}
	}
	return ""
}

func hasFiles(dir string, names []string) bool {
	for _, name := range names {
		if info, err := os.Stat(filepath.Join(dir, name)); err != nil || !info.Mode().IsRegular() {
			return false
		}
	}
	return true
}

// EnsureCUBLAS downloads and installs cuBLAS when it is missing.
func (rt *Runtime) EnsureCUBLAS(ctx context.Context) error {
	if rt.CUBLASDir() != "" {
		return nil
	}
	if rt.cublasCache == "" {
		return errors.New("cuBLAS is not installed and there is no download folder")
	}
	cublasMu.Lock()
	defer cublasMu.Unlock()
	if rt.CUBLASDir() != "" {
		return nil
	}
	if err := os.MkdirAll(rt.cublasCache, 0o755); err != nil {
		return err
	}
	archive := filepath.Join(rt.cublasCache, "libcublas.zip.part")
	defer os.Remove(archive)
	cublasReceived.Store(1)
	defer cublasReceived.Store(0)
	if err := download(ctx, archive); err != nil {
		return fmt.Errorf("download cuBLAS %s: %w", CUBLASVersion, err)
	}
	if err := extractDLLs(archive, rt.cublasCache); err != nil {
		return fmt.Errorf("install cuBLAS %s: %w", CUBLASVersion, err)
	}
	return nil
}

func download(ctx context.Context, path string) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, cublasURL, nil)
	if err != nil {
		return err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %s", response.Status)
	}
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(file, hash, progress{}), response.Body)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if size != CUBLASBytes || hex.EncodeToString(hash.Sum(nil)) != cublasSHA256 {
		return errors.New("archive does not match NVIDIA's published size and SHA-256")
	}
	return nil
}

type progress struct{}

func (progress) Write(data []byte) (int, error) {
	cublasReceived.Add(int64(len(data)))
	return len(data), nil
}

// extractDLLs writes each DLL to a temporary name first, so an interrupted install
// never leaves a truncated DLL that CUBLASDir would accept.
func extractDLLs(archive, dir string) error {
	reader, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer reader.Close()
	found := map[string]*zip.File{}
	for _, file := range reader.File {
		found[path.Base(file.Name)] = file // CUDA 13 keeps them in bin/x64/
	}
	for _, name := range cublasDLLs {
		file, ok := found[name]
		if !ok {
			return fmt.Errorf("%s is missing from the archive", name)
		}
		if err := extract(file, filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	return nil
}

func extract(file *zip.File, target string) error {
	source, err := file.Open()
	if err != nil {
		return err
	}
	defer source.Close()
	temp := target + ".part"
	out, err := os.Create(temp)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, source)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(temp, target)
	}
	if err != nil {
		os.Remove(temp)
	}
	return err
}
