// Package prometheus : provider d'observabilité qui lit les métriques des
// services dans Prometheus (API HTTP /api/v1/query). Par convention, un
// service expose http_requests_total{code} et http_request_duration_seconds
// (les stacks officielles le font), et ses séries portent symphony_project et
// symphony_environment ; la fiche d'un projet peut remplacer les requêtes.
package prometheus

import (
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/clemuscle/symphony/internal/provider"
	"github.com/clemuscle/symphony/internal/provider/observability"
)

type Provider struct {
	id     string
	client *observability.Client
	window string // fenêtre des SLO, durée PromQL (30d)
}

// New : url de Prometheus vu par Symphony, jeton Bearer facultatif, fenêtre
// des SLO (durée PromQL, défaut 30d)
func New(id, rawURL, token, window string) (*Provider, error) {
	c, err := observability.NewClient(rawURL, token, nil)
	if err != nil {
		return nil, err
	}
	if window == "" {
		window = "30d"
	}
	if !windowRe(window) {
		return nil, fmt.Errorf("slo_window %q invalide (durée PromQL : 7d, 30d, 12h…)", window)
	}
	return &Provider{id: id, client: c, window: window}, nil
}

func windowRe(w string) bool {
	if len(w) < 2 {
		return false
	}
	n, err := strconv.Atoi(w[:len(w)-1])
	return err == nil && n > 0 && strings.ContainsRune("smhdwy", rune(w[len(w)-1]))
}

func (p *Provider) ID() string   { return p.id }
func (p *Provider) Type() string { return "prometheus" }

func (p *Provider) Logs(provider.LogQuery) ([]provider.LogLine, error) {
	return nil, provider.ErrUnsupported
}

// Requêtes par convention ; {{selector}} est le sélecteur du service
const (
	upQuery           = `avg(up{{{selector}}})`
	requestRateQuery  = `sum(rate(http_requests_total{{{selector}}}[5m]))`
	errorRatioQuery   = `(sum(rate(http_requests_total{{{selector}},code=~"5.."}[5m])) or vector(0)) / sum(rate(http_requests_total{{{selector}}}[5m]))`
	latencyP99Query   = `histogram_quantile(0.99, sum by (le) (rate(http_request_duration_seconds_bucket{{{selector}}}[5m])))`
	availabilityQuery = `1 - (sum(increase(http_requests_total{{{selector}},code=~"5.."}[{{window}}])) or vector(0)) / sum(increase(http_requests_total{{{selector}}}[{{window}}]))`
)

// Signals : chaque mesure par une requête instantanée ; une série absente ou
// sans trafic (NaN) vaut nil, une erreur de Prometheus fait échouer l'ensemble
func (p *Provider) Signals(q provider.SignalQuery) (*provider.Signals, error) {
	selector := q.Selector
	if selector == "" {
		selector = observability.Selector(q.Service)
	}
	expand := func(query, fallback string) string {
		if query == "" {
			query = fallback
		}
		return strings.NewReplacer("{{selector}}", selector, "{{window}}", p.window).Replace(query)
	}
	s := &provider.Signals{Window: p.window, Query: selector, Requests: []provider.SeriesPoint{}}
	for _, m := range []struct {
		dst   **float64
		query string
	}{
		{&s.Up, expand("", upQuery)},
		{&s.RequestRate, expand(q.RequestRate, requestRateQuery)},
		{&s.ErrorRatio, expand(q.ErrorRatio, errorRatioQuery)},
		{&s.LatencyP99, expand(q.LatencyP99, latencyP99Query)},
		{&s.Availability, expand("", availabilityQuery)},
	} {
		v, err := p.instant(m.query)
		if err != nil {
			return nil, err
		}
		*m.dst = v
	}
	series, err := p.series(expand(q.RequestRate, requestRateQuery), time.Hour, time.Minute)
	if err != nil {
		return nil, err
	}
	s.Requests = series
	return s, nil
}

// apiResponse : réponse de l'API de Prometheus (vector ou matrix)
type apiResponse struct {
	Status string `json:"status"`
	Error  string `json:"error"`
	Data   struct {
		ResultType string `json:"resultType"`
		Result     []struct {
			Value  []any   `json:"value"`
			Values [][]any `json:"values"`
		} `json:"result"`
	} `json:"data"`
}

func (p *Provider) query(path string, params url.Values) (*apiResponse, error) {
	body, err := p.client.Get("prometheus", path, params)
	if err != nil {
		return nil, err
	}
	var r apiResponse
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("prometheus : réponse illisible")
	}
	if r.Status != "success" {
		return nil, fmt.Errorf("prometheus : %s", r.Error)
	}
	return &r, nil
}

// instant : la valeur d'une requête qui rend un seul échantillon
func (p *Provider) instant(q string) (*float64, error) {
	r, err := p.query("/api/v1/query", url.Values{"query": {q}})
	if err != nil {
		return nil, fmt.Errorf("%w (requête %s)", err, q)
	}
	if len(r.Data.Result) == 0 || len(r.Data.Result[0].Value) != 2 {
		return nil, nil
	}
	return sample(r.Data.Result[0].Value[1]), nil
}

// series : une requête sur la durée d (pas step), première série seulement
func (p *Provider) series(q string, d, step time.Duration) ([]provider.SeriesPoint, error) {
	end := time.Now()
	r, err := p.query("/api/v1/query_range", url.Values{
		"query": {q},
		"start": {strconv.FormatInt(end.Add(-d).Unix(), 10)},
		"end":   {strconv.FormatInt(end.Unix(), 10)},
		"step":  {strconv.Itoa(int(step.Seconds()))},
	})
	if err != nil {
		return nil, fmt.Errorf("%w (requête %s)", err, q)
	}
	points := []provider.SeriesPoint{}
	if len(r.Data.Result) == 0 {
		return points, nil
	}
	for _, v := range r.Data.Result[0].Values {
		if len(v) != 2 {
			continue
		}
		t, ok := v[0].(float64)
		val := sample(v[1])
		if !ok || val == nil {
			continue
		}
		points = append(points, provider.SeriesPoint{Time: time.Unix(int64(t), 0).UTC(), Value: *val})
	}
	return points, nil
}

// sample : un échantillon de Prometheus (une chaîne), nil s'il n'est pas un
// nombre fini (NaN : pas de trafic)
func sample(v any) *float64 {
	s, ok := v.(string)
	if !ok {
		return nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return nil
	}
	return &f
}

// Check : Prometheus répond à son API (buildinfo)
func (p *Provider) Check() (string, error) {
	body, err := p.client.Get("prometheus", "/api/v1/status/buildinfo", nil)
	if err != nil {
		return "", err
	}
	var r struct {
		Data struct {
			Version string `json:"version"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &r)
	return "Prometheus " + r.Data.Version, nil
}
