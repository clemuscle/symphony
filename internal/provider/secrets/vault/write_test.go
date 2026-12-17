package vault

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/clemuscle/symphony/internal/provider"
)

// kvServer : un moteur KV en mémoire, v2 sous secret/ ou v1 sous kv/, comme
// Vault (LIST, data/, metadata/)
func kvServer(t *testing.T) *httptest.Server {
	t.Helper()
	var mu sync.Mutex
	store := map[string]map[string]any{} // chemin → données
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("X-Vault-Token") != "root" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		p := r.URL.Path
		v2 := strings.HasPrefix(p, "/v1/secret/")
		var path string
		switch {
		case strings.HasPrefix(p, "/v1/secret/data/"):
			path = strings.TrimPrefix(p, "/v1/secret/data/")
		case strings.HasPrefix(p, "/v1/secret/metadata/"):
			path = strings.TrimPrefix(p, "/v1/secret/metadata/")
		case strings.HasPrefix(p, "/v1/kv/"):
			path = strings.TrimPrefix(p, "/v1/kv/")
		default:
			w.WriteHeader(http.StatusNotFound)
			return
		}
		switch {
		case r.Method == "LIST":
			prefix := strings.TrimSuffix(path, "/") + "/"
			seen := map[string]bool{}
			var keys []string
			for k := range store {
				if rest, ok := strings.CutPrefix(k, prefix); ok {
					name := rest
					if i := strings.Index(rest, "/"); i >= 0 {
						name = rest[:i+1]
					}
					if !seen[name] {
						seen[name] = true
						keys = append(keys, name)
					}
				}
			}
			if len(keys) == 0 {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"keys": keys}})
		case r.Method == "GET" && strings.Contains(p, "/metadata/"):
			if _, ok := store[path]; !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Write([]byte(`{"data":{"updated_time":"2026-10-19T10:00:00Z"}}`))
		case r.Method == "GET":
			data, ok := store[path]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			if v2 {
				json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"data": data}})
			} else {
				json.NewEncoder(w).Encode(map[string]any{"data": data})
			}
		case r.Method == "POST":
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			if v2 {
				body, _ = body["data"].(map[string]any)
			}
			store[path] = body
			w.WriteHeader(http.StatusNoContent)
		case r.Method == "DELETE":
			delete(store, path)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestWriteSecrets(t *testing.T) {
	srv := kvServer(t)
	for _, c := range []struct {
		name  string
		mount string
		kv    int
	}{{"KV v2", "secret", 2}, {"KV v1", "kv", 1}} {
		t.Run(c.name, func(t *testing.T) {
			p, err := New("vault", Config{URL: srv.URL, Token: "root", Mount: c.mount, KVVersion: c.kv})
			if err != nil {
				t.Fatal(err)
			}
			if list, err := p.ListSecrets("apps/api"); err != nil || len(list) != 0 {
				t.Fatalf("dossier absent : %v, %v", list, err)
			}
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			must(p.PutSecret("apps/api/db", "password", "s3cr3t"))
			must(p.PutSecret("apps/api/db", "user", "app")) // garde password
			must(p.PutSecret("apps/api/stripe", "key", "sk"))
			must(p.PutSecret("apps/api/sub/x", "k", "v")) // sous-dossier : ignoré
			if v, err := p.Get("apps/api/db", "password"); err != nil || v != "s3cr3t" {
				t.Errorf("Get après écriture : %q, %v", v, err)
			}
			list, err := p.ListSecrets("apps/api/")
			if err != nil {
				t.Fatal(err)
			}
			got := map[string][]string{}
			for _, s := range list {
				got[s.Name] = s.Keys
				if (s.UpdatedAt != nil) != (c.kv == 2) {
					t.Errorf("%s : updated_at %v", s.Name, s.UpdatedAt)
				}
			}
			if want := map[string][]string{"db": {"password", "user"}, "stripe": {"key"}}; !reflect.DeepEqual(got, want) {
				t.Errorf("liste : %v", got)
			}

			must(p.DeleteSecret("apps/api/db", "user"))
			if _, err := p.Get("apps/api/db", "password"); err != nil {
				t.Errorf("clé restante : %v", err)
			}
			if err := p.DeleteSecret("apps/api/db", "absente"); !errors.Is(err, provider.ErrNotFound) {
				t.Errorf("clé absente : %v", err)
			}
			must(p.DeleteSecret("apps/api/db", "password")) // dernière clé : le secret
			must(p.DeleteSecret("apps/api/stripe", ""))
			if _, err := p.Get("apps/api/db", "password"); !errors.Is(err, provider.ErrNotFound) {
				t.Errorf("secret supprimé : %v", err)
			}
			if list, _ := p.ListSecrets("apps/api"); len(list) != 0 {
				t.Errorf("après suppression : %v", list)
			}
		})
	}
}
