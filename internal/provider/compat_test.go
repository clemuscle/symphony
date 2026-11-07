package provider_test

import (
	"testing"

	"github.com/clemuscle/symphony/internal/provider"
	githubci "github.com/clemuscle/symphony/internal/provider/ci/githubactions"
	gitlabci "github.com/clemuscle/symphony/internal/provider/ci/gitlabci"
	githubscm "github.com/clemuscle/symphony/internal/provider/scm/github"
	gitlabscm "github.com/clemuscle/symphony/internal/provider/scm/gitlab"
)

// Un CI tourne sur les repos de sa forge : l'annuaire du registry dit la
// plateforme des providers réels
func TestCheckCompatible(t *testing.T) {
	reg := provider.NewRegistry()
	reg.RegisterSCM(gitlabscm.New("gitlab-local", "http://gitlab.local", ""), true)
	reg.RegisterSCM(githubscm.New("github", "", ""), false)
	reg.RegisterCI(gitlabci.New("gitlab-ci", "http://gitlab.local", ""), true)
	reg.RegisterCI(githubci.New("github-actions", ""), false)

	for _, c := range []struct {
		scm, ci string
		want    bool
	}{
		{"gitlab-local", "gitlab-ci", true},
		{"github", "github-actions", true},
		{"github", "gitlab-ci", false},
		{"gitlab-local", "github-actions", false},
	} {
		scm, err := reg.Lookup(provider.KindSCM, c.scm)
		if err != nil {
			t.Fatal(err)
		}
		ci, err := reg.Lookup(provider.KindCI, c.ci)
		if err != nil {
			t.Fatal(err)
		}
		if err := provider.CheckCompatible(scm, ci); (err == nil) != c.want {
			t.Errorf("%s + %s : err = %v, compatible attendu = %v", c.scm, c.ci, err, c.want)
		}
	}
	if def, err := reg.Lookup(provider.KindSCM, ""); err != nil || def.ID != "gitlab-local" || !def.Default {
		t.Errorf("SCM par défaut : %+v, %v", def, err)
	}
}
