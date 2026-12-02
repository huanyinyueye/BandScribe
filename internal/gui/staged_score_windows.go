package gui

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// A staged score is a file the desktop shell picked from disk and hands to
// the review page, which turns it into an editable project in the browser
// (alphaTab reads it there). Only the latest one is kept.

var stagedID = regexp.MustCompile(`^[0-9a-f]{32}$`)

var stagedFormats = []string{".pdf", ".gp", ".gpx", ".gp3", ".gp4", ".gp5", ".xml", ".musicxml", ".mxl", ".alphatex", ".atex"}

func (server *Server) stagedDir() string {
	return filepath.Join(server.projects.Name(), ".staged")
}

func (server *Server) stageScore(r *http.Request) (any, error) {
	part, err := uploadPart(r)
	if err != nil {
		return nil, err
	}
	name := filepath.Base(part.FileName())
	if !slices.Contains(stagedFormats, strings.ToLower(filepath.Ext(name))) || strings.ContainsAny(name, "/\\:") {
		return nil, apiError(http.StatusBadRequest, "請選擇 PDF、Guitar Pro、MusicXML 或 alphaTex 樂譜。")
	}
	if err := os.RemoveAll(server.stagedDir()); err != nil {
		return nil, err
	}
	var random [16]byte
	rand.Read(random[:])
	id := hex.EncodeToString(random[:])
	dir := filepath.Join(server.stagedDir(), id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	file, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		return nil, err
	}
	const limit = 64 << 20
	written, copyErr := io.Copy(file, io.LimitReader(part, limit+1))
	if err := errors.Join(copyErr, file.Close()); err != nil {
		return nil, err
	}
	if written == 0 || written > limit {
		os.RemoveAll(dir)
		return nil, apiError(http.StatusBadRequest, "樂譜是空的，或超過 64 MiB。")
	}
	return object{"id": id, "filename": name}, nil
}

func (server *Server) stagedScore(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !stagedID.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	dir := filepath.Join(server.stagedDir(), id)
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || !entries[0].Type().IsRegular() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeFile(w, r, filepath.Join(dir, entries[0].Name()))
}
