package argocd

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"text/template"

	"gopkg.in/yaml.v3"
)

// Fichiers d'un service dans le repo de déploiement (<path>/<nom>/). Argo CD
// les lit comme une application Kustomize : kustomization.yaml porte ce qui
// change d'un déploiement à l'autre (tag de l'image, réplicas, redémarrage),
// les autres fichiers décrivent le service.
const (
	kustomizationFile = "kustomization.yaml"
	deploymentFile    = "deployment.yaml"
	serviceFile       = "service.yaml"
	ingressFile       = "ingress.yaml"
	secretFile        = "externalsecret.yaml"
)

// restartAnnotation : changer sa valeur relance les pods (nouveau ReplicaSet)
const restartAnnotation = "symphony/restarted-at"

// nameRe : nom DNS (RFC 1123), exigé par Kubernetes pour les objets et par
// Argo CD pour les Applications
var nameRe = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)

func validName(name string) error {
	if len(name) > 63 || !nameRe.MatchString(name) {
		return fmt.Errorf("nom %q invalide pour Kubernetes (minuscules, chiffres, tirets, 63 caractères max.)", name)
	}
	return nil
}

// service : ce que Symphony déploie, rendu en manifests
type service struct {
	Name         string
	Image        string // sans tag : le tag est dans kustomization.yaml
	Tag          string
	Port         int
	Env          []envVar
	IngressHost  string // vide : pas d'Ingress
	IngressClass string // vide : classe par défaut du cluster
	// Variables secrètes : lues dans le coffre par External Secrets Operator
	// (ClusterSecretStore SecretStore) dans le Secret <nom>-env ; seules les
	// références vont dans Git
	Secrets     []secretVar
	SecretStore string
	// InfraEnv : variables lues dans les secrets créés par l'infra ;
	// HasInfra : le dossier infra/ est une ressource du service
	InfraEnv []infraVar
	HasInfra bool
	// Projet et environnement : labels des pods (métriques et logs leur
	// sont rattachés) ; MetricsPath : métriques à scruter, vide sans
	Project     string
	Environment string
	MetricsPath string
}

// PodLabels : labels des pods du service, repris par Prometheus et Loki
// (symphony_project, symphony_environment)
func (s service) PodLabels() map[string]string {
	labels := map[string]string{projectLabel: s.Project}
	if s.Environment != "" {
		labels[envLabel] = s.Environment
	}
	return labels
}

// ScrapeAnnotations : annotations des pods que suit la configuration usuelle
// de Prometheus (job kubernetes-pods), vides sans métriques
func (s service) ScrapeAnnotations() map[string]string {
	if s.MetricsPath == "" {
		return nil
	}
	return map[string]string{
		"prometheus.io/scrape": "true",
		"prometheus.io/port":   strconv.Itoa(s.Port),
		"prometheus.io/path":   s.MetricsPath,
	}
}

type envVar struct{ Name, Value string }

// secretVar : variable Name = clé Key du secret Path du coffre
type secretVar struct{ Name, Path, Key string }

func sortedEnv(vars map[string]string) []envVar {
	env := make([]envVar, 0, len(vars))
	for k, v := range vars {
		env = append(env, envVar{k, v})
	}
	sort.Slice(env, func(i, j int) bool { return env[i].Name < env[j].Name })
	return env
}

// kustomization : format de kustomization.yaml, relu par Stop et Restart.
// Les champs facultatifs servent à la base Kustomize d'une stack (préfixe,
// labels, variables de l'appli) : ils doivent survivre à une relecture.
type kustomization struct {
	APIVersion         string             `yaml:"apiVersion"`
	Kind               string             `yaml:"kind"`
	NamePrefix         string             `yaml:"namePrefix,omitempty"`
	Resources          []string           `yaml:"resources"`
	Labels             []kustomizeLabels  `yaml:"labels,omitempty"`
	CommonAnnotations  map[string]string  `yaml:"commonAnnotations,omitempty"`
	Images             []kustomizeImage   `yaml:"images,omitempty"`
	Replicas           []kustomizeCount   `yaml:"replicas,omitempty"`
	ConfigMapGenerator []kustomizeConfMap `yaml:"configMapGenerator,omitempty"`
	Patches            []kustomizePatch   `yaml:"patches,omitempty"`
}

type kustomizeImage struct {
	Name    string `yaml:"name"`
	NewName string `yaml:"newName,omitempty"`
	NewTag  string `yaml:"newTag"`
}

type kustomizeLabels struct {
	Pairs            map[string]string `yaml:"pairs"`
	IncludeSelectors bool              `yaml:"includeSelectors"`
	IncludeTemplates bool              `yaml:"includeTemplates,omitempty"`
}

type kustomizeConfMap struct {
	Name     string   `yaml:"name"`
	Literals []string `yaml:"literals"`
}

type kustomizePatch struct {
	Target struct {
		Kind string `yaml:"kind"`
		Name string `yaml:"name,omitempty"`
	} `yaml:"target"`
	Patch string `yaml:"patch"`
}

type kustomizeCount struct {
	Name  string `yaml:"name"`
	Count int    `yaml:"count"`
}

const kustomizationHeader = "# Généré par Symphony : tag de l'image, réplicas et redémarrages du service\n"

func (k kustomization) render() (string, error) {
	var b strings.Builder
	b.WriteString(kustomizationHeader)
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2) // comme les autres manifests (yaml.v3 indente de 4 par défaut)
	if err := enc.Encode(k); err != nil {
		return "", err
	}
	if err := enc.Close(); err != nil {
		return "", err
	}
	return b.String(), nil
}

