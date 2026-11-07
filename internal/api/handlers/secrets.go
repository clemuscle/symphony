package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/clemuscle/symphony/internal/app"
	"net/http"
	"regexp"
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

// projectSecrets : le projet, si l'utilisateur peut agir dessus, et le
// provider des secrets des applis (nil si le self-service est désactivé) ;
// la réponse d'erreur est écrite sinon
func projectSecrets(w http.ResponseWriter, r *http.Request, d *app.Deps) (*database.Project, provider.SecretsProvider, bool) {
	name := chi.URLParam(r, "name")
	proj, ok := authorizeProject(w, r, d.DB, name)
	if !ok {
		return nil, nil, false
	}
	if proj == nil {
		respondError(w, http.StatusNotFound, "projet introuvable : "+name)
		return nil, nil, false
	}
	id := d.Live.Get().AppSecrets
	if id == "" {
		return proj, nil, true
	}
	sp, err := d.Providers.Secrets(id)
	if err != nil {
		respondError(w, http.StatusConflict, "app_secrets : "+err.Error())
		return nil, nil, false
	}
	return proj, sp, true
}

// writableSecrets : projectSecrets, en refusant (409) un self-service désactivé
func writableSecrets(w http.ResponseWriter, r *http.Request, d *app.Deps) (*database.Project, provider.SecretsProvider, bool) {
	proj, sp, ok := projectSecrets(w, r, d)
	if ok && sp == nil {
		respondError(w, http.StatusConflict, "secrets en self-service désactivés : pas de section app_secrets dans la configuration")
		return nil, nil, false
	}
	return proj, sp, ok
}

// ListProjectSecrets : les secrets du projet, leurs clés, jamais les valeurs
func ListProjectSecrets(d *app.Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		proj, sp, ok := projectSecrets(w, r, d)
		if !ok {
			return
		}
		if sp == nil {
			// Désactivé : l'interface le dit, sans erreur
			respond(w, http.StatusOK, ProjectSecrets{Secrets: []provider.SecretInfo{}})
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
func PutProjectSecret(d *app.Deps) http.HandlerFunc {
	db := d.DB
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
		proj, sp, ok := writableSecrets(w, r, d)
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
func DeleteProjectSecret(d *app.Deps) http.HandlerFunc {
	db := d.DB
	return func(w http.ResponseWriter, r *http.Request) {
		secret := chi.URLParam(r, "secret")
		key := r.URL.Query().Get("key")
		if !secretNameRe.MatchString(secret) || (key != "" && !secretKeyRe.MatchString(key)) {
			respondError(w, http.StatusBadRequest, "nom de secret ou clé invalide")
			return
		}
		proj, sp, ok := writableSecrets(w, r, d)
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
	id := d.Live.Get().AppSecrets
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
