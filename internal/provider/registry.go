package provider

import (
	"fmt"
	"maps"
	"slices"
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

// Provider : ce que tous les providers ont en commun
type Provider interface {
	ID() string
	Check() (string, error)
}

// Index : les providers d'une configuration tels que l'annuaire les connaît
// (Info), par section, avec la règle du provider par défaut. Le Registry en
// tient un ; symphony validate en remplit un d'après les définitions seules.
type Index struct {
	sections map[string]*indexSection
}

type indexSection struct {
	infos map[string]Info
	def   string
}

func NewIndex() *Index {
	idx := &Index{sections: make(map[string]*indexSection, len(Kinds))}
	for _, k := range Kinds {
		idx.sections[k] = &indexSection{infos: map[string]Info{}}
	}
	return idx
}

// Add inscrit info ; dans une section qui a un défaut, le premier l'est tant
// qu'aucun autre n'est désigné (isDefault)
func (idx *Index) Add(info Info, isDefault bool) {
	s := idx.sections[info.Kind]
	s.infos[info.ID] = info
	if withDefault[info.Kind] && (isDefault || len(s.infos) == 1) {
		s.def = info.ID
	}
}

// Lookup : le provider id de la section kind (vide : celui par défaut). Un
// Index est un Directory.
func (idx *Index) Lookup(kind, id string) (Info, error) {
	s := idx.sections[kind]
	if id == "" {
		id = s.def
	}
	info, ok := s.infos[id]
	if !ok {
		return Info{}, fmt.Errorf("%s provider %q not found", kind, id)
	}
	info.Default = id == s.def
	return info, nil
}

// ids : les ids de la section kind, triés
func (idx *Index) ids(kind string) []string {
	return slices.Sorted(maps.Keys(idx.sections[kind].infos))
}

// Registry contient les providers par section et par id. Son contenu peut
// être remplacé d'un bloc (Replace) au rechargement de la configuration : les
// handlers gardent le même *Registry et voient soit l'ancien jeu de
// providers, soit le nouveau.
type Registry struct {
	mu  sync.RWMutex
	set *content
}

// content : un jeu de providers, jamais modifié une fois en place
type content struct {
	index *Index
	items map[string]map[string]Provider // section → id → provider
}

func NewRegistry() *Registry {
	c := &content{index: NewIndex(), items: make(map[string]map[string]Provider, len(Kinds))}
	for _, k := range Kinds {
		c.items[k] = map[string]Provider{}
	}
	return &Registry{set: c}
}

// Replace remplace tous les providers par ceux de next, qui ne doit plus être
// modifié ensuite
func (r *Registry) Replace(next *Registry) {
	c := next.current()
	r.mu.Lock()
	r.set = c
	r.mu.Unlock()
}

// kindOf : l'interface qu'un provider de chaque section implémente
var kindOf = map[string]func(Provider) bool{
	KindSecrets:       func(p Provider) bool { _, ok := p.(SecretsProvider); return ok },
	KindSCM:           func(p Provider) bool { _, ok := p.(SCMProvider); return ok },
	KindCI:            func(p Provider) bool { _, ok := p.(CIProvider); return ok },
	KindRegistry:      func(p Provider) bool { _, ok := p.(RegistryProvider); return ok },
	KindRuntime:       func(p Provider) bool { _, ok := p.(RuntimeProvider); return ok },
	KindIdentity:      func(p Provider) bool { _, ok := p.(IdentityProvider); return ok },
	KindNotifications: func(p Provider) bool { _, ok := p.(NotificationProvider); return ok },
	KindObservability: func(p Provider) bool { _, ok := p.(ObservabilityProvider); return ok },
}

// Register ajoute p, décrit par info (section, type, forge) ; p doit
// implémenter l'interface de sa section
func (r *Registry) Register(info Info, p Provider, isDefault bool) {
	if !kindOf[info.Kind](p) {
		panic(fmt.Sprintf("provider %s : pas un provider %s", p.ID(), info.Kind))
	}
	info.ID = p.ID()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.set.index.Add(info, isDefault)
	r.set.items[info.Kind][info.ID] = p
}

// Raccourcis (tests, providers simulés) : la forge est lue sur le provider
func (r *Registry) RegisterSCM(p SCMProvider, isDefault bool) {
	r.Register(Info{Kind: KindSCM, Platform: p.Platform()}, p, isDefault)
}
func (r *Registry) RegisterCI(p CIProvider, isDefault bool) {
	r.Register(Info{Kind: KindCI, Platform: p.Platform()}, p, isDefault)
}
func (r *Registry) RegisterRegistry(p RegistryProvider, isDefault bool) {
	r.Register(Info{Kind: KindRegistry}, p, isDefault)
}
func (r *Registry) RegisterRuntime(p RuntimeProvider, isDefault bool) {
	r.Register(Info{Kind: KindRuntime, Type: p.Type()}, p, isDefault)
}
func (r *Registry) RegisterSecrets(p SecretsProvider, isDefault bool) {
	r.Register(Info{Kind: KindSecrets, Type: p.Type()}, p, isDefault)
}
func (r *Registry) RegisterIdentity(p IdentityProvider, isDefault bool) {
	r.Register(Info{Kind: KindIdentity, Type: p.Type()}, p, isDefault)
}
func (r *Registry) RegisterNotifications(p NotificationProvider) {
	r.Register(Info{Kind: KindNotifications, Type: p.Type()}, p, false)
}
func (r *Registry) RegisterObservability(p ObservabilityProvider) {
	r.Register(Info{Kind: KindObservability, Type: p.Type()}, p, false)
}

func (r *Registry) current() *content {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.set
}

// find : le provider id de la section kind, ou celui par défaut si id est
// vide, et sa fiche, lus dans un même jeu
func (c *content) find(kind, id string) (Provider, Info, error) {
	info, err := c.index.Lookup(kind, id)
	if err != nil {
		return nil, Info{}, err
	}
	return c.items[kind][info.ID], info, nil
}

func get[P any](r *Registry, kind, id string) (P, error) {
	p, _, err := r.current().find(kind, id)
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
func (r *Registry) List(kind string) []string { return r.current().index.ids(kind) }

// Lookup : ce que l'annuaire sait du provider id de la section kind (vide :
// celui par défaut). Registry est un Directory.
func (r *Registry) Lookup(kind, id string) (Info, error) { return r.current().index.Lookup(kind, id) }

// Entry : un provider en place et sa fiche
type Entry struct {
	Info
	Provider Provider
}

// Entries : tous les providers en place, par section puis par id
func (r *Registry) Entries() []Entry {
	c := r.current()
	var out []Entry
	for _, kind := range Kinds {
		for _, id := range c.index.ids(kind) {
			p, info, _ := c.find(kind, id) // id vient de l'index
			out = append(out, Entry{Info: info, Provider: p})
		}
	}
	return out
}
