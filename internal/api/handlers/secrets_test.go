package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/clemuscle/symphony/internal/app"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/clemuscle/symphony/internal/auth"
	"github.com/clemuscle/symphony/internal/database"
	"github.com/clemuscle/symphony/internal/database/dbtest"
	"github.com/clemuscle/symphony/internal/provider"
	"github.com/clemuscle/symphony/internal/provider/fake"
	"github.com/go-chi/chi/v5"
)

// TestProjectSecrets : seule l'équipe du projet (et les admins) écrit ses
// secrets, sous apps/<projet>/ ; aucune réponse ne contient de valeur ;
// l'audit dit qui a écrit quelle clé, sans la valeur
func TestProjectSecrets(t *testing.T) {
	db := dbtest.Open(t)
	vault := fake.NewSecrets("vault")
	providers := provider.NewRegistry()
	providers.RegisterSecrets(vault, true)
	d := &app.Deps{Providers: providers, DB: db, Live: app.NewLive(&app.Settings{AppSecrets: "vault"})}

	name := fmt.Sprintf("sec-%d", time.Now().UnixNano()%1e9)
	if err := db.CreateProject(&database.Project{Name: name, RepoPath: "apps/" + name, Team: "team-payments"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.DeleteProject(name, "apps/"+name) })

	r := chi.NewRouter()
	r.Get("/projects/{name}/secrets", ListProjectSecrets(d))
	r.Put("/projects/{name}/secrets/{secret}", PutProjectSecret(d))
	r.Delete("/projects/{name}/secrets/{secret}", DeleteProjectSecret(d))
	call := func(u *auth.User, method, path string, body any) (int, string) {
		var buf bytes.Buffer
		if body != nil {
			json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		req = req.WithContext(auth.ContextWithUser(req.Context(), u))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	base := "/projects/" + name + "/secrets"
	put := map[string]any{"key": "password", "value": "s3cr3t"}

	cases := []struct {
		who      string
		u        *auth.User
		method   string
		path     string
		body     any
		want     int
		contains string
	}{
		{"eve (autre équipe) écrit", eve, "PUT", base + "/db", put, 403, "team-payments"},
		{"carol (viewer de l'équipe) liste", carol, "GET", base, nil, 403, "réservé"},
		{"bob écrit", bob, "PUT", base + "/db", put, 200, "secret://vault/apps/" + name + "/db#password"},
		{"bob, clé invalide", bob, "PUT", base + "/db", map[string]any{"key": "1x", "value": "v"}, 400, "clé invalide"},
		{"bob, valeur vide", bob, "PUT", base + "/db", map[string]any{"key": "k", "value": ""}, 400, "valeur requise"},
		{"bob, nom invalide", bob, "PUT", base + "/DB", put, 400, "nom de secret invalide"},
		{"bob, valeur trop longue", bob, "PUT", base + "/db", map[string]any{"key": "k", "value": strings.Repeat("x", maxSecretValue+1)}, 400, "64 Kio"},
		{"bob liste", bob, "GET", base, nil, 200, `"keys":["password"]`},
		{"eve supprime", eve, "DELETE", base + "/db", nil, 403, "réservé"},
		{"bob supprime une clé absente", bob, "DELETE", base + "/db?key=user", nil, 404, "introuvable"},
		{"alice (admin) supprime", alice, "DELETE", base + "/db", nil, 204, ""},
	}
	for _, c := range cases {
		code, body := call(c.u, c.method, c.path, c.body)
		if code != c.want || !strings.Contains(body, c.contains) || strings.Contains(body, "s3cr3t") {
			t.Errorf("%s : %d %s ; attendu %d contenant %q", c.who, code, strings.TrimSpace(body), c.want, c.contains)
		}
	}
	if list, _ := vault.ListSecrets("apps/" + name); len(list) != 0 {
		t.Errorf("secrets restants : %v", list)
	}
	entries, _ := db.ListAudit(50)
	found := false
	for _, e := range entries {
		raw, _ := json.Marshal(e)
		if bytes.Contains(raw, []byte("s3cr3t")) {
			t.Errorf("valeur dans l'audit : %s", raw)
		}
		found = found || (e.Action == "secret_put" && e.Resource == name)
	}
	if !found {
		t.Error("écriture absente de l'audit")
	}

	// Sans section app_secrets : liste vide, écriture refusée
	d.Live.Set(&app.Settings{})
	if code, body := call(bob, "GET", base, nil); code != 200 || !strings.Contains(body, `"provider":""`) {
		t.Errorf("désactivé, liste : %d %s", code, body)
	}
	if code, body := call(bob, "PUT", base+"/db", put); code != 409 || !strings.Contains(body, "app_secrets") {
		t.Errorf("désactivé, écriture : %d %s", code, body)
	}
}
