package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"bandscribe/internal/pipeline"
	"bandscribe/internal/score"
	"bandscribe/internal/scoreops"
)

// runPdf lays a score out as an A4 PDF with the same alphaTab code the review screen uses.
// alphaTab needs a browser, so the score and gui/dist/pdf-render.html are served on localhost and opened
// in the system's Microsoft Edge in headless mode (installed with Windows; nothing is bundled). The page
// posts the finished PDF back here.
func runPdf(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: bandscribe-cli pdf <project-dir|score.gp> --out <file.pdf> [--track <id|index>] [--notation both|score|tab|numbered]")
	}
	source := args[0]
	flags := flag.NewFlagSet("pdf", flag.ContinueOnError)
	out := flags.String("out", "", "destination .pdf file")
	track := flags.String("track", "", "print one track: track ID (project) or zero-based index; default prints the whole score")
	notation := flags.String("notation", "both", "both (standard + TAB), score, tab, or numbered")
	title := flags.String("title", "", "title when the score has none (default: project name or file name)")
	dist := flags.String("gui", filepath.Join(pipeline.AppRoot(), "gui", "dist"), "built WebView assets (gui/dist)")
	browser := flags.String("browser", os.Getenv("BANDSCRIBE_BROWSER"), "Edge or Chrome executable (default: installed Microsoft Edge)")
	timeout := flags.Duration("timeout", 5*time.Minute, "give up after this long")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	if *out == "" {
		return errors.New("--out is required")
	}
	if !slices.Contains([]string{"both", "score", "tab", "numbered"}, *notation) {
		return fmt.Errorf("--notation must be both, score, tab, or numbered")
	}
	if _, err := os.Stat(filepath.Join(*dist, "pdf-render.html")); err != nil {
		return fmt.Errorf("pdf-render.html not found in %s; build gui/ first or pass --gui", *dist)
	}
	exe, err := findBrowser(*browser)
	if err != nil {
		return err
	}
	work, err := os.MkdirTemp("", "bandscribe-pdf-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)

	scorePath, defaultTitle, trackIndex, err := pdfSource(source, *track, work)
	if err != nil {
		return err
	}
	if *title == "" {
		*title = defaultTitle
	}
	result, err := renderPdf(ctx, exe, *dist, scorePath, work, pdfQuery(trackIndex, *notation, *title), *timeout)
	if err != nil {
		return err
	}
	if err := os.WriteFile(*out, result.bytes, 0o644); err != nil {
		return err
	}
	absolute, _ := filepath.Abs(*out)
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(map[string]any{
		"path": absolute, "pages": result.pages, "bytes": len(result.bytes), "notation": *notation, "title": *title,
		"track": trackIndex, "image_texts": result.imageTexts, "dropped_texts": result.droppedTexts,
	})
}

// pdfSource returns the score file to lay out, a default title, and the zero-based track index (-1 = all).
// A project directory prints its current review revision.
func pdfSource(source, track, work string) (string, string, int, error) {
	info, err := os.Stat(source)
	if err != nil {
		return "", "", 0, err
	}
	index := -1
	if !info.IsDir() {
		if track != "" {
			if index, err = strconv.Atoi(track); err != nil || index < 0 {
				return "", "", 0, fmt.Errorf("--track must be a zero-based track index for a score file")
			}
		}
		return source, strings.TrimSuffix(filepath.Base(source), filepath.Ext(source)), index, nil
	}
	record, _, err := scoreops.Inspect(source, scoreops.Query{})
	if err != nil {
		return "", "", 0, err
	}
	if track != "" {
		index = slices.IndexFunc(record.Score.Tracks, func(item score.Track) bool { return item.ID == track })
		if index < 0 {
			if number, convErr := strconv.Atoi(track); convErr == nil && number >= 0 && number < len(record.Score.Tracks) {
				index = number
			} else {
				return "", "", 0, fmt.Errorf("unknown track %q", track)
			}
		}
	}
	scorePath := filepath.Join(work, "score.gp")
	if _, err := scoreops.Export(source, scoreops.Version{Revision: -1}, "gp", scorePath); err != nil {
		return "", "", 0, err
	}
	title := filepath.Base(source)
	var meta struct {
		Name string `json:"name"`
	}
	if data, err := os.ReadFile(filepath.Join(source, "project.json")); err == nil && json.Unmarshal(data, &meta) == nil && meta.Name != "" {
		title = meta.Name
	}
	return scorePath, title, index, nil
}

