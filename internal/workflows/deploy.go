package workflows

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"strings"
	"time"

	"github.com/clemuscle/symphony/internal/catalogue"
	"github.com/clemuscle/symphony/internal/database"
	"github.com/clemuscle/symphony/internal/gitops"
	"github.com/clemuscle/symphony/internal/provider"
	"github.com/clemuscle/symphony/internal/tasks"
)

// ─── Déployer ────────────────────────────────────────────────────────────────

// DeployParams : demande validée (Deploy, Promote, Rollback). Pas de
// variables ici : elles sont lues dans la fiche au moment du déploiement, et
// les secrets résolus à ce moment-là, jamais enregistrés.
type DeployParams struct {
	ProjectName  string `json:"project_name"`
	Environment  string `json:"environment,omitempty"`
	Image        string `json:"image"`
	Tag          string `json:"tag"`
	Port         int    `json:"port"`
	HostPort     int    `json:"host_port"`
	Runtime      string `json:"runtime"`
	Origin       string `json:"origin,omitempty"` // deploy, promotion, rollback
	PromotedFrom string `json:"promoted_from,omitempty"`
	// Approval : l'environnement demande l'accord d'un lead, et le
	// demandeur n'en est pas un
	Approval bool `json:"approval,omitempty"`
}

// Target : ce que la tâche montre du déploiement demandé (résultat
// « target », lu par l'activité, les approbations et les notifications)
func (p DeployParams) Target() DeployTarget {
	return DeployTarget{
		Environment:  p.Environment,
		Image:        provider.ImageRef(p.Image, p.Tag),
		Origin:       p.Origin,
		PromotedFrom: p.PromotedFrom,
		Approval:     p.Approval,
	}
}

// DeployTarget : résultat « target » d'une tâche de déploiement
type DeployTarget struct {
	Environment  string `json:"environment,omitempty"`
	Image        string `json:"image"`
	Origin       string `json:"origin,omitempty"`
	PromotedFrom string `json:"promoted_from,omitempty"`
	Approval     bool   `json:"approval,omitempty"`
}

// awaitApproval : première étape d'un déploiement. Sans approbation requise,
// elle passe aussitôt ; sinon la tâche attend qu'un lead de l'équipe (ou un
// admin) l'approuve ou la refuse (Runner.Decide).
func (d flows) awaitApproval(_ context.Context, x *tasks.Exec, p DeployParams) error {
	var target DeployTarget
	if !x.Get(ResultTarget, &target) {
		x.Set(ResultTarget, p.Target())
	}
	var decision tasks.Decision
	if p.Approval && !x.Get(tasks.ResultApproval, &decision) {
		x.WaitApproval()
	}
	return nil
}

func (d flows) deploy(_ context.Context, x *tasks.Exec, p DeployParams) error {
	var done provider.Deployment
	if x.Get(ResultDeployment, &done) {
		return nil
	}
	rt, err := d.Providers.Runtime(p.Runtime)
	if err != nil {
		return err
	}
	env, secretEnv, err := d.appEnvVars(p.ProjectName, p.Environment, rt.SecretRefs())
	if err != nil {
		return err
	}
	manifests, err := d.stackManifests(p.ProjectName, rt)
	if err != nil {
		return err
	}
	infra, err := d.stackInfra(p.ProjectName)
	if err != nil {
		return err
	}
	if p.PromotedFrom != "" {
		x.Progress("promotion %s → %s, %s : %s:%s", p.PromotedFrom, p.Environment, rt.ID(), p.Image, provider.OrLatest(p.Tag))
	} else {
		x.Progress("%s : %s:%s", rt.ID(), p.Image, provider.OrLatest(p.Tag))
	}
	deployment, err := rt.Deploy(provider.DeployRequest{
		Name:        provider.DeploymentName(p.ProjectName, p.Environment),
		Project:     p.ProjectName,
		Environment: p.Environment,
		Image:       p.Image,
		Tag:         p.Tag,
		Port:        p.Port,
		HostPort:    p.HostPort,
		EnvVars:     env,
		SecretEnv:   secretEnv,
		// Identifiants lus au moment du déploiement, jamais enregistrés dans la tâche
		RegistryAuth: registryAuth(d.Providers, d.DB, p.ProjectName, p.Image),
		Manifests:    manifests,
		Infra:        infra,
		MetricsPath:  d.metricsPath(p.ProjectName),
	})
	if err != nil {
		return err
	}
	deployment.Provider = rt.ID()
	var decision tasks.Decision
	x.Get(tasks.ResultApproval, &decision)
	release := &database.Deployment{
		ProjectName:  p.ProjectName,
		Environment:  p.Environment,
		DeploymentID: deployment.ID,
		RTProvider:   rt.ID(),
		Image:        p.Image,
		Tag:          p.Tag,
		Port:         deployment.Port,
		Status:       database.ReleaseDeploying,
		URL:          deployment.URL,
		Origin:       p.Origin,
		PromotedFrom: p.PromotedFrom,
		DeployedBy:   x.Task().CreatedBy,
		ApprovedBy:   decision.By,
		TaskID:       x.Task().ID,
	}
	if err := d.DB.CreateDeployment(release); err != nil {
		return fmt.Errorf("historique des déploiements : %w", err)
	}
	x.Set(ResultReleaseID, release.ID)
	x.Set(ResultDeployment, deployment)
	return nil
}

