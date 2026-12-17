package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/clemuscle/symphony/internal/app"
	"github.com/clemuscle/symphony/internal/auth"
	"github.com/clemuscle/symphony/internal/catalogue"
	"github.com/clemuscle/symphony/internal/config"
	"github.com/clemuscle/symphony/internal/gitops"
	"github.com/clemuscle/symphony/internal/provider"
)

// fakeGitLab sert les fichiers bruts d'un repo (chemin → contenu), comme
// GET /api/v4/projects/<repo>/repository/files/<fichier>/raw
func fakeGitLab(t *testing.T, repo string, files map[string]string) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for name, content := range files {
			want := "/api/v4/projects/" + strings.ReplaceAll(repo, "/", "%2F") +
				"/repository/files/" + strings.ReplaceAll(name, "/", "%2F") + "/raw"
			if r.URL.EscapedPath() == want && r.URL.Query().Get("ref") == "main" {
				w.Write([]byte(content))
				return
			}
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func writeBootstrap(t *testing.T, gitlabURL, path string) string {
	f := filepath.Join(t.TempDir(), "symphony.yaml")
	content := "config_source:\n" +
		"  scm:\n    type: gitlab\n    config:\n      url: " + gitlabURL + "\n      token: jeton\n" +
		"  repo: root/symphony-config\n" +
		"  path: " + path + "\n"
	if err := os.WriteFile(f, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestLoadConfigFromGit(t *testing.T) {
	srv := fakeGitLab(t, "root/symphony-config", map[string]string{
		"symphony.yaml": "providers:\n  scm:\n    - id: gitlab-local\n      type: gitlab\n" +
			"      config:\n        url: http://gitlab\n        token: jeton\n" +
			"stacks:\n  repo: root/symphony-stacks\n",
		"boucle.yaml": "config_source:\n  repo: root/autre\n",
	})

	cfg, err := loadConfig(writeBootstrap(t, srv.URL, "symphony.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Providers.SCM) != 1 || cfg.Providers.SCM[0].ID != "gitlab-local" ||
		cfg.Stacks.Repo != "root/symphony-stacks" {
		t.Errorf("config = %+v", cfg)
	}

	// La configuration distante ne peut pas renvoyer vers une autre source
	if _, err := loadConfig(writeBootstrap(t, srv.URL, "boucle.yaml")); err == nil ||
		!strings.Contains(err.Error(), "config_source") {
		t.Errorf("erreur config_source attendue, obtenu %v", err)
	}

	if _, err := loadConfig(writeBootstrap(t, srv.URL, "absent.yaml")); err == nil {
		t.Error("erreur attendue pour un fichier absent")
	}
}

func TestLoadConfigLocal(t *testing.T) {
	f := filepath.Join(t.TempDir(), "symphony.yaml")
	os.WriteFile(f, []byte("stacks:\n  repo: root/local\n"), 0o600)
	cfg, err := loadConfig(f)
	if err != nil || cfg.Stacks.Repo != "root/local" {
		t.Errorf("config = %+v, err = %v", cfg, err)
	}
}

// loadConfig lit le bootstrap puis la configuration qu'il désigne
func loadConfig(path string) (*config.Config, error) {
	src, err := newConfigSource(path)
	if err != nil {
		return nil, err
	}
	cfg, _, err := src.load()
	return cfg, err
}

// buildConfig : declare puis build, comme compile, sans les réglages
func buildConfig(cfg *config.Config) (*provider.Registry, *config.Config, error) {
	if _, err := declare(cfg); err != nil {
		return nil, nil, err
	}
	reg, resolved, _, err := build(cfg, false)
	return reg, resolved, err
}

// newTestWatcher : un configWatcher qui a mis en place cfg (contenu raw, lu
// dans source)
func newTestWatcher(t *testing.T, source *configSource, cfg *config.Config, raw []byte) *configWatcher {
	t.Helper()
	codec, _, _ := auth.NewCodec("")
	c, err := compile(cfg, codec)
	if err != nil {
		t.Fatal(err)
	}
	providers := provider.NewRegistry()
	syncer := gitops.NewSyncer(providers, catalogue.NewStore(), func() ([]gitops.ProjectRef, error) { return nil, nil }, "")
	w := &configWatcher{
		source:    source,
		providers: providers,
		live:      app.NewLive(c.settings),
		syncer:    syncer,
		discovery: gitops.NewDiscoverer(providers, nil, syncer.File, func() {}),
		stacks:    gitops.NewStackLoader(providers, nil, gitops.StackSource{}),
		codec:     codec,
	}
	w.install(raw, cfg, c)
	return w
}

func TestConfigWatcher(t *testing.T) {
	const v1 = `providers:
  scm:
    - id: gitlab-a
      type: gitlab
      config:
        url: http://gitlab
        token: jeton
  ci:
    - id: ci-a
      type: gitlab_ci
      config:
        url: http://gitlab
        scm_ref: gitlab-a
`
	content, readErr := []byte(v1), error(nil)
	source := &configSource{label: "test", read: func() ([]byte, error) { return content, readErr }}

	cfg, raw, err := source.load()
	if err != nil {
		t.Fatal(err)
	}
	w := newTestWatcher(t, source, cfg, raw)
	providers := w.providers
	assertSCM := func(want string) {
		t.Helper()
		if got := providers.List("scm"); len(got) != 1 || got[0] != want {
			t.Errorf("scm = %v, attendu [%s]", got, want)
		}
	}

	// Nouvelle configuration valide : appliquée à chaud
	content = []byte(strings.ReplaceAll(v1, "-a", "-b"))
	w.check()
	assertSCM("gitlab-b")
	if _, err := providers.CI("ci-a"); err == nil {
		t.Error("ci-a devrait avoir disparu")
	}

	// Configuration invalide : refusée, la précédente reste en place
	for _, bad := range []string{
		"providers: [pas une map",                 // YAML
		"catalogue:\n  file: catalog-info.yaml\n", // pas de SCM par défaut
		"catalogue:\n  repo: root/c\n",            // clé inconnue (ancien format)
	} {
		content = []byte(bad)
		w.check()
		assertSCM("gitlab-b")
		// Le refus et sa raison sont rapportés, la révision en place ne change pas
		st := w.Status()
		if st.Refused == nil || st.Refused.Revision != config.Revision([]byte(bad)) || st.Refused.Error == "" ||
			st.Revision != config.Revision([]byte(strings.ReplaceAll(v1, "-a", "-b"))) {
			t.Errorf("statut après refus = %+v", st)
		}
	}

	// Repo illisible : on garde la configuration en place
	readErr = errors.New("gitlab injoignable")
	w.check()
	assertSCM("gitlab-b")
	if st := w.Status(); st.ReadError == "" {
		t.Error("erreur de lecture non rapportée")
	}

	// De retour : la configuration (valide) est appliquée
	readErr = nil
	content = []byte(v1)
	w.check()
	assertSCM("gitlab-a")
	if ci, err := providers.Lookup(provider.KindCI, "ci-a"); err != nil || ci.Type != "gitlab_ci" || ci.Platform != provider.PlatformGitLab {
		t.Errorf("ci-a : %+v, %v", ci, err)
	}
	st := w.Status()
	if st.ReadError != "" || st.Refused != nil || st.Revision != config.Revision([]byte(v1)) ||
		st.Source != "test" {
		t.Errorf("statut après application = %+v", st)
	}
}

func TestBuildWebhooks(t *testing.T) {
	if s, err := buildWebhooks(&config.Config{}); err != nil || s.Enabled() {
		t.Errorf("sans section webhooks : %+v, %v", s, err)
	}
	cfg := &config.Config{Webhooks: &config.WebhooksConfig{URL: "http://symphony:8080/", Secret: "court"}}
	if _, err := buildWebhooks(cfg); err == nil {
		t.Error("secret trop court accepté")
	}
	cfg.Webhooks.Secret = "0123456789abcdef"
	s, err := buildWebhooks(cfg)
	if err != nil || !s.Enabled() || s.Endpoint("gitlab") != "http://symphony:8080/webhooks/gitlab" {
		t.Errorf("webhooks : %+v, %v", s, err)
	}
}
