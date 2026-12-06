package provider

import "fmt"

// Directory : ce qu'une configuration déclare comme providers, sans les
// providers eux-mêmes. Le Registry en marche en est un ; la configuration
// lue hors ligne (symphony validate) aussi, d'après ses définitions.
type Directory interface {
	// Lookup : le provider id de la section kind (vide : celui par défaut)
	Lookup(kind, id string) (Info, error)
}

// Info : un provider tel que l'annuaire le connaît
type Info struct {
	Kind     string
	ID       string
	Type     string // type de la configuration (docker, prometheus…), s'il est connu
	Platform string // forge d'un SCM ou d'un CI (gitlab, github) ; vide sinon
	Default  bool
}

// CheckCompatible vérifie qu'un CI peut tourner sur les repos d'un SCM :
// GitLab CI sur GitLab, GitHub Actions sur GitHub
func CheckCompatible(scm, ci Info) error {
	if scm.Platform != ci.Platform {
		return fmt.Errorf("ci provider %s (%s) incompatible avec le scm provider %s (%s)",
			ci.ID, ci.Platform, scm.ID, scm.Platform)
	}
	return nil
}
