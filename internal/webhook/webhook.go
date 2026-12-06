// Package webhook reçoit les événements de pipeline envoyés par GitLab et
// GitHub, et les transmet aux tâches qui les attendent. Les webhooks sont créés
// par Symphony sur les repos qu'il crée, avec un secret partagé vérifié à
// chaque appel (en-tête X-Gitlab-Token, signature X-Hub-Signature-256).
package webhook

import (
	"io"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/clemuscle/symphony/internal/metrics"
	"github.com/clemuscle/symphony/internal/provider/forge"
)

// Settings : configuration courante des webhooks
type Settings struct {
	// URL : Symphony vu par les forges ; vide = pas de webhook
	URL    string
	Secret string
}

// Enabled : les repos créés doivent être abonnés
func (s *Settings) Enabled() bool { return s != nil && s.URL != "" && s.Secret != "" }

// Endpoint : URL que la forge platform (gitlab, github) appelle
func (s *Settings) Endpoint(platform string) string {
	return strings.TrimRight(s.URL, "/") + "/webhooks/" + platform
}

// Sink reçoit les événements de pipeline (tasks.Runner)
type Sink interface {
	PipelineEvent(repo, pipelineID, status, webURL string)
}

// StatusRecorder met à jour l'historique des pipelines (database.DB)
type StatusRecorder interface {
	UpdatePipelineStatus(pipelineID, status string) error
}

const maxBody = 1 << 20 // un événement de pipeline fait quelques Ko

// Platforms : les forges dont Symphony reçoit les webhooks
func Platforms() []string { return slices.Sorted(maps.Keys(forge.Hooks)) }

// Handler traite POST /webhooks/<platform>. Route publique : l'appelant est
// authentifié par le secret partagé, vérifié par la forge (forge.Hooks). Les
// événements autres que les pipelines sont acquittés et ignorés.
func Handler(platform string, settings func() *Settings, sink Sink, recorder StatusRecorder) http.HandlerFunc {
	hook := forge.Hooks[platform]
	return func(w http.ResponseWriter, r *http.Request) {
		event := hook.Event(r)
		result := func(res string) { metrics.Webhook(platform, event, res) }
		s := settings()
		if !s.Enabled() {
			result("refused")
			http.Error(w, "webhooks désactivés", http.StatusNotFound)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, maxBody))
		if err != nil {
			result("error")
			http.Error(w, "lecture impossible", http.StatusBadRequest)
			return
		}
		if !hook.Verify(r, body, s.Secret) {
			result("refused")
			slog.Warn("webhook refusé : secret invalide", "platform", platform, "remote", r.RemoteAddr)
			http.Error(w, "secret invalide", http.StatusUnauthorized)
			return
		}
		if event != hook.Pipeline {
			result("ignored")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		ev, err := hook.Parse(body)
		if err != nil {
			result("error")
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := recorder.UpdatePipelineStatus(ev.ID, ev.Status); err != nil {
			slog.Warn("historique des pipelines", "pipeline", ev.ID, "error", err)
		}
		sink.PipelineEvent(ev.Repo, ev.ID, ev.Status, ev.WebURL)
		result("ok")
		w.WriteHeader(http.StatusNoContent)
	}
}
