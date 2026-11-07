package main

import (
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/clemuscle/symphony/internal/app"
	"github.com/clemuscle/symphony/internal/auth"
	"github.com/clemuscle/symphony/internal/config"
	"github.com/clemuscle/symphony/internal/environments"
	"github.com/clemuscle/symphony/internal/gitops"
	"github.com/clemuscle/symphony/internal/provider"
	"github.com/clemuscle/symphony/internal/provider/instrumented"
	envsecrets "github.com/clemuscle/symphony/internal/provider/secrets/env"
	"github.com/clemuscle/symphony/internal/webhook"
	officialstacks "github.com/clemuscle/symphony/stacks"
)

// Une configuration passe par trois étapes, les mêmes au démarrage, au
// rechargement et pour symphony validate :
//
//  1. declare : chaque définition de provider est conforme à son type, et
//     l'annuaire qui en découle (ids, types, forges, défauts) existe ;
//  2. settle : chaque section (environnements, notifications, découverte…)
//     ne désigne que des providers de cet annuaire ;
//  3. build : les providers sont construits, secrets résolus.
//
// Les deux premières ne lisent aucun secret : symphony validate les fait
// entièrement hors ligne.

// compiled : ce qu'une configuration produit, prêt à être mis en place
type compiled struct {
	providers   *provider.Registry
	settings    *app.Settings
	warnings    []string // appliquée, mais à corriger (ancien nom de section…)
	fingerprint string   // change quand un secret change dans son provider
}

// compile : les trois étapes, pour le serveur. Toute erreur fait refuser la
// configuration entière : une configuration à moitié appliquée retirerait
// des providers qui marchaient.
func compile(cfg *config.Config, codec *auth.Codec) (*compiled, error) {
	dir, err := declare(cfg)
	if err != nil {
		return nil, err
	}
	settings, warnings, err := settle(cfg, dir)
	if err != nil {
		return nil, err
	}
	providers, resolved, _, err := build(cfg, false)
	if err != nil {
		return nil, err
	}
	if settings.Policy, err = buildPolicy(resolved, providers, codec); err != nil {
		return nil, err
	}
	if settings.Webhooks, err = buildWebhooks(resolved); err != nil {
		return nil, err
	}
	fp, err := fingerprint(cfg, providers.Secrets)
	if err != nil {
		return nil, err
	}
	return &compiled{providers: providers, settings: settings, warnings: warnings, fingerprint: fp}, nil
}

// ─── 1. Annuaire déclaré ────────────────────────────────────────────────────

// declared : les providers que déclare une configuration, d'après ses
// définitions ; un provider.Directory hors ligne
type declared map[string]*declaredSection

type declaredSection struct {
	defs map[string]config.ProviderDef
	def  string
}

// declare vérifie les définitions (types et clés connus, ids uniques) et
// leurs références entre elles (scm_ref, SCM par défaut)
func declare(cfg *config.Config) (declared, error) {
	if err := validateProviders(cfg.Providers); err != nil {
		return nil, err
	}
	d := declared{}
	for _, kind := range provider.Kinds {
		d[kind] = &declaredSection{defs: map[string]config.ProviderDef{}}
	}
	d.add(provider.KindSecrets, config.ProviderDef{ID: envSecretsID, Type: "env"})
	for _, sec := range cfg.Providers.Sections() {
		for _, def := range *sec.Defs {
			d.add(sec.Kind, def)
		}
	}
	var errs []error
	if _, err := d.Lookup(provider.KindSCM, ""); err != nil {
		errs = append(errs, fmt.Errorf("pas de provider SCM par défaut : %w", err))
	}
	for _, sec := range cfg.Providers.Sections() {
		for _, def := range *sec.Defs {
			ref, ok := def.Config["scm_ref"]
			if !ok {
				continue
			}
			if _, err := d.Lookup(provider.KindSCM, ref); err != nil {
				errs = append(errs, fmt.Errorf("providers.%s %s : scm_ref %q : pas de provider SCM de cet id", sec.Kind, def.ID, ref))
			}
		}
	}
	return d, errors.Join(errs...)
}

func (d declared) add(kind string, def config.ProviderDef) {
	s := d[kind]
	s.defs[def.ID] = def
	// Comme le Registry : le premier, sauf si un autre est marqué default
	if provider.HasDefault(kind) && (def.Default || len(s.defs) == 1) {
		s.def = def.ID
	}
}

func (d declared) Lookup(kind, id string) (provider.Info, error) {
	s := d[kind]
	if id == "" {
		id = s.def
	}
	def, ok := s.defs[id]
	if !ok {
		return provider.Info{}, fmt.Errorf("%s provider %q not found", kind, id)
	}
	return provider.Info{Kind: kind, ID: id, Type: def.Type, Default: id == s.def,
		Platform: providerTypes[kind][def.Type].platform}, nil
}

