package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sync/atomic"
	"unicode/utf8"

	"github.com/clemuscle/symphony/internal/database"
	"github.com/clemuscle/symphony/internal/provider"
	"github.com/clemuscle/symphony/internal/tasks"
	"github.com/go-chi/chi/v5"
)

// ─── Secrets des applis en self-service ─────────────────────────────────────
//
// L'équipe d'un projet écrit ses secrets depuis Symphony, dans le coffre de la
// section app_secrets, sous apps/<projet>/<nom> ; la fiche les référence
// (secret://<provider>/apps/<projet>/<nom>#<clé>). Les valeurs ne repartent
// jamais : ni dans les réponses, ni dans les logs, ni dans l'audit.

// AppSecrets porte le provider de app_secrets, remplacé au rechargement de
// la configuration ; vide : pas de self-service
type AppSecrets struct{ id atomic.Pointer[string] }

func NewAppSecrets(id string) *AppSecrets {
	a := &AppSecrets{}
	a.Set(id)
	return a
}

func (a *AppSecrets) Set(id string) { a.id.Store(&id) }

// Provider : l'id du provider, vide sans self-service (a nil compris)
func (a *AppSecrets) Provider() string {
	if a == nil {
		return ""
	}
	return *a.id.Load()
}

var (
	// secretNameRe : un élément de chemin, sans / ni ..
	secretNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)
	// secretKeyRe : une clé lisible comme nom de variable
	secretKeyRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]{0,62}$`)
)

// maxSecretValue : taille maximale d'une valeur (64 Kio)
const maxSecretValue = 64 << 10

// appSecretsPrefix : le dossier des secrets d'un projet
func appSecretsPrefix(project string) string { return "apps/" + project }

// ProjectSecrets : les secrets d'un projet et ce qu'il faut pour les citer
// dans sa fiche
type ProjectSecrets struct {
	Provider string                `json:"provider"` // vide : self-service désactivé
	Prefix   string                `json:"prefix"`   // apps/<projet>
	Secrets  []provider.SecretInfo `json:"secrets"`
}

// secretsFor : le provider des secrets des applis, et le projet si
// l'utilisateur peut agir dessus (réponse d'erreur écrite sinon)
func secretsFor(w http.ResponseWriter, r *http.Request, db *database.DB, providers *provider.Registry,
	apps *AppSecrets) (provider.SecretsProvider, *database.Project, bool) {
	name := chi.URLParam(r, "name")
	proj, ok := authorizeProject(w, r, db, name)
	if !ok {
		return nil, nil, false
	}
	if proj == nil {
		respondError(w, http.StatusNotFound, "projet introuvable : "+name)
		return nil, nil, false
	}
	id := apps.Provider()
	if id == "" {
		respondError(w, http.StatusConflict, "secrets en self-service désactivés : pas de section app_secrets dans la configuration")
		return nil, nil, false
	}
	sp, err := providers.Secrets(id)
	if err != nil {
		respondError(w, http.StatusConflict, "app_secrets : "+err.Error())
		return nil, nil, false
	}
	return sp, proj, true
}

// ListProjectSecrets : les secrets du projet, leurs clés, jamais les valeurs
func ListProjectSecrets(providers *provider.Registry, db *database.DB, apps *AppSecrets) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if apps.Provider() == "" {
			// Désactivé : l'interface le dit, sans erreur
			if _, ok := authorizeProject(w, r, db, chi.URLParam(r, "name")); ok {
				respond(w, http.StatusOK, ProjectSecrets{Secrets: []provider.SecretInfo{}})
			}
			return
		}
		sp, proj, ok := secretsFor(w, r, db, providers, apps)
		if !ok {
			return
		}
		list, err := sp.ListSecrets(appSecretsPrefix(proj.Name))
		if err != nil {
			providerError(w, r, "liste des secrets", err)
			return
		}
		respond(w, http.StatusOK, ProjectSecrets{Provider: sp.ID(), Prefix: appSecretsPrefix(proj.Name), Secrets: list})
	}
}

// PutProjectSecret ajoute ou remplace une clé d'un secret du projet
func PutProjectSecret(providers *provider.Registry, db *database.DB, apps *AppSecrets) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		secret := chi.URLParam(r, "secret")
		if !secretNameRe.MatchString(secret) {
			respondError(w, http.StatusBadRequest, "nom de secret invalide (minuscules, chiffres, - et _, 63 caractères max.)")
			return
		}
		var req struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxSecretValue+4096)
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			respondError(w, http.StatusBadRequest, "body invalide (64 Kio max.)")
			return
		}
		switch {
		case !secretKeyRe.MatchString(req.Key):
			respondError(w, http.StatusBadRequest, "clé invalide (lettres, chiffres, _ . -, commence par une lettre ou _)")
			return
		case req.Value == "":
			respondError(w, http.StatusBadRequest, "valeur requise")
			return
		case len(req.Value) > maxSecretValue || !utf8.ValidString(req.Value):
			respondError(w, http.StatusBadRequest, "valeur invalide (texte, 64 Kio max.)")
			return
		}
		sp, proj, ok := secretsFor(w, r, db, providers, apps)
		if !ok {
			return
		}
		path := appSecretsPrefix(proj.Name) + "/" + secret
		if err := sp.PutSecret(path, req.Key, req.Value); err != nil {
			providerError(w, r, "écriture du secret", err)
			return
		}
		audit(db, r, "secret_put", proj.Name, map[string]any{"secret": secret, "key": req.Key})
		respond(w, http.StatusOK, map[string]string{
			"reference": fmt.Sprintf("%s%s/%s#%s", provider.SecretScheme, sp.ID(), path, req.Key),
		})
	}
}

// DeleteProjectSecret retire une clé (?key=) ou tout un secret du projet
func DeleteProjectSecret(providers *provider.Registry, db *database.DB, apps *AppSecrets) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		secret := chi.URLParam(r, "secret")
		key := r.URL.Query().Get("key")
		if !secretNameRe.MatchString(secret) || (key != "" && !secretKeyRe.MatchString(key)) {
			respondError(w, http.StatusBadRequest, "nom de secret ou clé invalide")
			return
		}
		sp, proj, ok := secretsFor(w, r, db, providers, apps)
		if !ok {
			return
		}
		err := sp.DeleteSecret(appSecretsPrefix(proj.Name)+"/"+secret, key)
		if errors.Is(err, provider.ErrNotFound) {
			respondError(w, http.StatusNotFound, "secret introuvable : "+secret)
			return
		}
		if err != nil {
			providerError(w, r, "suppression du secret", err)
			return
		}
		audit(db, r, "secret_delete", proj.Name, map[string]any{"secret": secret, "key": key})
		w.WriteHeader(http.StatusNoContent)
	}
}

// deleteSecrets : étape de la suppression d'un projet, ses secrets du coffre
// des applis (rien ne reste). Un projet découvert garde les siens, comme son
// repo : ses services peuvent tourner ailleurs.
func (d TaskDeps) deleteSecrets(_ context.Context, x *tasks.Exec) error {
	var p deleteParams
	if err := x.Params(&p); err != nil {
		return err
	}
	id := d.Secrets.Provider()
	if p.KeepRepo || id == "" {
		return nil
	}
	sp, err := d.Providers.Secrets(id)
	if err != nil {
		return err
	}
	list, err := sp.ListSecrets(appSecretsPrefix(p.Name))
	if err != nil {
		return fmt.Errorf("secrets du projet : %w", err)
	}
	for _, s := range list {
		x.Progress("secret %s", s.Name)
		if err := sp.DeleteSecret(appSecretsPrefix(p.Name)+"/"+s.Name, ""); err != nil && !errors.Is(err, provider.ErrNotFound) {
			return fmt.Errorf("secret %s : %w", s.Name, err)
		}
	}
	return nil
}
