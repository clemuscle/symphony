package main

import (
	"errors"
	"fmt"

	"github.com/clemuscle/symphony/internal/app"
	"github.com/clemuscle/symphony/internal/config"
	"github.com/clemuscle/symphony/internal/provider"
)

// buildObservability : pour chaque runtime, ses providers de métriques
// (clé metrics, un prometheus) et de journaux (clé logs, un loki)
func buildObservability(cfg *config.Config, dir provider.Directory) (map[string]app.Observability, error) {
	bindings := map[string]app.Observability{}
	var errs []error
	check := func(runtime, key, id, want string) {
		if id == "" {
			return
		}
		info, err := dir.Lookup(provider.KindObservability, id)
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("providers.runtime %s : %s %q absent de providers.observability", runtime, key, id))
		case info.Type != want:
			errs = append(errs, fmt.Errorf("providers.runtime %s : %s %q est un provider %s (%s attendu)", runtime, key, id, info.Type, want))
		}
	}
	for _, def := range cfg.Providers.Runtime {
		b := app.Observability{Metrics: def.Config[keyMetrics], Logs: def.Config[keyLogs]}
		check(def.ID, keyMetrics, b.Metrics, "prometheus")
		check(def.ID, keyLogs, b.Logs, "loki")
		if b.Metrics != "" || b.Logs != "" {
			bindings[def.ID] = b
		}
	}
	return bindings, errors.Join(errs...)
}