// waitRunning attend que le service tourne : immédiat pour Docker (la
// bascule a déjà vérifié le démarrage), le temps de la synchronisation et des
// pods pour Argo CD. La version de l'historique passe à running, ou failed.
func (d flows) waitRunning(ctx context.Context, x *tasks.Exec, p DeployParams) (err error) {
	var releaseID int
	if x.Get(ResultReleaseID, &releaseID) {
		defer func() {
			status := database.ReleaseRunning
			if err != nil {
				if ctx.Err() != nil {
					return // arrêt de Symphony : l'étape reprendra
				}
				status = database.ReleaseFailed
			}
			if serr := d.DB.SetReleaseStatus(releaseID, status); serr != nil {
				slog.Warn("historique des déploiements", "release", releaseID, "error", serr)
			}
		}()
	}
	var dep provider.Deployment
	if !x.Get(ResultDeployment, &dep) {
		return errors.New("déploiement absent des résultats de l'étape précédente")
	}
	rt, err := d.Providers.Runtime(p.Runtime)
	if err != nil {
		return err
	}
	var last string
	return poll(ctx, startupTimeout, func() (bool, error) {
		st, err := rt.Status(dep.ID)
		if err != nil {
			return false, fmt.Errorf("état du déploiement : %w", err)
		}
		last = st.Status
		if st.Sync != "" || st.Health != "" {
			x.Progress("%s · Argo CD : %s / %s", st.Status, st.Sync, st.Health)
		} else {
			x.Progress("%s", st.Status)
		}
		switch st.Status {
		case provider.DeploymentRunning:
			st.Provider = rt.ID()
			x.Set(ResultDeployment, st)
			return true, nil
		case provider.DeploymentError, provider.DeploymentStopped:
			return false, fmt.Errorf("le service ne démarre pas (%s)", x.Task().Detail)
		}
		return false, nil
	}, func() error { return fmt.Errorf("service toujours %s après %s", last, startupTimeout) })
}

