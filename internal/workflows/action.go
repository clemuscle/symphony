package workflows

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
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
	Ref        string            `json:"ref,omitempty"` // branche du repo ; vide : main
	Vars       map[string]string `json:"vars,omitempty"`
}

func (d flows) callActionWebhook(_ context.Context, x *tasks.Exec, p ActionParams) error {
	status, err := callWebhook(p.WebhookURL, map[string]any{
		"service":      p.Service,
		"action":       p.Action,
		"inputs":       p.Inputs,
		"task_id":      x.Task().ID,
		"triggered_at": time.Now().UTC().Format(time.RFC3339),
	})
	x.Set("http_status", status)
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
	if !x.Get("pipeline", &pipeline) {
		x.Progress("lancement sur %s", p.Repo)
		started, err := ci.TriggerPipeline(p.Repo, cmp.Or(p.Ref, database.DefaultBranch), p.Vars)
		if err != nil {
			return fmt.Errorf("pipeline: %w", err)
		}
		pipeline = *started
		x.Set("pipeline", pipeline)
		d.DB.CreatePipeline(&database.Pipeline{
			ProjectName: p.Repo,
			PipelineID:  pipeline.ID,
			CIProvider:  ci.ID(),
			Type:        "action",
			Status:      pipeline.Status,
			WebURL:      pipeline.WebURL,
			Ref:         pipeline.Ref,
			TriggeredBy: x.Task().CreatedBy,
		})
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
