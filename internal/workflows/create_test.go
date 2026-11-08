package workflows

import (
	"strings"
	"testing"

	"github.com/clemuscle/symphony/internal/catalogue"
	"github.com/clemuscle/symphony/internal/gitops"
	"github.com/clemuscle/symphony/internal/provider"
	gitlabci "github.com/clemuscle/symphony/internal/provider/ci/gitlabci"
)

func TestCatalogueFile(t *testing.T) {
	stack := &gitops.Stack{ID: "api-rest-go", Language: "go", Type: "api"}
	repo := &provider.Repo{WebURL: "http://gitlab.local/apps/payment-api"}
	ci := gitlabci.New("gitlab-ci", "http://gitlab.local", "")
	p := CreateParams{CreateProjectRequest: CreateProjectRequest{
		Name: "payment-api", Owner: "team-payments", Tier: "critical", Lifecycle: "production",
	}}

	// Sans fiche dans la stack : fiche minimale et action par défaut
	content, err := catalogueFile("", p, stack, repo, ci, "bob", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	fiche, err := gitops.ParseFiche(content, "payment-api")
	if err != nil {
		t.Fatalf("fiche illisible : %v\n%s", err, content)
	}
	// Fiche Backstage : un Component, l'équipe en propriétaire
	if fiche.Legacy || !strings.Contains(content, "apiVersion: backstage.io/v1alpha1\nkind: Component\n") ||
		!strings.Contains(content, "owner: team-payments") {
		t.Errorf("fiche au format Backstage attendue :\n%s", content)
	}
	svc := fiche.Service
	m := svc.Metadata
	if m.Owner != "team-payments" || m.Tier != "critical" || m.Lifecycle != "production" || m.Labels["stack"] != "api-rest-go" {
		t.Errorf("metadata : %+v", m)
	}
	if svc.Spec.Repo != repo.WebURL || len(svc.Spec.Links) != 2 {
		t.Errorf("spec : %+v", svc.Spec)
	}
	if len(svc.Spec.Actions) != 1 || svc.Spec.Actions[0].CIProvider != "gitlab-ci" {
		t.Errorf("actions : %+v", svc.Spec.Actions)
	}
	if strings.Contains(content, "slo:") || strings.Contains(content, "team:") || strings.Contains(content, "kubernetes:") {
		t.Errorf("champs vides écrits dans la fiche :\n%s", content)
	}

	// Fiche de la stack : ses liens et actions sont gardés, le formulaire
	// l'emporte sur ses valeurs ; les manifests Kubernetes de la stack y sont
	base := "kind: Service\nmetadata:\n  owner: team-x\n  tier: internal\nspec:\n" +
		"  links:\n    - title: Runbook\n      url: http://wiki/runbook\n" +
		"  actions:\n    - name: Scaler\n      inputs:\n        - id: REPLICAS\n          type: integer\n"
	p.Owner = ""
	content, err = catalogueFile(base, p, stack, repo, ci, "bob", &catalogue.Kubernetes{Helm: "deploy/chart"},
		&catalogue.Infra{Kubernetes: "deploy/infra", Env: map[string]catalogue.InfraSecretRef{"DATABASE_URL": {Secret: "db-app", Key: "uri"}}})
	if err != nil {
		t.Fatal(err)
	}
	f, _ := gitops.ParseFiche(content, "payment-api")
	svc = f.Service
	if svc.Metadata.Owner != "team-x" || svc.Metadata.Tier != "critical" {
		t.Errorf("fusion metadata : %+v", svc.Metadata)
	}
	if len(svc.Spec.Links) != 3 || svc.Spec.Links[2].Title != "Runbook" {
		t.Errorf("liens : %+v", svc.Spec.Links)
	}
	if len(svc.Spec.Actions) != 1 || svc.Spec.Actions[0].Name != "Scaler" || svc.Spec.Actions[0].CIProvider != "gitlab-ci" {
		t.Errorf("actions : %+v", svc.Spec.Actions)
	}
	if k := svc.Spec.Kubernetes; k == nil || k.Helm != "deploy/chart" {
		t.Errorf("kubernetes : %+v", k)
	}
	if in := svc.Spec.Infra; in == nil || in.Env["DATABASE_URL"].Secret != "db-app" {
		t.Errorf("infra : %+v", in)
	}

	if _, err := catalogueFile("kind: [", p, stack, repo, ci, "bob", nil, nil); err == nil {
		t.Error("fiche invalide de la stack acceptée")
	}
}
