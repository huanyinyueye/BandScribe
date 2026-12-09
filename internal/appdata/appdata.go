// Package appdata keeps everything BandScribe writes for a user in one folder,
// %LOCALAPPDATA%\BandScribe on Windows, so removing the app means removing
// the program folder and this one. Exports the user saves elsewhere stay.
package appdata

import (
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Root is %LOCALAPPDATA%\BandScribe (the user cache directory elsewhere).
func Root() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "BandScribe"), nil
}

// Path joins names under Root.
func Path(names ...string) (string, error) {
	root, err := Root()
	if err != nil {
		return "", err
	}
	return filepath.Join(append([]string{root}, names...)...), nil
}

// Legacy lists the folders releases up to 0.5.0 wrote to, which Migrate
// empties into Root and the uninstaller removes.
func Legacy() []string {
	var dirs []string
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs,
			filepath.Join(home, ".cache", "bandscribe", "models"),
			filepath.Join(home, ".cache", "bandscribe", "projects"))
	}
	if config, err := os.UserConfigDir(); err == nil {
		dirs = append(dirs, filepath.Join(config, "BandScribe"))
	}
	return dirs
}

// Migrate moves data from the folders older releases used into Root. An entry
// already in Root wins, and the old one is left for the user to remove. It is
// cheap when there is nothing to move, so every entry point calls it.
func Migrate() {
	root, err := Root()
	if err != nil {
		return
	}
	legacy := Legacy()
	for _, dir := range legacy {
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		if err := os.MkdirAll(root, 0o755); err != nil {
			log.Printf("Move old data: %v", err)
			return
		}
		if base := filepath.Base(dir); base == "models" || base == "projects" {
			move(dir, filepath.Join(root, base))
			continue
		}
		// The old settings folder: move what is in it, then the folder if empty.
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			move(filepath.Join(dir, entry.Name()), filepath.Join(root, entry.Name()))
		}
		os.Remove(dir)
	}
	if home, err := os.UserHomeDir(); err == nil {
		os.Remove(filepath.Join(home, ".cache", "bandscribe")) // only when empty
	}
}

func move(from, to string) {
	if _, err := os.Lstat(to); err == nil || !errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err := os.Rename(from, to); err != nil {
		log.Printf("Move %s to %s: %v", from, to, err)
		return
	}
	log.Printf("Moved %s to %s", from, to)
}

// tempPrefix starts the name of every scratch file and folder BandScribe makes
// in the system temp folder.
const tempPrefix = "bandscribe-"

// SweepTemp removes scratch files and folders that a run left behind when it
// was killed. Anything newer than a day may belong to a run still going.
func SweepTemp() {
	dir := os.TempDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-24 * time.Hour)
	for _, entry := range entries {
		if !strings.HasPrefix(strings.ToLower(entry.Name()), tempPrefix) {
			continue
		}
		info, err := entry.Info()
		if err != nil || info.ModTime().After(cutoff) {
			continue
		}
		if err := os.RemoveAll(filepath.Join(dir, entry.Name())); err != nil {
			log.Printf("Remove old scratch %s: %v", entry.Name(), err)
		}
	}
}

// scratchNames are the leftovers of a download, upload or save that stopped
// halfway: they hold nothing the app reads back.
var scratchNames = []string{".upload-", ".score-import-", ".run-next-"}

func isScratch(name string) bool {
	for _, prefix := range scratchNames {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return strings.HasPrefix(name, ".") && (strings.HasSuffix(name, ".part") || strings.HasSuffix(name, ".tmp"))
}

// Scratch lists BandScribe's scratch files and folders in the system temp
// folder and the halfway leftovers under roots (the model and project folders).
func Scratch(roots ...string) []string {
	var found []string
	if entries, err := os.ReadDir(os.TempDir()); err == nil {
		for _, entry := range entries {
			if strings.HasPrefix(strings.ToLower(entry.Name()), tempPrefix) {
				found = append(found, filepath.Join(os.TempDir(), entry.Name()))
			}
		}
	}
	for _, root := range roots {
		filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || path == root || !isScratch(entry.Name()) {
				return nil
			}
			found = append(found, path)
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		})
	}
	return found
}

// Size is the bytes of the files under path.
func Size(paths ...string) int64 {
	var total int64
	for _, path := range paths {
		filepath.WalkDir(path, func(_ string, entry fs.DirEntry, err error) error {
			if err == nil && !entry.IsDir() {
				if info, err := entry.Info(); err == nil {
					total += info.Size()
				}
			}
			return nil
		})
	}
	return total
}
