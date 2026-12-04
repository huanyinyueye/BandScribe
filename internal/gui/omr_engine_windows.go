package gui

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"bandscribe/internal/i18n"
)

// PDF recognition runs Audiveris. When it is not installed system-wide, BandScribe downloads the
// official console MSI once, on request, and unpacks it into the model cache with an administrative
// install (msiexec /a), which needs no elevation and touches nothing outside that folder. The MSI
// carries its own Java runtime.
const (
	audiverisVersion = "5.11.0"
	audiverisURL     = "https://github.com/Audiveris/audiveris/releases/download/" + audiverisVersion +
		"/Audiveris-" + audiverisVersion + "-windowsConsole-x86_64.msi"
	audiverisSHA256 = "5f1b4e96a12c53c7da426814b76e599363c4181e291855996e0a6878dda95f71"
	audiverisBytes  = 85062430
)

type omrEngine struct {
	mu       sync.Mutex
	running  bool
	failure  error // shown in the language of whoever asks
	received atomic.Int64
}

// audiverisDir is where the downloaded engine lives.
func (server *Server) audiverisDir() string {
	return filepath.Join(server.runtime.ModelCache(), "audiveris", audiverisVersion)
}

// audiverisPath prefers a system install, then the copy BandScribe downloaded.
func (server *Server) audiverisPath() string {
	for _, variable := range []string{"ProgramW6432", "ProgramFiles"} {
		folder := os.Getenv(variable)
		if !filepath.IsAbs(folder) {
			continue
		}
		if path := filepath.Join(folder, "Audiveris", "Audiveris.exe"); regularFile(path) {
			return path
		}
	}
	if path := filepath.Join(server.audiverisDir(), "Audiveris", "Audiveris.exe"); regularFile(path) {
		return path
	}
	return ""
}

func regularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func (server *Server) pdfSupport(r *http.Request) (any, error) {
	engine := &server.omr
	engine.mu.Lock()
	defer engine.mu.Unlock()
	failure := ""
	if engine.failure != nil {
		failure = i18n.Text(i18n.FromRequest(r), engine.failure)
	}
	return object{
		"available": server.audiverisPath() != "", "installing": engine.running, "error": failure,
		"received": engine.received.Load(), "total": audiverisBytes, "version": audiverisVersion,
	}, nil
}

// installPDFEngine starts the download in the background; the page follows it through pdf-support.
func (server *Server) installPDFEngine(r *http.Request) (any, error) {
	engine := &server.omr
	engine.mu.Lock()
	if !engine.running && server.audiverisPath() == "" {
		engine.running, engine.failure = true, nil
		engine.received.Store(0)
		go func() {
			err := server.downloadAudiveris(context.Background())
			engine.mu.Lock()
			engine.running = false
			if err != nil {
				log.Printf("Audiveris install: %v", err)
				engine.failure = err
			}
			engine.mu.Unlock()
		}()
	}
	engine.mu.Unlock()
	return server.pdfSupport(r)
}

type countingWriter struct{ n *atomic.Int64 }

func (w countingWriter) Write(p []byte) (int, error) { w.n.Add(int64(len(p))); return len(p), nil }

func (server *Server) downloadAudiveris(ctx context.Context) error {
	final := server.audiverisDir()
	if err := os.MkdirAll(filepath.Dir(final), 0o755); err != nil {
		return err
	}
	staging, err := os.MkdirTemp(filepath.Dir(final), "install-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)

	msi := filepath.Join(staging, "audiveris.msi")
	if err := fetchVerified(ctx, msi, &server.omr.received); err != nil {
		return err
	}
	unpacked := filepath.Join(staging, "files")
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, "msiexec.exe", "/a", msi, "/qn", "TARGETDIR="+unpacked)
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	if err := command.Run(); err != nil {
		return i18n.New("api.audiverisUnpackFailed", "error", err)
	}
	if !regularFile(filepath.Join(unpacked, "Audiveris", "Audiveris.exe")) {
		return i18n.New("api.audiverisExeMissing")
	}
	// The unpack also leaves a copy of the MSI at the top; only the program folder is kept.
	if err := os.RemoveAll(final); err != nil {
		return err
	}
	if err := os.MkdirAll(final, 0o755); err != nil {
		return err
	}
	return os.Rename(filepath.Join(unpacked, "Audiveris"), filepath.Join(final, "Audiveris"))
}

func fetchVerified(ctx context.Context, path string, received *atomic.Int64) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, audiverisURL, nil)
	if err != nil {
		return err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return i18n.New("api.audiverisDownloadFailed", "error", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return i18n.New("api.audiverisHttpFailed", "status", response.StatusCode)
	}
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	hash := sha256.New()
	_, err = io.Copy(io.MultiWriter(file, hash, countingWriter{received}), io.LimitReader(response.Body, audiverisBytes+1))
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return i18n.New("api.audiverisInterrupted", "error", err)
	}
	if hex.EncodeToString(hash.Sum(nil)) != audiverisSHA256 {
		return i18n.New("api.audiverisChecksum")
	}
	return nil
}