// poll appelle check toutes les 2 s jusqu'à ce qu'il réponde fini (true) ou
// échoue ; au-delà de timeout, l'erreur de timedOut ; ctx annulé : son erreur
// (arrêt de Symphony, l'étape reprendra)
func poll(ctx context.Context, timeout time.Duration, check func() (bool, error), timedOut func() error) error {
	deadline := time.Now().Add(timeout)
	for {
		done, err := check()
		if done || err != nil {
			return err
		}
		if time.Now().After(deadline) {
			return timedOut()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

// metricsPath : chemin des métriques que déclare la fiche du projet
// (symphony.io/metrics-path), vide sans
func (d flows) metricsPath(project string) string {
	svc, ok := d.Store.Get(project)
	if !ok {
		return ""
	}
	if p := svc.Metadata.Annotations[gitops.AnnotationMetricsPath]; strings.HasPrefix(p, "/") {
		return p
	}
	return ""
}

// appEnvVars : variables de l'application dans l'environnement env (fiche du
// projet). Secrets : références si le runtime les transmet lui-même (byRef),
// sinon résolus ici. Valeurs jamais enregistrées dans la tâche.
func (d flows) appEnvVars(project, env string, byRef bool) (map[string]string, map[string]provider.SecretRef, error) {
	secretType := func(id string) string {
		info, _ := d.Providers.Lookup(provider.KindSecrets, id) // absent : la résolution échouera
		return info.Type
	}
	plain, secrets, err := appEnv(d.Store, secretType, project, env)
	if err != nil {
		return nil, nil, err
	}
	if byRef {
		return plain, secrets, nil
	}
	for k, ref := range secrets {
		v, err := provider.ResolveSecret(ref.String(), d.Providers.Secrets)
		if err != nil {
			return nil, nil, fmt.Errorf("variable %s : %w", k, err)
		}
		plain[k] = v
	}
	return plain, nil, nil
}

// stackManifests : le chart Helm ou la base Kustomize que la fiche du projet
// déclare (spec.kubernetes, écrit par sa stack), lus sur main dans son repo.
// Seul un runtime Kubernetes s'en sert ; nil : il génère ses manifests.
func (d flows) stackManifests(project string, rt provider.RuntimeProvider) (*provider.Manifests, error) {
	if !rt.Kubernetes() {
		return nil, nil
	}
	svc, ok := d.Store.Get(project)
	if !ok || svc.Spec.Kubernetes == nil {
		return nil, nil
	}
	m := &provider.Manifests{Kind: provider.ManifestsHelm, Files: map[string]string{}}
	dir := svc.Spec.Kubernetes.Helm
	if dir == "" {
		m.Kind, dir = provider.ManifestsKustomize, svc.Spec.Kubernetes.Kustomize
	}
	dir = strings.Trim(path.Clean(dir), "/")
	if dir == "" || dir == "." || strings.HasPrefix(dir, "..") {
		return nil, fmt.Errorf("fiche du projet : spec.kubernetes %q invalide", dir)
	}
	files, err := d.repoDir(project, dir)
	if err != nil {
		return nil, fmt.Errorf("manifests %s : %w", m.Kind, err)
	}
	m.Files = files
	return m, nil
}

// stackInfra : l'infra que la fiche du projet déclare (spec.infra, écrite par
// sa stack), lue sur main dans son repo. Le runtime l'applique, ou refuse
// s'il ne sait pas (docker) : le service n'irait pas sans sa base.
func (d flows) stackInfra(project string) (*provider.Infra, error) {
	svc, ok := d.Store.Get(project)
	if !ok || svc.Spec.Infra == nil {
		return nil, nil
	}
	spec := *svc.Spec.Infra
	if err := gitops.CheckInfra(&spec); err != nil {
		return nil, fmt.Errorf("fiche du projet : spec.infra : %w", err)
	}
	files, err := d.repoDir(project, spec.Kubernetes)
	if err != nil {
		return nil, fmt.Errorf("infra : %w", err)
	}
	in := &provider.Infra{Files: files, Env: map[string]provider.InfraSecretRef{}}
	for name, ref := range spec.Env {
		in.Env[name] = provider.InfraSecretRef{Secret: ref.Secret, Key: ref.Key}
	}
	return in, nil
}

// repoDir : les fichiers du dossier dir du repo du projet, sur main, par
// chemin relatif à dir
func (d flows) repoDir(project, dir string) (map[string]string, error) {
	proj, err := d.DB.GetProjectByName(project)
	if err != nil {
		return nil, fmt.Errorf("projet %s : %w", project, err)
	}
	scm, err := d.Providers.SCM(proj.SCMProvider)
	if err != nil {
		return nil, err
	}
	list, err := scm.ListFiles(proj.RepoPath, proj.Branch, dir)
	if err != nil {
		return nil, fmt.Errorf("%s du repo %s : %w", dir, proj.RepoPath, err)
	}
	files := make(map[string]string, len(list))
	for _, f := range list {
		content, err := scm.GetFileContent(proj.RepoPath, proj.Branch, f)
		if err != nil {
			return nil, fmt.Errorf("lecture de %s : %w", f, err)
		}
		files[strings.TrimPrefix(f, dir+"/")] = content
	}
	return files, nil
}

// appEnv : variables de l'application dans l'environnement env, déclarées
// dans la fiche du projet (spec.environments[].env). Les valeurs secret://
// sont séparées des valeurs en clair et vérifiées : un projet ne lit que ses
// propres secrets (apps/<projet>/…), jamais ceux de Symphony.
func appEnv(store *catalogue.Store, secretType func(id string) string, project, env string) (plain map[string]string, secrets map[string]provider.SecretRef, err error) {
	plain, secrets = map[string]string{}, map[string]provider.SecretRef{}
	svc, ok := store.Get(project)
	if !ok {
		return plain, secrets, nil
	}
	for _, e := range svc.Spec.Environments {
		if e.Name != env {
			continue
		}
		for k, v := range e.Env {
			if !provider.IsSecretRef(v) {
				plain[k] = v
				continue
			}
			ref, err := provider.ParseSecretRef(v)
			if err != nil {
				return nil, nil, fmt.Errorf("variable %s : %w", k, err)
			}
			if err := checkAppSecret(project, ref, secretType); err != nil {
				return nil, nil, fmt.Errorf("variable %s : %w", k, err)
			}
			secrets[k] = ref
		}
	}
	return plain, secrets, nil
}

// registryAuth : identifiants du registry du projet (ou du registry par
// défaut), transmis seulement si l'image est hébergée sur ce registry, pour
// ne pas envoyer le token à un registry tiers
func registryAuth(providers *provider.Registry, db *database.DB, projectName, image string) *provider.RegistryAuth {
	regID := ""
	if proj, err := db.GetProjectByName(projectName); err == nil {
		regID = proj.RegProvider
	}
	reg, err := providers.GetRegistry(regID)
	if err != nil {
		return nil
	}
	auth := reg.Auth()
	if auth == nil || !strings.HasPrefix(image, auth.ServerAddress+"/") {
		return nil
	}
	return auth
}

// checkAppSecret : une application ne lit que les secrets de son projet,
// sous apps/<projet>/, et jamais l'environnement de Symphony (un provider de
// type env, quel que soit son id) ; secretType : le type d'un provider de
// secrets
func checkAppSecret(project string, ref provider.SecretRef, secretType func(id string) string) error {
	if secretType(ref.Provider) == "env" {
		return fmt.Errorf("%s : les variables d'environnement de Symphony ne sont pas accessibles aux applications", ref)
	}
	if prefix := provider.AppSecretsPrefix(project) + "/"; !strings.HasPrefix(ref.Path, prefix) {
		return fmt.Errorf("%s : un projet ne lit que ses secrets, sous %s", ref, prefix)
	}
	return nil
}
