// Package ghcr : GitHub Container Registry. Les images d'un repo
// owner/name sont publiées par son workflow sous ghcr.io/owner/name (en
// minuscules) ; tags et suppression passent par l'API des packages GitHub.
// Jeton : read:packages (tags, pull) et delete:packages (suppression).
package ghcr

import (
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/clemuscle/symphony/internal/provider"
	"github.com/clemuscle/symphony/internal/provider/forge"
)

const host = "ghcr.io"

type Provider struct {
	id      string
	owner   string // propriétaire par défaut des images (si repoPath n'en a pas)
	token   string
	api     *forge.Client
	mu      sync.Mutex
	login   string            // utilisateur du jeton, lu au premier besoin
	ownerOf map[string]string // owner → "orgs/<owner>" ou "user"
}

func New(id, owner, token string) *Provider {
	return &Provider{id: id, owner: owner, token: token, api: forge.GitHub(forge.GitHubAPI, token), ownerOf: map[string]string{}}
}

// WithAPIURL : autre API GitHub (tests, GitHub Enterprise)
func (p *Provider) WithAPIURL(u string) *Provider {
	p.api = forge.GitHub(u, p.token)
	return p
}

func (p *Provider) ID() string { return p.id }

// split : propriétaire et nom du package d'un repo GitHub owner/name
func (p *Provider) split(repoPath string) (owner, name string) {
	repoPath = strings.ToLower(strings.Trim(repoPath, "/"))
	if o, n, ok := strings.Cut(repoPath, "/"); ok {
		return o, n
	}
	return strings.ToLower(p.owner), repoPath
}

func (p *Provider) GetImageURL(repoPath string) string {
	owner, name := p.split(repoPath)
	return host + "/" + owner + "/" + name
}

// Auth : GHCR accepte un jeton GitHub comme mot de passe, avec son utilisateur
func (p *Provider) Auth() *provider.RegistryAuth {
	if p.token == "" {
		return nil
	}
	login, err := p.user()
	if err != nil {
		login = "symphony" // le pull dira si le jeton est refusé
	}
	return &provider.RegistryAuth{Username: login, Password: p.token, ServerAddress: host}
}

type packageVersion struct {
	UpdatedAt time.Time `json:"updated_at"`
	Metadata  struct {
		Container struct {
			Tags []string `json:"tags"`
		} `json:"container"`
	} `json:"metadata"`
}

// ListTags : tags des versions du package, la plus récente d'abord ("latest"
// en tête). Un repo sans image publiée renvoie une liste vide.
func (p *Provider) ListTags(repoPath string) ([]string, error) {
	owner, name := p.split(repoPath)
	base, err := p.packages(owner)
	if err != nil {
		return nil, err
	}
	versions, err := forge.List[packageVersion](p.api, "versions du package "+owner+"/"+name,
		base+"/packages/container/"+url.PathEscape(name)+"/versions")
	if errors.Is(err, provider.ErrNotFound) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	sort.SliceStable(versions, func(i, j int) bool { return versions[i].UpdatedAt.After(versions[j].UpdatedAt) })
	tags := []string{}
	hasLatest := false
	for _, v := range versions {
		for _, t := range v.Metadata.Container.Tags {
			if t == "latest" {
				hasLatest = true
				continue
			}
			tags = append(tags, t)
		}
	}
	if hasLatest {
		tags = append([]string{"latest"}, tags...)
	}
	return tags, nil
}

// DeleteImages supprime le package (toutes ses versions) : supprimer le repo
// GitHub ne le fait pas
func (p *Provider) DeleteImages(repoPath string) error {
	owner, name := p.split(repoPath)
	base, err := p.packages(owner)
	if err != nil {
		return err
	}
	data, status, err := p.api.Do("DELETE", base+"/packages/container/"+url.PathEscape(name), nil)
	if err != nil {
		return err
	}
	switch status {
	case http.StatusNoContent, http.StatusNotFound:
		return nil
	}
	return p.api.Error("suppression du package "+owner+"/"+name, status, data)
}

// packages : préfixe de l'API des packages pour owner : /orgs/<owner> pour
// une organisation, /user pour l'utilisateur du jeton
func (p *Provider) packages(owner string) (string, error) {
	p.mu.Lock()
	base, ok := p.ownerOf[owner]
	p.mu.Unlock()
	if ok {
		return base, nil
	}
	login, err := p.user()
	if err != nil {
		return "", err
	}
	base = "/orgs/" + url.PathEscape(owner)
	if strings.EqualFold(login, owner) {
		base = "/user"
	}
	p.mu.Lock()
	p.ownerOf[owner] = base
	p.mu.Unlock()
	return base, nil
}

// user : login de l'utilisateur du jeton, lu une fois
func (p *Provider) user() (string, error) {
	p.mu.Lock()
	login := p.login
	p.mu.Unlock()
	if login != "" {
		return login, nil
	}
	login, err := p.api.User()
	if err != nil {
		return "", err
	}
	p.mu.Lock()
	p.login = login
	p.mu.Unlock()
	return login, nil
}

func (p *Provider) Check() (string, error) {
	login, err := p.user()
	if err != nil {
		return "", err
	}
	return "connecté en tant que " + login, nil
}
