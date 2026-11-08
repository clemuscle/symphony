package handlers

import (
	"database/sql"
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
			if !t.AwaitingApproval() {
				continue
			}
			team, ok := teamOf(w, r, db, t.Resource)
			if !ok {
				return
			}
			list = append(list, Approval{
				Task:       t,
				Team:       team,
				CanApprove: canDecide(u, team, t, true),
				CanReject:  canDecide(u, team, t, false),
			})
		}
		respond(w, http.StatusOK, list)
	}
}

// canDecide : u peut approuver (approve) ou refuser la demande t d'un projet
// de l'équipe team : un lead de l'équipe ou un admin, et le demandeur peut
// retirer sa propre demande
func canDecide(u *auth.User, team string, t database.Task, approve bool) bool {
	return auth.CanApprove(u, team) || (!approve && u != nil && u.ID() == t.CreatedBy)
}

// teamOf : l'équipe du projet name, vide s'il n'existe pas ; une erreur
// de la base est une erreur interne (pas un projet sans équipe)
func teamOf(w http.ResponseWriter, r *http.Request, db *database.DB, name string) (string, bool) {
	p, err := db.GetProjectByName(name)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return "", true
	case err != nil:
		internalError(w, r, err)
		return "", false
	}
	return p.Team, true
}

// maxComment : longueur maximale du commentaire d'une décision
const maxComment = 500

// DecideTask approuve (approve) ou refuse un déploiement en attente. Un lead
// de l'équipe du projet ou un admin décide ; le demandeur peut retirer sa
// demande (refus).
func DecideTask(d *app.Deps, approve bool) http.HandlerFunc {
	db, runner := d.DB, d.Runner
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
		if !t.AwaitingApproval() {
			respondError(w, http.StatusConflict, tasks.ErrNotAwaitingApproval.Error())
			return
		}
		team, ok := teamOf(w, r, db, t.Resource)
		if !ok {
			return
		}
		if !canDecide(auth.UserFrom(r.Context()), team, *t, approve) {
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
		respond(w, http.StatusOK, decided)
	}
}
