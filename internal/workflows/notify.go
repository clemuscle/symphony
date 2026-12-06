package workflows

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"

	"github.com/clemuscle/symphony/internal/database"
	"github.com/clemuscle/symphony/internal/notify"
	"github.com/clemuscle/symphony/internal/provider"
	"github.com/clemuscle/symphony/internal/tasks"
)

// ─── Notifications des équipes ───────────────────────────────────────────────

// describeDeploy : « <projet> en <env> » et l'image, lus dans le résultat
// « target » de la tâche
func describeDeploy(t database.Task) (where string, target DeployTarget) {
	var result map[string]json.RawMessage
	err := json.Unmarshal(t.Result, &result)
	if raw := result[ResultTarget]; err == nil && raw != nil {
		err = json.Unmarshal(raw, &target)
	}
	if err != nil && len(t.Result) > 0 {
		slog.Warn("notification : cible du déploiement illisible", "task", t.ID, "error", err)
	}
	where = t.Resource
	if target.Environment != "" {
		where += " en " + target.Environment
	}
	return where, target
}

// verb : ce que fait la tâche de déploiement, selon son origine
func (t DeployTarget) verb() string {
	switch t.Origin {
	case database.OriginPromotion:
		return "promotion depuis " + t.PromotedFrom
	case database.OriginRollback:
		return "retour arrière"
	}
	return "déploiement"
}

// projectLink : la page du projet dans Symphony
func projectLink(n *notify.Dispatcher, project string) string {
	return n.Link("/?project=" + url.QueryEscape(project))
}

// notifyApprovalWait : un déploiement attend un lead de l'équipe
func (d flows) notifyApprovalWait(t database.Task) {
	if d.Notify == nil {
		return
	}
	where, target := describeDeploy(t)
	d.Notify.Send(d.DB.ProjectTeam(t.Resource), provider.Notification{
		Title: "Approbation demandée : " + where,
		Text:  fmt.Sprintf("%s demande %s %s (%s). Un lead de l'équipe l'approuve ou la refuse dans Symphony.", t.CreatedBy, articleFor(target), target.Image, target.verb()),
		URL:   d.Notify.Link("/tasks"),
		Level: provider.NotifyApproval,
	})
}

func articleFor(target DeployTarget) string {
	if target.Origin == database.OriginRollback {
		return "le retour à"
	}
	return "le déploiement de"
}

// notifyDecision : un lead a approuvé ou refusé un déploiement (le demandeur
// peut aussi retirer sa demande)
func (d flows) notifyDecision(t database.Task, dec tasks.Decision) {
	if d.Notify == nil {
		return
	}
	n := d.Notify
	where, target := describeDeploy(t)
	n.Send(d.DB.ProjectTeam(t.Resource), func() provider.Notification {
		if dec.Approved {
			return provider.Notification{
				Title: "Approuvé : " + where,
				Text:  fmt.Sprintf("%s approuve %s (%s) demandé par %s.", dec.By, target.Image, target.verb(), t.CreatedBy),
				URL:   projectLink(n, t.Resource),
				Level: provider.NotifyInfo,
			}
		}
		text := fmt.Sprintf("%s refuse %s (%s) demandé par %s.", dec.By, target.Image, target.verb(), t.CreatedBy)
		if dec.By == t.CreatedBy {
			text = fmt.Sprintf("%s retire sa demande : %s (%s).", dec.By, target.Image, target.verb())
		}
		if dec.Comment != "" {
			text += " « " + dec.Comment + " »"
		}
		return provider.Notification{Title: "Refusé : " + where, Text: text, URL: projectLink(n, t.Resource), Level: provider.NotifyFailure}
	}())
}

// notifyFinished : fin d'un déploiement (réussi ou non), ou échec d'une autre
// tâche d'un projet. Un refus est notifié par notifyDecision.
func (d flows) notifyFinished(t database.Task) {
	if d.Notify == nil {
		return
	}
	if d := tasks.DecisionOf(t); d != nil && !d.Approved {
		return
	}
	team := d.DB.ProjectTeam(t.Resource)
	link := projectLink(d.Notify, t.Resource)
	if t.Kind == KindDeploy {
		where, target := describeDeploy(t)
		if t.Status == database.TaskSuccess {
			d.Notify.Send(team, provider.Notification{
				Title: "Déployé : " + where,
				Text:  fmt.Sprintf("%s (%s) par %s.", target.Image, target.verb(), t.CreatedBy),
				URL:   link,
				Level: provider.NotifySuccess,
			})
			return
		}
		d.Notify.Send(team, provider.Notification{
			Title: "Échec du déploiement : " + where,
			Text:  fmt.Sprintf("%s (%s) par %s : %s", target.Image, target.verb(), t.CreatedBy, t.Error),
			URL:   link,
			Level: provider.NotifyFailure,
		})
		return
	}
	if t.Status == database.TaskFailed && team != "" {
		d.Notify.Send(team, provider.Notification{
			Title: fmt.Sprintf("Échec : %s de %s", taskLabel(t.Kind), t.Resource),
			Text:  fmt.Sprintf("Demandé par %s : %s", t.CreatedBy, t.Error),
			URL:   d.Notify.Link("/tasks"),
			Level: provider.NotifyFailure,
		})
	}
}

// taskLabel : le type de tâche, lisible
func taskLabel(kind string) string {
	switch kind {
	case KindCreateProject:
		return "création"
	case KindDeleteProject:
		return "suppression"
	case KindActionWebhook, KindActionPipeline:
		return "action"
	}
	return kind
}
