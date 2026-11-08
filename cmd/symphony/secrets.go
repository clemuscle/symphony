package main

import (
	"errors"
	"fmt"

	"github.com/clemuscle/symphony/internal/config"
	"github.com/clemuscle/symphony/internal/provider"
	"gopkg.in/yaml.v3"
)

// envSecretsID : provider de secrets toujours présent (variables d'environnement)
const envSecretsID = "env"

// resolveConfig renvoie une copie de cfg où chaque référence secret:// des
// providers et des webhooks est remplacée par le secret, section après
// section (provider.Kinds). visit (facultatif) reçoit chaque définition,
// telle quelle et résolue : build y construit le provider, et lookup voit les providers de
// secrets déjà construits. Toutes les erreurs sont rendues ensemble : une
// configuration à moitié résolue retirerait des providers qui marchaient.
func resolveConfig(cfg *config.Config, lookup provider.SecretLookup, visit func(kind string, def, resolved config.ProviderDef) error) (*config.Config, error) {
	out := *cfg
	var errs []error
	for _, sec := range out.Providers.Sections() {
		resolved := make([]config.ProviderDef, 0, len(*sec.Defs))
		for _, def := range *sec.Defs {
			r, err := resolveDef(def, lookup)
			if err == nil && visit != nil {
				err = visit(sec.Kind, def, r)
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("providers.%s %s : %w", sec.Kind, def.ID, err))
			}
			resolved = append(resolved, r)
		}
		*sec.Defs = resolved
	}
	if cfg.Webhooks != nil {
		w := *cfg.Webhooks
		s, err := provider.ResolveSecret(w.Secret, lookup)
		if err != nil {
			errs = append(errs, fmt.Errorf("webhooks.secret : %w", err))
		}
		w.Secret = s
		out.Webhooks = &w
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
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

// fingerprint résume une configuration résolue : il change quand un secret
// change dans son provider (rotation), alors que le fichier, lui, est le même
func fingerprint(resolved *config.Config) (string, error) {
	data, err := yaml.Marshal(resolved)
	if err != nil {
		return "", fmt.Errorf("empreinte de la configuration : %w", err)
	}
	return config.Revision(data), nil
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
