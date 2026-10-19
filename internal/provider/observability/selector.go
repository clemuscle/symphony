// Package observability : ce que partagent les providers d'observabilité
// (Prometheus, Loki) : le sélecteur des séries d'un service et l'appel HTTP.
package observability

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/clemuscle/symphony/internal/provider"
)

// Labels des séries et des flux d'un service : ceux des pods (symphony/project,
// symphony/environment), tels que Prometheus et Loki les nomment
const (
	ProjectLabel     = "symphony_project"
	EnvironmentLabel = "symphony_environment"
)

// Selector : le sélecteur par convention d'un service (labels project et
// environment de la requête), sans accolades, commun à PromQL et LogQL
func Selector(labels map[string]string) string {
	pairs := map[string]string{ProjectLabel: labels["project"]}
	if env := labels["environment"]; env != "" {
		pairs[EnvironmentLabel] = env
	}
	keys := make([]string, 0, len(pairs))
	for k := range pairs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = fmt.Sprintf("%s=%q", k, pairs[k])
	}
	return strings.Join(parts, ",")
}

// Client : appels HTTP authentifiés à un Prometheus ou un Loki
type Client struct {
	Base  string
	Token string // Bearer, facultatif
	HTTP  *http.Client
}

func NewClient(raw, token string) (*Client, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("url %q : URL http(s) attendue", raw)
	}
	return &Client{Base: strings.TrimRight(raw, "/"), Token: token, HTTP: &http.Client{Timeout: 15 * time.Second}}, nil
}

// Get : GET path?params ; une réponse hors 2xx est une erreur lisible
func (c *Client) Get(service, path string, params url.Values) ([]byte, error) {
	req, err := http.NewRequest("GET", c.Base+path+"?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s %s injoignable : %w", service, c.Base, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err := provider.CheckStatus(service+" "+c.Base, resp.StatusCode, body); err != nil {
		return nil, err
	}
	return body, nil
}
