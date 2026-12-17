package handlers

import (
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/clemuscle/symphony/internal/app"
	"github.com/clemuscle/symphony/internal/database"
	"github.com/clemuscle/symphony/internal/gitops"
	"github.com/clemuscle/symphony/internal/provider"
	"github.com/clemuscle/symphony/internal/provider/instrumented"
)

func ListStacks(d *app.Deps) http.HandlerFunc {
	stacks := d.Stacks
	return func(w http.ResponseWriter, r *http.Request) {
		list := stacks.GetStacks()
		if list == nil {
			list = []gitops.Stack{}
		}
		respond(w, http.StatusOK, list)
	}
}

func ListProviders(d *app.Deps) http.HandlerFunc {
	providers := d.Providers
	return func(w http.ResponseWriter, r *http.Request) {
		list := map[string][]providerInfo{}
		for _, kind := range provider.Kinds {
			list[kind] = []providerInfo{}
		}
		for _, e := range providers.Entries() {
			list[e.Kind] = append(list[e.Kind], providerInfo{ID: e.ID, Type: e.Type, Platform: e.Platform, Default: e.Default})
		}
		respond(w, http.StatusOK, list)
	}
}

// providerInfo : un provider en place, pour l'interface
type providerInfo struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Platform string `json:"platform,omitempty"` // forge d'un SCM, d'un CI ou d'un registry
	Default  bool   `json:"default"`
}

// ListIdentityGroups : groupes de l'annuaire du provider identity par défaut
// (équipes proposées comme owner d'un projet). supported vaut false si le
// provider n'a pas d'annuaire, ou s'il n'y a pas de provider identity.
// Les groupes qui donnent un rôle (auth.roles) ne sont pas des équipes : ils
// sont retirés.
func ListIdentityGroups(d *app.Deps) http.HandlerFunc {
	providers, security := d.Providers, d.Security
	return func(w http.ResponseWriter, r *http.Request) {
		idp, err := providers.Identity(r.URL.Query().Get("provider"))
		if err != nil {
			respond(w, http.StatusOK, map[string]any{"supported": false, "groups": []provider.Group{}})
			return
		}
		groups, err := idp.ListGroups()
		if errors.Is(err, provider.ErrUnsupported) {
			respond(w, http.StatusOK, map[string]any{"provider": idp.ID(), "supported": false, "groups": []provider.Group{}})
			return
		}
		if err != nil {
			providerError(w, r, "annuaire "+idp.ID(), err)
			return
		}
		teams := make([]provider.Group, 0, len(groups))
		for _, g := range groups {
			if !security.IsRoleGroup(g.Name) {
				teams = append(teams, g)
			}
		}
		respond(w, http.StatusOK, map[string]any{"provider": idp.ID(), "supported": true, "groups": teams})
	}
}

// ForceSync recharge le catalogue et les stacks depuis Git, et relance la
// découverte des services existants
func ForceSync(d *app.Deps) http.HandlerFunc {
	syncer, discovery, stacks, db := d.Syncer, d.Discovery, d.Stacks, d.DB
	return func(w http.ResponseWriter, r *http.Request) {
		audit(db, r, "force_sync", "catalogue+stacks+discovery", nil)
		// Fiches et stacks relues avant de répondre : l'interface relit
		// ensuite des listes à jour. La découverte (plus longue) suit seule.
		discovery.Wake()
		var wg sync.WaitGroup
		wg.Go(syncer.ForceSync)
		wg.Go(stacks.Reload)
		wg.Wait()
		respond(w, http.StatusOK, map[string]string{"status": "catalogue et stacks relus ; découverte lancée"})
	}
}

func ListAudit(d *app.Deps) http.HandlerFunc {
	db := d.DB
	return func(w http.ResponseWriter, r *http.Request) {
		entries, err := db.ListAudit(50)
		if err != nil {
			internalError(w, r, err)
			return
		}
		if entries == nil {
			entries = []database.AuditEntry{}
		}
		respond(w, http.StatusOK, entries)
	}
}

// AdminStatus : ce que l'admin plateforme doit savoir sans lire les logs :
// configuration en place et dernier refus, providers et leur dernier appel,
// stacks chargées et refusées, fiches catalogue en erreur, dernier scan de la
// découverte
func AdminStatus(d *app.Deps) http.HandlerFunc {
	providers, configStatus, stacks, syncer, discovery := d.Providers, d.ConfigStatus, d.Stacks, d.Syncer, d.Discovery
	return func(w http.ResponseWriter, r *http.Request) {
		cfg := configStatus()
		entries := providers.Entries()
		list := make([]providerStatus, 0, len(entries))
		for _, e := range entries {
			ps := providerStatus{Kind: e.Kind, ID: e.ID, Type: e.Type, Default: e.Default}
			if probed, ok := e.Provider.(interface{ Last() *instrumented.LastCall }); ok {
				ps.LastCall = probed.Last()
			}
			list = append(list, ps)
		}
		loaded := []string{}
		for _, s := range stacks.GetStacks() {
			loaded = append(loaded, s.ID)
		}
		respond(w, http.StatusOK, map[string]any{
			"config":    cfg,
			"providers": list,
			"stacks":    stacksStatus{StackReport: stacks.Report(), Loaded: loaded},
			"catalogue": syncer.Report(),
			"discovery": discovery.Report(),
		})
	}
}

type providerStatus struct {
	Kind     string                 `json:"kind"`
	ID       string                 `json:"id"`
	Type     string                 `json:"type"`
	Default  bool                   `json:"default"`
	LastCall *instrumented.LastCall `json:"last_call"`
}

type stacksStatus struct {
	gitops.StackReport
	Loaded []string `json:"loaded"`
}

// providerCheck : résultat de la vérification d'un provider
type providerCheck struct {
	Kind       string `json:"kind"`
	ID         string `json:"id"`
	OK         bool   `json:"ok"`
	Detail     string `json:"detail,omitempty"`
	Error      string `json:"error,omitempty"`
	DurationMS int64  `json:"duration_ms"`
}

// checkTimeout : au-delà, un provider qui ne répond pas est signalé sans
// attendre la fin de son appel
var checkTimeout = 20 * time.Second

// CheckProviders vérifie chaque provider en place, en parallèle : il répond
// et accepte ses identifiants. Rien n'est modifié chez les providers.
func CheckProviders(d *app.Deps) http.HandlerFunc {
	providers := d.Providers
	return func(w http.ResponseWriter, r *http.Request) {
		entries := providers.Entries()
		results := make([]providerCheck, len(entries))
		var wg sync.WaitGroup
		for i, e := range entries {
			wg.Add(1)
			go func() {
				defer wg.Done()
				results[i] = check(e)
			}()
		}
		wg.Wait()
		respond(w, http.StatusOK, results)
	}
}

func check(e provider.Entry) providerCheck {
	res := providerCheck{Kind: e.Kind, ID: e.ID}
	type outcome struct {
		detail string
		err    error
	}
	done := make(chan outcome, 1)
	start := time.Now()
	go func() {
		detail, err := e.Provider.Check()
		done <- outcome{detail, err}
	}()
	select {
	case o := <-done:
		res.OK, res.Detail = o.err == nil, o.detail
		if o.err != nil {
			res.Error = o.err.Error()
		}
	case <-time.After(checkTimeout):
		res.Error = "pas de réponse après " + checkTimeout.String()
	}
	res.DurationMS = time.Since(start).Milliseconds()
	return res
}
