package handlers

import (
	"strings"
	"testing"

	"github.com/clemuscle/symphony/internal/auth"
	"github.com/clemuscle/symphony/internal/catalogue"
	"github.com/clemuscle/symphony/internal/environments"
	"github.com/clemuscle/symphony/internal/gitops"
	"github.com/clemuscle/symphony/internal/provider"
	argocdrt "github.com/clemuscle/symphony/internal/provider/runtime/argocd"
	dockerrt "github.com/clemuscle/symphony/internal/provider/runtime/docker"
	"github.com/clemuscle/symphony/internal/workflows"
)

func TestProjectTeam(t *testing.T) {
	bob := &auth.User{Name: "bob", Role: auth.RoleDeveloper, Teams: []string{"team-payments"}}
	dev2 := &auth.User{Name: "eve", Role: auth.RoleDeveloper, Teams: []string{"team-a", "team-b"}}
	alone := &auth.User{Name: "dan", Role: auth.RoleDeveloper, Teams: []string{}}
	alice := &auth.User{Name: "alice", Role: auth.RoleAdmin, Teams: []string{"team-platform"}}
	cases := []struct {
		u       *auth.User
		owner   string
		want    string
		wantErr string
	}{
		{bob, "", "team-payments", ""},
		{bob, "team-payments", "team-payments", ""},
		{bob, "team-product", "", "pas membre de l'équipe team-product"},
		{dev2, "", "", "owner requis : l'une de vos équipes (team-a, team-b)"},
		{dev2, "team-b", "team-b", ""},
		{alone, "", "", "membre d'aucune équipe"},
		{alice, "team-product", "team-product", ""},
		{alice, "", "team-platform", ""},
	}
	for i, c := range cases {
		got, err := projectTeam(c.u, c.owner)
		switch {
		case c.wantErr != "" && (err == nil || !strings.Contains(err.Error(), c.wantErr)):
			t.Errorf("cas %d : erreur = %v, attendu %q", i, err, c.wantErr)
		case c.wantErr == "" && (err != nil || got != c.want):
			t.Errorf("cas %d : %q, %v ; attendu %q", i, got, err, c.want)
		}
	}
}

// Une stack avec infra n'est acceptée que si tous les environnements du
// projet tournent sur Kubernetes
func TestCheckInfraRuntimes(t *testing.T) {
	providers := provider.NewRegistry()
	providers.RegisterRuntime(dockerrt.New("docker", "/var/run/docker.sock"), true)
	argo, err := argocdrt.New("k8s", nil, argocdrt.Config{URL: "http://argocd", Repo: "p/d", RepoURL: "http://g/p/d.git"})
	if err != nil {
		t.Fatal(err)
	}
	providers.RegisterRuntime(argo, false)
	stack := &gitops.Stack{ID: "db", RTProvider: "docker",
		Infra: &catalogue.Infra{Kubernetes: "deploy/infra"},
		Files: []gitops.FileRule{{Path: "deploy/infra", When: gitops.When{"postgres": true}}}}
	envs := environments.List{{Name: "staging", Runtime: "docker"}, {Name: "production", Runtime: "k8s"}}
	req := workflows.CreateProjectRequest{Parameters: map[string]any{"postgres": true}}
	if err := checkInfraRuntimes(providers, envs, stack, req); err == nil || !strings.Contains(err.Error(), "staging tourne sur docker") {
		t.Errorf("staging sur Docker : %v", err)
	}
	stack.Environments = map[string]string{"staging": "k8s"}
	if err := checkInfraRuntimes(providers, envs, stack, req); err != nil {
		t.Errorf("tout sur Kubernetes : %v", err)
	}
	// Sans l'option, pas d'infra : Docker convient
	stack.Environments = nil
	req.Parameters["postgres"] = false
	if err := checkInfraRuntimes(providers, envs, stack, req); err != nil {
		t.Errorf("sans infra : %v", err)
	}
	// Sans environnements : le runtime du projet
	req.Parameters["postgres"] = true
	if err := checkInfraRuntimes(providers, nil, stack, req); err == nil {
		t.Error("runtime docker sans environnements accepté")
	}
}
