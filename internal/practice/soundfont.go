package practice

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const soundFontSize = 1_351_896
const soundFontSHA256 = "4978cf37e7164206f2d22dc4fdf4020ffe040787210bf781e31bdc79961f59ef"
const soundFontURL = "https://raw.githubusercontent.com/CoderLine/alphaTab/9f1aa10460df1b326123d28a2222f7b20d081e61/packages/alphatab/font/sonivox/sonivox.sf2"

var soundFontLock sync.Mutex

func SoundFont(ctx context.Context) (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(cache, "BandScribe", "soundfont")
	path := filepath.Join(dir, "sonivox.sf2")
	soundFontLock.Lock()
	defer soundFontLock.Unlock()
	if matchesSoundFont(path) {
		return path, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, soundFontURL, nil)
	if err != nil {
		return "", err
	}
	client := http.Client{Timeout: 45 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return "", fmt.Errorf("download Sonivox SoundFont: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download Sonivox SoundFont: HTTP %d", response.StatusCode)
	}
	file, err := os.CreateTemp(dir, ".sonivox-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(file.Name())
	hash := sha256.New()
	size, writeErr := io.Copy(io.MultiWriter(file, hash), io.LimitReader(response.Body, soundFontSize+1))
	closeErr := file.Close()
	if writeErr != nil {
		return "", writeErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	if size != soundFontSize || hex.EncodeToString(hash.Sum(nil)) != soundFontSHA256 {
		return "", fmt.Errorf("download Sonivox SoundFont: checksum mismatch")
	}
	return path, os.Rename(file.Name(), path)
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