// ─── 2. Sections ────────────────────────────────────────────────────────────

// settle : les réglages de chaque section, vérifiés contre l'annuaire dir ;
// toutes les erreurs ensemble, chacune préfixée de sa section. Policy et
// Webhooks demandent des secrets : build les complète.
func settle(cfg *config.Config, dir provider.Directory) (*app.Settings, []string, error) {
	s := &app.Settings{CatalogueFile: orDefault(cfg.Catalogue.File, gitops.DefaultCatalogueFile)}
	var errs []error
	check := func(section string, err error) {
		if err != nil {
			errs = append(errs, fmt.Errorf("%s : %w", section, err))
		}
	}
	var warnings []string
	var err error
	s.Stacks, warnings, err = stacksSource(cfg)
	check("stacks", err)
	s.Environments = environments.List(cfg.Environments)
	check("environments", environments.Validate(cfg.Environments, func(rt string) bool {
		_, err := dir.Lookup(provider.KindRuntime, rt)
		return rt != "" && err == nil
	}))
	s.Notifications, err = buildNotifications(cfg, dir)
	check("notifications", err)
	s.AppSecrets, err = buildAppSecrets(cfg, dir)
	check("app_secrets", err)
	s.Observability, err = buildObservability(cfg, dir)
	check("observabilité", err)
	s.Discovery, err = buildDiscovery(cfg, dir)
	check("catalogue.discovery", err)
	check("auth", checkAuth(cfg, dir))
	check("webhooks", checkWebhooks(cfg))
	return s, warnings, errors.Join(errs...)
}

// checkAuth : les rôles sont connus et le provider de la connexion existe
func checkAuth(cfg *config.Config, dir provider.Directory) error {
	if cfg.Auth == nil {
		return nil
	}
	if _, err := auth.NewRoleMapper(cfg.Auth.Roles); err != nil {
		return err
	}
	_, err := dir.Lookup(provider.KindIdentity, cfg.Auth.Identity)
	return err
}

// minWebhookSecret : longueur minimale du secret des webhooks entrants (pour
// qu'il ne se devine pas)
const minWebhookSecret = 16

// checkWebhooks : une URL et un secret ; la longueur d'un secret lu dans un
// coffre se vérifie à la construction
func checkWebhooks(cfg *config.Config) error {
	w := cfg.Webhooks
	switch {
	case w == nil || w.URL == "":
		return nil
	case !provider.IsSecretRef(w.Secret) && len(w.Secret) < minWebhookSecret:
		return fmt.Errorf("secret : %d caractères au moins requis (ex. secret://env/WEBHOOK_SECRET)", minWebhookSecret)
	}
	return nil
}

// stacksSource : d'où lire les stacks (section stacks, ou l'ancienne section
// templates), avec leurs défauts, et ce que l'admin doit corriger. Une stack
// officielle inconnue est une erreur : la configuration est refusée.
func stacksSource(cfg *config.Config) (gitops.StackSource, []string, error) {
	legacy := gitops.StackSource{Repo: "root/symphony-templates", Branch: defaultBranch, Path: "templates"}
	switch {
	case cfg.Stacks != nil && cfg.Templates != nil:
		return gitops.StackSource{}, nil, fmt.Errorf("stacks et templates (son ancien nom) : n'en garder qu'une")
	case cfg.Templates != nil:
		return gitops.StackSource{
				Repo:   orDefault(cfg.Templates.Repo, legacy.Repo),
				Branch: orDefault(cfg.Templates.Branch, legacy.Branch),
				Path:   orDefault(cfg.Templates.Path, legacy.Path),
			}, []string{"section templates : renommée stacks (l'ancien nom est lu jusqu'à la v1.0 ; " +
				"défauts de stacks : dossier stacks, et official pour le catalogue officiel)"}, nil
	case cfg.Stacks == nil:
		return legacy, []string{"pas de section stacks : stacks lues dans root/symphony-templates, dossier templates " +
			"(ancien défaut, à déclarer : il disparaît à la v1.0)"}, nil
	}
	src := gitops.StackSource{
		Repo:     cfg.Stacks.Repo,
		Branch:   orDefault(cfg.Stacks.Branch, defaultBranch),
		Path:     orDefault(cfg.Stacks.Path, "stacks"),
		Official: cfg.Stacks.Official,
	}
	available := gitops.OfficialNames(officialstacks.FS())
	for _, name := range src.Official {
		if name != "*" && !slices.Contains(available, name) {
			return src, nil, fmt.Errorf("official : %q inconnue (%s, ou * pour toutes)", name, strings.Join(available, ", "))
		}
	}
	var warnings []string
	if src.Repo == "" && len(src.Official) == 0 {
		warnings = append(warnings, "stacks : ni repo ni official, aucune stack n'est proposée")
	}
	return src, warnings, nil
}

