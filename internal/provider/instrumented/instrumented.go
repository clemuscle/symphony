// Package instrumented enveloppe les providers pour mesurer leurs appels
// (durée, erreurs) dans les métriques Prometheus. Les méthodes sans appel
// réseau (ID, Platform, ConfigFile…) sont transmises telles quelles ; les
// erreurs sont renvoyées inchangées (errors.Is(err, provider.ErrNotFound) marche).
package instrumented

import (
	"errors"
	"sync"
	"time"

	"github.com/clemuscle/symphony/internal/metrics"
	"github.com/clemuscle/symphony/internal/provider"
)

// probe : ce qu'une enveloppe sait de son provider, et son dernier appel
type probe struct {
	kind, id string
	mu       sync.Mutex
	last     *LastCall
}

func newProbe(kind, id string) *probe { return &probe{kind: kind, id: id} }

// LastCall : le dernier appel d'un provider, pour la page Administration.
// Error est vide si l'appel a réussi.
type LastCall struct {
	Method string    `json:"method"`
	At     time.Time `json:"at"`
	Error  string    `json:"error,omitempty"`
}

// Last : le dernier appel du provider (nil : pas encore appelé)
func (pr *probe) Last() *LastCall {
	pr.mu.Lock()
	defer pr.mu.Unlock()
	return pr.last
}

// call mesure f, un appel de la méthode method. Une ressource introuvable ou
// une opération non prise en charge ne sont pas des pannes du provider : ni
// pour les métriques, ni pour la page Administration.
func call[T any](pr *probe, method string, f func() (T, error)) (T, error) {
	start := time.Now()
	v, err := f()
	failed := err != nil && !errors.Is(err, provider.ErrNotFound) && !errors.Is(err, provider.ErrUnsupported)
	metrics.ObserveProviderCall(pr.kind, pr.id, method, start, failed)
	c := &LastCall{Method: method, At: start}
	if failed {
		c.Error = err.Error()
	}
	pr.mu.Lock()
	pr.last = c
	pr.mu.Unlock()
	return v, err
}

func call0(pr *probe, method string, f func() error) error {
	_, err := call(pr, method, func() (struct{}, error) { return struct{}{}, f() })
	return err
}

// Wrap enveloppe p, un provider de la section kind
func Wrap(kind string, p provider.Provider) provider.Provider {
	pr := newProbe(kind, p.ID())
	switch kind {
	case provider.KindSCM:
		return scm{p.(provider.SCMProvider), pr}
	case provider.KindCI:
		return ci{p.(provider.CIProvider), pr}
	case provider.KindRegistry:
		return registry{p.(provider.RegistryProvider), pr}
	case provider.KindRuntime:
		return runtime{p.(provider.RuntimeProvider), pr}
	case provider.KindSecrets:
		return secrets{p.(provider.SecretsProvider), pr}
	case provider.KindIdentity:
		return identity{p.(provider.IdentityProvider), pr}
	case provider.KindNotifications:
		return notifications{p.(provider.NotificationProvider), pr}
	case provider.KindObservability:
		return observability{p.(provider.ObservabilityProvider), pr}
	}
	panic("section de providers inconnue : " + kind)
}

// ─── SCM ──────────────────────────────────────────────────────────────────────

type scm struct {
	provider.SCMProvider
	*probe
}

func (s scm) Check() (string, error) {
	return call(s.probe, "Check", s.SCMProvider.Check)
}

func (s scm) CreateRepo(req provider.CreateRepoRequest) (*provider.Repo, error) {
	return call(s.probe, "CreateRepo", func() (*provider.Repo, error) { return s.SCMProvider.CreateRepo(req) })
}

func (s scm) PushFiles(repoPath, branch string, files map[string]string, commitMsg string) error {
	return call0(s.probe, "PushFiles", func() error { return s.SCMProvider.PushFiles(repoPath, branch, files, commitMsg) })
}

func (s scm) ListRepos() ([]provider.Repo, error) {
	return call(s.probe, "ListRepos", s.SCMProvider.ListRepos)
}

func (s scm) ListGroupRepos(group string) ([]provider.Repo, error) {
	return call(s.probe, "ListGroupRepos", func() ([]provider.Repo, error) { return s.SCMProvider.ListGroupRepos(group) })
}

func (s scm) GetFileContent(repoPath, branch, filePath string) (string, error) {
	return call(s.probe, "GetFileContent", func() (string, error) { return s.SCMProvider.GetFileContent(repoPath, branch, filePath) })
}

func (s scm) ListFiles(repoPath, branch, dirPath string) ([]string, error) {
	return call(s.probe, "ListFiles", func() ([]string, error) { return s.SCMProvider.ListFiles(repoPath, branch, dirPath) })
}

func (s scm) DeleteFile(repoPath, branch, filePath, commitMsg string) error {
	return call0(s.probe, "DeleteFile", func() error { return s.SCMProvider.DeleteFile(repoPath, branch, filePath, commitMsg) })
}

func (s scm) EnsureWebhook(repoPath, url, secret string) error {
	return call0(s.probe, "EnsureWebhook", func() error { return s.SCMProvider.EnsureWebhook(repoPath, url, secret) })
}

func (s scm) DeleteRepo(repoPath string) error {
	return call0(s.probe, "DeleteRepo", func() error { return s.SCMProvider.DeleteRepo(repoPath) })
}

// ─── CI ───────────────────────────────────────────────────────────────────────

type ci struct {
	provider.CIProvider
	*probe
}

