package provider

import (
	"fmt"
	"sort"
	"sync"
)

// Sections de providers, dans l'ordre de construction : les secrets d'abord
// (les autres définitions les citent), le SCM avant les runtimes (argocd
// écrit dans son repo de déploiement avec un SCM)
const (
	KindSecrets       = "secrets"
	KindSCM           = "scm"
	KindCI            = "ci"
	KindRegistry      = "registry"
	KindRuntime       = "runtime"
	KindIdentity      = "identity"
	KindNotifications = "notifications"
	KindObservability = "observability"
)

var Kinds = []string{KindSecrets, KindSCM, KindCI, KindRegistry, KindRuntime, KindIdentity, KindNotifications, KindObservability}

// withDefault : sections qui ont un provider par défaut (les autres sont
// toujours désignés par leur id : canaux d'une équipe, outils d'un runtime)
var withDefault = map[string]bool{
	KindSecrets: true, KindSCM: true, KindCI: true, KindRegistry: true, KindRuntime: true, KindIdentity: true,
}

// HasDefault : la section kind a un provider par défaut (le premier, ou
// celui marqué default)
func HasDefault(kind string) bool { return withDefault[kind] }

// checkable : ce que toutes les interfaces de providers ont en commun
type checkable interface {
	ID() string
	Check() (string, error)
}

// Registry contient les providers par section et par id. Son contenu peut
// être remplacé d'un bloc (Replace) au rechargement de la configuration : les
// handlers gardent le même *Registry et voient soit l'ancien jeu de
// providers, soit le nouveau.
type Registry struct {
	mu  sync.RWMutex
	set map[string]*section
}

type section struct {
	items map[string]checkable
	def   string
}

func NewRegistry() *Registry {
	set := make(map[string]*section, len(Kinds))
	for _, k := range Kinds {
		set[k] = &section{items: map[string]checkable{}}
	}
	return &Registry{set: set}
}

// Replace remplace tous les providers par ceux de next, qui ne doit plus être
// modifié ensuite
func (r *Registry) Replace(next *Registry) {
	next.mu.RLock()
	set := next.set
	next.mu.RUnlock()

	r.mu.Lock()
	r.set = set
	r.mu.Unlock()
}

// register ajoute p à la section kind ; le premier d'une section qui a un
// défaut l'est tant qu'aucun autre n'est désigné
func (r *Registry) register(kind string, p checkable, isDefault bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.set[kind]
	s.items[p.ID()] = p
	if withDefault[kind] && (isDefault || len(s.items) == 1) {
		s.def = p.ID()
	}
}

func (r *Registry) RegisterSCM(p SCMProvider, isDefault bool) { r.register(KindSCM, p, isDefault) }
func (r *Registry) RegisterCI(p CIProvider, isDefault bool)   { r.register(KindCI, p, isDefault) }
func (r *Registry) RegisterRegistry(p RegistryProvider, isDefault bool) {
	r.register(KindRegistry, p, isDefault)
}
func (r *Registry) RegisterRuntime(p RuntimeProvider, isDefault bool) {
	r.register(KindRuntime, p, isDefault)
}
func (r *Registry) RegisterSecrets(p SecretsProvider, isDefault bool) {
	r.register(KindSecrets, p, isDefault)
}
func (r *Registry) RegisterIdentity(p IdentityProvider, isDefault bool) {
	r.register(KindIdentity, p, isDefault)
}
func (r *Registry) RegisterNotifications(p NotificationProvider) {
	r.register(KindNotifications, p, false)
}
func (r *Registry) RegisterObservability(p ObservabilityProvider) {
	r.register(KindObservability, p, false)
}

func (r *Registry) current() map[string]*section {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.set
}

// find : le provider id de la section kind, ou celui par défaut si id est vide
func (r *Registry) find(kind, id string) (checkable, error) {
	s := r.current()[kind]
	if id == "" {
		id = s.def
	}
	p, ok := s.items[id]
	if !ok {
		return nil, fmt.Errorf("%s provider %q not found", kind, id)
	}
	return p, nil
}

func get[P any](r *Registry, kind, id string) (P, error) {
	p, err := r.find(kind, id)
	if err != nil {
		var zero P
		return zero, err
	}
	return p.(P), nil
}

func (r *Registry) SCM(id string) (SCMProvider, error) { return get[SCMProvider](r, KindSCM, id) }
func (r *Registry) CI(id string) (CIProvider, error)   { return get[CIProvider](r, KindCI, id) }
func (r *Registry) GetRegistry(id string) (RegistryProvider, error) {
	return get[RegistryProvider](r, KindRegistry, id)
}
func (r *Registry) Runtime(id string) (RuntimeProvider, error) {
	return get[RuntimeProvider](r, KindRuntime, id)
}
func (r *Registry) Secrets(id string) (SecretsProvider, error) {
	return get[SecretsProvider](r, KindSecrets, id)
}
func (r *Registry) Identity(id string) (IdentityProvider, error) {
	return get[IdentityProvider](r, KindIdentity, id)
}
func (r *Registry) Notifications(id string) (NotificationProvider, error) {
	return get[NotificationProvider](r, KindNotifications, id)
}
func (r *Registry) Observability(id string) (ObservabilityProvider, error) {
	return get[ObservabilityProvider](r, KindObservability, id)
}

// List : les ids de la section kind, triés
func (r *Registry) List(kind string) []string { return r.current()[kind].ids() }

func (s *section) ids() []string {
	ids := make([]string, 0, len(s.items))
	for id := range s.items {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// Lookup : ce que l'annuaire sait du provider id de la section kind (vide :
// celui par défaut). Registry est un Directory.
func (r *Registry) Lookup(kind, id string) (Info, error) {
	p, err := r.find(kind, id)
	if err != nil {
		return Info{}, err
	}
	info := Info{Kind: kind, ID: p.ID(), Default: p.ID() == r.current()[kind].def}
	if pl, ok := p.(interface{ Platform() string }); ok {
		info.Platform = pl.Platform()
	}
	if t, ok := p.(interface{ Type() string }); ok {
		info.Type = t.Type()
	}
	return info, nil
}

// Entry : un provider en place, avec sa section et sa vérification
type Entry struct {
	Kind    string
	ID      string
	Default bool
	Check   func() (string, error)
}

// Entries : tous les providers en place, par section puis par id
func (r *Registry) Entries() []Entry {
	set := r.current()
	var out []Entry
	for _, kind := range Kinds {
		s := set[kind]
		for _, id := range s.ids() {
			out = append(out, Entry{Kind: kind, ID: id, Default: id == s.def, Check: s.items[id].Check})
		}
	}
	return out
}
