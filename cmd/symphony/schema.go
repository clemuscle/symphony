package main

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/clemuscle/symphony/internal/config"
	"github.com/clemuscle/symphony/internal/provider"
)

// validateProviders vérifie chaque définition de la configuration : id
// présent et unique dans sa section, type connu, clés connues et complètes.
// Toutes les erreurs sont rapportées ensemble.
func validateProviders(p config.ProvidersConfig) error {
	var errs []error
	for _, s := range p.Sections() {
		seen := map[string]bool{}
		for i, def := range *s.Defs {
			where := fmt.Sprintf("providers.%s[%d]", s.Kind, i)
			if def.ID != "" {
				where = fmt.Sprintf("providers.%s %s", s.Kind, def.ID)
			}
			switch {
			case def.ID == "":
				errs = append(errs, fmt.Errorf("%s : id requis", where))
			case seen[def.ID]:
				errs = append(errs, fmt.Errorf("%s : id en double", where))
			case s.Kind == provider.KindSecrets && def.ID == envSecretsID:
				errs = append(errs, fmt.Errorf("%s : id réservé (variables d'environnement, toujours là)", where))
			}
			seen[def.ID] = true
			if err := validateDef(s.Kind, def); err != nil {
				errs = append(errs, fmt.Errorf("%s : %w", where, err))
			}
		}
	}
	return errors.Join(errs...)
}

// validateDef vérifie une définition contre le schéma de son type
func validateDef(kind string, def config.ProviderDef) error {
	types := providerTypes[kind]
	schema, ok := types[def.Type]
	if !ok {
		return fmt.Errorf("type %q inconnu (%s)", def.Type, strings.Join(sortedKeys(types), ", "))
	}
	allowed := slices.Concat(schema.required, schema.optional, schema.oneOf)
	var unknown, missing []string
	for k := range def.Config {
		if !slices.Contains(allowed, k) {
			unknown = append(unknown, k)
		}
	}
	for _, k := range schema.required {
		if def.Config[k] == "" {
			missing = append(missing, k)
		}
	}
	sort.Strings(unknown)
	var errs []error
	if len(unknown) > 0 {
		hint := ""
		if slices.ContainsFunc(unknown, func(k string) bool { return strings.HasSuffix(k, "_env") }) {
			hint = " ; une variable d'environnement s'écrit secret://env/<VARIABLE>"
		}
		errs = append(errs, fmt.Errorf("clé(s) inconnue(s) %s (connues : %s)%s",
			strings.Join(unknown, ", "), strings.Join(slices.Sorted(slices.Values(allowed)), ", "), hint))
	}
	if len(missing) > 0 {
		errs = append(errs, fmt.Errorf("clé(s) requise(s) absente(s) : %s", strings.Join(missing, ", ")))
	}
	if len(schema.oneOf) > 0 && !slices.ContainsFunc(schema.oneOf, func(k string) bool { return def.Config[k] != "" }) {
		errs = append(errs, fmt.Errorf("l'une de ces clés est requise : %s", strings.Join(schema.oneOf, ", ")))
	}
	return errors.Join(errs...)
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