func parseKustomization(content string) (kustomization, error) {
	var k kustomization
	if err := yaml.Unmarshal([]byte(content), &k); err != nil {
		return k, fmt.Errorf("%s: %w", kustomizationFile, err)
	}
	if len(k.Replicas) != 1 {
		return k, fmt.Errorf("%s: un seul bloc replicas attendu", kustomizationFile)
	}
	return k, nil
}

// files rend les manifests du service, chemins relatifs à son dossier
func (s service) files() (map[string]string, error) {
	files := make(map[string]string, 4)
	resources := []string{deploymentFile, serviceFile}
	if s.HasInfra {
		resources = append(resources, infraDir)
	}
	for file, tmpl := range map[string]*template.Template{deploymentFile: deploymentTmpl, serviceFile: serviceTmpl} {
		var b strings.Builder
		if err := tmpl.Execute(&b, s); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		files[file] = b.String()
	}
	if s.IngressHost != "" {
		var b strings.Builder
		if err := ingressTmpl.Execute(&b, s); err != nil {
			return nil, fmt.Errorf("%s: %w", ingressFile, err)
		}
		files[ingressFile] = b.String()
		resources = append(resources, ingressFile)
	}
	if len(s.Secrets) > 0 {
		var b strings.Builder
		if err := secretTmpl.Execute(&b, s); err != nil {
			return nil, fmt.Errorf("%s: %w", secretFile, err)
		}
		files[secretFile] = b.String()
		resources = append(resources, secretFile)
	}

	k, err := kustomization{
		APIVersion: "kustomize.config.k8s.io/v1beta1",
		Kind:       "Kustomization",
		Resources:  resources,
		Images:     []kustomizeImage{{Name: s.Image, NewTag: s.Tag}},
		Replicas:   []kustomizeCount{{Name: s.Name, Count: 1}},
	}.render()
	if err != nil {
		return nil, err
	}
	files[kustomizationFile] = k
	return files, nil
}

// q met une valeur entre guillemets : une chaîne JSON est une chaîne YAML
// valide, quel que soit son contenu (« : », « # », retours à la ligne…)
func q(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

var funcs = template.FuncMap{"q": q}

var deploymentTmpl = template.Must(template.New(deploymentFile).Funcs(funcs).Parse(`# Généré par Symphony
apiVersion: apps/v1
kind: Deployment
metadata:
  name: {{.Name}}
  labels:
    app.kubernetes.io/name: {{.Name}}
    app.kubernetes.io/managed-by: symphony
spec:
  replicas: 1
  selector:
    matchLabels:
      app.kubernetes.io/name: {{.Name}}
  template:
    metadata:
      labels:
        app.kubernetes.io/name: {{.Name}}
{{- range $k, $v := .PodLabels}}
        {{$k}}: {{q $v}}
{{- end}}
{{- with .ScrapeAnnotations}}
      annotations:
{{- range $k, $v := .}}
        {{$k}}: {{q $v}}
{{- end}}
{{- end}}
    spec:
      containers:
        - name: app
          image: {{q .Image}}
          ports:
            - name: http
              containerPort: {{.Port}}
{{- if or .Env .Secrets .InfraEnv}}
          env:
{{- range .Env}}
            - name: {{q .Name}}
              value: {{q .Value}}
{{- end}}
{{- range .Secrets}}
            - name: {{q .Name}}
              valueFrom:
                secretKeyRef:
                  name: {{$.Name}}-env
                  key: {{q .Name}}
{{- end}}
{{- range .InfraEnv}}
            - name: {{q .Name}}
              valueFrom:
                secretKeyRef:
                  name: {{q .Secret}}
                  key: {{q .Key}}
{{- end}}
{{- end}}
          readinessProbe:
            tcpSocket:
              port: http
          resources:
            requests:
              cpu: 10m
              memory: 32Mi
`))

var serviceTmpl = template.Must(template.New(serviceFile).Funcs(funcs).Parse(`# Généré par Symphony
apiVersion: v1
kind: Service
metadata:
  name: {{.Name}}
  labels:
    app.kubernetes.io/name: {{.Name}}
    app.kubernetes.io/managed-by: symphony
spec:
  selector:
    app.kubernetes.io/name: {{.Name}}
  ports:
    - name: http
      port: 80
      targetPort: http
`))

var ingressTmpl = template.Must(template.New(ingressFile).Funcs(funcs).Parse(`# Généré par Symphony
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: {{.Name}}
  labels:
    app.kubernetes.io/name: {{.Name}}
    app.kubernetes.io/managed-by: symphony
spec:
{{- if .IngressClass}}
  ingressClassName: {{q .IngressClass}}
{{- end}}
  rules:
    - host: {{q .IngressHost}}
      http:
        paths:
          - path: /
            pathType: Prefix
            backend:
              service:
                name: {{.Name}}
                port:
                  name: http
`))

// secretTmpl : ExternalSecret (External Secrets Operator) qui crée le Secret
// <nom>-env à partir du coffre ; aucune valeur dans Git
var secretTmpl = template.Must(template.New(secretFile).Funcs(funcs).Parse(`# Généré par Symphony : références des secrets, lus dans le coffre par
# External Secrets Operator (aucune valeur dans Git)
apiVersion: external-secrets.io/v1
kind: ExternalSecret
metadata:
  name: {{.Name}}-env
  labels:
    app.kubernetes.io/name: {{.Name}}
    app.kubernetes.io/managed-by: symphony
spec:
  refreshInterval: 1m
  secretStoreRef:
    kind: ClusterSecretStore
    name: {{q .SecretStore}}
  target:
    name: {{.Name}}-env
  data:
{{- range .Secrets}}
    - secretKey: {{q .Name}}
      remoteRef:
        key: {{q .Path}}
{{- if .Key}}
        property: {{q .Key}}
{{- end}}
{{- end}}
`))
