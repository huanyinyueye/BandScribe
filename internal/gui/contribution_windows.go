package gui

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"bandscribe/internal/contrib"
	"bandscribe/internal/pipeline"
)

// openContribution starts the consent-gated contribution worker. A broken
// contribution folder only disables contribution, never the app.
func (server *Server) openContribution(router *http.ServeMux) {
	dir, err := contrib.DefaultDir()
	if err == nil {
		server.contrib, err = contrib.NewService(dir, pipeline.Version, server.contributableProjects)
	}
	if err != nil {
		log.Printf("contribution disabled: %v", err)
	} else {
		go server.contrib.Run(context.Background(), 5*time.Minute)
	}
	router.HandleFunc("GET /api/contribution", server.withContribution(func(r *http.Request) (any, error) {
		return server.contrib.Status(), nil
	}))
	router.HandleFunc("PUT /api/contribution/consent", server.withContribution(func(r *http.Request) (any, error) {
		var request struct {
			Granted *bool `json:"granted"`
		}
		if err := decode(r, &request); err != nil || request.Granted == nil {
			return nil, apiError(http.StatusBadRequest, "api.contribGrantedRequired")
		}
		return server.contrib.SetConsent(*request.Granted)
	}))
	router.HandleFunc("PUT /api/contribution/songs/{project}", server.withContribution(func(r *http.Request) (any, error) {
		var request struct {
			OptOut bool `json:"opt_out"`
		}
		if err := decode(r, &request); err != nil {
			return nil, err
		}
		if _, err := server.projectDir(r.PathValue("project")); err != nil {
			return nil, err
		}
		return server.contrib.SetOptOut(r.PathValue("project"), request.OptOut)
	}))
	router.HandleFunc("GET /api/projects/{project}/contribution/preview", server.withContribution(server.previewContribution))
	router.HandleFunc("POST /api/projects/{project}/contribution", server.withContribution(server.contributeNow))
	router.HandleFunc("POST /api/contribution/send", server.withContribution(func(r *http.Request) (any, error) {
		server.contrib.Flush(r.Context(), true)
		return server.contrib.Status(), nil
	}))
	router.HandleFunc("DELETE /api/contribution", server.withContribution(func(r *http.Request) (any, error) {
		return server.contrib.Delete(r.Context(), "")
	}))
	router.HandleFunc("DELETE /api/contribution/{id}", server.withContribution(func(r *http.Request) (any, error) {
		return server.contrib.Delete(r.Context(), r.PathValue("id"))
	}))
	router.HandleFunc("GET /api/contribution/{id}/bundle", func(w http.ResponseWriter, r *http.Request) {
		if server.contrib == nil {
			writeError(w, apiError(http.StatusServiceUnavailable, "api.contribUnavailable"))
			return
		}
		envelope, err := server.contrib.Envelope(r.PathValue("id"))
		if errors.Is(err, os.ErrNotExist) {
			err = apiError(http.StatusNotFound, "api.contribNoBundle")
		}
		if err != nil {
			writeError(w, err)
			return
		}
		name := "bandscribe-contribution-" + r.PathValue("id")[:8] + ".bsc"
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
		w.Header().Set("Content-Length", strconv.Itoa(len(envelope)))
		_, _ = w.Write(envelope)
	})
}

func (server *Server) withContribution(handler func(*http.Request) (any, error)) http.HandlerFunc {
	return jsonHandler(func(r *http.Request) (any, error) {
		if server.contrib == nil {
			return nil, apiError(http.StatusServiceUnavailable, "api.contribUnavailable")
		}
		return handler(r)
	})
}

// contributable resolves a transcribed (not imported) song that is not being re-run.
func (server *Server) contributable(id string) (contrib.Project, error) {
	dir, err := server.projectDir(id)
	if err != nil {
		return contrib.Project{}, err
	}
	var meta struct {
		Name string `json:"name"`
		Kind string `json:"kind"`
	}
	if valid, err := readJSON(filepath.Join(dir, "project.json"), &meta); err != nil || !valid {
		return contrib.Project{}, apiError(http.StatusNotFound, "unknown project")
	}
	if meta.Kind == "score" {
		return contrib.Project{}, apiError(http.StatusConflict, "api.contribImported")
	}
	if server.jobs.active(id) != nil {
		return contrib.Project{}, apiError(http.StatusConflict, "api.contribWaitJob")
	}
	return contrib.Project{ID: id, Dir: dir, Title: meta.Name}, nil
}

func (server *Server) contributableProjects() ([]contrib.Project, error) {
	entries, err := os.ReadDir(server.projects.Name())
	if err != nil {
		return nil, err
	}
	var projects []contrib.Project
	for _, entry := range entries {
		if project, err := server.contributable(entry.Name()); err == nil {
			projects = append(projects, project)
		}
	}
	return projects, nil
}

func contributionError(err error) error {
	switch {
	case errors.Is(err, contrib.ErrNothingToShare):
		return apiError(http.StatusConflict, "api.contribNothing")
	case errors.Is(err, contrib.ErrNoConsent):
		return apiError(http.StatusConflict, "api.contribNoConsent")
	case errors.Is(err, contrib.ErrOptedOut):
		return apiError(http.StatusConflict, "api.contribOptedOut")
	}
	return err
}

// previewContribution builds the bundle locally and returns exactly the JSON
// that would be sealed, so the user can see what leaves the machine.
func (server *Server) previewContribution(r *http.Request) (any, error) {
	project, err := server.contributable(r.PathValue("project"))
	if err != nil {
		return nil, err
	}
	plain, summary, err := server.contrib.Preview(r.Context(), project)
	if err != nil {
		return nil, contributionError(err)
	}
	return object{"summary": summary, "bundle": json.RawMessage(plain)}, nil
}

func (server *Server) contributeNow(r *http.Request) (any, error) {
	project, err := server.contributable(r.PathValue("project"))
	if err != nil {
		return nil, err
	}
	record, err := server.contrib.Contribute(r.Context(), project, true)
	if err != nil {
		return nil, contributionError(err)
	}
	server.contrib.Flush(r.Context(), true)
	status := server.contrib.Status()
	for _, latest := range status.Records {
		if latest.ContributionID == record.ContributionID {
			record = latest
		}
	}
	return object{"record": record, "status": status}, nil
}
