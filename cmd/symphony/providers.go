package main

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/clemuscle/symphony/internal/config"
	"github.com/clemuscle/symphony/internal/provider"
	githubci "github.com/clemuscle/symphony/internal/provider/ci/githubactions"
	gitlabci "github.com/clemuscle/symphony/internal/provider/ci/gitlabci"
	keycloakidp "github.com/clemuscle/symphony/internal/provider/identity/keycloak"
	oidcidp "github.com/clemuscle/symphony/internal/provider/identity/oidc"
	slacknotify "github.com/clemuscle/symphony/internal/provider/notifications/slack"
	teamsnotify "github.com/clemuscle/symphony/internal/provider/notifications/teams"
	lokiobs "github.com/clemuscle/symphony/internal/provider/observability/loki"
	prometheusobs "github.com/clemuscle/symphony/internal/provider/observability/prometheus"
	"github.com/clemuscle/symphony/internal/provider/registry/ghcr"
	gitlabregistry "github.com/clemuscle/symphony/internal/provider/registry/gitlabregistry"
	argocdrt "github.com/clemuscle/symphony/internal/provider/runtime/argocd"
	dockerrt "github.com/clemuscle/symphony/internal/provider/runtime/docker"
	githubscm "github.com/clemuscle/symphony/internal/provider/scm/github"
	gitlabscm "github.com/clemuscle/symphony/internal/provider/scm/gitlab"
	envsecrets "github.com/clemuscle/symphony/internal/provider/secrets/env"
	vaultsecrets "github.com/clemuscle/symphony/internal/provider/secrets/vault"
)

// providerType : un type de provider : les clés de sa configuration, sa forge
// et sa construction. Une clé inconnue ou une clé requise absente fait
// refuser la configuration ; oneOf : au moins une de ces clés (un jeton, ou un
// SCM dont reprendre le jeton).
type providerType struct {
	required, optional, oneOf []string
	platform                  string // forge d'un SCM, d'un CI ou d'un registry
	// build crée le provider (définition résolue) et l'enregistre, enveloppé
	// pour mesurer ses appels (/metrics)
	build func(def config.ProviderDef, b *builder) (provider.Provider, error)
}

// observedBy : clés de chaque runtime qui désignent ses providers
// d'observabilité (lues par l'API, pas par le runtime)
var observedBy = []string{keyMetrics, keyLogs}

const (
	keyMetrics = "metrics" // un provider prometheus
	keyLogs    = "logs"    // un provider loki
)

// traefikKeys : clés d'un runtime docker dont les services passent par le
// Traefik de l'hôte ; les autres n'ont de sens qu'avec traefik_domain
var traefikKeys = []string{"traefik_network", "traefik_entrypoints", "traefik_tls", "traefik_certresolver", "traefik_port"}

