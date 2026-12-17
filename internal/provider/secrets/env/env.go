// Package env : provider de secrets qui lit les variables d'environnement
// (secret://env/GITLAB_TOKEN). Toujours disponible sous l'id "env".
package env

import (
	"fmt"
	"os"

	"github.com/clemuscle/symphony/internal/provider"
)

type Provider struct{ id string }

func New(id string) *Provider { return &Provider{id: id} }

func (p *Provider) ID() string   { return p.id }
func (p *Provider) Type() string { return "env" }

// Get lit la variable path ; key n'a pas de sens ici et doit être vide.
// Une variable vide compte comme absente.
func (p *Provider) Get(path, key string) (string, error) {
	if key != "" {
		return "", fmt.Errorf("pas de clé pour une variable d'environnement (#%s)", key)
	}
	v := os.Getenv(path)
	if v == "" {
		return "", fmt.Errorf("variable %s: %w", path, provider.ErrNotFound)
	}
	return v, nil
}

// Les variables d'environnement se lisent seulement
func (p *Provider) ListSecrets(string) ([]provider.SecretInfo, error) {
	return nil, provider.ErrUnsupported
}
func (p *Provider) PutSecret(_, _, _ string) error { return provider.ErrUnsupported }
func (p *Provider) DeleteSecret(_, _ string) error { return provider.ErrUnsupported }

// Check : rien à joindre, les variables d'environnement du processus
func (p *Provider) Check() (string, error) { return "variables d'environnement", nil }
