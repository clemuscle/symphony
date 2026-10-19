package main

import (
	"errors"
	"fmt"

	"github.com/clemuscle/symphony/internal/config"
	"github.com/clemuscle/symphony/internal/provider"
)

// buildAppSecrets : le provider de la section app_secrets, qui doit exister
// et savoir écrire (pas env). Sans section : "" (pas de self-service).
func buildAppSecrets(cfg *config.Config, providers *provider.Registry) (string, error) {
	if cfg.AppSecrets == nil {
		return "", nil
	}
	id := cfg.AppSecrets.Provider
	if id == "" {
		return "", errors.New("app_secrets.provider requis (id d'un provider de secrets inscriptible, ex. vault)")
	}
	if id == envSecretsID {
		return "", errors.New("app_secrets.provider : env se lit seulement, et une appli ne lit jamais l'environnement de Symphony")
	}
	if _, err := providers.Secrets(id); err != nil {
		return "", fmt.Errorf("app_secrets.provider %q absent de providers.secrets", id)
	}
	return id, nil
}
