package handlers

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/clemuscle/symphony/internal/app"
	"github.com/clemuscle/symphony/internal/auth"
	"github.com/clemuscle/symphony/internal/catalogue"
	"github.com/clemuscle/symphony/internal/database"
	"github.com/clemuscle/symphony/internal/environments"
	"github.com/clemuscle/symphony/internal/gitops"
	"github.com/clemuscle/symphony/internal/provider"
	"github.com/clemuscle/symphony/internal/workflows"
	"github.com/go-chi/chi/v5"
)

// CreateProjectRequest : la demande de création d'un projet
type CreateProjectRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Namespace   string `json:"namespace"`
	Stack       string `json:"stack"`
	// Parameters : valeurs des paramètres de la stack (spec.parameters)
	Parameters      map[string]any `json:"parameters"`
	Port            int            `json:"port"`
	SCMProvider     string         `json:"scm_provider"`
	RuntimeProvider string         `json:"runtime_provider"`

	// Équipe propriétaire : ses membres (et les admins) déploient le projet et
	// lancent ses actions. Défaut : la seule équipe du créateur. Reprise dans
	// la fiche catalogue (catalog-info.yaml), modifiable ensuite dans Git.
	Owner string `json:"owner"`

	// Fiche catalogue (catalogue.Tiers, catalogue.Lifecycles)
	Tier      string `json:"tier"`
	Lifecycle string `json:"lifecycle"`
}

// CreateProject valide la demande puis lance la création en tâche (202) :
// repo, squelette, fiche catalogue, webhook et première pipeline
func CreateProject(d *app.Deps) http.HandlerFunc {
	providers, db, stacks, runner := d.Providers, d.DB, d.Stacks, d.Runner
	return func(w http.ResponseWriter, r *http.Request) {
		envs := d.Live.Get().Environments
		var req CreateProjectRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			respondError(w, http.StatusBadRequest, "body invalide: "+err.Error())
			return
		}

		req.Name = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(req.Name), " ", "-"))
		if err := provider.CheckName("name", req.Name); err != nil {
			respondError(w, http.StatusBadRequest, err.Error())
			return
		}
		if req.Port == 0 {
			req.Port = provider.DefaultPort
		}
		owner, err := projectTeam(auth.UserFrom(r.Context()), strings.TrimSpace(req.Owner))
		if err != nil {
			respondError(w, http.StatusForbidden, err.Error())
			return
		}
		req.Owner = owner
		req.Tier = cmp.Or(req.Tier, catalogue.DefaultTier)
		req.Lifecycle = cmp.Or(req.Lifecycle, catalogue.DefaultLifecycle)
		if !slices.Contains(catalogue.Tiers, req.Tier) {
			respondError(w, http.StatusBadRequest, fmt.Sprintf("tier invalide : %s attendu", strings.Join(catalogue.Tiers, ", ")))
			return
		}
		if !slices.Contains(catalogue.Lifecycles, req.Lifecycle) {
			respondError(w, http.StatusBadRequest, fmt.Sprintf("lifecycle invalide : %s attendu", strings.Join(catalogue.Lifecycles, ", ")))
			return
		}

		stack, err := stacks.GetStack(req.Stack)
		if err != nil {
			respondError(w, http.StatusBadRequest, "stack introuvable: "+req.Stack)
			return
		}
		// Défauts, valeurs verrouillées et conditions, validés par le JSON
		// Schema de la stack : la tâche reçoit les valeurs complètes
		if req.Parameters, err = stack.Resolve(req.Parameters); err != nil {
			respondError(w, http.StatusBadRequest, err.Error())
			return
		}
		scm, err := providers.Lookup(provider.KindSCM, cmp.Or(req.SCMProvider, stack.SCMProvider))
		if err != nil {
			respondError(w, http.StatusBadRequest, "scm provider: "+err.Error())
			return
		}
		ci, err := providers.Lookup(provider.KindCI, stack.CIProvider)
		if err != nil {
			respondError(w, http.StatusBadRequest, "ci provider: "+err.Error())
			return
		}
		// La CI de la stack est propre à son CI : changer de SCM vers une autre
		// plateforme donnerait un repo dont la CI ne tourne pas
		if err := provider.CheckCompatible(scm, ci); err != nil {
			respondError(w, http.StatusBadRequest, err.Error())
			return
		}
		runtime := cmp.Or(req.RuntimeProvider, stack.RTProvider)
		if err := checkInfraRuntimes(providers, envs, stack, req.Parameters, runtime); err != nil {
			respondError(w, http.StatusBadRequest, err.Error())
			return
		}
		if _, err := db.GetProjectByName(req.Name); err == nil {
			respondError(w, http.StatusConflict, "le projet existe déjà: "+req.Name)
			return
		} else if !errors.Is(err, sql.ErrNoRows) {
			internalError(w, r, err)
			return
		}

		submit(w, r, runner, db, workflows.KindCreateProject, req.Name, workflows.CreateParams{
			Name: req.Name, Description: req.Description, Namespace: req.Namespace, Stack: stack.ID,
			Parameters: req.Parameters, Port: req.Port,
			Owner: req.Owner, Tier: req.Tier, Lifecycle: req.Lifecycle,
			SCMProvider: scm.ID, CIProvider: ci.ID, RuntimeProvider: runtime,
		}, map[string]any{
			"stack":    stack.ID,
			"language": stack.Language,
			"scm":      scm.ID,
		})
	}
}

