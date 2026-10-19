package handlers

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/clemuscle/symphony/internal/catalogue"
	"github.com/clemuscle/symphony/internal/database"
	"github.com/clemuscle/symphony/internal/environments"
	"github.com/clemuscle/symphony/internal/gitops"
	"github.com/clemuscle/symphony/internal/provider"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

// ─── Observabilité des services ──────────────────────────────────────────────
//
// Chaque runtime désigne ses providers de métriques (prometheus) et de
// journaux (loki) ; la page d'un projet montre, par environnement, le
// trafic, les erreurs, la latence et les SLO de sa fiche, et les journaux.

// ObservabilityBinding : les providers d'un runtime (ids, vides : aucun)
type ObservabilityBinding struct {
	Metrics string
	Logs    string
}

// Observability porte les liaisons runtime → providers, remplacées au
// rechargement de la configuration
type Observability struct {
	p atomic.Pointer[map[string]ObservabilityBinding]
}

func NewObservability(b map[string]ObservabilityBinding) *Observability {
	o := &Observability{}
	o.Set(b)
	return o
}

func (o *Observability) Set(b map[string]ObservabilityBinding) {
	if b == nil {
		b = map[string]ObservabilityBinding{}
	}
	o.p.Store(&b)
}

// For : les providers du runtime, vides sans (o nil compris)
func (o *Observability) For(runtime string) ObservabilityBinding {
	if o == nil {
		return ObservabilityBinding{}
	}
	return (*o.p.Load())[runtime]
}

// ServiceHealth : un environnement du projet vu par ses providers
type ServiceHealth struct {
	Environment string            `json:"environment"` // vide : sans environnements
	Runtime     string            `json:"runtime"`
	Metrics     string            `json:"metrics_provider"` // vide : pas de métriques pour ce runtime
	Logs        string            `json:"logs_provider"`
	Signals     *provider.Signals `json:"signals,omitempty"`
	SLO         *SLOStatus        `json:"slo,omitempty"`
	// Error : provider injoignable ou requête refusée (le détail est dans les
	// logs de Symphony)
	Error string `json:"error,omitempty"`
}

// SLOStatus : les objectifs de la fiche (spec.slo) face aux mesures
type SLOStatus struct {
	Availability    *float64 `json:"availability_target,omitempty"` // 0.999
	LatencyP99      *float64 `json:"latency_p99_target,omitempty"`  // secondes
	AvailabilityMet *bool    `json:"availability_met,omitempty"`
	LatencyMet      *bool    `json:"latency_met,omitempty"`
	// ErrorBudgetLeft : part du budget d'erreur restante sur la fenêtre
	// (négative : objectif dépassé)
	ErrorBudgetLeft *float64 `json:"error_budget_left,omitempty"`
}

// parseAvailability : « 99.9% » ou « 99.9 » → 0.999 ; nil si illisible
func parseAvailability(s string) *float64 {
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "%"))
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f <= 0 || f >= 100 {
		return nil
	}
	f /= 100
	return &f
}

// parseLatency : « 200ms », « 1.5s » → secondes ; nil si illisible
func parseLatency(s string) *float64 {
	d, err := time.ParseDuration(strings.TrimSpace(s))
	if err != nil || d <= 0 {
		return nil
	}
	f := d.Seconds()
	return &f
}

// sloStatus : les objectifs de la fiche, comparés aux signaux
func sloStatus(slo catalogue.SLO, s *provider.Signals) *SLOStatus {
	st := &SLOStatus{Availability: parseAvailability(slo.Availability), LatencyP99: parseLatency(slo.LatencyP99)}
	if st.Availability == nil && st.LatencyP99 == nil {
		return nil
	}
	if s == nil {
		return st
	}
	if st.Availability != nil && s.Availability != nil {
		met := *s.Availability >= *st.Availability
		left := 1 - (1-*s.Availability)/(1-*st.Availability)
		st.AvailabilityMet, st.ErrorBudgetLeft = &met, &left
	}
	if st.LatencyP99 != nil && s.LatencyP99 != nil {
		met := *s.LatencyP99 <= *st.LatencyP99
		st.LatencyMet = &met
	}
	return st
}

// signalQuery : la requête d'un service, avec les requêtes de sa fiche
func signalQuery(project, env string, svc catalogue.Service, ok bool) provider.SignalQuery {
	q := provider.SignalQuery{Labels: map[string]string{"project": project, "environment": env}}
	if ok {
		a := svc.Metadata.Annotations
		q.Selector = a[gitops.AnnotationPromSelector]
		q.RequestRate = a[gitops.AnnotationPromRequestRate]
		q.ErrorRatio = a[gitops.AnnotationPromErrorRatio]
		q.LatencyP99 = a[gitops.AnnotationPromLatencyP99]
	}
	return q
}

