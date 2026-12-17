package database

import (
	"time"

	"github.com/clemuscle/symphony/internal/provider"
)

// Pipeline : une pipeline lancée par Symphony, rattachée au repo du projet
// (colonne project_name, qui contient le chemin du repo)
type Pipeline struct {
	ID          int       `json:"id"`
	Repo        string    `json:"repo"`
	PipelineID  string    `json:"pipeline_id"`
	CIProvider  string    `json:"ci_provider"`
	Type        string    `json:"type"`
	Status      string    `json:"status"`
	WebURL      string    `json:"web_url"`
	Ref         string    `json:"ref"`
	TriggeredBy string    `json:"triggered_by"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Types de pipelines lancées par Symphony
const (
	PipelineManual = "manual" // relancée depuis l'interface
	PipelineAction = "action" // action Day-2 de la fiche
)

// RecordPipeline : la pipeline started, lancée par by sur le repo avec le CI ci
func (db *DB) RecordPipeline(repo, ci, kind, by string, started provider.Pipeline) error {
	return db.CreatePipeline(&Pipeline{Repo: repo, PipelineID: started.ID, CIProvider: ci, Type: kind,
		Status: started.Status, WebURL: started.WebURL, Ref: started.Ref, TriggeredBy: by})
}

func (db *DB) CreatePipeline(p *Pipeline) error {
	return db.QueryRow(`
		INSERT INTO pipelines (project_name, pipeline_id, ci_provider, type, status, web_url, ref, triggered_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		RETURNING id, created_at`,
		p.Repo, p.PipelineID, p.CIProvider, p.Type, p.Status,
		p.WebURL, p.Ref, p.TriggeredBy,
	).Scan(&p.ID, &p.CreatedAt)
}

func (db *DB) UpdatePipelineStatus(pipelineID, status string) error {
	_, err := db.Exec(`UPDATE pipelines SET status=$1, updated_at=NOW() WHERE pipeline_id=$2`,
		status, pipelineID)
	return err
}

func (db *DB) ListPipelines(repo string, limit int) ([]Pipeline, error) {
	rows, err := db.Query(`
		SELECT id, project_name, pipeline_id, COALESCE(ci_provider,''), COALESCE(type,''), COALESCE(status,''),
		       COALESCE(web_url,''), COALESCE(ref,''), COALESCE(triggered_by,''), created_at, COALESCE(updated_at, created_at)
		FROM pipelines WHERE project_name=$1
		ORDER BY created_at DESC LIMIT $2`, repo, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var pipelines []Pipeline
	for rows.Next() {
		var p Pipeline
		if err := rows.Scan(&p.ID, &p.Repo, &p.PipelineID, &p.CIProvider, &p.Type,
			&p.Status, &p.WebURL, &p.Ref, &p.TriggeredBy, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		pipelines = append(pipelines, p)
	}
	return pipelines, rows.Err()
}
