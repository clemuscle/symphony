package main

import (
	"errors"
	"fmt"

	"github.com/clemuscle/symphony/internal/config"
	"github.com/clemuscle/symphony/internal/provider"
)

// buildAppSecrets : le provider de la section app_secrets, qui doit exister
// et savoir écrire (pas env). Sans section : "" (pas de self-service).
func buildAppSecrets(cfg *config.Config, dir provider.Directory) (string, error) {
	if cfg.AppSecrets == nil {
		return "", nil
	}
	id := cfg.AppSecrets.Provider
	switch {
	case id == "":
		return "", errors.New("provider requis (id d'un provider de secrets inscriptible, ex. vault)")
	case id == envSecretsID:
		return "", errors.New("provider : env se lit seulement, et une appli ne lit jamais l'environnement de Symphony")
	}
	if _, err := dir.Lookup(provider.KindSecrets, id); err != nil {
		return "", fmt.Errorf("provider %q absent de providers.secrets", id)
	}
	return id, nil
}
