package gui

import (
	"errors"
	"net/http"
	"os"
	"slices"

	"bandscribe/internal/appdata"
	"bandscribe/internal/pipeline"
)

// storage is what 設定 shows under 儲存位置: how much the models, the
// projects and the scratch leftovers take.
func (server *Server) storage(*http.Request) (any, error) {
	models, projects := server.runtime.ModelCache(), server.projects.Name()
	scratch := appdata.Scratch(models, projects)
	return object{
		"models":   appdata.Size(models),
		"projects": appdata.Size(projects),
		"scratch":  appdata.Size(scratch...),
	}, nil
}

// clearScratch removes the scratch leftovers. It waits for no job: while
// anything runs on the runtime its scratch is in use, so it refuses instead.
func (server *Server) clearScratch(r *http.Request) (any, error) {
	release, err := server.runtime.TryIdle()
	if err != nil {
		return nil, apiError(http.StatusConflict, "api.storageBusy")
	}
	defer release()
	var failed error
	for _, path := range appdata.Scratch(server.runtime.ModelCache(), server.projects.Name()) {
		failed = errors.Join(failed, os.RemoveAll(path))
	}
	if failed != nil {
		return nil, failed
	}
	return server.storage(r)
}

// removeModel deletes one downloaded model of the profile's list.
func (server *Server) removeModel(r *http.Request) (any, error) {
	id := r.PathValue("model")
	profile, err := server.setupProfile(r)
	if err != nil {
		return nil, err
	}
	models, err := server.runtime.SetupModels(profile)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(models, func(model pipeline.SetupModel) bool { return model.ID == id }) {
		return nil, apiError(http.StatusNotFound, "api.unknownModel")
	}
	if err := server.runtime.RemoveSetupModel(id); errors.Is(err, pipeline.ErrBusy) {
		return nil, apiError(http.StatusConflict, "api.storageBusy")
	} else if err != nil {
		return nil, err
	}
	return server.modelSetup(r)
}
