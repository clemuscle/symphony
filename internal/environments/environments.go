// Package environments : les environnements de déploiement (staging,
// production…) déclarés par l'équipe plateforme dans la configuration, dans
// l'ordre de promotion. Un environnement protégé ne reçoit que des promotions :
// une image déjà déployée et saine dans l'environnement précédent. Un
// environnement avec approbation (approval: lead) fait attendre le déploiement
// demandé par un developer jusqu'à l'accord d'un lead de l'équipe du projet.
package environments

import (
	"errors"
	"fmt"
	"regexp"
)

type Environment struct {
	Name      string `yaml:"name" json:"name"`
	Runtime   string `yaml:"runtime" json:"runtime"` // runtime par défaut ; une stack peut le changer
	Protected bool   `yaml:"protected" json:"protected"`
	// Approval : "lead" (un lead de l'équipe ou un admin approuve chaque
	// déploiement demandé par un developer), "none" ou vide : aucune
	Approval string `yaml:"approval" json:"approval"`
}

// ApprovalLead : les déploiements attendent l'accord d'un lead
const ApprovalLead = "lead"

// NeedsApproval : un déploiement dans e attend un accord
func (e Environment) NeedsApproval() bool { return e.Approval == ApprovalLead }

// nameRe : court et DNS, le nom finit dans celui des déploiements (<projet>-<env>)
var nameRe = regexp.MustCompile(`^[a-z][a-z0-9-]{0,19}$`)

// Validate vérifie une liste d'environnements : noms DNS uniques, runtime
// existant (runtimeExists), et un premier environnement non protégé (une
// promotion part toujours de l'environnement précédent)
func Validate(envs []Environment, runtimeExists func(string) bool) error {
	var errs []error
	seen := map[string]bool{}
	for i, e := range envs {
		where := fmt.Sprintf("environments[%d]", i)
		if e.Name != "" {
			where = "environments " + e.Name
		}
		if !nameRe.MatchString(e.Name) {
			errs = append(errs, fmt.Errorf("%s : nom invalide (minuscules, chiffres, tirets, 20 caractères max.)", where))
		}
		if seen[e.Name] {
			errs = append(errs, fmt.Errorf("%s : nom en double", where))
		}
		seen[e.Name] = true
		if !runtimeExists(e.Runtime) {
			errs = append(errs, fmt.Errorf("%s : runtime %q inconnu", where, e.Runtime))
		}
		if e.Approval != "" && e.Approval != "none" && e.Approval != ApprovalLead {
			errs = append(errs, fmt.Errorf("%s : approval %q inconnu (lead, none)", where, e.Approval))
		}
		if i == 0 && e.Protected {
			errs = append(errs, fmt.Errorf("%s : le premier environnement ne peut pas être protégé (rien à promouvoir)", where))
		}
	}
	return errors.Join(errs...)
}

// List : les environnements, dans l'ordre de promotion (vide : aucun
// environnement, un déploiement par projet)
type List []Environment

// Find : l'environnement name et sa position
func (l List) Find(name string) (Environment, int, bool) {
	for i, e := range l {
		if e.Name == name {
			return e, i, true
		}
	}
	return Environment{}, -1, false
}

// Previous : l'environnement d'où l'on promeut vers name
func (l List) Previous(name string) (Environment, bool) {
	_, i, ok := l.Find(name)
	if !ok || i == 0 {
		return Environment{}, false
	}
	return l[i-1], true
}

// Names : les noms, pour les messages d'erreur
func (l List) Names() []string {
	names := make([]string, len(l))
	for i, e := range l {
		names[i] = e.Name
	}
	return names
}
