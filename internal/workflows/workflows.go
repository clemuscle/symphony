package workflows

import (
	"log/slog"
	"time"

	"github.com/clemuscle/symphony/internal/app"
	"github.com/clemuscle/symphony/internal/database"
	"github.com/clemuscle/symphony/internal/metrics"
	"github.com/clemuscle/symphony/internal/tasks"
)

// Types de tâches
const (
	KindCreateProject  = "create_project"
	KindDeleteProject  = "delete_project"
	KindDeploy         = "deploy"
	KindActionWebhook  = "action_webhook"
	KindActionPipeline = "action_pipeline"
)

// Résultats des tâches (Exec.Set), lus aussi par le front (types.ts :
// TaskResult) : ce qu'une étape a fait, et ce qu'une étape rejouée retrouve
const (
	ResultRepo         = "repo"          // provider.Repo créé
	ResultPushedAt     = "pushed_at"     // premier commit poussé
	ResultPipelinesURL = "pipelines_url" // page des pipelines du repo
	ResultPipeline     = "pipeline"      // provider.Pipeline lancée
	ResultDeployment   = "deployment"    // provider.Deployment
	ResultTarget       = "target"        // DeployTarget
	ResultReleaseID    = "release_id"    // version de l'historique
	ResultRegistryURL  = "registry_url"
	ResultWebhook      = "webhook"     // abonnement aux pipelines du repo
	ResultHTTPStatus   = "http_status" // réponse du webhook d'une action
)

// flows : ce dont les étapes des tâches ont besoin. Les providers et les
// réglages sont relus à chaque étape : la configuration peut changer pendant
// une tâche.
type flows struct{ *app.Deps }

// startupTimeout : délai pour qu'un service déployé soit prêt (pull de
// l'image, synchronisation Argo CD, démarrage des pods)
var startupTimeout = 5 * time.Minute

// Register déclare les types de tâches de Symphony
func Register(deps *app.Deps) {
	r, d := deps.Runner, flows{deps}
	r.Register(tasks.Definition{Kind: KindCreateProject, Steps: []tasks.Step{
		{Label: "Repo et squelette", Run: tasks.WithParams(d.createRepo)},
		{Label: "Projet et webhook", Run: tasks.WithParams(d.registerProject)},
		{Label: "Première pipeline (image)", Run: tasks.WithParams(d.waitFirstPipeline)},
	}})
	r.Register(tasks.Definition{Kind: KindDeploy, Steps: []tasks.Step{
		{Label: "Approbation", Run: tasks.WithParams(d.awaitApproval)},
		{Label: "Déploiement", Run: tasks.WithParams(d.deploy)},
		{Label: "Démarrage du service", Run: tasks.WithParams(d.waitRunning)},
	}})
	r.Register(tasks.Definition{Kind: KindDeleteProject, Steps: []tasks.Step{
		{Label: "Déploiements", Run: tasks.WithParams(d.deleteDeployments)},
		{Label: "Secrets", Run: tasks.WithParams(d.deleteSecrets)},
		{Label: "Repo et images", Run: tasks.WithParams(d.deleteRepo)},
		{Label: "Fiche catalogue", Run: tasks.WithParams(d.deleteCatalogue)},
		{Label: "Projet", Run: tasks.WithParams(d.deleteRecord)},
	}})
	r.Register(tasks.Definition{Kind: KindActionWebhook, Steps: []tasks.Step{
		{Label: "Appel du webhook", Run: tasks.WithParams(d.callActionWebhook)},
	}})
	r.Register(tasks.Definition{Kind: KindActionPipeline, Steps: []tasks.Step{
		{Label: "Pipeline", Run: tasks.WithParams(d.runActionPipeline)},
	}})

	// Fin de tâche : métriques, et audit des échecs (la demande elle-même est
	// journalisée à la soumission, avec l'adresse de l'appelant)
	onFinish := func(t database.Task) {
		end := time.Now()
		if t.FinishedAt != nil {
			end = *t.FinishedAt
		}
		metrics.TaskFinished(t.Kind, t.Status, end.Sub(t.CreatedAt))
		if t.Status == database.TaskFailed {
			if err := d.DB.LogAudit(t.Kind+"_failed", t.Resource, map[string]any{
				"task_id": t.ID,
				"error":   t.Error,
			}, t.CreatedBy, ""); err != nil {
				slog.Warn("audit", "task", t.ID, "error", err)
			}
		}
		d.notifyFinished(t)
	}
	r.SetHooks(tasks.Hooks{OnFinish: onFinish, OnApprovalWait: d.notifyApprovalWait, OnDecision: d.notifyDecision})
}
