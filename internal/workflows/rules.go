package workflows

import (
	"errors"
	"fmt"

	"github.com/clemuscle/symphony/internal/database"
	"github.com/clemuscle/symphony/internal/provider"
)

// ─── Règles de la promotion et du retour arrière ───────────────────────────

// Refusal : une demande que les règles de déploiement refusent (l'état du
// projet ne le permet pas) ; NotFound : la version demandée n'existe pas
type Refusal struct {
	Reason   string
	NotFound bool
}

func (e *Refusal) Error() string { return e.Reason }

func refuse(format string, a ...any) error { return &Refusal{Reason: fmt.Sprintf(format, a...)} }

// PromotionSource : l'image à promouvoir depuis l'environnement from, celle
// qui y tourne, saine, avec un tag immuable (un tag mobile ne désigne pas
// une version : la production pourrait changer sans nouvelle promotion)
func PromotionSource(rt provider.RuntimeProvider, project, from string) (image, tag string, err error) {
	current, err := rt.Status(provider.DeploymentName(project, from))
	switch {
	case errors.Is(err, provider.ErrNotFound):
		return "", "", refuse("%s n'est pas déployé en %s : rien à promouvoir", project, from)
	case err != nil:
		return "", "", err
	case current.Status != provider.DeploymentRunning || current.Image == "":
		return "", "", refuse("le déploiement en %s n'est pas sain (%s) : promotion refusée", from, current.Status)
	}
	image, tag = provider.SplitImage(current.Image, "")
	if provider.MutableTag(tag) {
		return "", "", refuse("%s tourne en %s : déployer un tag immuable (sha) en %s pour pouvoir le promouvoir",
			from, current.Image, from)
	}
	return image, tag, nil
}

// RollbackTarget : la version de history (l'historique du projet dans
// l'environnement env, la plus récente d'abord) à laquelle revenir :
// releaseID, sinon la plus récente qui y a tourné, avec un tag immuable, et
// dont l'image diffère de celle en place (current, celle du runtime ou à
// défaut de l'historique)
func RollbackTarget(rt provider.RuntimeProvider, history []database.Deployment, project, env string, releaseID int) (target *database.Deployment, current string, err error) {
	if st, err := rt.Status(provider.DeploymentName(project, env)); err == nil {
		current = st.Image
	} else if !errors.Is(err, provider.ErrNotFound) {
		return nil, "", err
	}
	if current == "" && len(history) > 0 {
		current = provider.ImageRef(history[0].Image, history[0].Tag)
	}
	for i := range history {
		h := &history[i]
		if releaseID != 0 {
			if h.ID == releaseID {
				target = h
				break
			}
			continue
		}
		if h.RanOnce() && !provider.MutableTag(h.Tag) && provider.ImageRef(h.Image, h.Tag) != current {
			target = h
			break
		}
	}
	where := project
	if env != "" {
		where += " en " + env
	}
	switch {
	case target == nil && releaseID != 0:
		return nil, "", &Refusal{Reason: fmt.Sprintf("version #%d absente de l'historique de %s", releaseID, where), NotFound: true}
	case target == nil:
		return nil, "", refuse("aucune version précédente de %s à laquelle revenir", where)
	case !target.RanOnce():
		return nil, "", refuse("la version #%d n'a jamais démarré (%s) : retour refusé", target.ID, target.Status)
	case provider.MutableTag(target.Tag):
		return nil, "", refuse("la version #%d est un tag mobile (%s) : elle ne désigne pas une version", target.ID, provider.OrLatest(target.Tag))
	}
	return target, current, nil
}
