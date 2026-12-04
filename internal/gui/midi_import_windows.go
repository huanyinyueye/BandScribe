package gui

import (
	"io"
	"net/http"
	"path/filepath"
	"strings"

	"bandscribe/internal/export/musicxml"
	"bandscribe/internal/midiimport"
)

const maxMIDIBytes = 16 << 20

// importMIDI reads a Standard MIDI File (the request body) into a score and answers with
// its MusicXML, which the score import page previews and turns into an editable project
// like any other score. ?name= is the file name, for the title.
func (server *Server) importMIDI(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxMIDIBytes))
	if err != nil {
		writeError(w, apiError(http.StatusRequestEntityTooLarge, "arrange.midiTooLarge"))
		return
	}
	name := strings.TrimSpace(strings.TrimSuffix(filepath.Base(r.URL.Query().Get("name")), filepath.Ext(r.URL.Query().Get("name"))))
	if name == "" || name == "." {
		name = "MIDI"
	}
	sheet, err := midiimport.Read(data, name)
	if err != nil {
		writeError(w, apiErrorf(http.StatusUnprocessableEntity, "arrange.midiFailed", "detail", err.Error()))
		return
	}
	body, err := musicxml.Bytes(sheet)
	if err != nil {
		writeError(w, apiErrorf(http.StatusUnprocessableEntity, "arrange.midiFailed", "detail", err.Error()))
		return
	}
	w.Header().Set("Content-Type", "application/vnd.recordare.musicxml+xml")
	w.WriteHeader(http.StatusOK)
	w.Write(body)
}
