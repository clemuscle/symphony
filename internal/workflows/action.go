package workflows

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/clemuscle/symphony/internal/database"
	"github.com/clemuscle/symphony/internal/provider"
	"github.com/clemuscle/symphony/internal/tasks"
)

// ─── Actions Day-2 ──────────────────────────────────────────────────────────

type ActionParams struct {
	Service    string            `json:"service"`
	Action     string            `json:"action"`
	Inputs     map[string]string `json:"inputs"`
	WebhookURL string            `json:"webhook_url,omitempty"`
	CIProvider string            `json:"ci_provider,omitempty"`
	Repo       string            `json:"repo,omitempty"`
	Ref        string            `json:"ref,omitempty"`      // branche du repo ; vide : main
	Pipeline   string            `json:"pipeline,omitempty"` // pipeline de l'action (fiche), facultatif
}

// vars : les variables de la pipeline d'une action, ses inputs (déclarés par
// la fiche) et celles de Symphony, que les CI des stacks lisent (un workflow
// GitHub les déclare toutes en entrées de workflow_dispatch)
func (p ActionParams) vars() map[string]string {
	vars := make(map[string]string, len(p.Inputs)+3)
	for k, v := range p.Inputs {
		vars[k] = v
	}
	vars["SYMPHONY_SERVICE"] = p.Service
	vars["SYMPHONY_ACTION"] = p.Action
	if p.Pipeline != "" {
		vars["SYMPHONY_PIPELINE"] = p.Pipeline
	}
	return vars
}

func (d flows) callActionWebhook(_ context.Context, x *tasks.Exec, p ActionParams) error {
	status, err := callWebhook(p.WebhookURL, map[string]any{
		"service":      p.Service,
		"action":       p.Action,
		"inputs":       p.Inputs,
		"task_id":      x.Task().ID,
		"triggered_at": time.Now().UTC().Format(time.RFC3339),
	})
	x.Set(ResultHTTPStatus, status)
	if err != nil {
		return fmt.Errorf("webhook: %w", err)
	}
	return nil
}

// runActionPipeline lance la pipeline de l'action, puis attend sa fin
func (d flows) runActionPipeline(_ context.Context, x *tasks.Exec, p ActionParams) error {
	ci, err := d.Providers.CI(p.CIProvider)
	if err != nil {
		return err
	}
	var pipeline provider.Pipeline
	if !x.Get(ResultPipeline, &pipeline) {
		x.Progress("lancement sur %s", p.Repo)
		started, err := ci.TriggerPipeline(p.Repo, cmp.Or(p.Ref, provider.DefaultBranch), p.vars())
		if err != nil {
			return fmt.Errorf("pipeline: %w", err)
		}
		pipeline = *started
		x.Set(ResultPipeline, pipeline)
		if err := d.DB.RecordPipeline(p.Repo, ci.ID(), database.PipelineAction, x.Task().CreatedBy, pipeline); err != nil {
			slog.Warn("historique des pipelines", "repo", p.Repo, "error", err)
		}
	}
	x.WaitPipeline(ci.ID(), p.Repo, pipeline.ID, pipeline.WebURL, time.Now())
	return nil
}

// callWebhook envoie le payload en POST et renvoie le code HTTP ; erreur si >= 400
func callWebhook(url string, payload map[string]any) (int, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return 0, err
	}
	resp, err := webhookClient.Post(url, "application/json", bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return resp.StatusCode, fmt.Errorf("status %d — %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return resp.StatusCode, nil
}

var webhookClient = &http.Client{Timeout: 10 * time.Second}
