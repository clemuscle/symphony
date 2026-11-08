package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/clemuscle/symphony/internal/app"
	"github.com/clemuscle/symphony/internal/database"
	"github.com/clemuscle/symphony/internal/tasks"
	"github.com/go-chi/chi/v5"
)

// submit soumet une tâche, journalise la demande et répond 202 avec la tâche
func submit(w http.ResponseWriter, r *http.Request, runner *tasks.Runner, db *database.DB,
	kind, resource string, params any, details map[string]any) {
	task, err := runner.Submit(kind, resource, params, userID(r))
	var busy *tasks.BusyError
	if errors.As(err, &busy) {
		respondError(w, http.StatusConflict, busy.Error())
		return
	}
	if err != nil {
		internalError(w, r, err)
		return
	}
	if details == nil {
		details = map[string]any{}
	}
	details["task_id"] = task.ID
	audit(db, r, kind, resource, details)
	respond(w, http.StatusAccepted, task)
}

// ─── API ─────────────────────────────────────────────────────────────────────

// ListTasks : tâches récentes, ?resource= pour un projet ou un service
func ListTasks(d *app.Deps) http.HandlerFunc {
	db := d.DB
	return func(w http.ResponseWriter, r *http.Request) {
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		if limit <= 0 || limit > 200 {
			limit = 50
		}
		list, err := db.ListTasks(database.TaskFilter{Resource: r.URL.Query().Get("resource"), Limit: limit})
		if err != nil {
			internalError(w, r, err)
			return
		}
		respond(w, http.StatusOK, list)
	}
}

func GetTask(d *app.Deps) http.HandlerFunc {
	db := d.DB
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
		if err != nil {
			respondError(w, http.StatusBadRequest, "id invalide")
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
		respond(w, http.StatusOK, t)
	}
}

// TaskEvents diffuse les changements de tâches en Server-Sent Events
// (événement « task », la tâche en JSON). Un commentaire toutes les 20 s
// garde la connexion ouverte à travers les proxys.
func TaskEvents(d *app.Deps) http.HandlerFunc {
	hub := d.Runner.Hub()
	return func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			respondError(w, http.StatusInternalServerError, "streaming non pris en charge")
			return
		}
		events, unsubscribe := hub.Subscribe()
		defer unsubscribe()

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Accel-Buffering", "no") // nginx : pas de mise en tampon
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, "retry: 3000\n\n")
		flusher.Flush()

		ping := time.NewTicker(20 * time.Second)
		defer ping.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case t, open := <-events:
				if !open {
					return // abonné trop lent : le navigateur se reconnecte et relit la liste
				}
				data, err := json.Marshal(t)
				if err != nil {
					continue
				}
				fmt.Fprintf(w, "event: task\ndata: %s\n\n", data)
				flusher.Flush()
			case <-ping.C:
				fmt.Fprint(w, ": ping\n\n")
				flusher.Flush()
			}
		}
	}
}