// healthTargets : (environnement, runtime) du projet ; un seul, vide, sans
// environnements configurés
func healthTargets(envs *environments.Holder, stacks *gitops.StackLoader, p *database.Project) [][2]string {
	list := projectEnvironments(envs, stacks, p)
	if len(list) == 0 {
		return [][2]string{{"", p.RTProvider}}
	}
	out := make([][2]string, len(list))
	for i, e := range list {
		out[i] = [2]string{e.Name, e.Runtime}
	}
	return out
}

// ProjectHealth : par environnement du projet, trafic, erreurs, latence et
// SLO lus dans le provider de métriques de son runtime. Un provider en
// erreur ne fait pas échouer la réponse : l'environnement porte l'erreur.
func ProjectHealth(providers *provider.Registry, db *database.DB, store *catalogue.Store, stacks *gitops.StackLoader,
	envs *environments.Holder, obs *Observability) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name := chi.URLParam(r, "name")
		p, err := db.GetProjectByName(name)
		if err != nil {
			respondError(w, http.StatusNotFound, "projet introuvable : "+name)
			return
		}
		svc, ok := store.Get(name)
		out := []ServiceHealth{}
		for _, t := range healthTargets(envs, stacks, p) {
			env, rt := t[0], t[1]
			b := obs.For(rt)
			h := ServiceHealth{Environment: env, Runtime: rt, Metrics: b.Metrics, Logs: b.Logs}
			if b.Metrics != "" {
				h.Signals, h.Error = signals(providers, b.Metrics, signalQuery(name, env, svc, ok), r)
			}
			if ok {
				h.SLO = sloStatus(svc.Spec.SLO, h.Signals)
			}
			out = append(out, h)
		}
		respond(w, http.StatusOK, out)
	}
}

// signals : les signaux d'un service, ou un message d'erreur sans détail
// (journalisé, avec l'identifiant de la requête)
func signals(providers *provider.Registry, id string, q provider.SignalQuery, r *http.Request) (*provider.Signals, string) {
	mp, err := providers.Observability(id)
	if err == nil {
		var s *provider.Signals
		if s, err = mp.Signals(q); err == nil {
			return s, ""
		}
	}
	slog.Warn("métriques d'un service", "provider", id, "project", q.Labels["project"],
		"environment", q.Labels["environment"], "error", err, "request_id", middleware.GetReqID(r.Context()))
	return nil, "métriques indisponibles (" + id + ") : détail dans les logs de Symphony, requête " + middleware.GetReqID(r.Context())
}

// maxLogSince : profondeur maximale des journaux lus
const maxLogSince = 7 * 24 * time.Hour

// ProjectLogs : les journaux d'un environnement du projet (?environment=),
// lus dans le provider de journaux de son runtime ; ?errors=true pour les
// erreurs seulement, ?q= pour un texte, ?since= (1h, 24h…), ?limit=.
// Réservé à l'équipe du projet : un journal peut contenir des données
// sensibles.
func ProjectLogs(providers *provider.Registry, db *database.DB, store *catalogue.Store, stacks *gitops.StackLoader,
	envs *environments.Holder, obs *Observability) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name := chi.URLParam(r, "name")
		proj, ok := authorizeProject(w, r, db, name)
		if !ok {
			return
		}
		if proj == nil {
			respondError(w, http.StatusNotFound, "projet introuvable : "+name)
			return
		}
		q := r.URL.Query()
		env := q.Get("environment")
		rt := proj.RTProvider
		if len(envs.List()) > 0 {
			var found bool
			if rt, found = environmentRuntime(envs, stacks, proj, env); !found {
				respondError(w, http.StatusBadRequest, "environment requis : "+envNames(envs))
				return
			}
		}
		id := obs.For(rt).Logs
		if id == "" {
			respondError(w, http.StatusConflict, "pas de provider de journaux pour le runtime "+rt+" (clé logs)")
			return
		}
		lq := provider.LogQuery{
			Labels:   map[string]string{"project": name, "environment": env},
			Errors:   q.Get("errors") == "true",
			Contains: q.Get("q"),
		}
		if svc, ok := store.Get(name); ok {
			lq.Selector = svc.Metadata.Annotations[gitops.AnnotationLokiSelector]
		}
		if s := q.Get("since"); s != "" {
			d, err := time.ParseDuration(s)
			if err != nil || d <= 0 || d > maxLogSince {
				respondError(w, http.StatusBadRequest, "since invalide (durée, 168h max.)")
				return
			}
			lq.Since = d
		}
		if l := q.Get("limit"); l != "" {
			n, err := strconv.Atoi(l)
			if err != nil || n <= 0 || n > 1000 {
				respondError(w, http.StatusBadRequest, "limit invalide (1 à 1000)")
				return
			}
			lq.Limit = n
		}
		lp, err := providers.Observability(id)
		if err != nil {
			respondError(w, http.StatusConflict, "logs : "+err.Error())
			return
		}
		lines, err := lp.Logs(lq)
		if errors.Is(err, provider.ErrUnsupported) {
			respondError(w, http.StatusConflict, id+" ne fournit pas de journaux")
			return
		}
		if err != nil {
			providerError(w, r, "journaux", err)
			return
		}
		respond(w, http.StatusOK, lines)
	}
}
