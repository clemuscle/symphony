package app

import (
	"github.com/clemuscle/symphony/internal/auth"
	"github.com/clemuscle/symphony/internal/catalogue"
	"github.com/clemuscle/symphony/internal/config"
	"github.com/clemuscle/symphony/internal/database"
	"github.com/clemuscle/symphony/internal/gitops"
	"github.com/clemuscle/symphony/internal/notify"
	"github.com/clemuscle/symphony/internal/provider"
	"github.com/clemuscle/symphony/internal/tasks"
)

// Deps : ce dont l'API et les tâches ont besoin, assemblé une fois au
// démarrage. Providers et Live changent de contenu au rechargement de la
// configuration : à relire à chaque appel, jamais à garder.
type Deps struct {
	Providers *provider.Registry
	Live      *Live
	DB        *database.DB
	Store     *catalogue.Store // fiches des projets
	Syncer    *gitops.Syncer
	Discovery *gitops.Discoverer
	Stacks    *gitops.StackLoader
	Runner    *tasks.Runner
	Notify    *notify.Dispatcher
	Security  *auth.Holder
	// ConfigStatus : la configuration en place et ses derniers rechargements
	ConfigStatus func() config.Status
}
