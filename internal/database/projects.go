package database

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"
)

type Project struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Language    string `json:"language"`
	Type        string `json:"type"`
	Port        int    `json:"port"`
	Namespace   string `json:"namespace"`
	SCMProvider string `json:"scm_provider"`
	CIProvider  string `json:"ci_provider"`
	RegProvider string `json:"registry_provider"`
	RTProvider  string `json:"runtime_provider"`
	RepoPath    string `json:"repo_path"`
	RepoURL     string `json:"repo_url"`
	RegistryURL string `json:"registry_url"`
	Stack       string `json:"stack"`
	// StackParameters : valeurs des paramètres de la stack, à la création
	StackParameters map[string]any `json:"stack_parameters"`
	Team            string         `json:"team"` // équipe propriétaire (groupe de l'annuaire)
	// Branch : branche par défaut du repo (fiche, manifests, pipelines)
	Branch string `json:"branch"`
	// DiscoveredFrom : source de la découverte (<scm>/<groupe>) ; vide : créé
	// par Symphony
	DiscoveredFrom string    `json:"discovered_from"`
	CreatedBy      string    `json:"created_by"`
	CreatedAt      time.Time `json:"created_at"`
	// Deleting n'est pas en base : renseigné par l'API pendant une suppression en cours
	Deleting bool `json:"deleting,omitempty"`
}

// DefaultBranch : branche d'un projet dont la base ne connaît pas la branche
// (projets antérieurs à la migration 006)
const DefaultBranch = "main"

func (db *DB) CreateProject(p *Project) error {
	params, err := jsonParams(p.StackParameters)
	if err != nil {
		return err
	}
	return db.QueryRow(`
		INSERT INTO projects
			(name, description, language, type, port, namespace,
			 scm_provider, ci_provider, reg_provider, rt_provider,
			 repo_path, repo_url, registry_url, stack, stack_parameters, created_by, team,
			 branch, discovered_from)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19)
		RETURNING id, created_at`,
		p.Name, p.Description, p.Language, p.Type, p.Port, p.Namespace,
		p.SCMProvider, p.CIProvider, p.RegProvider, p.RTProvider,
		p.RepoPath, p.RepoURL, p.RegistryURL, p.Stack, params, p.CreatedBy, p.Team,
		cmp.Or(p.Branch, DefaultBranch), p.DiscoveredFrom,
	).Scan(&p.ID, &p.CreatedAt)
}

// UpdateDiscoveredProject reprend ce que la fiche d'un projet découvert a
// changé (équipe, description, port, branche, providers de la source)
func (db *DB) UpdateDiscoveredProject(p *Project) error {
	_, err := db.Exec(`
		UPDATE projects SET team=$2, description=$3, language=$4, type=$5, port=$6, branch=$7,
		       repo_url=$8, ci_provider=$9, reg_provider=$10, updated_at=NOW()
		WHERE name=$1 AND discovered_from <> ''`,
		p.Name, p.Team, p.Description, p.Language, p.Type, p.Port, cmp.Or(p.Branch, DefaultBranch),
		p.RepoURL, p.CIProvider, p.RegProvider)
	return err
}

func jsonParams(params map[string]any) ([]byte, error) {
	if len(params) == 0 {
		return []byte("{}"), nil
	}
	b, err := json.Marshal(params)
	if err != nil {
		return nil, fmt.Errorf("paramètres de la stack : %w", err)
	}
	return b, nil
}

const projectColumns = `id, name, COALESCE(description,''), COALESCE(language,''), COALESCE(type,''),
	COALESCE(port,0), COALESCE(namespace,''),
	COALESCE(scm_provider,''), COALESCE(ci_provider,''), COALESCE(reg_provider,''), COALESCE(rt_provider,''),
	COALESCE(repo_path,''), COALESCE(repo_url,''), COALESCE(registry_url,''),
	COALESCE(stack,''), stack_parameters, COALESCE(created_by,''), team, created_at,
	branch, discovered_from`

func scanProject(row interface{ Scan(...any) error }) (*Project, error) {
	var p Project
	var params []byte
	if err := row.Scan(&p.ID, &p.Name, &p.Description, &p.Language, &p.Type, &p.Port,
		&p.Namespace, &p.SCMProvider, &p.CIProvider, &p.RegProvider, &p.RTProvider,
		&p.RepoPath, &p.RepoURL, &p.RegistryURL, &p.Stack, &params, &p.CreatedBy, &p.Team, &p.CreatedAt,
		&p.Branch, &p.DiscoveredFrom); err != nil {
		return nil, err
	}
	p.StackParameters = map[string]any{}
	if err := json.Unmarshal(params, &p.StackParameters); err != nil {
		return nil, fmt.Errorf("projet %s : stack_parameters : %w", p.Name, err)
	}
	return &p, nil
}

func (db *DB) ListProjects() ([]Project, error) {
	rows, err := db.Query(`SELECT ` + projectColumns + ` FROM projects ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var projects []Project
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		projects = append(projects, *p)
	}
	return projects, rows.Err()
}

func (db *DB) GetProjectByName(name string) (*Project, error) {
	return scanProject(db.QueryRow(`SELECT `+projectColumns+` FROM projects WHERE name=$1`, name))
}

// DeleteProject supprime le projet et l'historique de ses pipelines
// (pipelines.project_name contient le chemin du repo). L'audit est conservé.
func (db *DB) DeleteProject(name, repoPath string) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM pipelines WHERE project_name=$1`, repoPath); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM projects WHERE name=$1`, name); err != nil {
		return err
	}
	return tx.Commit()
}

// ProjectTeam : l'équipe du projet name, vide s'il n'existe pas ou si la base
// ne répond pas (journalisé)
func (db *DB) ProjectTeam(name string) string {
	p, err := db.GetProjectByName(name)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			slog.Warn("équipe du projet", "project", name, "error", err)
		}
		return ""
	}
	return p.Team
}