func pdfQuery(track int, notation, title string) url.Values {
	query := url.Values{"notation": {notation}, "title": {title}}
	if track >= 0 {
		query.Set("tracks", strconv.Itoa(track))
	}
	return query
}

type pdfResult struct {
	bytes                           []byte
	pages, imageTexts, droppedTexts int
}

func renderPdf(ctx context.Context, exe, dist, scorePath, work string, query url.Values, timeout time.Duration) (pdfResult, error) {
	token := make([]byte, 16)
	if _, err := rand.Read(token); err != nil {
		return pdfResult{}, err
	}
	base := "/__pdf/" + hex.EncodeToString(token)
	done := make(chan pdfResult, 1)
	failed := make(chan error, 1)
	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.Dir(dist)))
	mux.HandleFunc(base+"/score", func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, scorePath) })
	mux.HandleFunc(base+"/result", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		data, err := io.ReadAll(io.LimitReader(r.Body, 1<<30))
		if err != nil || !strings.HasPrefix(string(data), "%PDF-") {
			http.Error(w, "not a PDF", http.StatusBadRequest)
			return
		}
		number := func(name string) int { value, _ := strconv.Atoi(r.Header.Get(name)); return value }
		w.WriteHeader(http.StatusNoContent)
		done <- pdfResult{bytes: data, pages: number("X-Pdf-Pages"), imageTexts: number("X-Pdf-Image-Texts"), droppedTexts: number("X-Pdf-Dropped-Texts")}
	})
	mux.HandleFunc(base+"/error", func(w http.ResponseWriter, r *http.Request) {
		message, _ := io.ReadAll(io.LimitReader(r.Body, 4096))
		w.WriteHeader(http.StatusNoContent)
		failed <- fmt.Errorf("PDF layout failed: %s", message)
	})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return pdfResult{}, err
	}
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go server.Serve(listener)
	defer server.Close()

	query.Set("score", base+"/score")
	query.Set("result", base+"/result")
	query.Set("error", base+"/error")
	page := "http://" + listener.Addr().String() + "/pdf-render.html?" + query.Encode()
	browser := exec.Command(exe, "--headless=new", "--disable-gpu", "--no-first-run", "--no-default-browser-check",
		"--disable-extensions", "--disable-sync", "--user-data-dir="+filepath.Join(work, "browser"), page)
	if err := browser.Start(); err != nil {
		return pdfResult{}, fmt.Errorf("start browser: %w", err)
	}
	exited := make(chan struct{})
	go func() { _ = browser.Wait(); close(exited) }()
	defer func() {
		// Edge keeps helper processes; end the whole tree so the temp profile can be removed.
		_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(browser.Process.Pid)).Run()
		select {
		case <-exited:
		case <-time.After(5 * time.Second):
		}
	}()

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case result := <-done:
			return result, nil
		case err := <-failed:
			return pdfResult{}, err
		case <-timer.C:
			return pdfResult{}, fmt.Errorf("PDF layout did not finish within %s", timeout)
		case <-ctx.Done():
			return pdfResult{}, ctx.Err()
		}
	}
}

func findBrowser(explicit string) (string, error) {
	if explicit != "" {
		if _, err := os.Stat(explicit); err != nil {
			return "", fmt.Errorf("browser %s: %w", explicit, err)
		}
		return explicit, nil
	}
	var candidates []string
	for _, root := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LocalAppData")} {
		if root == "" {
			continue
		}
		candidates = append(candidates,
			filepath.Join(root, "Microsoft", "Edge", "Application", "msedge.exe"),
			filepath.Join(root, "Google", "Chrome", "Application", "chrome.exe"))
	}
	for _, candidate := range candidates {
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}
	}
	return "", errors.New("Microsoft Edge was not found; install Edge or pass --browser <path to msedge.exe or chrome.exe>")
}
