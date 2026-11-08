package main

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/clemuscle/symphony/internal/app"
	"github.com/clemuscle/symphony/internal/auth"
	"github.com/clemuscle/symphony/internal/config"
	"github.com/clemuscle/symphony/internal/gitops"
	"github.com/clemuscle/symphony/internal/metrics"
	"github.com/clemuscle/symphony/internal/provider"
	"github.com/clemuscle/symphony/internal/webhook"
)

// configSource lit la configuration : dans le repo Git désigné par le
// config_source du bootstrap local, sinon dans le fichier local lui-même
type configSource struct {
	desc  []any  // attributs de log
	label string // pour la page Administration
	read  func() ([]byte, error)
}

// newConfigSource lit le bootstrap local. S'il contient config_source, la
// configuration est lue dans Git par un SCM construit comme les autres, avec
// les providers de secrets du bootstrap ; le bootstrap n'est lu qu'une fois.
func newConfigSource(path string) (*configSource, error) {
	local, err := config.Load(path)
	if err != nil {
		return nil, err
	}
	src := local.ConfigSource
	if src == nil {
		return &configSource{
			desc:  []any{"source", path},
			label: path,
			read:  func() ([]byte, error) { return os.ReadFile(path) },
		}, nil
	}
	boot, err := bootstrapConfig(local)
	if err != nil {
		return nil, fmt.Errorf("bootstrap %s : %w", path, err)
	}
	if _, err := declare(boot); err != nil {
		return nil, fmt.Errorf("bootstrap %s : %w", path, err)
	}
	reg, _, _, err := build(boot, false)
	if err != nil {
		return nil, fmt.Errorf("bootstrap %s : %w", path, err)
	}
	scm, err := reg.SCM("")
	if err != nil {
		return nil, fmt.Errorf("bootstrap %s : %w", path, err)
	}
	repo, branch, file := src.Repo, orDefault(src.Branch, provider.DefaultBranch), orDefault(src.Path, defaultConfigFile)
	return &configSource{
		desc:  []any{"bootstrap", path, "repo", repo, "branch", branch, "path", file},
		label: fmt.Sprintf("%s:%s (branche %s)", repo, file, branch),
		read: func() ([]byte, error) {
			content, err := scm.GetFileContent(repo, branch, file)
			if err != nil {
				return nil, fmt.Errorf("lecture de la configuration %s:%s dans %s : %w", file, branch, repo, err)
			}
			return []byte(content), nil
		},
	}, nil
}

// bootstrapConfig : la configuration que porte un bootstrap, ses providers de
// secrets et le SCM de config_source (id config-source par défaut)
func bootstrapConfig(local *config.Config) (*config.Config, error) {
	src := local.ConfigSource
	if src.Repo == "" {
		return nil, errors.New("config_source.repo requis")
	}
	scm := src.SCM
	if scm.ID == "" {
		scm.ID = "config-source"
	}
	scm.Default = true
	return &config.Config{Providers: config.ProvidersConfig{
		Secrets: local.Providers.Secrets,
		SCM:     []config.ProviderDef{scm},
	}}, nil
}

// load lit et décode la configuration
func (s *configSource) load() (*config.Config, []byte, error) {
	raw, err := s.read()
	if err != nil {
		return nil, nil, err
	}
	cfg, err := parse(raw)
	return cfg, raw, err
}

// parse décode une configuration lue (pas un bootstrap)
func parse(raw []byte) (*config.Config, error) {
	cfg, err := config.Parse(raw)
	if err != nil {
		return nil, err
	}
	if cfg.ConfigSource != nil {
		return nil, errors.New("config_source n'est autorisé que dans le bootstrap local")
	}
	return cfg, nil
}

// logProviders journalise les providers en place, par section
func logProviders(msg string, providers *provider.Registry) {
	var attrs []any
	for _, kind := range provider.Kinds {
		attrs = append(attrs, kind, providers.List(kind))
	}
	slog.Info(msg, attrs...)
}

// configWatcher relit la configuration périodiquement et l'applique à chaud.
// Une configuration illisible ou invalide est refusée et la précédente reste
// en place. Le bootstrap local, lui, n'est relu qu'au redémarrage.
type configWatcher struct {
	source    *configSource
	providers *provider.Registry
	live      *app.Live
	syncer    *gitops.Syncer
	discovery *gitops.Discoverer
	stacks    *gitops.StackLoader
	codec     *auth.Codec
	interval  time.Duration
	// resubscribe : appelé (en arrière-plan) quand l'URL ou le secret des
	// webhooks change, pour réabonner les repos des projets
	resubscribe func(*webhook.Settings)

	last        []byte // dernier contenu traité (appliqué ou refusé)
	refused     bool   // le dernier contenu traité a été refusé
	lastErr     string // dernière erreur de lecture, pour ne la journaliser qu'une fois
	fingerprint string // empreinte de la configuration en place, secrets résolus
	secretErr   string // dernière erreur de relecture des secrets

	statusMu sync.Mutex
	status   config.Status
}