// providerTypes : les types connus, par section
var providerTypes = map[string]map[string]providerType{
	provider.KindSecrets: {
		"vault": {
			required: []string{"url"},
			optional: []string{"namespace", "mount", "kv_version", "token", "role_id", "secret_id", "approle_mount"},
			build: func(def config.ProviderDef, b *builder) (provider.Provider, error) {
				return newVault(def)
			},
		},
		"env": {build: func(def config.ProviderDef, b *builder) (provider.Provider, error) {
			return envsecrets.New(def.ID), nil
		}},
	},
	provider.KindSCM: {
		"gitlab": {required: []string{"url", "token"}, optional: []string{"namespace"}, platform: provider.PlatformGitLab,
			build: func(def config.ProviderDef, b *builder) (provider.Provider, error) {
				c := def.Config
				return gitlabscm.New(def.ID, c["url"], c["token"]).WithNamespace(c["namespace"]), nil
			}},
		"github": {required: []string{"token"}, optional: []string{"org"}, platform: provider.PlatformGitHub,
			build: func(def config.ProviderDef, b *builder) (provider.Provider, error) {
				return githubscm.New(def.ID, def.Config["token"], def.Config["org"]), nil
			}},
	},
	provider.KindCI: {
		"gitlab_ci": {required: []string{"url"}, oneOf: []string{"token", "scm_ref"}, platform: provider.PlatformGitLab,
			build: func(def config.ProviderDef, b *builder) (provider.Provider, error) {
				token, err := b.token(def)
				if err != nil {
					return nil, err
				}
				return gitlabci.New(def.ID, def.Config["url"], token), nil
			}},
		"github_actions": {oneOf: []string{"token", "scm_ref"}, platform: provider.PlatformGitHub,
			build: func(def config.ProviderDef, b *builder) (provider.Provider, error) {
				token, err := b.token(def)
				if err != nil {
					return nil, err
				}
				return githubci.New(def.ID, token), nil
			}},
	},
	provider.KindRegistry: {
		"gitlab_registry": {required: []string{"url", "registry_host"}, oneOf: []string{"token", "scm_ref"}, platform: provider.PlatformGitLab,
			build: func(def config.ProviderDef, b *builder) (provider.Provider, error) {
				token, err := b.token(def)
				if err != nil {
					return nil, err
				}
				return gitlabregistry.New(def.ID, def.Config["url"], def.Config["registry_host"], token), nil
			}},
		"ghcr": {optional: []string{"owner"}, oneOf: []string{"token", "scm_ref"}, platform: provider.PlatformGitHub,
			build: func(def config.ProviderDef, b *builder) (provider.Provider, error) {
				token, err := b.token(def)
				if err != nil {
					return nil, err
				}
				return ghcr.New(def.ID, def.Config["owner"], token), nil
			}},
	},
	provider.KindRuntime: {
		"docker": {
			optional: slices.Concat([]string{"socket", "health_timeout", "tls_ca", "tls_cert", "tls_key", "public_host",
				"traefik_domain"}, traefikKeys, observedBy),
			build: func(def config.ProviderDef, b *builder) (provider.Provider, error) {
				return newDocker(def)
			},
		},
		"argocd": {
			required: []string{"url", "token", "repo", "repo_url"},
			optional: append([]string{"scm_ref", "insecure", "branch", "path", "project", "cluster",
				"namespace", "ingress_domain", "ingress_class", "ingress_port",
				"secret_store", "secret_store_provider"}, observedBy...),
			build: func(def config.ProviderDef, b *builder) (provider.Provider, error) {
				return newArgoCD(def, b.reg)
			},
		},
	},
	provider.KindIdentity: {
		"oidc": {
			required: []string{"issuer", "client_id"},
			optional: []string{"discovery_url", "client_secret", "redirect_url", "groups_claim"},
			build: func(def config.ProviderDef, b *builder) (provider.Provider, error) {
				return oidcidp.New(def.ID, oidcSettings(def))
			},
		},
		"keycloak": {
			required: []string{"url", "realm", "client_id"},
			optional: []string{"public_url", "client_secret", "redirect_url", "groups_claim",
				"directory_client_id", "directory_client_secret"},
			build: func(def config.ProviderDef, b *builder) (provider.Provider, error) {
				c := def.Config
				// url : Keycloak vu par Symphony, public_url vu par le navigateur
				// (défaut : url) ; l'annuaire demande un client de service
				return keycloakidp.New(def.ID, oidcSettings(def), keycloakidp.Config{
					URL:                   c["url"],
					PublicURL:             c["public_url"],
					Realm:                 c["realm"],
					DirectoryClientID:     c["directory_client_id"],
					DirectoryClientSecret: c["directory_client_secret"],
				})
			},
		},
	},
	provider.KindNotifications: {
		"slack": {required: []string{"webhook_url"}, build: func(def config.ProviderDef, b *builder) (provider.Provider, error) {
			return slacknotify.New(def.ID, def.Config["webhook_url"])
		}},
		"teams": {required: []string{"webhook_url"}, build: func(def config.ProviderDef, b *builder) (provider.Provider, error) {
			return teamsnotify.New(def.ID, def.Config["webhook_url"])
		}},
	},
	provider.KindObservability: {
		"prometheus": {required: []string{"url"}, optional: []string{"token", "slo_window"},
			build: func(def config.ProviderDef, b *builder) (provider.Provider, error) {
				return prometheusobs.New(def.ID, def.Config["url"], def.Config["token"], def.Config["slo_window"])
			}},
		"loki": {required: []string{"url"}, optional: []string{"token", "tenant"},
			build: func(def config.ProviderDef, b *builder) (provider.Provider, error) {
				return lokiobs.New(def.ID, def.Config["url"], def.Config["token"], def.Config["tenant"])
			}},
	},
}

// builder : le registry en construction et les définitions déjà résolues
type builder struct {
	reg  *provider.Registry
	scms map[string]config.ProviderDef // SCM résolus, par id : jeton repris par scm_ref
}

// token : le jeton du provider (token), sinon celui du SCM scm_ref (une seule
// référence au secret pour GitLab et sa CI)
func (b *builder) token(def config.ProviderDef) (string, error) {
	if token := def.Config["token"]; token != "" {
		return token, nil
	}
	scm, ok := b.scms[def.Config["scm_ref"]]
	if !ok {
		return "", fmt.Errorf("scm_ref %q : pas de provider SCM de cet id", def.Config["scm_ref"])
	}
	return scm.Config["token"], nil
}

