package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/clemuscle/symphony/internal/app"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/clemuscle/symphony/internal/auth"
	"github.com/clemuscle/symphony/internal/catalogue"
	"github.com/clemuscle/symphony/internal/database"
	"github.com/clemuscle/symphony/internal/database/dbtest"
	"github.com/clemuscle/symphony/internal/environments"
	"github.com/clemuscle/symphony/internal/gitops"
	"github.com/clemuscle/symphony/internal/provider"
	"github.com/clemuscle/symphony/internal/provider/fake"
	"github.com/go-chi/chi/v5"
)

// obsFake : métriques ou journaux, selon typ ; fail fait échouer les signaux
type obsFake struct {
	id, typ string
	fail    bool
	last    provider.SignalQuery
	lastLog provider.LogQuery
}

func (o *obsFake) ID() string             { return o.id }
func (o *obsFake) Type() string           { return o.typ }
func (o *obsFake) Check() (string, error) { return "", nil }
func (o *obsFake) Signals(q provider.SignalQuery) (*provider.Signals, error) {
	o.last = q
	if o.fail {
		return nil, errors.New("prometheus http://interne:9090 : status 500")
	}
	f := func(v float64) *float64 { return &v }
	return &provider.Signals{Up: f(1), RequestRate: f(12), ErrorRatio: f(0.002), LatencyP99: f(0.3), Availability: f(0.9995), Window: "30d"}, nil
}
func (o *obsFake) Logs(q provider.LogQuery) ([]provider.LogLine, error) {
	o.lastLog = q
	return []provider.LogLine{{Time: time.Now(), Line: "boom error"}}, nil
}

func TestProjectHealthAndLogs(t *testing.T) {
	db := dbtest.Open(t)
	prom, loki := &obsFake{id: "prom", typ: "prometheus"}, &obsFake{id: "loki", typ: "loki"}
	providers := provider.NewRegistry()
	providers.RegisterRuntime(fake.NewRuntime("docker-local", false), true)
	providers.RegisterRuntime(fake.NewRuntime("argocd-k3s", true), false)
	providers.RegisterObservability(prom)
	providers.RegisterObservability(loki)
	envs := environments.List{
		{Name: "staging", Runtime: "docker-local"},
		{Name: "production", Runtime: "argocd-k3s", Protected: true},
	}
	stacks := gitops.NewStackLoader(providers, nil, gitops.StackSource{})
	store := catalogue.NewStore()

	name := fmt.Sprintf("obs-%d", time.Now().UnixNano()%1e9)
	if err := db.CreateProject(&database.Project{Name: name, RepoPath: "apps/" + name, Team: "team-payments"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.DeleteProject(name, "apps/"+name) })
	svc := catalogue.Service{}
	svc.Metadata.Name = name
	svc.Metadata.Annotations = map[string]string{gitops.AnnotationPromErrorRatio: "custom({{selector}})"}
	svc.Spec.SLO = catalogue.SLO{Availability: "99.9%", LatencyP99: "200ms"}
	store.Replace([]catalogue.Service{svc})
	d := &app.Deps{Providers: providers, DB: db, Store: store, Stacks: stacks, Live: app.NewLive(&app.Settings{
		Environments:  envs,
		Observability: map[string]app.Observability{"argocd-k3s": {Metrics: "prom", Logs: "loki"}},
	})}

	r := chi.NewRouter()
	r.Get("/projects/{name}/health", ProjectHealth(d))
	r.Get("/projects/{name}/logs", ProjectLogs(d))
	call := func(u *auth.User, path string) (int, string) {
		req := httptest.NewRequest("GET", path, nil)
		req = req.WithContext(auth.ContextWithUser(req.Context(), u))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}

	code, body := call(carol, "/projects/"+name+"/health")
	var health []ServiceHealth
	json.Unmarshal([]byte(body), &health)
	if code != 200 || len(health) != 2 {
		t.Fatalf("santé : %d %s", code, body)
	}
	staging, production := health[0], health[1]
	if staging.Metrics != "" || staging.Signals != nil || staging.SLO == nil || staging.SLO.AvailabilityMet != nil {
		t.Errorf("staging (sans métriques) : %+v", staging)
	}
	if production.Metrics != "prom" || production.Signals == nil || production.SLO == nil ||
		!*production.SLO.AvailabilityMet || *production.SLO.LatencyMet || *production.SLO.ErrorBudgetLeft < 0.49 || *production.SLO.ErrorBudgetLeft > 0.51 {
		t.Errorf("production : %+v, SLO %+v", production, production.SLO)
	}
	if prom.last.Labels["project"] != name || prom.last.Labels["environment"] != "production" || prom.last.ErrorRatio != "custom({{selector}})" {
		t.Errorf("requête : %+v", prom.last)
	}

	// Prometheus en panne : l'environnement porte une erreur sans détail
	prom.fail = true
	_, body = call(carol, "/projects/"+name+"/health")
	if !strings.Contains(body, "métriques indisponibles (prom)") || strings.Contains(body, "interne:9090") {
		t.Errorf("erreur du provider : %s", body)
	}

	for _, c := range []struct {
		who  string
		u    *auth.User
		path string
		want int
		in   string
	}{
		{"eve (autre équipe)", eve, "/logs?environment=production", 403, "réservé"},
		{"bob, staging sans journaux", bob, "/logs?environment=staging", 409, "clé logs"},
		{"bob, sans environnement", bob, "/logs", 400, "environment requis"},
		{"bob, since invalide", bob, "/logs?environment=production&since=30d", 400, "since"},
		{"bob, erreurs", bob, "/logs?environment=production&errors=true&q=boom&since=6h", 200, "boom error"},
	} {
		code, body := call(c.u, "/projects/"+name+c.path)
		if code != c.want || !strings.Contains(body, c.in) {
			t.Errorf("%s : %d %s", c.who, code, body)
		}
	}
	if !loki.lastLog.Errors || loki.lastLog.Contains != "boom" || loki.lastLog.Since != 6*time.Hour || loki.lastLog.Labels["environment"] != "production" {
		t.Errorf("requête de journaux : %+v", loki.lastLog)
	}
}

func TestParseSLO(t *testing.T) {
	if a := parseAvailability("99.95 %"); a == nil || *a < 0.99949 || *a > 0.99951 {
		t.Errorf("99.95 %% : %v", a)
	}
	if parseAvailability("100%") != nil || parseAvailability("") != nil || parseLatency("vite") != nil {
		t.Error("valeurs illisibles acceptées")
	}
	if l := parseLatency("1.5s"); l == nil || *l != 1.5 {
		t.Errorf("1.5s : %v", l)
	}
}
