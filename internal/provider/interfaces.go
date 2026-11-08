package provider

import (
	"errors"
	"time"
)

// ErrNotFound : la ressource n'existe pas (ou plus) chez le provider
var ErrNotFound = errors.New("introuvable")

// ErrUnsupported : le provider ne sait pas faire cette opération
var ErrUnsupported = errors.New("non pris en charge par ce provider")

// ─── SCM ──────────────────────────────────────────────────────────────────────

type SCMProvider interface {
	ID() string
	Platform() string // "gitlab", "github"
	CreateRepo(req CreateRepoRequest) (*Repo, error)
	PushFiles(repoPath, branch string, files map[string]string, commitMsg string) error
	ListRepos() ([]Repo, error)
	// ListGroupRepos : les repos actifs (ni archivés, ni forks, ni en cours de
	// suppression) d'un groupe
	// GitLab (sous-groupes compris) ou d'une organisation ou d'un compte
	// GitHub ; ErrNotFound si le groupe est absent
	ListGroupRepos(group string) ([]Repo, error)
	GetFileContent(repoPath, branch, filePath string) (string, error)
	ListFiles(repoPath, branch, dirPath string) ([]string, error)  // ErrNotFound si le dossier est absent
	DeleteFile(repoPath, branch, filePath, commitMsg string) error // ErrNotFound si absent
	DeleteRepo(repoPath string) error                              // ErrNotFound si absent
	// FileURL : la page web du fichier path du repo (repoWebURL) sur branch
	FileURL(repoWebURL, branch, path string) string
	// EnsureWebhook abonne url aux événements de pipeline du repo, avec secret
	// (vérifié à la réception) ; si url y est déjà abonnée, son secret est mis
	// à jour (rotation). ErrUnsupported si le provider ne sait pas le faire.
	EnsureWebhook(repoPath, url, secret string) error
	// Check : le provider répond et accepte ses identifiants (check.go)
	Check() (string, error)
}

type CreateRepoRequest struct {
	Name        string
	Description string
	Namespace   string
	Private     bool
}

type Repo struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Path          string `json:"path"` // "namespace/name"
	WebURL        string `json:"web_url"`
	HTTPCloneURL  string `json:"http_clone_url"`
	SSHCloneURL   string `json:"ssh_clone_url"`
	DefaultBranch string `json:"default_branch"`
}

// ─── CI ───────────────────────────────────────────────────────────────────────

type CIProvider interface {
	ID() string
	Platform() string                      // plateforme SCM sur laquelle ce CI tourne : "gitlab", "github"
	ConfigFile() string                    // chemin du fichier CI dans le repo (".gitlab-ci.yml", ".github/workflows/ci.yml")
	PipelinesURL(repoWebURL string) string // page des pipelines du repo
	TriggerPipeline(repoPath, ref string, vars map[string]string) (*Pipeline, error)
	GetPipeline(repoPath, pipelineID string) (*Pipeline, error)
	ListPipelines(repoPath string, limit int) ([]Pipeline, error)
	// Check : le provider répond et accepte ses identifiants (check.go)
	Check() (string, error)
}

type Pipeline struct {
	ID         string     `json:"id"`
	Status     string     `json:"status"` // pending, running, success, failed, canceled
	WebURL     string     `json:"web_url"`
	Ref        string     `json:"ref"`
	CreatedAt  time.Time  `json:"created_at"`
	FinishedAt *time.Time `json:"finished_at"`
}

// ─── REGISTRY ─────────────────────────────────────────────────────────────────

type RegistryProvider interface {
	ID() string
	GetImageURL(repoPath string) string
	ListTags(repoPath string) ([]string, error)
	Auth() *RegistryAuth // identifiants de pull, nil si aucun
	// DeleteImages supprime les images du projet, quand la suppression du
	// repo ne s'en charge pas (GHCR). Sans effet s'il n'y en a pas.
	DeleteImages(repoPath string) error
	// Check : le provider répond et accepte ses identifiants (check.go)
	Check() (string, error)
}

// RegistryAuth : identifiants transmis au runtime pour puller une image
type RegistryAuth struct {
	Username      string `json:"username"`
	Password      string `json:"password"`
	ServerAddress string `json:"serveraddress"`
}

