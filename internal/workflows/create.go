package workflows

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/clemuscle/symphony/internal/catalogue"
	"github.com/clemuscle/symphony/internal/database"
	"github.com/clemuscle/symphony/internal/gitops"
	"github.com/clemuscle/symphony/internal/provider"
	"github.com/clemuscle/symphony/internal/tasks"
)

type CreateProjectRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Namespace   string `json:"namespace"`
	Stack       string `json:"stack"`
	// Parameters : valeurs des paramètres de la stack (spec.parameters)
	Parameters      map[string]any    `json:"parameters"`
	Port            int               `json:"port"`
	SCMProvider     string            `json:"scm_provider"`
	RuntimeProvider string            `json:"runtime_provider"`
	EnvVars         map[string]string `json:"env_vars"`

	// Équipe propriétaire : ses membres (et les admins) déploient le projet et
	// lancent ses actions. Défaut : la seule équipe du créateur. Reprise dans
	// la fiche catalogue (catalog-info.yaml), modifiable ensuite dans Git.
	Owner string `json:"owner"`

	// Fiche catalogue
	Tier      string `json:"tier"`      // critical, standard, internal
	Lifecycle string `json:"lifecycle"` // production, staging, experimental
}

// ─── Créer un projet ─────────────────────────────────────────────────────────

// CreateParams : demande validée par CreateProject
type CreateParams struct {
	CreateProjectRequest
	SCMProvider string `json:"scm_id"`
	CIProvider  string `json:"ci_id"`
}

// createRepo récupère le skeleton et le template CI, crée le repo et y
// pousse le tout en un commit (qui lance la première pipeline). Rejouée après
// un redémarrage, elle ne recrée pas un repo déjà créé.
func (d flows) createRepo(_ context.Context, x *tasks.Exec, p CreateParams) error {
	var repo provider.Repo
	var pushedAt time.Time
	created := x.Get("repo", &repo)
	if created && x.Get("pushed_at", &pushedAt) {
		return nil
	}
	stack, err := d.Stacks.GetStack(p.Stack)
	if err != nil {
		return err
	}
	scm, err := d.Providers.SCM(p.SCMProvider)
	if err != nil {
		return err
	}
	ci, err := d.Providers.CI(p.CIProvider)
	if err != nil {
		return err
	}

	// Lus avant de créer le repo : une stack cassée ne laisse pas de repo vide
	x.Progress("lecture de la stack %s", stack.ID)
	files, err := scaffoldFiles(d.Stacks, stack, ci, p.Name, p.Description, p.Port, p.Parameters)
	if err != nil {
		return err
	}
	if !created {
		x.Progress("création du repo")
		r, err := scm.CreateRepo(provider.CreateRepoRequest{
			Name:        p.Name,
			Description: p.Description,
			Namespace:   p.Namespace,
			Private:     true,
		})
		if err != nil {
			return fmt.Errorf("création du repo: %w", err)
		}
		repo = *r
		x.Set("repo", repo)
		x.Set("pipelines_url", ci.PipelinesURL(repo.WebURL))
	}

	// La fiche catalogue vit dans le repo : elle dépend de son URL
	file := d.Syncer.File()
	fiche, err := catalogueFile(files[file], p, stack, &repo, ci, x.Task().CreatedBy,
		stackKubernetes(stack, files), stack.InfraKept(p.Parameters))
	if err != nil {
		return err
	}
	files[file] = fiche

	// Un seul commit : il lance la première pipeline, et sur GitLab un premier
	// commit sans .gitlab-ci.yml déclencherait l'Auto DevOps
	x.Progress("push du squelette et de la CI (%d fichiers)", len(files))
	pushedAt = time.Now()
	if err := scm.PushFiles(repo.Path, repo.DefaultBranch, files, "chore: scaffold initial [symphony]"); err != nil {
		return fmt.Errorf("push du squelette: %w", err)
	}
	x.Set("pushed_at", pushedAt)
	return nil
}

