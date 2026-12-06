package forge

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/clemuscle/symphony/internal/provider"
)

// ─── Webhooks entrants ──────────────────────────────────────────────────────

// PipelineEvent : une pipeline qui change d'état, lue dans un webhook
type PipelineEvent struct {
	Repo, ID, Status, WebURL string
}

// Hook : ce qu'une forge envoie à /webhooks/<plateforme> et comment le lire
type Hook struct {
	// Event : le type d'événement de la requête
	Event func(r *http.Request) string
	// Pipeline : le type des événements de pipeline (les autres sont ignorés)
	Pipeline string
	// Verify : la requête vient de la forge (secret partagé), en temps constant
	Verify func(r *http.Request, body []byte, secret string) bool
	Parse  func(body []byte) (PipelineEvent, error)
}

// Hooks : les webhooks de chaque forge
var Hooks = map[string]Hook{
	provider.PlatformGitLab: {
		Event:    func(r *http.Request) string { return r.Header.Get("X-Gitlab-Event") },
		Pipeline: "Pipeline Hook",
		// GitLab renvoie le secret tel quel
		Verify: func(r *http.Request, _ []byte, secret string) bool {
			return subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Gitlab-Token")), []byte(secret)) == 1
		},
		Parse: parseGitLabPipeline,
	},
	provider.PlatformGitHub: {
		Event:    func(r *http.Request) string { return r.Header.Get("X-GitHub-Event") },
		Pipeline: "workflow_run",
		// GitHub signe le corps (HMAC-SHA256)
		Verify: func(r *http.Request, body []byte, secret string) bool {
			mac := hmac.New(sha256.New, []byte(secret))
			mac.Write(body)
			want := "sha256=" + hex.EncodeToString(mac.Sum(nil))
			return hmac.Equal([]byte(r.Header.Get("X-Hub-Signature-256")), []byte(want))
		},
		Parse: parseGitHubWorkflowRun,
	},
}

var errIncomplete = errors.New("événement de pipeline incomplet")

func parseGitLabPipeline(body []byte) (PipelineEvent, error) {
	var ev struct {
		ObjectKind       string `json:"object_kind"`
		ObjectAttributes struct {
			ID     int64  `json:"id"`
			Status string `json:"status"`
			URL    string `json:"url"`
		} `json:"object_attributes"`
		Project struct {
			PathWithNamespace string `json:"path_with_namespace"`
			WebURL            string `json:"web_url"`
		} `json:"project"`
	}
	if err := json.Unmarshal(body, &ev); err != nil {
		return PipelineEvent{}, fmt.Errorf("événement illisible : %w", err)
	}
	if ev.ObjectKind != "pipeline" || ev.ObjectAttributes.ID == 0 || ev.Project.PathWithNamespace == "" || ev.ObjectAttributes.Status == "" {
		return PipelineEvent{}, errIncomplete
	}
	e := PipelineEvent{Repo: ev.Project.PathWithNamespace, ID: fmt.Sprint(ev.ObjectAttributes.ID),
		Status: ev.ObjectAttributes.Status, WebURL: ev.ObjectAttributes.URL}
	if e.WebURL == "" && ev.Project.WebURL != "" {
		e.WebURL = strings.TrimRight(ev.Project.WebURL, "/") + "/-/pipelines/" + e.ID
	}
	return e, nil
}

func parseGitHubWorkflowRun(body []byte) (PipelineEvent, error) {
	var ev struct {
		WorkflowRun struct {
			ID         int64  `json:"id"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
			HTMLURL    string `json:"html_url"`
		} `json:"workflow_run"`
		Repository struct {
			FullName string `json:"full_name"`
		} `json:"repository"`
	}
	if err := json.Unmarshal(body, &ev); err != nil {
		return PipelineEvent{}, fmt.Errorf("événement illisible : %w", err)
	}
	if ev.WorkflowRun.ID == 0 || ev.Repository.FullName == "" || ev.WorkflowRun.Status == "" {
		return PipelineEvent{}, errIncomplete
	}
	return PipelineEvent{Repo: ev.Repository.FullName, ID: fmt.Sprint(ev.WorkflowRun.ID),
		Status: GitHubRunStatus(ev.WorkflowRun.Status, ev.WorkflowRun.Conclusion), WebURL: ev.WorkflowRun.HTMLURL}, nil
}

// GitHubRunStatus traduit statut et conclusion GitHub en statut Symphony (ceux de
// GitLab CI) : pending, running, success, failed, canceled, skipped
func GitHubRunStatus(status, conclusion string) string {
	switch status {
	case "completed":
		switch conclusion {
		case "success":
			return provider.PipelineSuccess
		case "cancelled":
			return provider.PipelineCanceled
		case "skipped", "neutral":
			return provider.PipelineSkipped
		default: // failure, timed_out, startup_failure, action_required, stale
			return provider.PipelineFailed
		}
	case "in_progress":
		return provider.PipelineRunning
	default: // queued, requested, waiting, pending
		return provider.PipelinePending
	}
}
