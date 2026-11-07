package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"github.com/clemuscle/symphony/internal/config"
	"github.com/clemuscle/symphony/internal/provider"
	"gopkg.in/yaml.v3"
)

// envSecretsID : provider de secrets toujours présent (variables d'environnement)
const envSecretsID = "env"

// resolveConfig renvoie une copie de cfg où chaque référence secret:// des
// providers et des webhooks est remplacée par le secret. La moindre
// référence introuvable fait échouer l'ensemble : une configuration à moitié
// résolue retirerait des providers qui marchaient.
func resolveConfig(cfg *config.Config, lookup provider.SecretLookup) (*config.Config, error) {
	out := *cfg
	for _, sec := range out.Providers.Sections() {
		resolved := make([]config.ProviderDef, len(*sec.Defs))
		for i, def := range *sec.Defs {
			r, err := resolveDef(def, lookup)
			if err != nil {
				return nil, fmt.Errorf("providers.%s %s : %w", sec.Kind, def.ID, err)
			}
			resolved[i] = r
		}
		*sec.Defs = resolved
	}
	if cfg.Webhooks != nil {
		w := *cfg.Webhooks
		s, err := provider.ResolveSecret(w.Secret, lookup)
		if err != nil {
			return nil, fmt.Errorf("webhooks.secret : %w", err)
		}
		w.Secret = s
		out.Webhooks = &w
	}
	return &out, nil
}

// resolveDef : copie de def, références secret:// remplacées
func resolveDef(def config.ProviderDef, lookup provider.SecretLookup) (config.ProviderDef, error) {
	c := make(map[string]string, len(def.Config))
	for k, v := range def.Config {
		s, err := provider.ResolveSecret(v, lookup)
		if err != nil {
			return def, fmt.Errorf("%s : %w", k, err)
		}
		c[k] = s
	}
	def.Config = c
	return def, nil
}

// hasSecretRef : une valeur de def est une référence secret://
func hasSecretRef(def config.ProviderDef) bool {
	for _, v := range def.Config {
		if provider.IsSecretRef(v) {
			return true
		}
	}
	return false
}

// fingerprint résume la configuration cfg, secrets lus par lookup : il
// change quand un secret change dans son provider (rotation), alors que le
// fichier, lui, est le même
func fingerprint(cfg *config.Config, lookup provider.SecretLookup) (string, error) {
	resolved, err := resolveConfig(cfg, lookup)
	if err != nil {
		return "", err
	}
	data, err := yaml.Marshal(resolved)
	if err != nil {
		return "", fmt.Errorf("empreinte de la configuration : %w", err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])[:12], nil
}

// offlineSecrets : un provider de secrets qui ne lit rien (symphony
// validate) ; ses références sont acceptées, leurs valeurs inconnues
type offlineSecrets struct{ id, typ string }

func (p offlineSecrets) ID() string                      { return p.id }
func (p offlineSecrets) Type() string                    { return p.typ }
func (p offlineSecrets) Get(_, _ string) (string, error) { return "secret non lu hors ligne", nil }
func (p offlineSecrets) Check() (string, error)          { return "hors ligne", nil }
func (p offlineSecrets) ListSecrets(string) ([]provider.SecretInfo, error) {
	return nil, provider.ErrUnsupported
}
func (p offlineSecrets) PutSecret(_, _, _ string) error { return provider.ErrUnsupported }
func (p offlineSecrets) DeleteSecret(_, _ string) error { return provider.ErrUnsupported }
