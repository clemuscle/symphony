// Package app : ce qui relie les parties de Symphony à l'exécution. Settings
// porte ce qu'une version de la configuration règle (hors providers, qui ont
// leur Registry) ; Live la version en place, remplacée d'un bloc au
// rechargement : une requête voit toute l'ancienne ou toute la nouvelle.
package app

import (
	"sync/atomic"

	"github.com/clemuscle/symphony/internal/auth"
	"github.com/clemuscle/symphony/internal/environments"
	"github.com/clemuscle/symphony/internal/gitops"
	"github.com/clemuscle/symphony/internal/notify"
	"github.com/clemuscle/symphony/internal/webhook"
)

type Settings struct {
	Policy        *auth.Policy
	Webhooks      *webhook.Settings // désactivés : Enabled() faux
	Environments  environments.List
	Notifications *notify.Settings // nil : personne n'est prévenu
	// AppSecrets : provider de secrets où les équipes écrivent ceux de leurs
	// applis (section app_secrets) ; vide : pas de self-service
	AppSecrets string
	// Observability : providers de métriques et de journaux de chaque runtime
	Observability map[string]Observability
	Discovery     gitops.DiscoverySettings
	Stacks        gitops.StackSource
	CatalogueFile string
}

// Observability : les providers d'observabilité d'un runtime (ids, vides : aucun)
type Observability struct {
	Metrics string
	Logs    string
}

// Live : les réglages en place
type Live struct{ p atomic.Pointer[Settings] }

func NewLive(s *Settings) *Live {
	l := &Live{}
	l.Set(s)
	return l
}

func (l *Live) Set(s *Settings) {
	if s.Policy == nil {
		s.Policy = &auth.Policy{}
	}
	if s.Webhooks == nil {
		s.Webhooks = &webhook.Settings{}
	}
	l.p.Store(s)
}

// Get : les réglages en place, à lire une fois par requête
func (l *Live) Get() *Settings { return l.p.Load() }