// defaultBranch : branche des repos de la configuration (stacks, config_source)
const defaultBranch = "main"

// ─── 3. Providers ───────────────────────────────────────────────────────────

// build crée les providers de cfg, section après section (provider.Kinds) :
// chaque définition est résolue avec les providers de secrets déjà
// construits, puis construite. Renvoie aussi la configuration résolue.
//
// Hors ligne (offline), les providers de secrets sont construits pour être
// vérifiés puis remplacés par un substitut qui ne lit rien : une valeur
// secrète est alors inconnue, et un provider qui ne se construit pas faute de
// la connaître est signalé (unverifiable) au lieu d'être refusé.
func build(cfg *config.Config, offline bool) (reg *provider.Registry, resolved *config.Config, unverifiable []string, err error) {
	reg = provider.NewRegistry()
	if offline {
		reg.RegisterSecrets(offlineSecrets{envSecretsID, "env"}, false)
	} else {
		reg.RegisterSecrets(instrumented.Secrets(envsecrets.New(envSecretsID)), false)
	}
	b := &builder{reg: reg, scms: map[string]config.ProviderDef{}}
	out := *cfg
	var errs []error
	for _, sec := range out.Providers.Sections() {
		done := make([]config.ProviderDef, 0, len(*sec.Defs))
		for _, def := range *sec.Defs {
			r, err := resolveDef(def, reg.Secrets)
			if err != nil {
				// Référence mal formée ou provider de secrets absent : hors
				// ligne aussi, c'est une erreur
				errs = append(errs, fmt.Errorf("providers.%s %s : %w", sec.Kind, def.ID, err))
				continue
			}
			if sec.Kind == provider.KindSCM {
				b.scms[r.ID] = r
			}
			err = providerTypes[sec.Kind][r.Type].build(r, b)
			switch {
			case err != nil && offline && hasSecretRef(def):
				unverifiable = append(unverifiable, fmt.Sprintf("providers.%s %s", sec.Kind, def.ID))
			case err != nil:
				errs = append(errs, fmt.Errorf("providers.%s %s : %w", sec.Kind, def.ID, err))
			}
			if offline && sec.Kind == provider.KindSecrets {
				reg.RegisterSecrets(offlineSecrets{def.ID, def.Type}, def.Default)
			}
			done = append(done, r)
		}
		*sec.Defs = done
	}
	if err := errors.Join(errs...); err != nil {
		return nil, nil, nil, err
	}
	if cfg.Webhooks != nil {
		w := *cfg.Webhooks
		if w.Secret, err = provider.ResolveSecret(w.Secret, reg.Secrets); err != nil {
			return nil, nil, nil, fmt.Errorf("webhooks.secret : %w", err)
		}
		out.Webhooks = &w
	}
	return reg, &out, unverifiable, nil
}

// buildPolicy construit l'authentification et le CORS de la configuration
// (résolue) : connexion par le provider identity auth.identity (défaut : celui
// par défaut). Sans section auth, l'authentification est désactivée
// (développement local).
func buildPolicy(cfg *config.Config, providers *provider.Registry, codec *auth.Codec) (*auth.Policy, error) {
	p := &auth.Policy{CORSOrigins: cfg.CORSOrigins}
	if cfg.Auth == nil {
		slog.Warn("authentification désactivée (pas de section auth) : tout le monde est admin")
		return p, nil
	}
	idp, err := providers.Identity(cfg.Auth.Identity)
	if err != nil {
		return nil, fmt.Errorf("auth : provider identity : %w", err)
	}
	a, err := auth.NewAuthenticator(idp.OIDC(), cfg.Auth.Roles, codec)
	if err != nil {
		return nil, fmt.Errorf("auth (provider %s) : %w", idp.ID(), err)
	}
	p.Auth = a
	slog.Info("authentification OIDC", "identity", idp.ID(), "type", idp.Type(), "issuer", idp.OIDC().Issuer, "client_id", idp.OIDC().ClientID)
	return p, nil
}

// buildWebhooks : réglages des webhooks entrants (configuration résolue).
// Sans section webhooks, les tâches suivent les pipelines par sondage.
func buildWebhooks(cfg *config.Config) (*webhook.Settings, error) {
	if cfg.Webhooks == nil || cfg.Webhooks.URL == "" {
		return &webhook.Settings{}, nil
	}
	if len(cfg.Webhooks.Secret) < minWebhookSecret {
		return nil, fmt.Errorf("webhooks.secret : %d caractères au moins requis (ex. secret://env/WEBHOOK_SECRET)", minWebhookSecret)
	}
	return &webhook.Settings{URL: cfg.Webhooks.URL, Secret: cfg.Webhooks.Secret}, nil
}