// ─── RUNTIME ──────────────────────────────────────────────────────────────────

type RuntimeProvider interface {
	ID() string
	Type() string // "docker", "argocd"
	Deploy(req DeployRequest) (*Deployment, error)
	Stop(deploymentID string) error
	Restart(deploymentID string) error
	Status(deploymentID string) (*Deployment, error)
	List() ([]Deployment, error)
	Logs(deploymentID string, lines int) (string, error)
	// SecretRefs : le runtime transmet lui-même les secrets à l'application
	// (DeployRequest.SecretEnv, des références : Symphony ne lit pas leur
	// valeur) ; sinon Symphony les résout et les passe dans EnvVars. Un runtime
	// qui écrit dans Git (argocd) ne doit jamais recevoir de valeur.
	SecretRefs() bool
	// Kubernetes : le runtime déploie sur Kubernetes, avec le chart Helm ou la
	// base Kustomize d'une stack (DeployRequest.Manifests) et son infra
	// (DeployRequest.Infra)
	Kubernetes() bool
	// Remove supprime les déploiements du projet, dans tous ses environnements,
	// et tout ce qu'ils ont créé (conteneurs et images, ou Applications,
	// ressources et manifests). Sans effet s'il n'y en a pas. La suppression
	// peut finir après le retour : List ne les montre plus quand elle est
	// terminée.
	Remove(project string) error
	// Check : le provider répond et accepte ses identifiants (check.go)
	Check() (string, error)
}

type DeployRequest struct {
	// Name : nom du déploiement (conteneur, Application), unique par runtime :
	// DeploymentName(Project, Environment)
	Name        string            `json:"name"`
	Project     string            `json:"project"`
	Environment string            `json:"environment"` // vide : sans environnements
	Image       string            `json:"image"`
	Tag         string            `json:"tag"`
	Port        int               `json:"port"`      // port écouté par l'appli dans le container
	HostPort    int               `json:"host_port"` // 0 : celui du déploiement précédent, sinon choisi par le runtime
	EnvVars     map[string]string `json:"env_vars"`
	// Variables dont la valeur est un secret, quand SecretRefs() : références
	// seules, lues dans le cluster par le runtime
	SecretEnv     map[string]SecretRef `json:"-"`
	HealthCheck   string               `json:"health_check"`
	RestartPolicy string               `json:"restart_policy"`
	RegistryAuth  *RegistryAuth        `json:"-"` // renseigné par l'API, jamais lu du body
	// Manifests : chart Helm ou base Kustomize fournis par la stack du projet,
	// lus dans son repo ; nil : le runtime génère les siens. Un runtime qui
	// n'en a pas l'usage (docker) les ignore.
	Manifests *Manifests `json:"-"`
	// Infra : manifests d'opérateurs de la stack (base de données…), appliqués
	// avec le service ; un runtime qui ne sait pas le faire (docker) refuse
	Infra *Infra `json:"-"`
	// MetricsPath : chemin des métriques Prometheus de l'appli (fiche,
	// symphony.io/metrics-path) ; le runtime fait scruter ses pods. Vide : aucune
	MetricsPath string `json:"-"`
}

// Infra : les fichiers de l'infra d'un service et les variables de l'appli
// lues dans les secrets qu'elle crée
type Infra struct {
	Files map[string]string // chemin relatif au dossier de l'infra → contenu
	// Env : variable → secret (nom sans le préfixe du déploiement) et clé
	Env map[string]InfraSecretRef
}

type InfraSecretRef struct{ Secret, Key string }

// InfraResource : un objet de l'infra d'un déploiement et son état
type InfraResource struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Health string `json:"health"` // Healthy, Progressing, Degraded…
}

// Manifests : les fichiers d'un chart Helm ou d'une base Kustomize
type Manifests struct {
	Kind  string            // ManifestsHelm ou ManifestsKustomize
	Files map[string]string // chemin relatif au chart ou à la base → contenu
}

const (
	ManifestsHelm      = "helm"
	ManifestsKustomize = "kustomize"
)