// checkInfraRuntimes : l'infra d'une stack (manifests d'opérateurs) ne
// s'applique que sur Kubernetes ; un projet qui l'aurait est refusé si l'un de
// ses environnements tourne sur un autre runtime, avant de créer son repo
func checkInfraRuntimes(providers *provider.Registry, envs environments.List, stack *gitops.Stack, params map[string]any, runtime string) error {
	if stack.InfraKept(params) == nil {
		return nil
	}
	targets := map[string]string{} // environnement → runtime
	if list := envs; len(list) > 0 {
		for _, e := range list {
			targets[e.Name] = stack.RuntimeFor(e.Name, e.Runtime)
		}
	} else {
		targets[""] = runtime
	}
	for env, id := range targets {
		rt, err := providers.Runtime(id)
		if err != nil {
			return fmt.Errorf("runtime %s : %w", id, err)
		}
		if !rt.Kubernetes() {
			where := "le runtime " + rt.ID()
			if env != "" {
				where = fmt.Sprintf("l'environnement %s tourne sur %s (%s)", env, rt.ID(), rt.Type())
			}
			return fmt.Errorf("cette stack crée son infra (manifests d'opérateurs) sur Kubernetes, mais %s : choisir une stack sans infra, ou en désactiver l'option", where)
		}
	}
	return nil
}

// projectTeam : l'équipe propriétaire d'un nouveau projet. Un developer
// choisit parmi ses équipes (la seule, par défaut) ; un admin peut nommer
// n'importe quelle équipe. Authentification désactivée : saisie libre.
func projectTeam(u *auth.User, owner string) (string, error) {
	if u == nil {
		return "", errors.New("utilisateur inconnu")
	}
	if u.Role.AtLeast(auth.RoleAdmin) {
		if owner == "" && len(u.Teams) == 1 {
			return u.Teams[0], nil
		}
		if owner == "" {
			return u.Name, nil // anonyme (authentification désactivée) ou admin sans équipe
		}
		return owner, nil
	}
	if owner == "" {
		switch len(u.Teams) {
		case 0:
			return "", errors.New("vous n'êtes membre d'aucune équipe : un projet doit appartenir à une équipe")
		case 1:
			return u.Teams[0], nil
		default:
			return "", fmt.Errorf("owner requis : l'une de vos équipes (%s)", strings.Join(u.Teams, ", "))
		}
	}
	if !u.InTeam(owner) {
		return "", fmt.Errorf("vous n'êtes pas membre de l'équipe %s (vos équipes : %s)", owner, strings.Join(u.Teams, ", "))
	}
	return owner, nil
}

// DeleteProject lance la suppression en tâche et répond 202 : GitLab purge
// le container registry de façon asynchrone, ce qui peut prendre plusieurs
// minutes. Pendant ce temps, ListProjects marque le projet "deleting".
// Un projet découvert est seulement retiré de Symphony (ses déploiements
// compris) : son repo et ses images restent. Tant que sa source le donne, le
// retirer ne sert à rien : le scan suivant le reprendrait.
func DeleteProject(d *app.Deps) http.HandlerFunc {
	db, runner, discovery := d.DB, d.Runner, d.Discovery
	return func(w http.ResponseWriter, r *http.Request) {
		name := chi.URLParam(r, "name")
		proj, ok := getProject(w, r, db, name)
		if !ok {
			return
		}
		discovered := proj.DiscoveredFrom != ""
		if discovered && discovery.Matched(name) {
			respondError(w, http.StatusConflict, fmt.Sprintf(
				"projet découvert dans %s : le scan suivant le reprendrait. Retirer sa fiche du repo %s, "+
					"ou l'exclure (catalogue.discovery.sources[].exclude), puis le retirer de Symphony", proj.DiscoveredFrom, proj.RepoPath))
			return
		}
		submit(w, r, runner, db, workflows.KindDeleteProject, name, workflows.DeleteParams{
			Name:        proj.Name,
			RepoPath:    proj.RepoPath,
			SCMProvider: proj.SCMProvider,
			RegProvider: proj.RegProvider,
			KeepRepo:    discovered,
		}, map[string]any{"repo": proj.RepoPath, "keep_repo": discovered})
	}
}

