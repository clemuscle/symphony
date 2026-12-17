package fake

import (
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/clemuscle/symphony/internal/provider"
)

// Secrets : coffre en mémoire, lisible par références secret:// et
// inscriptible (secrets des applis en self-service), comme Vault
type Secrets struct {
	id   string
	mu   sync.Mutex
	data map[string]map[string]string // chemin → clé → valeur
}

func NewSecrets(id string) *Secrets { return &Secrets{id: id, data: map[string]map[string]string{}} }

func (s *Secrets) ID() string             { return s.id }
func (s *Secrets) Type() string           { return "fake" }
func (s *Secrets) Check() (string, error) { return "coffre en mémoire", nil }

func (s *Secrets) Get(path, key string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v, ok := s.data[path][key]; ok {
		return v, nil
	}
	return "", fmt.Errorf("secret %s#%s: %w", path, key, provider.ErrNotFound)
}

func (s *Secrets) ListSecrets(prefix string) ([]provider.SecretInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	prefix = strings.Trim(prefix, "/") + "/"
	list := []provider.SecretInfo{}
	for path, kv := range s.data {
		name, ok := strings.CutPrefix(path, prefix)
		if !ok || strings.Contains(name, "/") {
			continue
		}
		info := provider.SecretInfo{Name: name}
		for k := range kv {
			info.Keys = append(info.Keys, k)
		}
		sort.Strings(info.Keys)
		list = append(list, info)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	return list, nil
}

func (s *Secrets) PutSecret(path, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.data[path] == nil {
		s.data[path] = map[string]string{}
	}
	s.data[path][key] = value
	return nil
}

func (s *Secrets) DeleteSecret(path, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	kv, ok := s.data[path]
	if !ok {
		return fmt.Errorf("secret %s: %w", path, provider.ErrNotFound)
	}
	if key != "" {
		if _, ok := kv[key]; !ok {
			return fmt.Errorf("clé %s du secret %s: %w", key, path, provider.ErrNotFound)
		}
		delete(kv, key)
		if len(kv) > 0 {
			return nil
		}
	}
	delete(s.data, path)
	return nil
}
