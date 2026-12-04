package gui

import (
	"io"
	"net/http"
	"strings"
	"sync"

	"bandscribe/internal/drumkit"
	"bandscribe/internal/i18n"
	"bandscribe/internal/instrumentsettings"
)

// Per-instrument transcription defaults. Jobs read the saved document through
// pipeline.Runtime.Config; these routes only read and write it.
//
//	GET  /api/settings/instruments        the saved (or default) document and its catalog
//	PUT  /api/settings/instruments        replace it with a complete, valid document
//	POST /api/settings/instruments/reset  delete it, so the defaults apply again

var instrumentSettingsLock sync.Mutex

func (server *Server) registerInstrumentSettingsRoutes(router *http.ServeMux) {
	router.HandleFunc("GET /api/settings/instruments", jsonHandler(server.getInstrumentSettings))
	router.HandleFunc("PUT /api/settings/instruments", jsonHandler(server.putInstrumentSettings))
	router.HandleFunc("POST /api/settings/instruments/reset", jsonHandler(server.resetInstrumentSettings))
}

type instrumentSettingsView struct {
	Path     string                         `json:"path"`
	Saved    bool                           `json:"saved"`
	Settings instrumentsettings.Settings    `json:"settings"`
	Defaults instrumentsettings.Settings    `json:"defaults"`
	Catalog  instrumentsettings.CatalogView `json:"catalog"`
}

func instrumentSettingsResponse(lang string) (*instrumentSettingsView, error) {
	path, err := instrumentsettings.DefaultPath()
	if err != nil {
		return nil, err
	}
	settings, saved, err := instrumentsettings.LoadOrDefaults(path)
	if err != nil {
		return nil, apiErrorf(http.StatusConflict, "api.instrumentSettingsUnreadable", "error", err)
	}
	return &instrumentSettingsView{Path: path, Saved: saved, Settings: settings,
		Defaults: instrumentsettings.Defaults(), Catalog: catalogIn(lang)}, nil
}

func (server *Server) getInstrumentSettings(r *http.Request) (any, error) {
	instrumentSettingsLock.Lock()
	defer instrumentSettingsLock.Unlock()
	return instrumentSettingsResponse(i18n.FromRequest(r))
}

func (server *Server) putInstrumentSettings(r *http.Request) (any, error) {
	settings, err := instrumentsettings.Decode(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return nil, apiError(http.StatusBadRequest, err.Error())
	}
	path, err := instrumentsettings.DefaultPath()
	if err != nil {
		return nil, err
	}
	instrumentSettingsLock.Lock()
	defer instrumentSettingsLock.Unlock()
	if err := instrumentsettings.Save(path, settings); err != nil {
		return nil, err
	}
	return instrumentSettingsResponse(i18n.FromRequest(r))
}

func (server *Server) resetInstrumentSettings(r *http.Request) (any, error) {
	path, err := instrumentsettings.DefaultPath()
	if err != nil {
		return nil, err
	}
	instrumentSettingsLock.Lock()
	defer instrumentSettingsLock.Unlock()
	if err := instrumentsettings.Reset(path); err != nil {
		return nil, err
	}
	return instrumentSettingsResponse(i18n.FromRequest(r))
}

// The catalogs keep their 繁體中文 labels; other languages look them up by the stable ID
// (api.<prefix><ID>, e.g. api.techniqueHammerPull). A label without a key stays as it is.

// labelKey is the dictionary key of a catalog entry: labelKey("drum", "kick_2") = "api.drumKick2".
func labelKey(prefix, id string) string {
	var key strings.Builder
	key.WriteString("api." + prefix)
	for _, part := range strings.FieldsFunc(id, func(r rune) bool {
		return !('a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9')
	}) {
		key.WriteString(strings.ToUpper(part[:1]) + part[1:])
	}
	return key.String()
}

func localLabel(lang, key, label string) string {
	if i18n.Normalize(lang) == i18n.Chinese || !i18n.Has(key) {
		return label
	}
	return i18n.T(lang, key)
}

func optionsIn(lang, prefix string, options []instrumentsettings.Option) []instrumentsettings.Option {
	named := make([]instrumentsettings.Option, len(options))
	for index, option := range options {
		named[index] = instrumentsettings.Option{ID: option.ID, Label: localLabel(lang, labelKey(prefix, option.ID), option.Label)}
	}
	return named
}

// catalogIn is the settings catalog with its labels in lang.
func catalogIn(lang string) instrumentsettings.CatalogView {
	catalog := instrumentsettings.Catalog()
	catalog.Families = optionsIn(lang, "family", catalog.Families)
	catalog.Notations = optionsIn(lang, "notation", catalog.Notations)
	grids := optionsIn(lang, "grid", catalog.Grids)
	for index, grid := range catalog.Grids { // "1/16" → api.grid16
		grids[index].Label = localLabel(lang, labelKey("grid", strings.TrimPrefix(grid.ID, "1/")), grid.Label)
	}
	catalog.Grids = grids
	catalog.Triplets = optionsIn(lang, "triplet", catalog.Triplets)
	techniques := make(map[string][]instrumentsettings.Option, len(catalog.Techniques))
	for family, options := range catalog.Techniques {
		techniques[family] = optionsIn(lang, "technique", options)
	}
	catalog.Techniques = techniques
	voices := make([]instrumentsettings.DrumVoice, len(catalog.DrumVoices))
	for index, voice := range catalog.DrumVoices {
		voices[index] = voice
		if piece, ok := drumkit.ByPitch(voice.Pitch); ok {
			voices[index].Label = localLabel(lang, labelKey("drum", piece.ID), voice.Label)
		}
	}
	catalog.DrumVoices = voices
	return catalog
}

// drumPiecesIn names drum kit pieces in lang.
func drumPiecesIn(lang string, pieces []drumkit.Piece) []drumkit.Piece {
	named := make([]drumkit.Piece, len(pieces))
	for index, piece := range pieces {
		piece.Name = localLabel(lang, labelKey("drum", piece.ID), piece.Name)
		named[index] = piece
	}
	return named
}
