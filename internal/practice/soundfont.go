package practice

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// GeneralUser GS v2.0.3 (S. Christian Collins, free for use in software). It has distinct
// overdriven/distortion guitars, finger/pick basses and full GM drum kits, which the
// 1.3 MB Sonivox bank bundled with alphaTab lacks. Pinned by commit, size and SHA-256.
const (
	soundFontName   = "GeneralUser-GS.sf2"
	soundFontSize   = 32_319_396
	soundFontSHA256 = "9575028c7a1f589f5770fccc8cff2734566af40cd26ed836944e9a5152688cfe"
	soundFontURL    = "https://raw.githubusercontent.com/mrbumpy409/GeneralUser-GS/684543d5e5efaef08d02be50dcda8d552478fa60/GeneralUser-GS.sf2"
)

var ErrSoundFontChecksum = errors.New("SoundFont checksum mismatch")

// SoundFontStatus is the shared download state reported to the GUI and CLI.
type SoundFontStatus struct {
	Ready       bool   `json:"ready"`
	Downloading bool   `json:"downloading"`
	Received    int64  `json:"received"`
	Total       int64  `json:"total"`
	Error       string `json:"error,omitempty"`
}

type soundFontState struct {
	sync.Mutex
	status   SoundFontStatus
	verified os.FileInfo
	done     chan struct{}
}

var soundFont soundFontState

func soundFontPath() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cache, "BandScribe", "soundfont", soundFontName), nil
}

// SoundFontFile returns the verified SoundFont path, or "" when it has not been downloaded.
func SoundFontFile() (string, error) {
	path, err := soundFontPath()
	if err != nil {
		return "", err
	}
	soundFont.Lock()
	defer soundFont.Unlock()
	if soundFont.status.Downloading {
		return "", nil
	}
	info, err := os.Stat(path)
	if err != nil {
		soundFont.verified = nil
		return "", nil
	}
	if soundFont.verified != nil && os.SameFile(info, soundFont.verified) &&
		info.Size() == soundFont.verified.Size() && info.ModTime().Equal(soundFont.verified.ModTime()) {
		return path, nil
	}
	if !matchesSoundFont(path) {
		return "", nil
	}
	soundFont.verified = info
	return path, nil
}

// SoundFontState reports whether the SoundFont is ready and how far a running download got.
func SoundFontState() (SoundFontStatus, error) {
	path, err := SoundFontFile()
	if err != nil {
		return SoundFontStatus{}, err
	}
	soundFont.Lock()
	defer soundFont.Unlock()
	status := soundFont.status
	status.Ready = path != ""
	status.Total = soundFontSize
	return status, nil
}

// StartSoundFontDownload begins a background download unless the file is ready or already downloading.
func StartSoundFontDownload() (SoundFontStatus, error) {
	path, err := SoundFontFile()
	if err != nil {
		return SoundFontStatus{}, err
	}
	if path == "" {
		if done, owner := claimDownload(); owner {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
				defer cancel()
				_, err := downloadSoundFont(ctx, nil)
				finishDownload(done, err)
			}()
		}
	}
	return SoundFontState()
}

// DownloadSoundFont downloads and verifies the SoundFont in the foreground (CLI) and returns its path.
// progress receives the byte count; it may be nil.
func DownloadSoundFont(ctx context.Context, progress func(received, total int64)) (string, error) {
	for {
		if path, err := SoundFontFile(); err != nil || path != "" {
			return path, err
		}
		done, owner := claimDownload()
		if owner {
			path, err := downloadSoundFont(ctx, progress)
			finishDownload(done, err)
			return path, err
		}
		select {
		case <-done:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
}

// claimDownload returns the running download's done channel, and whether the caller now owns it.
func claimDownload() (chan struct{}, bool) {
	soundFont.Lock()
	defer soundFont.Unlock()
	if soundFont.done != nil {
		return soundFont.done, false
	}
	soundFont.done = make(chan struct{})
	soundFont.status = SoundFontStatus{Downloading: true, Total: soundFontSize}
	return soundFont.done, true
}

func finishDownload(done chan struct{}, err error) {
	soundFont.Lock()
	soundFont.status.Downloading = false
	if err != nil {
		soundFont.status.Error = err.Error()
	}
	soundFont.done = nil
	soundFont.Unlock()
	close(done)
}

func downloadSoundFont(ctx context.Context, progress func(received, total int64)) (string, error) {
	path, err := soundFontPath()
	if err != nil {
		return "", err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, soundFontURL, nil)
	if err != nil {
		return "", err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return "", fmt.Errorf("download SoundFont: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download SoundFont: HTTP %d", response.StatusCode)
	}
	file, err := os.CreateTemp(dir, ".soundfont-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(file.Name())
	hash := sha256.New()
	counter := &progressWriter{report: progress}
	size, writeErr := io.Copy(io.MultiWriter(file, hash, counter), io.LimitReader(response.Body, soundFontSize+1))
	closeErr := file.Close()
	if writeErr != nil {
		return "", fmt.Errorf("download SoundFont: %w", writeErr)
	}
	if closeErr != nil {
		return "", closeErr
	}
	if size != soundFontSize || hex.EncodeToString(hash.Sum(nil)) != soundFontSHA256 {
		return "", fmt.Errorf("download SoundFont: %w (%d bytes)", ErrSoundFontChecksum, size)
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return "", err
	}
	return path, nil
}

type progressWriter struct {
	received int64
	report   func(received, total int64)
}

func (writer *progressWriter) Write(data []byte) (int, error) {
	writer.received += int64(len(data))
	soundFont.Lock()
	soundFont.status.Received = writer.received
	soundFont.Unlock()
	if writer.report != nil {
		writer.report(writer.received, soundFontSize)
	}
	return len(data), nil
}

func matchesSoundFont(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, io.LimitReader(file, soundFontSize+1))
	return err == nil && size == soundFontSize && hex.EncodeToString(hash.Sum(nil)) == soundFontSHA256
}