// Status : la configuration en place et ses derniers rechargements
func (w *configWatcher) Status() config.Status {
	w.statusMu.Lock()
	defer w.statusMu.Unlock()
	return w.status
}

func (w *configWatcher) updateStatus(f func(*config.Status)) {
	w.statusMu.Lock()
	defer w.statusMu.Unlock()
	f(&w.status)
}

// install met en place une configuration compilée (raw, son contenu) :
// providers, réglages, et ceux des composants qui en dépendent
func (w *configWatcher) install(raw []byte, cfg *config.Config, c *compiled) {
	w.providers.Replace(c.providers)
	w.live.Set(c.settings)
	w.syncer.SetFile(c.settings.CatalogueFile)
	w.discovery.SetSettings(c.settings.Discovery)
	w.stacks.SetSource(c.settings.Stacks)
	w.fingerprint = c.fingerprint
	w.last = raw
	w.updateStatus(func(s *config.Status) {
		s.Source = w.source.label
		s.Revision = config.Revision(raw)
		s.AppliedAt = time.Now()
		s.CheckedAt = s.AppliedAt
		s.Refused = nil
		s.Types = cfg.ProviderTypes()
		s.Warnings = c.warnings
	})
}

// apply compile cfg, la met en place, puis relit ce qui en dépend :
// catalogue, stacks, et abonnements des repos si les webhooks ont changé
func (w *configWatcher) apply(raw []byte, cfg *config.Config) error {
	c, err := compile(cfg, w.codec)
	if err != nil {
		return err
	}
	old := w.live.Get().Webhooks
	w.install(raw, cfg, c)
	logProviders("configuration rechargée", w.providers)
	if hooks := c.settings.Webhooks; hooks.Enabled() && *hooks != *old {
		go w.resubscribe(hooks)
	}
	go w.syncer.ForceSync()
	go w.stacks.Reload()
	return nil
}

func (w *configWatcher) Start() {
	ticker := time.NewTicker(w.interval)
	for range ticker.C {
		w.check()
	}
}

func (w *configWatcher) check() {
	raw, err := w.source.read()
	w.updateStatus(func(s *config.Status) {
		s.CheckedAt = time.Now()
		s.ReadError = ""
		if err != nil {
			s.ReadError = err.Error()
		}
	})
	if err != nil {
		// Lecture impossible (GitLab injoignable…) : on réessaiera
		metrics.Reload("config", "error")
		if err.Error() != w.lastErr {
			w.lastErr = err.Error()
			slog.Warn("configuration illisible, configuration en place conservée", "error", err)
		}
		return
	}
	w.lastErr = ""

	cfg, err := parse(raw)
	if !bytes.Equal(raw, w.last) {
		if err == nil {
			err = w.apply(raw, cfg)
		}
		w.last = raw
		w.refused = err != nil
		if err != nil {
			slog.Error("configuration refusée, configuration en place conservée", "error", err)
			w.updateStatus(func(s *config.Status) {
				s.Refused = &config.Refusal{Revision: config.Revision(raw), At: time.Now(), Error: err.Error()}
			})
		}
	} else if err == nil && !w.refused && bytes.Contains(raw, []byte(provider.SecretScheme)) {
		w.checkSecrets(raw, cfg)
	}
	// Tant qu'une version refusée reste dans Git, la configuration en place
	// n'est pas la dernière : on continue de le compter
	if w.refused {
		metrics.Reload("config", "refused")
	} else {
		metrics.Reload("config", "ok")
	}
}

// checkSecrets relit les secrets de la configuration en place (inchangée) :
// si l'un d'eux a changé dans son provider (rotation), elle est réappliquée.
// Les providers de secrets en place servent à la relecture.
func (w *configWatcher) checkSecrets(raw []byte, cfg *config.Config) {
	resolved, err := resolveConfig(cfg, w.providers.Secrets, nil)
	var fp string
	if err == nil {
		fp, err = fingerprint(resolved)
	}
	w.updateStatus(func(s *config.Status) {
		s.SecretsError = ""
		if err != nil {
			s.SecretsError = err.Error()
		}
	})
	if err != nil {
		if err.Error() != w.secretErr {
			w.secretErr = err.Error()
			slog.Warn("secrets illisibles, configuration en place conservée", "error", err)
		}
		return
	}
	w.secretErr = ""
	if fp == w.fingerprint {
		return
	}
	slog.Info("secret modifié dans son provider : configuration réappliquée")
	if err := w.apply(raw, cfg); err != nil {
		slog.Error("configuration refusée après changement d'un secret, configuration en place conservée", "error", err)
		w.updateStatus(func(s *config.Status) {
			s.SecretsError = "secret modifié, configuration refusée : " + err.Error()
		})
	}
}
