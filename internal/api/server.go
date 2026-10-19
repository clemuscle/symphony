package api

import (
	_ "embed"
	"log/slog"
	"net/http"

	"github.com/clemuscle/symphony/internal/api/handlers"
	"github.com/clemuscle/symphony/internal/auth"
	"github.com/clemuscle/symphony/internal/catalogue"
	"github.com/clemuscle/symphony/internal/config"
	"github.com/clemuscle/symphony/internal/database"
	"github.com/clemuscle/symphony/internal/environments"
	"github.com/clemuscle/symphony/internal/gitops"
	"github.com/clemuscle/symphony/internal/metrics"
	"github.com/clemuscle/symphony/internal/notify"
	"github.com/clemuscle/symphony/internal/provider"
	"github.com/clemuscle/symphony/internal/tasks"
	"github.com/clemuscle/symphony/internal/web"
	"github.com/clemuscle/symphony/internal/webhook"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

type Server struct {
	providers *provider.Registry
	store     *catalogue.Store
	db        *database.DB
	syncer    *gitops.Syncer
	stacks    *gitops.StackLoader
}

func NewServer(
	providers *provider.Registry,
	store *catalogue.Store,
	db *database.DB,
	syncer *gitops.Syncer,
	discovery *gitops.Discoverer,
	stacks *gitops.StackLoader,
	security *auth.Holder,
	runner *tasks.Runner,
	hooks *webhook.Holder,
	envs *environments.Holder,
	notifier *notify.Dispatcher,
	appSecrets *handlers.AppSecrets,
	observability *handlers.Observability,
	configStatus func() config.Status,
) http.Handler {
	s := &Server{
		providers: providers,
		store:     store,
		db:        db,
		syncer:    syncer,
		stacks:    stacks,
	}

	r := chi.NewRouter()
	r.Use(requestID)
	r.Use(middleware.RealIP)
	r.Use(requestLogger)
	r.Use(metrics.Middleware) // avant Recoverer : une panique rattrapée compte comme un 500
	r.Use(middleware.Recoverer)
	r.Use(security.CORS)

	// Health et métriques Prometheus (publics : à protéger au niveau réseau)
	r.Get("/healthz", s.healthz)
	r.Method(http.MethodGet, "/metrics", metrics.Handler())
	// Spécification OpenAPI de l'API (publique : elle ne décrit que des routes)
	r.Get("/api/openapi.yaml", serveOpenAPI)

	// Webhooks entrants : hors /api/v1, authentifiés par leur secret partagé
	r.Post("/webhooks/gitlab", webhook.GitLab(hooks, runner, db))
	r.Post("/webhooks/github", webhook.GitHub(hooks, runner, db))

	// Connexion OIDC (Backend-for-Frontend : le navigateur ne voit pas de jeton)
	r.Get("/auth/login", security.Login)
	r.Get("/auth/callback", security.Callback)
	r.Post("/auth/logout", security.Logout)

	// API v1 : utilisateur reconnu, puis rôle minimum par route
	viewer, developer, admin := auth.Require(auth.RoleViewer), auth.Require(auth.RoleDeveloper), auth.Require(auth.RoleAdmin)
	lead := auth.Require(auth.RoleLead)
	r.Route("/api/v1", func(r chi.Router) {
		r.Use(security.Authenticate)
		r.Get("/me", security.Me) // sans rôle : le front affiche « aucun rôle »

		// Catalogue
		r.With(viewer).Get("/services", handlers.ListServices(store))
		r.With(viewer).Get("/services/{name}", handlers.GetService(store))
		r.With(developer).Post("/services/{name}/actions/{action}", handlers.TriggerAction(store, providers, db, runner))

		// Stacks
		r.With(viewer).Get("/stacks", handlers.ListStacks(stacks))

		// Projets
		r.With(viewer).Get("/projects", handlers.ListProjects(db, store, stacks, envs))
		r.With(developer).Post("/projects", handlers.CreateProject(providers, db, stacks, envs, runner))
		r.With(admin).Delete("/projects/{name}", handlers.DeleteProject(db, runner, discovery))
		r.With(viewer).Get("/projects/{name}/image", handlers.GetProjectImage(providers, db))
		r.With(developer).Post("/projects/{name}/promote", handlers.Promote(providers, db, stacks, envs, runner))
		r.With(developer).Post("/projects/{name}/rollback", handlers.Rollback(providers, db, stacks, envs, runner))
		// Secrets des applis : l'équipe du projet (vérifiée par le handler) ;
		// leurs noms et clés seulement, jamais les valeurs
		r.With(developer).Get("/projects/{name}/secrets", handlers.ListProjectSecrets(providers, db, appSecrets))
		r.With(developer).Put("/projects/{name}/secrets/{secret}", handlers.PutProjectSecret(providers, db, appSecrets))
		r.With(developer).Delete("/projects/{name}/secrets/{secret}", handlers.DeleteProjectSecret(providers, db, appSecrets))
		// Observabilité : santé et SLO pour tous ; journaux pour l'équipe
		r.With(viewer).Get("/projects/{name}/health", handlers.ProjectHealth(providers, db, store, stacks, envs, observability))
		r.With(developer).Get("/projects/{name}/logs", handlers.ProjectLogs(providers, db, store, stacks, envs, observability))

		// Environnements (staging, production…), dans l'ordre de promotion
		r.With(viewer).Get("/environments", handlers.ListEnvironments(envs))
		r.With(viewer).Get("/releases", handlers.ListReleases(db))

		// Repos (liste depuis les SCM providers)
		r.With(viewer).Get("/repos", handlers.ListRepos(providers))

		// Pipelines
		r.With(developer).Post("/pipelines/trigger", handlers.TriggerPipeline(providers, db))
		r.With(viewer).Get("/pipelines/status", handlers.GetPipelineStatus(providers, db))
		r.With(viewer).Get("/pipelines/*", handlers.ListPipelines(db))

		// Déploiements (les logs peuvent contenir des données sensibles : developer)
		r.With(viewer).Get("/deployments", handlers.ListDeployments(providers, db))
		r.With(developer).Post("/deployments", handlers.Deploy(providers, db, stacks, envs, runner))
		r.With(developer).Delete("/deployments/{id}", handlers.StopDeployment(providers, db))
		r.With(developer).Get("/deployments/{id}/logs", handlers.GetLogs(providers, db))
		r.With(developer).Post("/deployments/{id}/restart", handlers.RestartDeployment(providers, db))

		// Tâches (création, déploiement, suppression, actions) et leur flux SSE
		r.With(viewer).Get("/tasks", handlers.ListTasks(db))
		r.With(viewer).Get("/tasks/events", handlers.TaskEvents(runner.Hub()))
		r.With(viewer).Get("/tasks/{id}", handlers.GetTask(db))
		// Approbations : un lead de l'équipe décide (vérifié par le handler) ;
		// le demandeur, developer, peut retirer sa demande
		r.With(viewer).Get("/approvals", handlers.ListApprovals(db))
		r.With(lead).Post("/tasks/{id}/approve", handlers.DecideTask(db, runner, notifier, true))
		r.With(developer).Post("/tasks/{id}/reject", handlers.DecideTask(db, runner, notifier, false))

		// Admin
		r.With(viewer).Get("/providers", handlers.ListProviders(providers))
		r.With(viewer).Get("/identity/groups", handlers.ListIdentityGroups(providers, security))
		r.With(admin).Post("/sync", handlers.ForceSync(syncer, discovery, stacks, db))
		r.With(admin).Get("/audit", handlers.ListAudit(db))
		r.With(admin).Get("/admin/status", handlers.AdminStatus(providers, configStatus, stacks, syncer, discovery))
		r.With(admin).Get("/admin/providers/check", handlers.CheckProviders(providers))
	})

	// Front Vue embarqué : tout ce qui n'est pas une route de l'API
	r.Handle("/*", web.Handler())

	slog.Info("API server configuré")
	return r
}

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	respond(w, http.StatusOK, map[string]string{
		"status": "ok",
	})
}

// openAPISpec : la spécification de l'API, tenue à jour avec les routes
// (TestOpenAPICoversRoutes)
//
//go:embed openapi.yaml
var openAPISpec []byte

func serveOpenAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.Write(openAPISpec)
}