// boolKey : la clé booléenne key de c (true, false), def si absente
func boolKey(c map[string]string, key string, def bool) (bool, error) {
	switch c[key] {
	case "":
		return def, nil
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	return false, fmt.Errorf("%s %q invalide (true, false)", key, c[key])
}

func oidcSettings(def config.ProviderDef) provider.OIDCSettings {
	c := def.Config
	return provider.OIDCSettings{
		Issuer:       c["issuer"],
		DiscoveryURL: c["discovery_url"],
		ClientID:     c["client_id"],
		ClientSecret: c["client_secret"],
		RedirectURL:  c["redirect_url"],
		GroupsClaim:  c["groups_claim"],
	}
}

func newVault(def config.ProviderDef) (*vaultsecrets.Provider, error) {
	c := def.Config
	kv := 0
	if v := c["kv_version"]; v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return nil, fmt.Errorf("kv_version %q invalide", v)
		}
		kv = n
	}
	return vaultsecrets.New(def.ID, vaultsecrets.Config{
		URL:          c["url"],
		Namespace:    c["namespace"],
		Mount:        c["mount"],
		KVVersion:    kv,
		Token:        c["token"],
		RoleID:       c["role_id"],
		SecretID:     c["secret_id"],
		AppRoleMount: c["approle_mount"],
	})
}

// newDocker : health_timeout, attente maximale du HEALTHCHECK de l'image à
// la bascule (durée Go, défaut 2m) ; hôte distant : socket tcp://<hôte>:2376
// avec tls_ca, tls_cert et tls_key ; public_host : l'hôte des URL ;
// traefik_* : services exposés par le Traefik de l'hôte
func newDocker(def config.ProviderDef) (*dockerrt.Provider, error) {
	c := def.Config
	opts := dockerrt.Options{TLSCA: c["tls_ca"], TLSCert: c["tls_cert"], TLSKey: c["tls_key"], PublicHost: c["public_host"]}
	if c["traefik_domain"] != "" {
		tlsOn, err := boolKey(c, "traefik_tls", true)
		if err != nil {
			return nil, err
		}
		opts.Traefik = &dockerrt.Traefik{Domain: c["traefik_domain"], Network: c["traefik_network"],
			Entrypoints: c["traefik_entrypoints"], TLS: tlsOn, CertResolver: c["traefik_certresolver"]}
		if v := c["traefik_port"]; v != "" {
			port, err := strconv.Atoi(v)
			if err != nil || port <= 0 || port > 65535 {
				return nil, fmt.Errorf("traefik_port %q invalide", v)
			}
			opts.Traefik.Port = port
		}
	} else {
		for _, k := range traefikKeys {
			if c[k] != "" {
				return nil, errors.New("traefik_domain requis avec les autres clés traefik_")
			}
		}
	}
	if v := c["health_timeout"]; v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return nil, fmt.Errorf("health_timeout %q invalide (ex. 90s, 2m)", v)
		}
		opts.HealthTimeout = d
	}
	rt, err := dockerrt.NewWithOptions(def.ID, orDefault(c["socket"], "/var/run/docker.sock"), opts)
	if err != nil {
		return nil, err
	}
	return rt, nil
}

// newArgoCD : le runtime écrit dans le repo de déploiement avec le SCM
// scm_ref (défaut : SCM par défaut), construit avant lui
func newArgoCD(def config.ProviderDef, reg *provider.Registry) (*argocdrt.Provider, error) {
	scm, err := reg.SCM(def.Config["scm_ref"])
	if err != nil {
		return nil, err
	}
	c := def.Config
	insecure, err := boolKey(c, "insecure", false)
	if err != nil {
		return nil, err
	}
	return argocdrt.New(def.ID, scm, argocdrt.Config{
		URL:           c["url"],
		Token:         c["token"],
		Insecure:      insecure,
		Repo:          c["repo"],
		Branch:        c["branch"],
		Path:          c["path"],
		RepoURL:       c["repo_url"],
		Project:       c["project"],
		Cluster:       c["cluster"],
		Namespace:     c["namespace"],
		IngressDomain: c["ingress_domain"],
		IngressClass:  c["ingress_class"],
		IngressPort:   c["ingress_port"],

		SecretStore:         c["secret_store"],
		SecretStoreProvider: orDefault(c["secret_store_provider"], "vault"),
	})
}
