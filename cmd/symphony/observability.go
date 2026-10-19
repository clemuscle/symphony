package main

import (
	"errors"
	"fmt"

	"github.com/clemuscle/symphony/internal/api/handlers"
	"github.com/clemuscle/symphony/internal/config"
	"github.com/clemuscle/symphony/internal/provider"
)

// buildObservability : pour chaque runtime, ses providers de métriques
// (clé metrics, un prometheus) et de journaux (clé logs, un loki), vérifiés
// contre providers.observability
func buildObservability(cfg *config.Config, providers *provider.Registry) (map[string]handlers.ObservabilityBinding, error) {
	bindings := map[string]handlers.ObservabilityBinding{}
	var errs []error
	check := func(runtime, key, id, want string) {
		if id == "" {
			return
		}
		p, err := providers.Observability(id)
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("providers.runtime %s : %s %q absent de providers.observability", runtime, key, id))
		case p.Type() != want:
			errs = append(errs, fmt.Errorf("providers.runtime %s : %s %q est un provider %s (%s attendu)", runtime, key, id, p.Type(), want))
		}
	}
	for _, def := range cfg.Providers.Runtime {
		b := handlers.ObservabilityBinding{Metrics: def.Config["metrics"], Logs: def.Config["logs"]}
		check(def.ID, "metrics", b.Metrics, "prometheus")
		check(def.ID, "logs", b.Logs, "loki")
		if b.Metrics != "" || b.Logs != "" {
			bindings[def.ID] = b
		}
	}
	return bindings, errors.Join(errs...)
}