func (c ci) Check() (string, error) {
	return call(c.probe, "Check", c.CIProvider.Check)
}

func (c ci) TriggerPipeline(repoPath, ref string, vars map[string]string) (*provider.Pipeline, error) {
	return call(c.probe, "TriggerPipeline", func() (*provider.Pipeline, error) {
		return c.CIProvider.TriggerPipeline(repoPath, ref, vars)
	})
}

func (c ci) GetPipeline(repoPath, pipelineID string) (*provider.Pipeline, error) {
	return call(c.probe, "GetPipeline", func() (*provider.Pipeline, error) {
		return c.CIProvider.GetPipeline(repoPath, pipelineID)
	})
}

func (c ci) ListPipelines(repoPath string, limit int) ([]provider.Pipeline, error) {
	return call(c.probe, "ListPipelines", func() ([]provider.Pipeline, error) {
		return c.CIProvider.ListPipelines(repoPath, limit)
	})
}

// ─── REGISTRY ─────────────────────────────────────────────────────────────────

type registry struct {
	provider.RegistryProvider
	*probe
}

func (r registry) Check() (string, error) {
	return call(r.probe, "Check", r.RegistryProvider.Check)
}

func (r registry) ListTags(repoPath string) ([]string, error) {
	return call(r.probe, "ListTags", func() ([]string, error) { return r.RegistryProvider.ListTags(repoPath) })
}

func (r registry) DeleteImages(repoPath string) error {
	return call0(r.probe, "DeleteImages", func() error { return r.RegistryProvider.DeleteImages(repoPath) })
}

// ─── RUNTIME ──────────────────────────────────────────────────────────────────

type runtime struct {
	provider.RuntimeProvider
	*probe
}

func (r runtime) Check() (string, error) {
	return call(r.probe, "Check", r.RuntimeProvider.Check)
}

func (r runtime) Deploy(req provider.DeployRequest) (*provider.Deployment, error) {
	return call(r.probe, "Deploy", func() (*provider.Deployment, error) { return r.RuntimeProvider.Deploy(req) })
}

func (r runtime) Stop(deploymentID string) error {
	return call0(r.probe, "Stop", func() error { return r.RuntimeProvider.Stop(deploymentID) })
}

func (r runtime) Restart(deploymentID string) error {
	return call0(r.probe, "Restart", func() error { return r.RuntimeProvider.Restart(deploymentID) })
}

func (r runtime) Status(deploymentID string) (*provider.Deployment, error) {
	return call(r.probe, "Status", func() (*provider.Deployment, error) { return r.RuntimeProvider.Status(deploymentID) })
}

func (r runtime) List() ([]provider.Deployment, error) {
	return call(r.probe, "List", r.RuntimeProvider.List)
}

func (r runtime) Logs(deploymentID string, lines int) (string, error) {
	return call(r.probe, "Logs", func() (string, error) { return r.RuntimeProvider.Logs(deploymentID, lines) })
}

func (r runtime) Remove(name string) error {
	return call0(r.probe, "Remove", func() error { return r.RuntimeProvider.Remove(name) })
}

// ─── SECRETS ──────────────────────────────────────────────────────────────────

type secrets struct {
	provider.SecretsProvider
	*probe
}

func (s secrets) Check() (string, error) {
	return call(s.probe, "Check", s.SecretsProvider.Check)
}

func (s secrets) Get(path, key string) (string, error) {
	return call(s.probe, "Get", func() (string, error) { return s.SecretsProvider.Get(path, key) })
}

func (s secrets) ListSecrets(prefix string) ([]provider.SecretInfo, error) {
	return call(s.probe, "ListSecrets", func() ([]provider.SecretInfo, error) { return s.SecretsProvider.ListSecrets(prefix) })
}

func (s secrets) PutSecret(path, key, value string) error {
	return call0(s.probe, "PutSecret", func() error { return s.SecretsProvider.PutSecret(path, key, value) })
}

func (s secrets) DeleteSecret(path, key string) error {
	return call0(s.probe, "DeleteSecret", func() error { return s.SecretsProvider.DeleteSecret(path, key) })
}

// ─── IDENTITY ─────────────────────────────────────────────────────────────────

type identity struct {
	provider.IdentityProvider
	*probe
}

func (i identity) Check() (string, error) {
	return call(i.probe, "Check", i.IdentityProvider.Check)
}

func (i identity) ListGroups() ([]provider.Group, error) {
	return call(i.probe, "ListGroups", i.IdentityProvider.ListGroups)
}

type notifications struct {
	provider.NotificationProvider
	*probe
}

func (n notifications) Check() (string, error) {
	return call(n.probe, "Check", n.NotificationProvider.Check)
}

func (n notifications) Notify(msg provider.Notification) error {
	return call0(n.probe, "Notify", func() error { return n.NotificationProvider.Notify(msg) })
}

type observability struct {
	provider.ObservabilityProvider
	*probe
}

func (o observability) Check() (string, error) {
	return call(o.probe, "Check", o.ObservabilityProvider.Check)
}

func (o observability) Signals(q provider.SignalQuery) (*provider.Signals, error) {
	return call(o.probe, "Signals", func() (*provider.Signals, error) { return o.ObservabilityProvider.Signals(q) })
}

func (o observability) Logs(q provider.LogQuery) ([]provider.LogLine, error) {
	return call(o.probe, "Logs", func() ([]provider.LogLine, error) { return o.ObservabilityProvider.Logs(q) })
}
