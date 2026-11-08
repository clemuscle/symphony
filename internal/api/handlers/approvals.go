package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/clemuscle/symphony/internal/app"
	"github.com/clemuscle/symphony/internal/auth"
	"github.com/clemuscle/symphony/internal/database"
	"github.com/clemuscle/symphony/internal/tasks"
	"github.com/clemuscle/symphony/internal/workflows"
	"github.com/go-chi/chi/v5"
)

// ─── Approbations ────────────────────────────────────────────────────────────

// Approval : un déploiement qui attend l'accord d'un lead, et ce que
// l'utilisateur de la requête peut en faire
type Approval struct {
	Task database.Task `json:"task"`
	Team string        `json:"team"`
	// CanApprove : lead de l'équipe ou admin ; CanReject : de même, ou le
	// demandeur (il retire sa demande)
	CanApprove bool `json:"can_approve"`
	CanReject  bool `json:"can_reject"`
}

// ListApprovals : les déploiements en attente d'approbation, les plus
// récents d'abord (la cloche des leads dans l'interface)
func ListApprovals(d *app.Deps) http.HandlerFunc {
	db := d.DB
	return func(w http.ResponseWriter, r *http.Request) {
		u := auth.UserFrom(r.Context())
		unfinished, err := db.ListTasks(database.TaskFilter{Unfinished: true})
		if err != nil {
			internalError(w, r, err)
			return
		}
		list := []Approval{}
		for _, t := range unfinished {
			if t.Wait == nil || !t.Wait.Approval {
				continue
			}
			team := db.ProjectTeam(t.Resource)
			can := auth.CanApprove(u, team)
			list = append(list, Approval{
				Task:       t,
				Team:       team,
				CanApprove: can,
				CanReject:  can || (u != nil && u.ID() == t.CreatedBy),
			})
		}
		respond(w, http.StatusOK, list)
	}
}

// maxComment : longueur maximale du commentaire d'une décision
const maxComment = 500

// DecideTask approuve (approve) ou refuse un déploiement en attente. Un lead
// de l'équipe du projet ou un admin décide ; le demandeur peut retirer sa
// demande (refus).
func DecideTask(d *app.Deps, approve bool) http.HandlerFunc {
	db, runner, notifier := d.DB, d.Runner, d.Notify
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
		if err != nil {
			respondError(w, http.StatusBadRequest, "id invalide")
			return
		}
		var req struct {
			Comment string `json:"comment"`
		}
		// Corps facultatif : sans commentaire, un POST vide suffit
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			respondError(w, http.StatusBadRequest, "body invalide")
			return
		}
		if utf8.RuneCountInString(req.Comment) > maxComment {
			respondError(w, http.StatusBadRequest, fmt.Sprintf("commentaire trop long (%d caractères max.)", maxComment))
			return
		}
		t, err := db.GetTask(id)
		if tasks.IsNotFound(err) {
			respondError(w, http.StatusNotFound, err.Error())
			return
		}
		if err != nil {
			internalError(w, r, err)
			return
		}
		if t.Finished() || t.Wait == nil || !t.Wait.Approval {
			respondError(w, http.StatusConflict, tasks.ErrNotAwaitingApproval.Error())
			return
		}
		u := auth.UserFrom(r.Context())
		team := db.ProjectTeam(t.Resource)
		allowed := auth.CanApprove(u, team) || (!approve && u != nil && u.ID() == t.CreatedBy)
		if !allowed {
			msg := "approbation réservée aux leads de l'équipe " + team + " et aux admins"
			if team == "" {
				msg = "projet sans équipe : approbation réservée aux admins"
			}
			respondError(w, http.StatusForbidden, msg)
			return
		}
		decided, err := runner.Decide(id, tasks.Decision{Approved: approve, By: userID(r), At: time.Now(), Comment: req.Comment})
		if errors.Is(err, tasks.ErrNotAwaitingApproval) {
			respondError(w, http.StatusConflict, err.Error())
			return
		}
		if err != nil {
			internalError(w, r, err)
			return
		}
		action := "deploy_rejected"
		if approve {
			action = "deploy_approved"
		}
		audit(db, r, action, t.Resource, map[string]any{"task_id": id, "comment": req.Comment})
		workflows.NotifyDecision(notifier, team, *decided, approve, userID(r), req.Comment)
		respond(w, http.StatusOK, decided)
	}
}
