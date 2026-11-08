package provider

import (
	"fmt"
	"regexp"
)

// Un projet, un déploiement, une stack ou un objet de l'infra finit dans un
// nom Kubernetes, d'image ou d'hôte : un label DNS (RFC 1123)
const MaxNameLen = 63

var dnsLabel = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)

// CheckName : name est un label DNS ; what nomme la chose dans l'erreur
func CheckName(what, name string) error {
	if len(name) > MaxNameLen || !dnsLabel.MatchString(name) {
		return fmt.Errorf("%s %q invalide : minuscules, chiffres et tirets, %d caractères max.", what, name, MaxNameLen)
	}
	return nil
}

// DeploymentName : nom du déploiement d'un projet dans un environnement
// (<projet>-<environnement>), le projet seul sans environnement
func DeploymentName(project, environment string) string {
	if environment == "" {
		return project
	}
	return project + "-" + environment
}

// DefaultPort : port de l'appli quand ni la demande ni la fiche n'en donnent
const DefaultPort = 8080

// Labels qui rattachent un déploiement à son projet et à son environnement,
// dans la syntaxe de chaque outil. Prometheus et Loki renomment les labels
// des pods Kubernetes (symphony/project → symphony_project) : leurs séries
// et leurs flux portent les noms Series*.
// DefaultBranch : branche des repos que Symphony crée ou lit sans en savoir
// plus (projet, configuration, stacks)
const DefaultBranch = "main"

const (
	DockerManagedLabel = "symphony" // "true" sur tout conteneur créé par Symphony
	DockerProjectLabel = "symphony.project"
	DockerEnvLabel     = "symphony.environment"
	KubeProjectLabel   = "symphony/project"
	KubeEnvLabel       = "symphony/environment"
	SeriesProjectLabel = "symphony_project"
	SeriesEnvLabel     = "symphony_environment"
)
