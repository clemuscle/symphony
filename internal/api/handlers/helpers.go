package handlers

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"

	"github.com/clemuscle/symphony/internal/auth"
	"github.com/clemuscle/symphony/internal/database"
	"github.com/go-chi/chi/v5/middleware"
)

func respond(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("encode response", "error", err)
	}
}

func respondError(w http.ResponseWriter, code int, msg string) {
	respond(w, code, map[string]string{"error": msg})
}

// internalError : erreur de Symphony lui-même (base, tâches). Le détail va
// dans les logs ; le client ne reçoit que l'identifiant de la requête, pour
// retrouver le détail.
func internalError(w http.ResponseWriter, r *http.Request, err error) {
	id := middleware.GetReqID(r.Context())
	slog.Error("erreur interne", "request_id", id, "method", r.Method, "path", r.URL.Path, "error", err)
	respond(w, http.StatusInternalServerError, map[string]string{
		"error":      "erreur interne (requête " + id + ")",
		"request_id": id,
	})
}

// providerError : un provider (GitLab, Docker…) a échoué. Le client sait
// lequel et quoi ; la réponse brute du provider reste dans les logs.
func providerError(w http.ResponseWriter, r *http.Request, what string, err error) {
	id := middleware.GetReqID(r.Context())
	slog.Error("échec d'un provider", "request_id", id, "method", r.Method, "path", r.URL.Path, "operation", what, "error", err)
	respond(w, http.StatusBadGateway, map[string]string{
		"error":      what + " : échec du provider (requête " + id + ")",
		"request_id": id,
	})
}

// userID : utilisateur de la requête, « system » hors authentification
func userID(r *http.Request) string {
	if u := auth.UserFrom(r.Context()); u != nil {
		return u.ID()
	}
	return "system"
}

// audit journalise une action avec l'utilisateur et l'adresse de la requête
func audit(db *database.DB, r *http.Request, action, resource string, details map[string]any) {
	ip := r.RemoteAddr
	if host, _, err := net.SplitHostPort(ip); err == nil {
		ip = host
	}
	if err := db.LogAudit(action, resource, details, userID(r), ip); err != nil {
		slog.Warn("audit", "action", action, "error", err)
	}
}

// Healthz : le serveur répond (sonde de vie, HEALTHCHECK de l'image)
func Healthz(w http.ResponseWriter, _ *http.Request) {
	respond(w, http.StatusOK, map[string]string{"status": "ok"})
}

// queryLimit : le paramètre ?limit= (def s'il est absent), entre 1 et max ;
// 400 écrit s'il est invalide
func queryLimit(w http.ResponseWriter, r *http.Request, def, max int) (int, bool) {
	raw := r.URL.Query().Get("limit")
	if raw == "" {
		return def, true
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > max {
		respondError(w, http.StatusBadRequest, fmt.Sprintf("limit invalide (1 à %d)", max))
		return 0, false
	}
	return n, true
}
