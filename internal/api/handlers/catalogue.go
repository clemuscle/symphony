package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/clemuscle/symphony/internal/app"
	"github.com/clemuscle/symphony/internal/catalogue"
	"github.com/clemuscle/symphony/internal/provider"
	"github.com/clemuscle/symphony/internal/workflows"
	"github.com/go-chi/chi/v5"
)

func ListServices(d *app.Deps) http.HandlerFunc {
	store := d.Store
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		services := store.Search(
			q.Get("q"),
			q.Get("tier"),
			q.Get("lifecycle"),
		)
		if services == nil {
			services = []catalogue.Service{}
		}
		respond(w, http.StatusOK, services)
	}
}

func GetService(d *app.Deps) http.HandlerFunc {
	store := d.Store
	return func(w http.ResponseWriter, r *http.Request) {
		name := chi.URLParam(r, "name")
		svc, ok := store.Get(name)
		if !ok {
			respondError(w, http.StatusNotFound, "service introuvable: "+name)
			return
		}
		respond(w, http.StatusOK, svc)
	}
}

func TriggerAction(d *app.Deps) http.HandlerFunc {
	store, providers, db, runner := d.Store, d.Providers, d.DB, d.Runner
	return func(w http.ResponseWriter, r *http.Request) {
		svcName := chi.URLParam(r, "name")
		actionName := chi.URLParam(r, "action")

		svc, ok := store.Get(svcName)
		if !ok {
			respondError(w, http.StatusNotFound, "service introuvable: "+svcName)
			return
		}
		// La fiche porte le nom du projet
		proj, ok := authorizeProject(w, r, db, svcName)
		if !ok {
			return
		}

		var action *catalogue.Action
		for i := range svc.Spec.Actions {
			if svc.Spec.Actions[i].Name == actionName {
				action = &svc.Spec.Actions[i]
				break
			}
		}
		if action == nil {
			respondError(w, http.StatusNotFound, "action introuvable: "+actionName)
			return
		}

		// Body vide autorisé (action sans inputs)
		raw := map[string]any{}
		if err := json.NewDecoder(r.Body).Decode(&raw); err != nil && !errors.Is(err, io.EOF) {
			respondError(w, http.StatusBadRequest, "body invalide")
			return
		}
		inputs, err := resolveInputs(action.Inputs, raw)
		if err != nil {
			respondError(w, http.StatusBadRequest, err.Error())
			return
		}

		// Une action à la fois par service ; elle s'exécute en tâche (202)
		resource := svcName
		switch {
		case action.WebhookURL != "":
			submit(w, r, runner, db, workflows.KindActionWebhook, resource, workflows.ActionParams{
				Service:    svcName,
				Action:     actionName,
				Inputs:     inputs,
				WebhookURL: action.WebhookURL,
			}, map[string]any{"action": actionName, "mode": "webhook", "inputs": inputs})

		case action.CIProvider != "":
			// Le repo est celui du projet, jamais celui que dit la fiche : un
			// repo pourrait sinon lancer les pipelines d'un autre
			if proj == nil || proj.RepoPath == "" {
				respondError(w, http.StatusBadRequest, "action pipeline : projet sans repo connu de Symphony")
				return
			}
			repoPath := proj.RepoPath
			ci, err := providers.Lookup(provider.KindCI, action.CIProvider)
			if err != nil {
				respondError(w, http.StatusBadRequest, "ci provider: "+err.Error())
				return
			}
			scm, err := providers.Lookup(provider.KindSCM, proj.SCMProvider)
			if err != nil {
				respondError(w, http.StatusBadRequest, "scm provider: "+err.Error())
				return
			}
			if err := provider.CheckCompatible(scm, ci); err != nil {
				respondError(w, http.StatusBadRequest, err.Error())
				return
			}

			vars := make(map[string]string, len(inputs)+3)
			for k, v := range inputs {
				vars[k] = v
			}
			vars["SYMPHONY_SERVICE"] = svcName
			vars["SYMPHONY_ACTION"] = actionName
			if action.Pipeline != "" {
				vars["SYMPHONY_PIPELINE"] = action.Pipeline
			}
			submit(w, r, runner, db, workflows.KindActionPipeline, resource, workflows.ActionParams{
				Service:    svcName,
				Action:     actionName,
				Inputs:     inputs,
				CIProvider: ci.ID,
				Repo:       repoPath,
				Ref:        proj.Branch,
				Vars:       vars,
			}, map[string]any{"action": actionName, "mode": "pipeline", "ci_provider": ci.ID, "repo": repoPath, "inputs": inputs})

		default:
			respondError(w, http.StatusBadRequest, "action non configurée : définir webhook_url ou ci_provider")
		}
	}
}

// resolveInputs valide les valeurs reçues contre les inputs déclarés par l'action :
// défauts, champs requis, entiers et bornes, options. Les clés non déclarées sont
// refusées : en mode pipeline, elles deviendraient des variables CI arbitraires
// (et pourraient écraser CI_REGISTRY_IMAGE, etc.).
func resolveInputs(declared []catalogue.Input, raw map[string]any) (map[string]string, error) {
	known := make(map[string]bool, len(declared))
	for _, in := range declared {
		known[in.ID] = true
	}
	for k := range raw {
		if !known[k] {
			return nil, fmt.Errorf("input inconnu: %s", k)
		}
	}

	out := make(map[string]string, len(declared))
	for _, in := range declared {
		val := ""
		if v, ok := raw[in.ID]; ok && v != nil {
			val = strings.TrimSpace(fmt.Sprint(v))
		}
		if val == "" {
			val = in.Default
		}
		if val == "" {
			if in.Required {
				return nil, fmt.Errorf("input requis: %s", in.ID)
			}
			continue
		}

		if in.Type == "integer" {
			n, err := strconv.Atoi(val)
			if err != nil {
				return nil, fmt.Errorf("input %s: entier attendu, reçu %q", in.ID, val)
			}
			if in.Min != nil && n < *in.Min {
				return nil, fmt.Errorf("input %s: minimum %d", in.ID, *in.Min)
			}
			if in.Max != nil && n > *in.Max {
				return nil, fmt.Errorf("input %s: maximum %d", in.ID, *in.Max)
			}
		}
		if len(in.Options) > 0 && !slices.Contains(in.Options, val) {
			return nil, fmt.Errorf("input %s: valeur %q hors options %v", in.ID, val, in.Options)
		}
		out[in.ID] = val
	}
	return out, nil
}
