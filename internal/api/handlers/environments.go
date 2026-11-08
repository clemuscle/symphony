package handlers

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/clemuscle/symphony/internal/app"
	"github.com/clemuscle/symphony/internal/database"
	"github.com/clemuscle/symphony/internal/environments"
	"github.com/clemuscle/symphony/internal/gitops"
	"github.com/clemuscle/symphony/internal/provider"
	"github.com/clemuscle/symphony/internal/workflows"
	"github.com/go-chi/chi/v5"
)

// ListEnvironments : les environnements de la configuration, dans l'ordre de
// promotion
func ListEnvironments(d *app.Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		envs := d.Live.Get().Environments
		respond(w, http.StatusOK, envs)
	}
}

// projectEnvironments : les environnements avec le runtime du projet dans
// chacun (celui de sa stack si elle en change, sinon celui de la
// configuration)
func projectEnvironments(envs environments.List, stacks *gitops.StackLoader, p *database.Project) environments.List {
	out := make(environments.List, len(envs))
	stack, stackErr := stacks.GetStack(p.Stack)
	for i, e := range envs {
		if stackErr == nil {
			e.Runtime = stack.RuntimeFor(e.Name, e.Runtime)
		}
		out[i] = e
	}
	return out
}

// projectTargets : où le projet se déploie, ses environnements ; sans
// environnements configurés, un seul, sans nom, sur le runtime du projet
func projectTargets(envs environments.List, stacks *gitops.StackLoader, p *database.Project) environments.List {
	if len(envs) == 0 {
		return environments.List{{Runtime: p.RTProvider}}
	}
	return projectEnvironments(envs, stacks, p)
}

// projectTarget : l'environnement name du projet (requis s'il y en a de
// configurés) ; la réponse d'erreur est écrite sinon
func projectTarget(w http.ResponseWriter, envs environments.List, stacks *gitops.StackLoader, p *database.Project, name string) (environments.Environment, bool) {
	env, _, found := projectTargets(envs, stacks, p).Find(name)
	if !found {
		respondError(w, http.StatusBadRequest, "environment requis : "+envNames(envs))
	}
	return env, found
}

// Promote déploie dans l'environnement to l'image qui tourne, saine, dans
// l'environnement précédent : seul moyen d'atteindre un environnement protégé
func Promote(d *app.Deps) http.HandlerFunc {
	providers, db, stacks, runner := d.Providers, d.DB, d.Stacks, d.Runner
	return func(w http.ResponseWriter, r *http.Request) {
		envs := d.Live.Get().Environments
		name := chi.URLParam(r, "name")
		var req struct {
			To string `json:"to"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			respondError(w, http.StatusBadRequest, "body invalide")
			return
		}
		proj, ok := knownProject(w, r, db, name)
		if !ok {
			return
		}
		targets := projectEnvironments(envs, stacks, proj)
		to, _, found := targets.Find(req.To)
		if !found {
			respondError(w, http.StatusBadRequest, "environnement inconnu : "+req.To)
			return
		}
		from, ok := targets.Previous(to.Name)
		if !ok {
			respondError(w, http.StatusBadRequest, to.Name+" est le premier environnement : rien à promouvoir")
			return
		}

		rt, err := providers.Runtime(from.Runtime)
		if err != nil {
			respondError(w, http.StatusBadRequest, "runtime de "+from.Name+" : "+err.Error())
			return
		}
		image, tag, err := workflows.PromotionSource(rt, proj.Name, from.Name)
		if err != nil {
			ruleError(w, r, "état du déploiement en "+from.Name, err)
			return
		}
		approval := needsApproval(r, to, proj)
		submit(w, r, runner, db, workflows.KindDeploy, proj.Name, workflows.DeployParams{
			ProjectName:  proj.Name,
			Environment:  to.Name,
			Image:        image,
			Tag:          tag,
			Port:         proj.Port,
			Runtime:      to.Runtime,
			Origin:       database.OriginPromotion,
			PromotedFrom: from.Name,
			Approval:     approval,
		}, map[string]any{
			"promotion": from.Name + " → " + to.Name,
			"image":     provider.ImageRef(image, tag),
			"provider":  to.Runtime,
			"approval":  approval,
		})
	}
}

// ─── Historique et retour arrière ────────────────────────────────────────────

// ListReleases : l'historique des déploiements (?project=, ?environment=,
// ?latest=true pour la dernière version de chaque projet dans chaque
// environnement : la matrice versions × environnements)
func ListReleases(d *app.Deps) http.HandlerFunc {
	db := d.DB
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		limit, ok := queryLimit(w, r, 50, 500)
		if !ok {
			return
		}
		f := database.ReleaseFilter{Project: q.Get("project"), Latest: q.Get("latest") == "true", Limit: limit}
		if q.Has("environment") {
			env := q.Get("environment")
			f.Environment = &env
		}
		list, err := db.ListReleases(f)
		if err != nil {
			internalError(w, r, err)
			return
		}
		respond(w, http.StatusOK, list)
	}
}

// Rollback redéploie dans un environnement une version qui y a déjà tourné :
// release_id, sinon la plus récente dont l'image diffère de celle en place.
// Un environnement protégé l'accepte (la version y est déjà passée) ;
// l'approbation, elle, s'applique comme à un déploiement.
func Rollback(d *app.Deps) http.HandlerFunc {
	providers, db, stacks, runner := d.Providers, d.DB, d.Stacks, d.Runner
	return func(w http.ResponseWriter, r *http.Request) {
		envs := d.Live.Get().Environments
		name := chi.URLParam(r, "name")
		var req struct {
			Environment string `json:"environment"`
			ReleaseID   int    `json:"release_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			respondError(w, http.StatusBadRequest, "body invalide")
			return
		}
		proj, ok := knownProject(w, r, db, name)
		if !ok {
			return
		}
		env, ok := projectTarget(w, envs, stacks, proj, req.Environment)
		if !ok {
			return
		}
		rt, err := providers.Runtime(env.Runtime)
		if err != nil {
			respondError(w, http.StatusBadRequest, "runtime : "+err.Error())
			return
		}
		history, err := db.ListReleases(database.ReleaseFilter{Project: proj.Name, Environment: &env.Name, Limit: 200})
		if err != nil {
			internalError(w, r, err)
			return
		}

		target, current, err := workflows.RollbackTarget(rt, history, proj.Name, env.Name, req.ReleaseID)
		if err != nil {
			ruleError(w, r, "état du déploiement", err)
			return
		}
		approval := needsApproval(r, env, proj)
		submit(w, r, runner, db, workflows.KindDeploy, proj.Name, workflows.DeployParams{
			ProjectName: proj.Name,
			Environment: env.Name,
			Image:       target.Image,
			Tag:         target.Tag,
			Port:        proj.Port,
			Runtime:     rt.ID(),
			Origin:      database.OriginRollback,
			Approval:    approval,
		}, map[string]any{
			"rollback":    current + " → " + provider.ImageRef(target.Image, target.Tag),
			"release_id":  target.ID,
			"environment": env.Name,
			"provider":    rt.ID(),
			"approval":    approval,
		})
	}
}

// ruleError : un refus des règles de déploiement (409, 404 pour une version
// absente), sinon une erreur du provider (what)
func ruleError(w http.ResponseWriter, r *http.Request, what string, err error) {
	var refusal *workflows.Refusal
	switch {
	case errors.As(err, &refusal) && refusal.NotFound:
		respondError(w, http.StatusNotFound, refusal.Reason)
	case errors.As(err, &refusal):
		respondError(w, http.StatusConflict, refusal.Reason)
	default:
		providerError(w, r, what, err)
	}
}
