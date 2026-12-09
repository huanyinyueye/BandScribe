package gui

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"time"

	"bandscribe/internal/pipeline"
	"bandscribe/internal/scoreops"
	"bandscribe/internal/shared"
)

// openShared starts shared corrections (internal/shared): its own consent,
// separate from contributions. A broken folder only disables sharing.
func (server *Server) openShared(router *http.ServeMux) {
	dir, err := shared.DefaultDir()
	if err == nil {
		ffmpeg := ""
		if server.runtime != nil {
			ffmpeg = server.runtime.FFmpeg()
		}
		server.shared, err = shared.NewService(dir, pipeline.Version, ffmpeg, server.sharedProjects)
	}
	if err != nil {
		log.Printf("shared corrections disabled: %v", err)
	} else {
		go server.shared.Run(context.Background(), 5*time.Minute)
	}
	router.HandleFunc("GET /api/shared", server.withShared(func(r *http.Request) (any, error) {
		return server.shared.Status(), nil
	}))
	router.HandleFunc("PUT /api/shared/consent", server.withShared(func(r *http.Request) (any, error) {
		var request struct {
			Granted *bool `json:"granted"`
		}
		if err := decode(r, &request); err != nil || request.Granted == nil {
			return nil, apiError(http.StatusBadRequest, "api.contribGrantedRequired")
		}
		return server.shared.SetConsent(*request.Granted)
	}))
	router.HandleFunc("PUT /api/shared/songs/{project}", server.withShared(func(r *http.Request) (any, error) {
		var request struct {
			OptOut bool `json:"opt_out"`
		}
		if err := decode(r, &request); err != nil {
			return nil, err
		}
		if _, err := server.projectDir(r.PathValue("project")); err != nil {
			return nil, err
		}
		return server.shared.SetOptOut(r.PathValue("project"), request.OptOut)
	}))
	router.HandleFunc("DELETE /api/shared", server.withShared(func(r *http.Request) (any, error) {
		return server.shared.Delete(r.Context(), "")
	}))
	router.HandleFunc("DELETE /api/shared/songs/{project}", server.withShared(func(r *http.Request) (any, error) {
		return server.shared.Delete(r.Context(), r.PathValue("project"))
	}))
	router.HandleFunc("GET /api/projects/{project}/shared", server.withShared(func(r *http.Request) (any, error) {
		project, err := server.sharedProject(r.PathValue("project"))
		if err != nil {
			return nil, err
		}
		return server.shared.Query(r.Context(), project, r.URL.Query().Get("refresh") == "1")
	}))
	router.HandleFunc("POST /api/projects/{project}/shared/upload", server.withShared(func(r *http.Request) (any, error) {
		project, err := server.sharedProject(r.PathValue("project"))
		if err != nil {
			return nil, err
		}
		record, err := server.shared.Upload(r.Context(), project)
		return record, sharedError(err)
	}))
	router.HandleFunc("POST /api/projects/{project}/shared/apply", server.withShared(server.applyShared))
	router.HandleFunc("POST /api/projects/{project}/shared/report", server.withShared(func(r *http.Request) (any, error) {
		var request struct {
			IDs []string `json:"ids"`
		}
		if err := decode(r, &request); err != nil || len(request.IDs) == 0 {
			return nil, apiError(http.StatusBadRequest, "api.sharedBadReport")
		}
		project, err := server.sharedProject(r.PathValue("project"))
		if err != nil {
			return nil, err
		}
		return object{"reported": len(request.IDs)}, sharedError(server.shared.Report(r.Context(), project, request.IDs))
	}))
}

func (server *Server) withShared(handler func(*http.Request) (any, error)) http.HandlerFunc {
	return jsonHandler(func(r *http.Request) (any, error) {
		if server.shared == nil {
			return nil, apiError(http.StatusServiceUnavailable, "api.sharedUnavailable")
		}
		return handler(r)
	})
}

// sharedProject is a transcribed (not imported) song that is not being re-run, with its mix.
func (server *Server) sharedProject(id string) (shared.Project, error) {
	project, err := server.contributable(id)
	if err != nil {
		return shared.Project{}, err
	}
	audio, _ := inputFile(project.Dir)
	return shared.Project{ID: project.ID, Dir: project.Dir, Title: project.Title, Audio: audio}, nil
}

func (server *Server) sharedProjects() ([]shared.Project, error) {
	projects, err := server.contributableProjects()
	if err != nil {
		return nil, err
	}
	out := make([]shared.Project, 0, len(projects))
	for _, project := range projects {
		audio, _ := inputFile(project.Dir)
		out = append(out, shared.Project{ID: project.ID, Dir: project.Dir, Title: project.Title, Audio: audio})
	}
	return out, nil
}

func sharedError(err error) error {
	switch {
	case errors.Is(err, shared.ErrNoConsent):
		return apiError(http.StatusConflict, "api.sharedNoConsent")
	case errors.Is(err, shared.ErrOptedOut):
		return apiError(http.StatusConflict, "api.sharedOptedOut")
	case errors.Is(err, shared.ErrNothingToShare):
		return apiError(http.StatusConflict, "api.contribNothing")
	}
	return err
}

// applyShared replaces bars with other people's corrections as one score
// revision, so the review's undo takes it back. Bars picked one by one count
// as the user's own correction; "apply what most agree on" does not.
func (server *Server) applyShared(r *http.Request) (any, error) {
	var request struct {
		scoreops.Version
		Choices  []shared.Choice `json:"choices"`
		Majority bool            `json:"majority"`
	}
	if err := decode(r, &request); err != nil {
		return nil, err
	}
	project, err := server.sharedProject(r.PathValue("project"))
	if err != nil {
		return nil, err
	}
	replacements, choices, err := server.shared.Replacements(project, request.Choices, request.Majority)
	if err != nil {
		return nil, apiError(http.StatusConflict, err.Error())
	}
	if len(replacements.Bars) == 0 {
		return nil, apiError(http.StatusConflict, "api.sharedNothingToApply")
	}
	options, err := json.Marshal(replacements)
	if err != nil {
		return nil, err
	}
	server.edits.Lock()
	result, err := scoreops.Edit(project.Dir, scoreops.EditRequest{Version: request.Version, Operation: "replace_bar_notes", Options: options})
	server.edits.Unlock()
	if err != nil {
		return nil, scoreOperationError(err)
	}
	if err := server.shared.Applied(project, choices, request.Majority); err != nil {
		return nil, err
	}
	view, err := server.shared.View(project)
	return object{"result": result, "view": view, "applied": len(choices)}, err
}