// scaffoldFiles : squelette et CI de la stack, variables remplacées ; les
// fichiers dont la condition (spec.files) n'est pas remplie sont omis
func scaffoldFiles(stacks *gitops.StackLoader, stack *gitops.Stack, ci provider.CIProvider,
	name, description string, port int, params map[string]any) (map[string]string, error) {
	skeleton, err := stacks.GetScaffoldFiles(*stack)
	if err != nil {
		return nil, fmt.Errorf("skeleton: %w", err)
	}
	files := make(map[string]string, len(skeleton)+1)
	for file, content := range skeleton {
		if stack.Keep(file, params) {
			files[file] = replacePlaceholders(content, name, description, stack, port, params)
		}
	}
	ciContent, err := stacks.GetCITemplate(*stack)
	if err != nil {
		return nil, fmt.Errorf("template CI: %w", err)
	}
	files[ci.ConfigFile()] = replacePlaceholders(ciContent, name, description, stack, port, params)
	return files, nil
}

// stackKubernetes : les manifests Kubernetes de la stack, s'ils sont dans
// les fichiers du repo créé (un paramètre peut les omettre)
func stackKubernetes(stack *gitops.Stack, files map[string]string) *catalogue.Kubernetes {
	k := stack.Kubernetes
	switch {
	case k == nil:
		return nil
	case k.Helm != "" && files[path.Join(k.Helm, "Chart.yaml")] != "":
		return &catalogue.Kubernetes{Helm: k.Helm}
	case k.Kustomize != "" && files[path.Join(k.Kustomize, "kustomization.yaml")] != "":
		return &catalogue.Kubernetes{Kustomize: k.Kustomize}
	}
	return nil
}

// registerProject enregistre le projet et abonne Symphony aux pipelines du
// repo. Le webhook n'est pas bloquant : le projet existe, un échec est
// signalé dans les résultats.
func (d flows) registerProject(_ context.Context, x *tasks.Exec, p CreateParams) error {
	var repo provider.Repo
	if !x.Get("repo", &repo) {
		return errors.New("repo absent des résultats de l'étape précédente")
	}
	stack, err := d.Stacks.GetStack(p.Stack)
	if err != nil {
		return err
	}
	ci, err := d.Providers.CI(p.CIProvider)
	if err != nil {
		return err
	}

	proj, err := d.DB.GetProjectByName(p.Name)
	if errors.Is(err, sql.ErrNoRows) {
		// Registry : facultatif, un projet sans registry reste déployable avec
		// une image saisie à la main
		regProvider, registryURL := stack.RegProvider, ""
		if reg, err := d.Providers.GetRegistry(stack.RegProvider); err == nil {
			regProvider, registryURL = reg.ID(), reg.GetImageURL(repo.Path)
		}
		rtProvider := p.RuntimeProvider
		if rtProvider == "" {
			rtProvider = stack.RTProvider
		}
		proj = &database.Project{
			Name:            p.Name,
			Description:     p.Description,
			Language:        stack.Language,
			Type:            stack.Type,
			Port:            p.Port,
			Namespace:       p.Namespace,
			SCMProvider:     p.SCMProvider,
			CIProvider:      ci.ID(),
			RegProvider:     regProvider,
			RTProvider:      rtProvider,
			RepoPath:        repo.Path,
			RepoURL:         repo.HTTPCloneURL,
			RegistryURL:     registryURL,
			Stack:           stack.ID,
			StackParameters: p.Parameters,
			Team:            p.Owner,
			CreatedBy:       x.Task().CreatedBy,
			Branch:          repo.DefaultBranch,
		}
		if err := d.DB.CreateProject(proj); err != nil {
			return fmt.Errorf("enregistrement du projet: %w", err)
		}
	} else if err != nil {
		return fmt.Errorf("db: %w", err)
	}
	x.Set("registry_url", proj.RegistryURL)

	// La fiche est dans le repo depuis le premier commit : le catalogue la lit
	// dès que le projet est en base
	go d.Syncer.ForceSync()

	if s := d.Live.Get().Webhooks; s.Enabled() {
		x.Progress("webhook de pipeline")
		scm, err := d.Providers.SCM(p.SCMProvider)
		if err == nil {
			err = scm.EnsureWebhook(repo.Path, s.Endpoint(scm.Platform()), s.Secret)
		}
		if err != nil {
			slog.Warn("webhook de pipeline", "project", p.Name, "error", err)
			x.Set("webhook", "sondage seulement : "+err.Error())
		} else {
			x.Set("webhook", "ok")
		}
	} else {
		x.Set("webhook", "désactivé (sondage)")
	}
	return nil
}

