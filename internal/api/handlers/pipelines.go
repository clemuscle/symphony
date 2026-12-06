package handlers

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/clemuscle/symphony/internal/app"
	"github.com/clemuscle/symphony/internal/database"
	"github.com/go-chi/chi/v5"
)

// TriggerPipeline relance la pipeline d'un projet, sur son repo et avec son
// CI, sans variables : une pipeline paramétrée passe par une action Day-2,
// dont les entrées sont déclarées et validées
func TriggerPipeline(d *app.Deps) http.HandlerFunc {
	providers, db := d.Providers, d.DB
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Project string `json:"project"`
			Ref     string `json:"ref"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			respondError(w, http.StatusBadRequest, "body invalide")
			return
		}
		if req.Project == "" {
			respondError(w, http.StatusBadRequest, "project requis")
			return
		}
		proj, ok := authorizeProject(w, r, db, req.Project)
		if !ok {
			return
		}
		if proj == nil || proj.RepoPath == "" {
			respondError(w, http.StatusNotFound, "projet introuvable : "+req.Project)
			return
		}
		if req.Ref == "" {
			req.Ref = proj.Branch
		}
		ci, err := providers.CI(proj.CIProvider)
		if err != nil {
			respondError(w, http.StatusBadRequest, "ci provider: "+err.Error())
			return
		}

		pipeline, err := ci.TriggerPipeline(proj.RepoPath, req.Ref, nil)
		if err != nil {
			providerError(w, r, "lancement de la pipeline", err)
			return
		}

		if err := db.RecordPipeline(proj.RepoPath, ci.ID(), database.PipelineManual, userID(r), *pipeline); err != nil {
			slog.Warn("historique des pipelines", "project", proj.Name, "error", err)
		}
		audit(db, r, "trigger_pipeline", proj.Name, map[string]any{
			"ref":         req.Ref,
			"ci_provider": ci.ID(),
			"pipeline_id": pipeline.ID,
		})

		respond(w, http.StatusOK, pipeline)
	}
}

func GetPipelineStatus(d *app.Deps) http.HandlerFunc {
	providers, db := d.Providers, d.DB
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		repoPath := q.Get("repo")
		pipelineID := q.Get("id")
		ciID := q.Get("provider")

		if repoPath == "" || pipelineID == "" {
			respondError(w, http.StatusBadRequest, "repo et id requis")
			return
		}

		ci, err := providers.CI(ciID)
		if err != nil {
			respondError(w, http.StatusBadRequest, "ci provider: "+err.Error())
			return
		}

		pipeline, err := ci.GetPipeline(repoPath, pipelineID)
		if err != nil {
			providerError(w, r, "état de la pipeline", err)
			return
		}

		if err := db.UpdatePipelineStatus(pipelineID, pipeline.Status); err != nil {
			slog.Warn("historique des pipelines", "pipeline", pipelineID, "error", err)
		}
		respond(w, http.StatusOK, pipeline)
	}
}

func ListPipelines(d *app.Deps) http.HandlerFunc {
	db := d.DB
	return func(w http.ResponseWriter, r *http.Request) {
		// wildcard : le nom de projet contient un "/" (ex. root/mon-projet)
		project := chi.URLParam(r, "*")
		pipelines, err := db.ListPipelines(project, 20)
		if err != nil {
			internalError(w, r, err)
			return
		}
		if pipelines == nil {
			pipelines = []database.Pipeline{}
		}
		respond(w, http.StatusOK, pipelines)
	}
}
