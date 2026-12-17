// Package loki : provider d'observabilité qui lit les journaux des services
// dans Loki (API HTTP /loki/api/v1/query_range). Par convention, les flux
// d'un service portent symphony_project et symphony_environment (labels de
// ses pods) ; la fiche d'un projet peut remplacer le sélecteur.
package loki

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/clemuscle/symphony/internal/provider"
	"github.com/clemuscle/symphony/internal/provider/observability"
)

type Provider struct {
	id     string
	client *observability.Client
}

// New : tenant (X-Scope-OrgID, Loki multi-tenant) est facultatif
func New(id, rawURL, token, tenant string) (*Provider, error) {
	header := http.Header{}
	if tenant != "" {
		header.Set("X-Scope-OrgID", tenant)
	}
	c, err := observability.NewClient(rawURL, token, header)
	if err != nil {
		return nil, err
	}
	return &Provider{id: id, client: c}, nil
}

func (p *Provider) ID() string   { return p.id }
func (p *Provider) Type() string { return "loki" }

func (p *Provider) Signals(provider.SignalQuery) (*provider.Signals, error) {
	return nil, provider.ErrUnsupported
}

// errorFilter : lignes d'erreur, en texte ou en JSON (niveau error, fatal…)
const errorFilter = `|~ "(?i)(error|exception|panic|fatal|traceback)"`

// Logs : les lignes du service, les plus récentes d'abord
func (p *Provider) Logs(q provider.LogQuery) ([]provider.LogLine, error) {
	selector := q.Selector
	if selector == "" {
		selector = observability.Selector(q.Service)
	}
	query := "{" + selector + "}"
	if q.Errors {
		query += " " + errorFilter
	}
	if q.Contains != "" {
		query += " |= " + strconv.Quote(q.Contains)
	}
	since, limit := q.Since, q.Limit
	if since <= 0 {
		since = time.Hour
	}
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	end := time.Now()
	body, err := p.client.Get("loki", "/loki/api/v1/query_range", url.Values{
		"query":     {query},
		"start":     {strconv.FormatInt(end.Add(-since).UnixNano(), 10)},
		"end":       {strconv.FormatInt(end.UnixNano(), 10)},
		"limit":     {strconv.Itoa(limit)},
		"direction": {"backward"},
	})
	if err != nil {
		return nil, fmt.Errorf("%w (requête %s)", err, query)
	}
	var r struct {
		Status string `json:"status"`
		Data   struct {
			Result []struct {
				Values [][2]string `json:"values"`
			} `json:"result"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &r); err != nil || r.Status != "success" {
		return nil, fmt.Errorf("loki : réponse illisible")
	}
	lines := []provider.LogLine{}
	for _, stream := range r.Data.Result {
		for _, v := range stream.Values {
			ns, err := strconv.ParseInt(v[0], 10, 64)
			if err != nil {
				continue
			}
			lines = append(lines, provider.LogLine{Time: time.Unix(0, ns).UTC(), Line: strings.TrimRight(v[1], "\n")})
		}
	}
	// Plusieurs flux (pods) : fusionnés, les plus récents d'abord
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].Time.After(lines[j].Time) })
	if len(lines) > limit {
		lines = lines[:limit]
	}
	return lines, nil
}

// Check : Loki est prêt (/ready)
func (p *Provider) Check() (string, error) {
	body, err := p.client.Get("loki", "/loki/api/v1/status/buildinfo", nil)
	if err != nil {
		return "", err
	}
	var r struct {
		Version string `json:"version"`
	}
	_ = json.Unmarshal(body, &r)
	return "Loki " + r.Version, nil
}