type Deployment struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Project     string    `json:"project"`     // projet déployé (labels du runtime)
	Environment string    `json:"environment"` // vide : déploiement sans environnement
	Image       string    `json:"image"`
	Status      string    `json:"status"` // running, deploying, stopped, error
	URL         string    `json:"url"`
	Port        int       `json:"port"` // port publié côté hôte (celui de l'URL)
	CreatedAt   time.Time `json:"created_at"`
	// Runtime qui porte le déploiement, renseigné par l'API
	Provider string `json:"provider"`
	// État GitOps (runtime argocd) : synchronisation avec Git et santé
	Sync   string `json:"sync,omitempty"`   // Synced, OutOfSync
	Health string `json:"health,omitempty"` // Healthy, Progressing, Degraded…
	// Infra : objets de l'infra de la stack (runtime argocd)
	Infra []InfraResource `json:"infra,omitempty"`
}

// ─── SECRETS ──────────────────────────────────────────────────────────────────

// SecretsProvider lit des secrets (Vault, variables d'environnement…). La
// configuration y fait référence par secret://<id>/<path>#<key>.
type SecretsProvider interface {
	ID() string
	Type() string // "env", "vault"
	// Get renvoie la valeur key du secret path ; ErrNotFound si l'un ou
	// l'autre est absent. Pour env, path est le nom de la variable.
	Get(path, key string) (string, error)
	// Secrets des applis en self-service (Vault, OpenBao) ; ErrUnsupported
	// pour un provider en lecture seule (env).
	// ListSecrets : les secrets directement sous le dossier prefix, avec
	// leurs clés, jamais leurs valeurs (vide si le dossier n'existe pas)
	ListSecrets(prefix string) ([]SecretInfo, error)
	// PutSecret ajoute ou remplace la clé key du secret path
	PutSecret(path, key, value string) error
	// DeleteSecret retire la clé key du secret path ; key vide, ou dernière
	// clé : le secret entier, toutes ses versions
	DeleteSecret(path, key string) error
	// Check : le provider répond et accepte ses identifiants (check.go)
	Check() (string, error)
}

// SecretInfo : un secret et ses clés, sans les valeurs
type SecretInfo struct {
	Name      string     `json:"name"` // dernier élément du chemin
	Keys      []string   `json:"keys"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"` // KV v2 seulement
}

// ─── OBSERVABILITY ────────────────────────────────────────────────────────────

// ObservabilityProvider lit l'état des services déployés : métriques
// (Prometheus) ou journaux (Loki). Chaque runtime désigne les siens (clés
// metrics et logs de sa configuration).
type ObservabilityProvider interface {
	ID() string
	Type() string // "prometheus", "loki"
	// Signals : trafic, erreurs, latence et disponibilité d'un service ;
	// ErrUnsupported pour un provider de journaux
	Signals(q SignalQuery) (*Signals, error)
	// Logs : les dernières lignes d'un service, les plus récentes d'abord ;
	// ErrUnsupported pour un provider de métriques
	Logs(q LogQuery) ([]LogLine, error)
	// Check : le provider répond (check.go)
	Check() (string, error)
}

// Service : le service dont on lit les séries ou les journaux (sélecteur par
// convention : labels symphony_project et symphony_environment)
type Service struct {
	Project     string
	Environment string // vide : tous
}

// SignalQuery : les séries d'un service, et les requêtes qui remplacent
// celles par convention (fiche du projet ; {{selector}} y est remplacé par le
// sélecteur du service)
type SignalQuery struct {
	Service
	Selector    string // remplace le sélecteur par convention
	RequestRate string
	ErrorRatio  string
	LatencyP99  string
}

// Signals : une mesure absente (pas de trafic, pas de série) vaut nil
type Signals struct {
	Up           *float64      `json:"up"`           // part des instances scrutées qui répondent
	RequestRate  *float64      `json:"request_rate"` // requêtes par seconde (5 min)
	ErrorRatio   *float64      `json:"error_ratio"`  // part de réponses 5xx (5 min)
	LatencyP99   *float64      `json:"latency_p99"`  // secondes (5 min)
	Availability *float64      `json:"availability"` // part de réponses hors 5xx sur la fenêtre des SLO
	Window       string        `json:"window"`       // fenêtre des SLO (ex. 30d)
	Requests     []SeriesPoint `json:"requests"`     // requêtes par seconde, dernière heure
	Query        string        `json:"query"`        // sélecteur utilisé, pour le diagnostic
}

