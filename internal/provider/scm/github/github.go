package github

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/clemuscle/symphony/internal/provider"
	"github.com/clemuscle/symphony/internal/provider/forge"
)

type Provider struct {
	id    string
	token string
	org   string
	api   *forge.Client
}

func New(id, token, org string) *Provider {
	return &Provider{id: id, token: token, org: org, api: forge.GitHub(forge.GitHubAPI, token)}
}

// WithAPIURL : autre API GitHub (tests, GitHub Enterprise)
func (p *Provider) WithAPIURL(u string) *Provider {
	p.api = forge.GitHub(u, p.token)
	return p
}

func (p *Provider) ID() string { return p.id }

func (p *Provider) Platform() string { return provider.PlatformGitHub }

// CreateRepo crée le repo dans l'organisation (Namespace, sinon org), ou
// dans le compte du jeton. Il est initialisé (README) : l'API Git, qui
// pousse le squelette en un commit, ne travaille pas sur un repo vide.
func (p *Provider) CreateRepo(req provider.CreateRepoRequest) (*provider.Repo, error) {
	owner := p.org
	if req.Namespace != "" {
		owner = req.Namespace
	}

	payload := map[string]any{
		"name":        req.Name,
		"description": req.Description,
		"private":     req.Private,
		"auto_init":   true,
	}

	apiPath := "/user/repos"
	if owner != "" {
		apiPath = "/orgs/" + owner + "/repos"
	}

	data, status, err := p.api.Do("POST", apiPath, payload)
	if err != nil {
		return nil, err
	}
	if status != 201 {
		return nil, fmt.Errorf("github createRepo: status %d — %s", status, string(data))
	}

	var repo struct {
		FullName      string `json:"full_name"`
		Name          string `json:"name"`
		HTMLURL       string `json:"html_url"`
		CloneURL      string `json:"clone_url"`
		SSHURL        string `json:"ssh_url"`
		DefaultBranch string `json:"default_branch"`
	}
	if err := json.Unmarshal(data, &repo); err != nil {
		return nil, fmt.Errorf("github createRepo : réponse illisible: %w", err)
	}

	return &provider.Repo{
		ID:            repo.FullName,
		Name:          repo.Name,
		Path:          repo.FullName,
		WebURL:        repo.HTMLURL,
		HTTPCloneURL:  repo.CloneURL,
		SSHCloneURL:   repo.SSHURL,
		DefaultBranch: cmp.Or(repo.DefaultBranch, provider.DefaultBranch),
	}, nil
}

func (p *Provider) PushFile(repoPath, branch, filePath, content, commitMsg string) error {
	encoded := base64.StdEncoding.EncodeToString([]byte(content))

	// Vérifier si le fichier existe pour récupérer le SHA
	var sha string
	existing, status, _ := p.api.Do("GET",
		fmt.Sprintf("/repos/%s/contents/%s?ref=%s", repoPath, filePath, branch), nil)
	if status == 200 {
		var f struct {
			SHA string `json:"sha"`
		}
		if err := json.Unmarshal(existing, &f); err != nil {
			return fmt.Errorf("github pushFile : réponse illisible: %w", err)
		}
		sha = f.SHA
	}

	payload := map[string]any{
		"message": commitMsg,
		"content": encoded,
		"branch":  branch,
	}
	if sha != "" {
		payload["sha"] = sha
	}

	_, status, err := p.api.Do("PUT",
		fmt.Sprintf("/repos/%s/contents/%s", repoPath, filePath), payload)
	if err != nil {
		return err
	}
	if status != 200 && status != 201 {
		return fmt.Errorf("github pushFile %s: status %d", filePath, status)
	}
	return nil
}

