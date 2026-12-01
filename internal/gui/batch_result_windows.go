package gui

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"

	"bandscribe/internal/score"
)

const unavailableBatchScore = "既有樂譜或預覽不完整，無法確認版本。批次轉譜已保留現有資料。"

var previewFormats = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\.gp$`),
	regexp.MustCompile(`(?i)\.(gp[345]|gpx)$`),
	regexp.MustCompile(`(?i)\.(musicxml|mxl)$`),
}

func runExports(runDir string) ([]string, error) {
	names := []string{}
	files, err := os.ReadDir(filepath.Join(runDir, "exports"))
	if errors.Is(err, os.ErrNotExist) {
		return names, nil
	}
	for _, file := range files {
		if file.Type().IsRegular() {
			names = append(names, file.Name())
		}
	}
	return names, err
}

func PreviewExport(exports []string) string {
	for _, format := range previewFormats {
		for _, name := range exports {
			if format.MatchString(name) {
				return name
			}
		}
	}
	return ""
}

func batchResult(dir string, manifest object, exports []string) (string, error) {
	runDir := filepath.Join(dir, "run")
	status, _ := manifest["status"].(string)
	preview := PreviewExport(exports)
	path := filepath.Join(runDir, "score.json")
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if status == "done" || preview != "" {
			return "blocked", nil
		}
		return batchResultWithoutPreview(dir)
	case err != nil:
		return "", err
	case !info.Mode().IsRegular():
		return "blocked", nil
	}
	if preview == "" {
		if status == "done" {
			return "blocked", nil
		}
		return batchResultWithoutPreview(dir)
	}
	if _, err := score.Load(path); err != nil {
		return "blocked", nil
	}
	file, err := os.Lstat(filepath.Join(runDir, "exports", preview))
	if err != nil {
		return "", err
	}
	if !file.Mode().IsRegular() || file.Size() == 0 || file.ModTime().Before(info.ModTime()) {
		return "blocked", nil
	}
	if status == "done" && !hasReportedPreview(manifest, preview) {
		return "blocked", nil
	}
	if status != "done" {
		stages, _ := manifest["stages"].(map[string]any)
		if stages["qa"] != nil || stages["export"] != nil {
			return "blocked", nil
		}
		if status == "running" {
			started, err := os.Stat(filepath.Join(runDir, "manifest.json"))
			if err != nil {
				return "", err
			}
			if !info.ModTime().Before(started.ModTime()) {
				return "blocked", nil
			}
		}
	}
	return "reuse", nil
}

func hasReportedPreview(manifest object, preview string) bool {
	exports, _ := manifest["exports"].(map[string]any)
	for _, value := range exports {
		report, _ := value.(map[string]any)
		path, _ := report["path"].(string)
		if report["error"] == nil && filepath.Base(path) == preview {
			return true
		}
	}
	return false
}

func batchResultWithoutPreview(dir string) (string, error) {
	revisions, err := os.ReadDir(filepath.Join(dir, "corrections"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if len(revisions) > 0 {
		return "blocked", nil
	}
	return "new", nil
}

const previousRun = ".run-previous"

func restoreRun(dir string) error {
	runDir := filepath.Join(dir, "run")
	if _, err := os.Lstat(runDir); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	previous := filepath.Join(dir, previousRun)
	if _, err := os.Lstat(previous); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	return os.Rename(previous, runDir)
}

func publishRun(dir, staged string, saveConfig func() error) error {
	runDir := filepath.Join(dir, "run")
	relocate := func(record object, field string) {
		if path, ok := record[field].(string); ok {
			if relative, err := filepath.Rel(staged, path); err == nil && filepath.IsLocal(relative) {
				record[field] = filepath.Join(runDir, relative)
			}
		}
	}
	manifestPath, qaPath := filepath.Join(staged, "manifest.json"), filepath.Join(staged, "qa.json")
	var manifest, qa object
	if _, err := readJSON(manifestPath, &manifest); err != nil {
		return err
	}
	if _, err := readJSON(qaPath, &qa); err != nil {
		return err
	}
	relocate(qa, "report")
	if record, ok := manifest["qa"].(map[string]any); ok {
		relocate(record, "report")
	}
	if exports, ok := manifest["exports"].(map[string]any); ok {
		for _, value := range exports {
			if record, ok := value.(map[string]any); ok {
				relocate(record, "path")
			}
		}
	}
	if err := errors.Join(saveJSON(manifestPath, manifest), saveJSON(qaPath, qa)); err != nil {
		return err
	}
	previous := filepath.Join(dir, previousRun)
	if err := os.RemoveAll(previous); err != nil {
		return err
	}
	if err := os.Rename(runDir, previous); err != nil {
		return err
	}
	if err := os.Rename(staged, runDir); err != nil {
		return errors.Join(err, os.Rename(previous, runDir))
	}
	if err := saveConfig(); err != nil {
		if moveErr := os.Rename(runDir, staged); moveErr != nil {
			return errors.Join(err, moveErr)
		}
		return errors.Join(err, os.Rename(previous, runDir))
	}
	_ = os.RemoveAll(previous)
	return nil
}

func stageRun(dir, published string, reuseCache bool) (string, error) {
	staged, err := os.MkdirTemp(dir, ".run-next-")
	if err != nil {
		return "", err
	}
	if !reuseCache {
		return staged, nil
	}
	stems := filepath.Join(published, "stems")
	info, err := os.Lstat(stems)
	if errors.Is(err, os.ErrNotExist) {
		return staged, nil
	}
	if err == nil && info.IsDir() {
		err = os.CopyFS(filepath.Join(staged, "stems"), os.DirFS(stems))
	}
	if err != nil {
		_ = os.RemoveAll(staged)
		return "", err
	}
	return staged, nil
}
