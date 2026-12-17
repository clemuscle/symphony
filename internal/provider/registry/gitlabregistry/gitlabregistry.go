package gitlabregistry

import (
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/clemuscle/symphony/internal/provider"
	"github.com/clemuscle/symphony/internal/provider/forge"
)

// Provider : container registry intégré à GitLab. Les images d'un projet
// sont publiées sous <registry_host>/<namespace>/<projet>.
type Provider struct {
	id           string
	registryHost string
	token        string
	api          *forge.Client
}

func New(id, baseURL, registryHost, token string) *Provider {
	return &Provider{
		id:           id,
		registryHost: strings.TrimRight(registryHost, "/"),
		token:        token,
		api:          forge.GitLab(baseURL, token),
	}
}

func (p *Provider) ID() string { return p.id }

// GetImageURL renvoie l'image racine du projet (sans tag). Le registry
// n'accepte que des chemins en minuscules.
func (p *Provider) GetImageURL(repoPath string) string {
	return p.registryHost + "/" + strings.ToLower(repoPath)
}

// Auth : le registry GitLab accepte un personal access token comme mot de
// passe, quel que soit le username
func (p *Provider) Auth() *provider.RegistryAuth {
	if p.token == "" {
		return nil
	}
	return &provider.RegistryAuth{Username: "symphony", Password: p.token, ServerAddress: p.registryHost}
}

// ListTags liste les tags de l'image racine du projet, "latest" en tête.
// Un projet sans image publiée renvoie une liste vide ; ErrNotFound si le
// projet n'existe pas.
func (p *Provider) ListTags(repoPath string) ([]string, error) {
	type registryRepo struct {
		Path string `json:"path"`
		Tags []struct {
			Name string `json:"name"`
		} `json:"tags"`
	}
	repos, err := forge.List[registryRepo](p.api, "images de "+repoPath,
		fmt.Sprintf("/projects/%s/registry/repositories?tags=true", url.PathEscape(repoPath)))
	if err != nil {
		return nil, err
	}

	tags := []string{}
	for _, r := range repos {
		if !strings.EqualFold(r.Path, repoPath) {
			continue // sous-image (<projet>/<nom>), pas celle déployée
		}
		for _, t := range r.Tags {
			tags = append(tags, t.Name)
		}
	}
	sort.SliceStable(tags, func(i, j int) bool { return tags[i] == "latest" && tags[j] != "latest" })
	return tags, nil
}

// DeleteImages : sans effet, GitLab purge le registry d'un projet avec lui
// (DeleteRepo attend la fin de cette purge)
func (p *Provider) DeleteImages(repoPath string) error { return nil }

// Check : l'utilisateur du jeton, qui sert aussi aux pulls
func (p *Provider) Check() (string, error) {
	user, err := p.api.User()
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("connecté en tant que %s, images sur %s", user, p.registryHost), nil
}
