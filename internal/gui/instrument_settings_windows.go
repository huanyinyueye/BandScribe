package gui

import (
	"io"
	"net/http"
	"sync"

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

func instrumentSettingsResponse() (*instrumentSettingsView, error) {
	path, err := instrumentsettings.DefaultPath()
	if err != nil {
		return nil, err
	}
	settings, saved, err := instrumentsettings.LoadOrDefaults(path)
	if err != nil {
		return nil, apiError(http.StatusConflict, "儲存的樂器設定無法讀取："+err.Error())
	}
	return &instrumentSettingsView{Path: path, Saved: saved, Settings: settings,
		Defaults: instrumentsettings.Defaults(), Catalog: instrumentsettings.Catalog()}, nil
}

func (server *Server) getInstrumentSettings(*http.Request) (any, error) {
	instrumentSettingsLock.Lock()
	defer instrumentSettingsLock.Unlock()
	return instrumentSettingsResponse()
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
	return instrumentSettingsResponse()
}

func (server *Server) resetInstrumentSettings(*http.Request) (any, error) {
	path, err := instrumentsettings.DefaultPath()
	if err != nil {
		return nil, err
	}
	instrumentSettingsLock.Lock()
	defer instrumentSettingsLock.Unlock()
	if err := instrumentsettings.Reset(path); err != nil {
		return nil, err
	}
	return instrumentSettingsResponse()
}