type SeriesPoint struct {
	Time  time.Time `json:"time"`
	Value float64   `json:"value"`
}

// LogQuery : les journaux d'un service
type LogQuery struct {
	Service
	Selector string        // remplace le sélecteur par convention (fiche)
	Contains string        // texte cherché, vide : tout
	Errors   bool          // lignes d'erreur seulement
	Since    time.Duration // défaut : 1 h
	Limit    int           // défaut : 200
}

type LogLine struct {
	Time time.Time `json:"time"`
	Line string    `json:"line"`
}

// ─── NOTIFICATIONS ────────────────────────────────────────────────────────────

// NotificationProvider : un canal où Symphony prévient une équipe (Slack,
// Microsoft Teams…), par webhook entrant
type NotificationProvider interface {
	ID() string
	Type() string // "slack", "teams"
	Notify(n Notification) error
	// Check : réglages lisibles, sans rien publier (check.go)
	Check() (string, error)
}

// Notification : un message court, avec un lien vers Symphony
type Notification struct {
	Title string
	Text  string
	URL   string // vide : pas de lien
	Level string // info, success, failure, approval
}

// Forges : la plateforme d'un SCM, d'un CI ou d'un registry ; un CI ne
// tourne que sur les repos de sa forge
const (
	PlatformGitLab = "gitlab"
	PlatformGitHub = "github"
)

// Statuts d'une pipeline (ceux de GitLab CI ; GitHub Actions est traduit)
const (
	PipelinePending  = "pending"
	PipelineRunning  = "running"
	PipelineSuccess  = "success"
	PipelineFailed   = "failed"
	PipelineCanceled = "canceled"
	PipelineSkipped  = "skipped"
)

// PipelineDone : la pipeline est finie, et réussie (ok)
func PipelineDone(status string) (done, ok bool) {
	switch status {
	case PipelineSuccess:
		return true, true
	case PipelineFailed, PipelineCanceled, PipelineSkipped:
		return true, false
	}
	return false, false
}

// Statuts d'un déploiement, communs aux runtimes
const (
	DeploymentDeploying = "deploying"
	DeploymentRunning   = "running"
	DeploymentStopped   = "stopped"
	DeploymentError     = "error"
)

// Niveaux d'une notification
const (
	NotifyInfo     = "info"
	NotifySuccess  = "success"
	NotifyFailure  = "failure"
	NotifyApproval = "approval"
)

// ─── IDENTITY ─────────────────────────────────────────────────────────────────

// IdentityProvider : fournisseur d'identité OIDC (connexion des utilisateurs),
// et annuaire quand il en a un (Keycloak)
type IdentityProvider interface {
	ID() string
	Type() string // "oidc", "keycloak"
	OIDC() OIDCSettings
	// ListGroups : groupes de l'annuaire (équipes), triés par nom.
	// ErrUnsupported si le provider n'a pas d'annuaire.
	ListGroups() ([]Group, error)
	// Check : le provider répond et accepte ses identifiants (check.go)
	Check() (string, error)
}

// OIDCSettings : ce dont la connexion OIDC a besoin
type OIDCSettings struct {
	Issuer       string // tel que le voit le navigateur (claim iss)
	DiscoveryURL string // où Symphony lit la découverte, si elle diffère de l'issuer
	ClientID     string
	ClientSecret string // vide : client public (PKCE)
	RedirectURL  string // vide : déduite de la requête
	GroupsClaim  string // défaut : groups
}

// Discovery : où lire la découverte OIDC (DiscoveryURL, sinon Issuer) ;
// l'issuer attendu dans les jetons reste Issuer
func (s OIDCSettings) Discovery() string {
	if s.DiscoveryURL != "" {
		return s.DiscoveryURL
	}
	return s.Issuer
}

type Group struct {
	Name string `json:"name"`
	Path string `json:"path"` // chemin complet dans l'annuaire (/parent/enfant)
}