// waitFirstPipeline attend la pipeline lancée par le push du squelette : à sa
// fin, l'image du service est dans le registry
func (d flows) waitFirstPipeline(_ context.Context, x *tasks.Exec, p CreateParams) error {
	var repo provider.Repo
	var pushedAt time.Time
	if !x.Get("repo", &repo) || !x.Get("pushed_at", &pushedAt) {
		return errors.New("repo absent des résultats de l'étape précédente")
	}
	var pipelinesURL string
	x.Get("pipelines_url", &pipelinesURL)
	x.WaitPipeline(p.CIProvider, repo.Path, "", pipelinesURL, pushedAt)
	return nil
}

// catalogueFile construit la fiche catalogue d'un nouveau projet, poussée dans
// son repo avec le squelette. Une fiche fournie par la stack (même nom dans
// le skeleton) sert de base : elle peut y déclarer liens, SLO et actions.
// kube : les manifests Kubernetes de la stack créés dans le repo (nil sinon) ;
// infra : son infra, si elle y est.
func catalogueFile(base string, p CreateParams, stack *gitops.Stack, repo *provider.Repo,
	ci provider.CIProvider, createdBy string, kube *catalogue.Kubernetes, infra *catalogue.Infra) (string, error) {
	svc := catalogue.Service{}
	if base != "" {
		var err error
		if svc, err = gitops.ParseService(p.Name, base); err != nil {
			return "", fmt.Errorf("fiche catalogue de la stack: %w", err)
		}
	}
	svc.Metadata.Name = p.Name
	m := &svc.Metadata
	m.Description = cmp.Or(p.Description, m.Description)
	m.Owner = cmp.Or(p.Owner, m.Owner, createdBy)
	m.Tier = cmp.Or(p.Tier, m.Tier)
	m.Lifecycle = cmp.Or(p.Lifecycle, m.Lifecycle)
	if !slices.Contains(m.Tags, stack.Language) {
		m.Tags = append(m.Tags, stack.Language)
	}
	if m.Labels == nil {
		m.Labels = map[string]string{}
	}
	m.Labels["stack"] = stack.ID
	if mp := stack.MetricsPath(p.Parameters); mp != "" {
		if m.Annotations == nil {
			m.Annotations = map[string]string{}
		}
		m.Annotations[gitops.AnnotationMetricsPath] = mp
	}

	sp := &svc.Spec
	sp.Type = cmp.Or(sp.Type, stack.Type)
	sp.Language = cmp.Or(sp.Language, stack.Language)
	sp.Repo = repo.WebURL
	if sp.Kubernetes == nil {
		sp.Kubernetes = kube
	}
	if sp.Infra == nil {
		sp.Infra = infra
	}
	sp.Links = append([]catalogue.Link{
		{Title: "Repository", URL: repo.WebURL, Icon: "code"},
		{Title: "Pipelines", URL: ci.PipelinesURL(repo.WebURL), Icon: "ci"},
	}, sp.Links...)
	if len(sp.Actions) == 0 {
		sp.Actions = []catalogue.Action{{
			Name:        "Relancer la pipeline",
			Description: "Relance la pipeline CI sur main",
		}}
	}
	// Les actions pipeline de la stack visent le CI du projet
	for i := range sp.Actions {
		if sp.Actions[i].WebhookURL == "" && sp.Actions[i].CIProvider == "" {
			sp.Actions[i].CIProvider = ci.ID()
		}
	}

	fiche, err := gitops.RenderFiche(svc,
		"# Fiche catalogue du service (Component Backstage), lue par Symphony toutes les 15 s.\n"+
			"# À tenir à jour par l'équipe : owner, tier, SLO, liens, dépendances, actions.\n")
	if err != nil {
		return "", fmt.Errorf("fiche catalogue: %w", err)
	}
	return fiche, nil
}

// replacePlaceholders : variables du squelette et de la CI, et
// {{params.<nom>}} pour chaque paramètre de la stack
func replacePlaceholders(content, name, description string, stack *gitops.Stack, port int, params map[string]any) string {
	pairs := []string{
		"{{SERVICE_NAME}}", name,
		"{{SERVICE_DESCRIPTION}}", description,
		"{{LANGUAGE}}", stack.Language,
		"{{TYPE}}", stack.Type,
		"{{PORT}}", fmt.Sprintf("%d", port),
		"{{YEAR}}", fmt.Sprintf("%d", time.Now().Year()),
	}
	return strings.NewReplacer(append(pairs, stack.ParamPlaceholders(params)...)...).Replace(content)
}
