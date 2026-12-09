package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"bandscribe/internal/appdata"
)

// errDeclined tells Uninstall.cmd to keep the program folder.
var errDeclined = errors.New("uninstall cancelled / 已取消")

// runUninstall removes what BandScribe wrote for this user: the app folder,
// what older releases left in %APPDATA% and ~/.cache, and scratch files in
// %TEMP%. Uninstall.cmd then removes the program folder; the installer's
// uninstaller removes it itself. Exports and a model folder the user picked in
// 設定 are theirs: listed, never removed.
func runUninstall(args []string) error {
	flags := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	yes := flags.Bool("yes", false, "do not ask before removing")
	if err := flags.Parse(args); err != nil {
		return err
	}
	root, err := appdata.Root()
	if err != nil {
		return err
	}
	kept := keptFolders(root)
	var targets []string
	for _, dir := range append([]string{root}, appdata.Legacy()...) {
		if _, err := os.Lstat(dir); err == nil {
			targets = append(targets, dir)
		}
	}
	if entries, err := os.ReadDir(os.TempDir()); err == nil {
		for _, entry := range entries {
			if strings.HasPrefix(strings.ToLower(entry.Name()), "bandscribe-") {
				targets = append(targets, filepath.Join(os.TempDir(), entry.Name()))
			}
		}
	}

	if len(targets) == 0 {
		fmt.Println("No BandScribe data on this computer. / 這台電腦上沒有 BandScribe 的資料。")
	} else {
		fmt.Println("These will be removed / 以下會刪除:")
		for _, target := range targets {
			fmt.Printf("  %s  (%s)\n", target, size(target))
		}
	}
	if len(kept) > 0 {
		fmt.Println("Kept, remove them yourself if you no longer need them / 保留，不需要可自行刪除:")
		for _, dir := range kept {
			fmt.Println("  " + dir)
		}
	}
	if !*yes {
		fmt.Print("Remove BandScribe from this computer? / 確定從這台電腦移除 BandScribe？ [y/N] ")
		answer, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if !strings.EqualFold(strings.TrimSpace(answer), "y") {
			return errDeclined
		}
	}
	// RemoveAll removes all it can, so a file Windows will not let go of (one
	// still in use, an orphaned socket) leaves only itself behind. Say which,
	// and let Uninstall.cmd go on removing the program.
	var left []string
	for _, target := range targets {
		if removeAll(target) != nil {
			filepath.WalkDir(target, func(path string, entry fs.DirEntry, err error) error {
				if err == nil && !entry.IsDir() {
					left = append(left, "  "+path)
				}
				return nil
			})
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		os.Remove(filepath.Join(home, ".cache", "bandscribe")) // only when empty
	}
	if len(left) > 0 {
		fmt.Printf("Windows kept these files; delete them after a restart / 這些檔案被 Windows 鎖住，重新開機後可以手動刪除:\n%s\n", strings.Join(left, "\n"))
		return nil
	}
	fmt.Println("BandScribe data removed. / 已刪除 BandScribe 的資料。")
	return nil
}

// keptFolders are the export folder and a model folder chosen in 設定, read
// from settings.json before it is removed.
func keptFolders(root string) []string {
	var prefs struct {
		Models  string `json:"models"`
		Exports string `json:"exports"`
	}
	if data, err := os.ReadFile(filepath.Join(root, "settings.json")); err == nil {
		json.Unmarshal(data, &prefs)
	}
	if prefs.Exports == "" {
		if home, err := os.UserHomeDir(); err == nil {
			prefs.Exports = filepath.Join(home, "Documents", "BandScribe")
		}
	}
	var kept []string
	for _, dir := range []string{prefs.Models, prefs.Exports} {
		if _, err := os.Stat(dir); dir != "" && err == nil {
			kept = append(kept, dir)
		}
	}
	return kept
}

// removeAll retries for a few seconds: WebView2 and the inference CLI let go
// of their files a moment after the app exits.
func removeAll(path string) error {
	var err error
	for range 10 {
		if err = os.RemoveAll(path); err == nil {
			return nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	return err
}

func size(path string) string {
	total := appdata.Size(path)
	switch {
	case total >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(total)/(1<<30))
	case total >= 1<<20:
		return fmt.Sprintf("%.0f MB", float64(total)/(1<<20))
	default:
		return fmt.Sprintf("%.0f KB", float64(total)/(1<<10))
	}
}