// projectView : un projet et sa fiche catalogue (absente si son repo n'en a pas)
type projectView struct {
	database.Project
	Service *catalogue.Service `json:"service"`
	// Environnements du projet, avec son runtime dans chacun
	Environments []environments.Environment `json:"environments"`
	// Deleting : une suppression est en cours
	Deleting bool `json:"deleting,omitempty"`
	// Platform : la forge du repo (gitlab, github) ; Links : ses pages
	Platform string       `json:"platform"`
	Links    projectLinks `json:"links"`
}

// projectLinks : les pages du projet dans sa forge
type projectLinks struct {
	Repo      string `json:"repo"`
	Pipelines string `json:"pipelines,omitempty"`
	Fiche     string `json:"fiche,omitempty"` // la fiche, à modifier dans le repo
}

// view : le projet p tel que le voit l'interface
func view(d *app.Deps, p database.Project, envs environments.List, deleting bool) projectView {
	v := projectView{Project: p, Environments: projectEnvironments(envs, d.Stacks, &p), Deleting: deleting}
	if svc, ok := d.Store.Get(p.Name); ok {
		v.Service = &svc
	}
	// URL web du repo : la fiche la donne, sinon on la déduit de l'URL de clone
	v.Links.Repo = strings.TrimSuffix(p.RepoURL, ".git")
	if v.Service != nil && v.Service.Spec.Repo != "" {
		v.Links.Repo = v.Service.Spec.Repo
	}
	if scm, err := d.Providers.SCM(p.SCMProvider); err == nil {
		v.Platform = scm.Platform()
		v.Links.Fiche = scm.FileURL(v.Links.Repo, p.Branch, d.Syncer.File())
	}
	if ci, err := d.Providers.CI(p.CIProvider); err == nil {
		v.Links.Pipelines = ci.PipelinesURL(v.Links.Repo)
	}
	return v
}

func ListProjects(d *app.Deps) http.HandlerFunc {
	db := d.DB
	return func(w http.ResponseWriter, r *http.Request) {
		envs := d.Live.Get().Environments
		projects, err := db.ListProjects()
		if err != nil {
			internalError(w, r, err)
			return
		}
		// Suppressions en cours : tâches delete_project non terminées
		active, err := db.ListTasks(database.TaskFilter{Unfinished: true})
		if err != nil {
			internalError(w, r, err)
			return
		}
		deleting := map[string]bool{}
		for _, t := range active {
			if t.Kind == workflows.KindDeleteProject {
				deleting[t.Resource] = true
			}
		}
		views := make([]projectView, len(projects))
		for i, p := range projects {
			views[i] = view(d, p, envs, deleting[p.Name])
		}
		respond(w, http.StatusOK, views)
	}
}

// GetProjectImage renvoie l'image du projet dans son registry et ses tags,
// pour préremplir un déploiement
func GetProjectImage(d *app.Deps) http.HandlerFunc {
	providers, db := d.Providers, d.DB
	return func(w http.ResponseWriter, r *http.Request) {
		name := chi.URLParam(r, "name")
		proj, ok := getProject(w, r, db, name)
		if !ok {
			return
		}
		// Projets créés avant le registry provider : registry par défaut
		reg, err := providers.GetRegistry(proj.RegProvider)
		if err != nil {
			respondError(w, http.StatusNotFound, "registry provider: "+err.Error())
			return
		}
		tags, err := reg.ListTags(proj.RepoPath)
		if errors.Is(err, provider.ErrNotFound) {
			respondError(w, http.StatusNotFound, "repo introuvable dans le registry: "+proj.RepoPath)
			return
		}
		if err != nil {
			providerError(w, r, "tags du registry", err)
			return
		}
		respond(w, http.StatusOK, map[string]any{
			"registry_provider": reg.ID(),
			"image":             reg.GetImageURL(proj.RepoPath),
			"tags":              tags,
			"port":              proj.Port,
			"runtime_provider":  proj.RTProvider,
		})
	}
}

func ListRepos(d *app.Deps) http.HandlerFunc {
	providers := d.Providers
	return func(w http.ResponseWriter, r *http.Request) {
		scmID := r.URL.Query().Get("provider")
		scm, err := providers.SCM(scmID)
		if err != nil {
			respondError(w, http.StatusBadRequest, err.Error())
			return
		}
		repos, err := scm.ListRepos()
		if err != nil {
			providerError(w, r, "liste des repos", err)
			return
		}
		respond(w, http.StatusOK, repos)
	}
}
