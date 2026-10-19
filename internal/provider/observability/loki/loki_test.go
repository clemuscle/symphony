package loki

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/clemuscle/symphony/internal/provider"
)

func TestLogs(t *testing.T) {
	var query, tenant string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query, tenant = r.URL.Query().Get("query"), r.Header.Get("X-Scope-OrgID")
		// Deux flux (deux pods) : fusionnés, les plus récents d'abord
		w.Write([]byte(`{"status":"success","data":{"resultType":"streams","result":[
			{"stream":{"pod":"a"},"values":[["1700000003000000000","trois\n"],["1700000001000000000","un"]]},
			{"stream":{"pod":"b"},"values":[["1700000002000000000","deux"]]}]}}`))
	}))
	defer srv.Close()

	p, err := New("loki", srv.URL, "", "demo")
	if err != nil {
		t.Fatal(err)
	}
	lines, err := p.Logs(provider.LogQuery{Labels: map[string]string{"project": "api", "environment": "production"}, Errors: true, Contains: `a"b`})
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 3 || lines[0].Line != "trois" || lines[2].Line != "un" {
		t.Errorf("lignes : %+v", lines)
	}
	if !strings.HasPrefix(query, `{symphony_environment="production",symphony_project="api"} |~ "(?i)(error`) ||
		!strings.HasSuffix(query, `|= "a\"b"`) || tenant != "demo" {
		t.Errorf("requête %q, tenant %q", query, tenant)
	}
	if _, err := p.Signals(provider.SignalQuery{}); !errors.Is(err, provider.ErrUnsupported) {
		t.Errorf("Signals : %v", err)
	}
}
