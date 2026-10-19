package prometheus

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/clemuscle/symphony/internal/provider"
)

func TestSignals(t *testing.T) {
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer jeton" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		q := r.URL.Query().Get("query")
		queries = append(queries, q)
		switch {
		case r.URL.Path == "/api/v1/query_range":
			w.Write([]byte(`{"status":"success","data":{"resultType":"matrix","result":[{"values":[[1700000000,"2.5"],[1700000060,"NaN"],[1700000120,"3"]]}]}}`))
		case strings.HasPrefix(q, "avg(up"):
			w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[{"value":[1700000000,"1"]}]}}`))
		case strings.HasPrefix(q, "histogram_quantile"):
			w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[{"value":[1700000000,"NaN"]}]}}`))
		case strings.HasPrefix(q, "1 - "):
			w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[{"value":[1700000000,"0.999"]}]}}`))
		case strings.HasPrefix(q, "custom"):
			w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[{"value":[1700000000,"0.25"]}]}}`))
		default:
			w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[]}}`))
		}
	}))
	defer srv.Close()

	p, err := New("prom", srv.URL, "jeton", "7d")
	if err != nil {
		t.Fatal(err)
	}
	s, err := p.Signals(provider.SignalQuery{
		Labels:     map[string]string{"project": "api", "environment": "staging"},
		ErrorRatio: "custom({{selector}})",
	})
	if err != nil {
		t.Fatal(err)
	}
	if s.Up == nil || *s.Up != 1 || s.RequestRate != nil || s.LatencyP99 != nil || s.ErrorRatio == nil || *s.ErrorRatio != 0.25 ||
		s.Availability == nil || *s.Availability != 0.999 || s.Window != "7d" || len(s.Requests) != 2 {
		t.Errorf("signaux : %+v", s)
	}
	joined := strings.Join(queries, "\n")
	for _, want := range []string{`symphony_environment="staging",symphony_project="api"`, `custom(symphony_environment="staging",symphony_project="api")`, "[7d]"} {
		if !strings.Contains(joined, want) {
			t.Errorf("requêtes sans %s :\n%s", want, joined)
		}
	}

	// Sélecteur de la fiche, à la place de la convention
	queries = nil
	if _, err := p.Signals(provider.SignalQuery{Selector: `job="api"`}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(queries[0], `up{job="api"}`) {
		t.Errorf("sélecteur de la fiche : %v", queries)
	}
	if _, err := p.Logs(provider.LogQuery{}); !errors.Is(err, provider.ErrUnsupported) {
		t.Errorf("Logs : %v", err)
	}
	bad, _ := New("prom", srv.URL, "", "")
	if _, err := bad.Signals(provider.SignalQuery{}); err == nil || !strings.Contains(err.Error(), "401") {
		t.Errorf("jeton refusé : %v", err)
	}
	for _, w := range []string{"30", "d", "-1d", "1x"} {
		if _, err := New("prom", srv.URL, "", w); err == nil {
			t.Errorf("fenêtre %q acceptée", w)
		}
	}
}