// PushFiles pousse tous les fichiers en un seul commit (API Git : arbre,
// commit, mise à jour de la branche). Un commit par fichier lancerait un
// workflow par fichier.
func (p *Provider) PushFiles(repoPath, branch string, files map[string]string, commitMsg string) error {
	var ref struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	// Juste après CreateRepo, le commit initial peut ne pas être encore visible
	var err error
	for attempt := 0; attempt < 5; attempt++ {
		if err = p.git("GET", repoPath, "/git/ref/heads/"+branch, nil, http.StatusOK, &ref); err == nil {
			break
		}
		time.Sleep(time.Duration(attempt+1) * time.Second)
	}
	if err != nil {
		return fmt.Errorf("branche %s: %w", branch, err)
	}
	var parent struct {
		Tree struct {
			SHA string `json:"sha"`
		} `json:"tree"`
	}
	if err := p.git("GET", repoPath, "/git/commits/"+ref.Object.SHA, nil, http.StatusOK, &parent); err != nil {
		return err
	}

	paths := make([]string, 0, len(files))
	for path := range files {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	entries := make([]map[string]string, len(paths))
	for i, path := range paths {
		entries[i] = map[string]string{"path": path, "mode": "100644", "type": "blob", "content": files[path]}
	}
	var tree, commit struct {
		SHA string `json:"sha"`
	}
	if err := p.git("POST", repoPath, "/git/trees", map[string]any{
		"base_tree": parent.Tree.SHA, "tree": entries,
	}, http.StatusCreated, &tree); err != nil {
		return err
	}
	if err := p.git("POST", repoPath, "/git/commits", map[string]any{
		"message": commitMsg, "tree": tree.SHA, "parents": []string{ref.Object.SHA},
	}, http.StatusCreated, &commit); err != nil {
		return err
	}
	return p.git("PATCH", repoPath, "/git/refs/heads/"+branch, map[string]any{"sha": commit.SHA}, http.StatusOK, nil)
}

// git appelle l'API Git du repo et décode la réponse dans v si le statut est want
func (p *Provider) git(method, repoPath, path string, body any, want int, v any) error {
	data, status, err := p.api.Do(method, "/repos/"+repoPath+path, body)
	if err != nil {
		return err
	}
	if status == http.StatusNotFound {
		return fmt.Errorf("github %s %s: %w", method, path, provider.ErrNotFound)
	}
	if status != want {
		return fmt.Errorf("github %s %s: status %d — %s", method, path, status, strings.TrimSpace(string(data)))
	}
	if v != nil {
		return json.Unmarshal(data, v)
	}
	return nil
}

// githubRepo : un repo dans les listes de l'API
type githubRepo struct {
	FullName      string `json:"full_name"`
	Name          string `json:"name"`
	HTMLURL       string `json:"html_url"`
	CloneURL      string `json:"clone_url"`
	DefaultBranch string `json:"default_branch"`
	Archived      bool   `json:"archived"`
	Fork          bool   `json:"fork"`
}

func (g githubRepo) repo() provider.Repo {
	return provider.Repo{
		ID:            g.FullName,
		Name:          g.Name,
		Path:          g.FullName,
		WebURL:        g.HTMLURL,
		HTTPCloneURL:  g.CloneURL,
		DefaultBranch: g.DefaultBranch,
	}
}

func (p *Provider) ListRepos() ([]provider.Repo, error) {
	list := "/user/repos?type=all"
	if p.org != "" {
		list = "/orgs/" + p.org + "/repos?type=all"
	}
	items, err := forge.List[githubRepo](p.api, "repos", list)
	if err != nil {
		return nil, err
	}
	repos := make([]provider.Repo, len(items))
	for i, r := range items {
		repos[i] = r.repo()
	}
	return repos, nil
}

// ListGroupRepos : les repos d'une organisation ; un compte personnel est
// aussi accepté (ses repos privés si c'est celui du jeton)
func (p *Provider) ListGroupRepos(owner string) ([]provider.Repo, error) {
	list := "/orgs/" + owner + "/repos?type=all"
	if _, status, err := p.api.Do("GET", "/orgs/"+owner, nil); err != nil {
		return nil, err
	} else if status == 404 {
		me, err := p.api.User()
		switch {
		case err == nil && strings.EqualFold(me, owner):
			list = "/user/repos?affiliation=owner"
		default:
			list = "/users/" + owner + "/repos?type=owner"
		}
	}
	items, err := forge.List[githubRepo](p.api, "repos de "+owner, list)
	if err != nil {
		return nil, err
	}
	var repos []provider.Repo
	for _, r := range items {
		if r.Archived || r.Fork {
			continue
		}
		repos = append(repos, r.repo())
	}
	return repos, nil
}

func (p *Provider) GetFileContent(repoPath, branch, filePath string) (string, error) {
	data, status, err := p.api.Do("GET",
		fmt.Sprintf("/repos/%s/contents/%s?ref=%s", repoPath, filePath, branch), nil)
	if err != nil {
		return "", err
	}
	if status == 404 {
		return "", fmt.Errorf("getFile %s: %w", filePath, provider.ErrNotFound)
	}
	if status != 200 {
		return "", fmt.Errorf("getFile %s: status %d", filePath, status)
	}

	var f struct {
		Content  string `json:"content"`
		Encoding string `json:"encoding"`
	}
	if err := json.Unmarshal(data, &f); err != nil {
		return "", fmt.Errorf("github getFile : réponse illisible: %w", err)
	}

	if f.Encoding == "base64" {
		decoded, err := base64.StdEncoding.DecodeString(
			strings.ReplaceAll(f.Content, "\n", ""))
		if err != nil {
			return "", err
		}
		return string(decoded), nil
	}
	return f.Content, nil
}

func (p *Provider) ListFiles(repoPath, branch, dirPath string) ([]string, error) {
	data, status, err := p.api.Do("GET",
		fmt.Sprintf("/repos/%s/contents/%s?ref=%s", repoPath, dirPath, branch), nil)
	if err != nil {
		return nil, err
	}
	if status == 404 {
		return nil, fmt.Errorf("listFiles %s: %w", dirPath, provider.ErrNotFound)
	}
	if status != 200 {
		return nil, fmt.Errorf("listFiles %s: status %d", dirPath, status)
	}

	var items []struct {
		Name string `json:"name"`
		Path string `json:"path"`
		Type string `json:"type"`
	}
	if err := json.Unmarshal(data, &items); err != nil {
		return nil, fmt.Errorf("github listFiles : réponse illisible: %w", err)
	}

	// L'API contents n'est pas récursive : on descend dans les sous-dossiers
	var paths []string
	for _, item := range items {
		switch item.Type {
		case "file":
			paths = append(paths, item.Path)
		case "dir":
			sub, err := p.ListFiles(repoPath, branch, item.Path)
			if err != nil {
				return nil, err
			}
			paths = append(paths, sub...)
		}
	}
	return paths, nil
}

func (p *Provider) DeleteFile(repoPath, branch, filePath, commitMsg string) error {
	// L'API contents exige le SHA du fichier à supprimer
	existing, status, err := p.api.Do("GET",
		fmt.Sprintf("/repos/%s/contents/%s?ref=%s", repoPath, filePath, branch), nil)
	if err != nil {
		return err
	}
	if status == 404 {
		return provider.ErrNotFound
	}
	if status != 200 {
		return fmt.Errorf("github deleteFile %s: status %d", filePath, status)
	}
	var f struct {
		SHA string `json:"sha"`
	}
	if err := json.Unmarshal(existing, &f); err != nil {
		return fmt.Errorf("github deleteFile : réponse illisible: %w", err)
	}

	_, status, err = p.api.Do("DELETE", fmt.Sprintf("/repos/%s/contents/%s", repoPath, filePath),
		map[string]any{"message": commitMsg, "sha": f.SHA, "branch": branch})
	if err != nil {
		return err
	}
	if status != 200 {
		return fmt.Errorf("github deleteFile %s: status %d", filePath, status)
	}
	return nil
}

// EnsureWebhook abonne url aux événements workflow_run du repo, signés avec
// secret (X-Hub-Signature-256) ; un webhook vers url qui existe déjà reçoit
// le secret courant (GitHub ne le rend pas)
func (p *Provider) EnsureWebhook(repoPath, hookURL, secret string) error {
	var existing []struct {
		ID     int64 `json:"id"`
		Config struct {
			URL string `json:"url"`
		} `json:"config"`
	}
	if err := p.git("GET", repoPath, "/hooks", nil, http.StatusOK, &existing); err != nil {
		return err
	}
	config := map[string]string{
		"url":          hookURL,
		"content_type": "json",
		"secret":       secret,
		"insecure_ssl": "0",
	}
	for _, h := range existing {
		if h.Config.URL == hookURL {
			return p.git("PATCH", repoPath, fmt.Sprintf("/hooks/%d", h.ID), map[string]any{
				"config": config, "events": []string{"workflow_run"}, "active": true,
			}, http.StatusOK, nil)
		}
	}
	return p.git("POST", repoPath, "/hooks", map[string]any{
		"name": "web", "config": config, "events": []string{"workflow_run"}, "active": true,
	}, http.StatusCreated, nil)
}

// DeleteRepo nécessite un token avec le scope delete_repo
func (p *Provider) DeleteRepo(repoPath string) error {
	data, status, err := p.api.Do("DELETE", "/repos/"+repoPath, nil)
	if err != nil {
		return err
	}
	switch status {
	case 204:
		return nil
	case 404:
		return provider.ErrNotFound
	default:
		return fmt.Errorf("github deleteRepo %s: status %d — %s", repoPath, status, string(data))
	}
}

func (p *Provider) Check() (string, error) {
	user, err := p.api.User()
	if err != nil {
		return "", err
	}
	return "connecté en tant que " + user, nil
}
