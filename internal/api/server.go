package api

import (
	_ "embed"
	"github.com/clemuscle/symphony/internal/app"
	"net/http"

	"github.com/clemuscle/symphony/internal/api/handlers"
	"github.com/clemuscle/symphony/internal/auth"
	"github.com/clemuscle/symphony/internal/metrics"
	"github.com/clemuscle/symphony/internal/web"
	"github.com/clemuscle/symphony/internal/webhook"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

// NewServer : toutes les routes de Symphony
func NewServer(d *app.Deps) http.Handler {
	security := d.Security
	r := chi.NewRouter()
	r.Use(requestID)
	r.Use(middleware.RealIP)
	r.Use(requestLogger)
	r.Use(metrics.Middleware) // avant Recoverer : une panique rattrapée compte comme un 500
	r.Use(middleware.Recoverer)
	r.Use(security.CORS)

	// Health et métriques Prometheus (publics : à protéger au niveau réseau)
	r.Get("/healthz", healthz)
	r.Method(http.MethodGet, "/metrics", metrics.Handler())
	// Spécification OpenAPI de l'API (publique : elle ne décrit que des routes)
	r.Get("/api/openapi.yaml", serveOpenAPI)

	// Webhooks entrants : hors /api/v1, authentifiés par leur secret partagé
	webhooks := func() *webhook.Settings { return d.Live.Get().Webhooks }
	r.Post("/webhooks/gitlab", webhook.GitLab(webhooks, d.Runner, d.DB))
	r.Post("/webhooks/github", webhook.GitHub(webhooks, d.Runner, d.DB))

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
		r.With(viewer).Get("/services", handlers.ListServices(d))
		r.With(viewer).Get("/services/{name}", handlers.GetService(d))
		r.With(developer).Post("/services/{name}/actions/{action}", handlers.TriggerAction(d))

		// Stacks
		r.With(viewer).Get("/stacks", handlers.ListStacks(d))

		// Projets
		r.With(viewer).Get("/projects", handlers.ListProjects(d))
		r.With(developer).Post("/projects", handlers.CreateProject(d))
		r.With(admin).Delete("/projects/{name}", handlers.DeleteProject(d))
		r.With(viewer).Get("/projects/{name}/image", handlers.GetProjectImage(d))
		r.With(developer).Post("/projects/{name}/promote", handlers.Promote(d))
		r.With(developer).Post("/projects/{name}/rollback", handlers.Rollback(d))
		// Secrets des applis : l'équipe du projet (vérifiée par le handler) ;
		// leurs noms et clés seulement, jamais les valeurs
		r.With(developer).Get("/projects/{name}/secrets", handlers.ListProjectSecrets(d))
		r.With(developer).Put("/projects/{name}/secrets/{secret}", handlers.PutProjectSecret(d))
		r.With(developer).Delete("/projects/{name}/secrets/{secret}", handlers.DeleteProjectSecret(d))
		// Observabilité : santé et SLO pour tous ; journaux pour l'équipe
		r.With(viewer).Get("/projects/{name}/health", handlers.ProjectHealth(d))
		r.With(developer).Get("/projects/{name}/logs", handlers.ProjectLogs(d))

		// Environnements (staging, production…), dans l'ordre de promotion
		r.With(viewer).Get("/environments", handlers.ListEnvironments(d))
		r.With(viewer).Get("/releases", handlers.ListReleases(d))

		// Repos (liste depuis les SCM providers)
		r.With(viewer).Get("/repos", handlers.ListRepos(d))

		// Pipelines
		r.With(developer).Post("/pipelines/trigger", handlers.TriggerPipeline(d))
		r.With(viewer).Get("/pipelines/status", handlers.GetPipelineStatus(d))
		r.With(viewer).Get("/pipelines/*", handlers.ListPipelines(d))

		// Déploiements (les logs peuvent contenir des données sensibles : developer)
		r.With(viewer).Get("/deployments", handlers.ListDeployments(d))
		r.With(developer).Post("/deployments", handlers.Deploy(d))
		r.With(developer).Delete("/deployments/{id}", handlers.StopDeployment(d))
		r.With(developer).Get("/deployments/{id}/logs", handlers.GetLogs(d))
		r.With(developer).Post("/deployments/{id}/restart", handlers.RestartDeployment(d))

		// Tâches (création, déploiement, suppression, actions) et leur flux SSE
		r.With(viewer).Get("/tasks", handlers.ListTasks(d))
		r.With(viewer).Get("/tasks/events", handlers.TaskEvents(d))
		r.With(viewer).Get("/tasks/{id}", handlers.GetTask(d))
		// Approbations : un lead de l'équipe décide (vérifié par le handler) ;
		// le demandeur, developer, peut retirer sa demande
		r.With(viewer).Get("/approvals", handlers.ListApprovals(d))
		r.With(lead).Post("/tasks/{id}/approve", handlers.DecideTask(d, true))
		r.With(developer).Post("/tasks/{id}/reject", handlers.DecideTask(d, false))

		// Admin
		r.With(viewer).Get("/providers", handlers.ListProviders(d))
		r.With(viewer).Get("/identity/groups", handlers.ListIdentityGroups(d))
		r.With(admin).Post("/sync", handlers.ForceSync(d))
		r.With(admin).Get("/audit", handlers.ListAudit(d))
		r.With(admin).Get("/admin/status", handlers.AdminStatus(d))
		r.With(admin).Get("/admin/providers/check", handlers.CheckProviders(d))
	})

	// Front Vue embarqué : tout ce qui n'est pas une route de l'API
	r.Handle("/*", web.Handler())

	return r
}

func healthz(w http.ResponseWriter, r *http.Request) {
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
