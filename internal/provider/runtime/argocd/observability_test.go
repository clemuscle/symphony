package argocd

import (
	"strings"
	"testing"
)

// Les pods portent projet et environnement (Prometheus et Loki les en
// tirent), et les annotations de scrape quand l'appli expose des métriques :
// manifests générés, chart Helm et base Kustomize de la stack
func TestPodLabelsAndScrape(t *testing.T) {
	s := service{Name: "api-staging", Image: "img", Tag: "1", Port: 8080, Project: "api", Environment: "staging", MetricsPath: "/metrics"}

	files, err := s.files()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`symphony/project: "api"`, `symphony/environment: "staging"`,
		`prometheus.io/scrape: "true"`, `prometheus.io/port: "8080"`, `prometheus.io/path: "/metrics"`} {
		if !strings.Contains(files[deploymentFile], want) {
			t.Errorf("deployment.yaml sans %s :\n%s", want, files[deploymentFile])
		}
	}

	helm, err := s.helmFiles(map[string]string{"Chart.yaml": "name: app"})
	if err != nil {
		t.Fatal(err)
	}
	v, _ := parseHelmValues(helm[helmValuesFile])
	if v.PodLabels[projectLabel] != "api" || v.PodLabels[envLabel] != "staging" || v.PodAnnotations["prometheus.io/path"] != "/metrics" {
		t.Errorf("values.yaml : %+v", v)
	}

	kust, err := s.kustomizeFiles(map[string]string{kustomizationFile: "resources: []"})
	if err != nil {
		t.Fatal(err)
	}
	k, _ := parseKustomization(kust[kustomizationFile])
	if len(k.Labels) != 2 || !k.Labels[1].IncludeTemplates || k.Labels[1].IncludeSelectors || k.Labels[1].Pairs[projectLabel] != "api" ||
		len(k.Patches) != 1 || !strings.Contains(k.Patches[0].Patch, "prometheus.io/scrape") {
		t.Errorf("kustomization : %+v", k)
	}

	// Sans métriques : labels, pas de scrape
	s.MetricsPath, s.Environment = "", ""
	files, _ = s.files()
	if strings.Contains(files[deploymentFile], "prometheus.io") || strings.Contains(files[deploymentFile], envLabel) ||
		!strings.Contains(files[deploymentFile], projectLabel) {
		t.Errorf("sans métriques ni environnement :\n%s", files[deploymentFile])
	}
	kust, _ = s.kustomizeFiles(map[string]string{kustomizationFile: "resources: []"})
	if k, _ := parseKustomization(kust[kustomizationFile]); len(k.Patches) != 0 {
		t.Errorf("patch de scrape sans métriques : %+v", k.Patches)
	}
}
