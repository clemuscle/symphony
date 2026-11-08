package gitlabci

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/clemuscle/symphony/internal/provider"
	"github.com/clemuscle/symphony/internal/provider/forge"
)

type Provider struct {
	id      string
	baseURL string
	api     *forge.Client
}

func New(id, baseURL, token string) *Provider {
	return &Provider{id: id, baseURL: strings.TrimRight(baseURL, "/"), api: forge.GitLab(baseURL, token)}
}

func (p *Provider) ID() string { return p.id }

func (p *Provider) Platform() string { return provider.PlatformGitLab }

func (p *Provider) ConfigFile() string { return ".gitlab-ci.yml" }

func (p *Provider) PipelinesURL(repoWebURL string) string { return repoWebURL + "/-/pipelines" }

func (p *Provider) TriggerPipeline(repoPath, ref string, vars map[string]string) (*provider.Pipeline, error) {
	encoded := url.PathEscape(repoPath)

	variables := make([]map[string]string, 0, len(vars))
	for k, v := range vars {
		variables = append(variables, map[string]string{"key": k, "value": v})
	}

	data, status, err := p.api.Do("POST",
		fmt.Sprintf("/projects/%s/pipeline", encoded),
		map[string]any{"ref": ref, "variables": variables})
	if err != nil {
		return nil, err
	}
	if status != 201 {
		return nil, fmt.Errorf("triggerPipeline: status %d — %s", status, string(data))
	}

	var result struct {
		ID     int    `json:"id"`
		Status string `json:"status"`
		WebURL string `json:"web_url"`
		Ref    string `json:"ref"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, fmt.Errorf("gitlab triggerPipeline : réponse illisible: %w", err)
	}

	return &provider.Pipeline{
		ID:        fmt.Sprintf("%d", result.ID),
		Status:    result.Status,
		WebURL:    result.WebURL,
		Ref:       result.Ref,
		CreatedAt: time.Now(),
	}, nil
}

func (p *Provider) GetPipeline(repoPath, pipelineID string) (*provider.Pipeline, error) {
	var result struct {
		ID         int        `json:"id"`
		Status     string     `json:"status"`
		WebURL     string     `json:"web_url"`
		Ref        string     `json:"ref"`
		CreatedAt  time.Time  `json:"created_at"`
		FinishedAt *time.Time `json:"finished_at"`
	}
	if err := p.api.Get("pipeline "+pipelineID+" de "+repoPath,
		fmt.Sprintf("/projects/%s/pipelines/%s", url.PathEscape(repoPath), url.PathEscape(pipelineID)), &result); err != nil {
		return nil, err
	}

	return &provider.Pipeline{
		ID:         fmt.Sprintf("%d", result.ID),
		Status:     result.Status,
		WebURL:     result.WebURL,
		Ref:        result.Ref,
		CreatedAt:  result.CreatedAt,
		FinishedAt: result.FinishedAt,
	}, nil
}

func (p *Provider) ListPipelines(repoPath string, limit int) ([]provider.Pipeline, error) {
	if limit == 0 {
		limit = 20
	}
	encoded := url.PathEscape(repoPath)
	data, _, err := p.api.Do("GET",
		fmt.Sprintf("/projects/%s/pipelines?per_page=%d&order_by=id&sort=desc", encoded, limit), nil)
	if err != nil {
		return nil, err
	}

	var results []struct {
		ID        int       `json:"id"`
		Status    string    `json:"status"`
		WebURL    string    `json:"web_url"`
		Ref       string    `json:"ref"`
		CreatedAt time.Time `json:"created_at"`
	}
	if err := json.Unmarshal(data, &results); err != nil {
		return nil, fmt.Errorf("gitlab listPipelines : réponse illisible: %w", err)
	}

	pipelines := make([]provider.Pipeline, len(results))
	for i, r := range results {
		pipelines[i] = provider.Pipeline{
			ID:        fmt.Sprintf("%d", r.ID),
			Status:    r.Status,
			WebURL:    r.WebURL,
			Ref:       r.Ref,
			CreatedAt: r.CreatedAt,
		}
	}
	return pipelines, nil
}

func (p *Provider) Check() (string, error) {
	user, err := p.api.User()
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("connecté en tant que %s sur %s", user, p.baseURL), nil
}
