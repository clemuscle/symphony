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

// Selector : le sélecteur par convention du service s, sans accolades,
// commun à PromQL et LogQL
func Selector(s provider.Service) string {
	pairs := map[string]string{provider.SeriesProjectLabel: s.Project}
	if env := s.Environment; env != "" {
		pairs[provider.SeriesEnvLabel] = env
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
	base   string
	header http.Header // Authorization (jeton, facultatif) et en-têtes propres au service
	http   *http.Client
}

// NewClient : token (Bearer) est facultatif ; header : en-têtes ajoutés à
// chaque requête (tenant Loki…), nil sinon
func NewClient(raw, token string, header http.Header) (*Client, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("url %q : URL http(s) attendue", raw)
	}
	h := header.Clone()
	if h == nil {
		h = http.Header{}
	}
	if token != "" {
		h.Set("Authorization", "Bearer "+token)
	}
	return &Client{base: strings.TrimRight(raw, "/"), header: h, http: &http.Client{Timeout: 15 * time.Second}}, nil
}

// Get : GET path?params ; une réponse hors 2xx est une erreur lisible
func (c *Client) Get(service, path string, params url.Values) ([]byte, error) {
	req, err := http.NewRequest("GET", c.base+path+"?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header = c.header.Clone()
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s %s injoignable : %w", service, c.base, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("%s %s : lecture : %w", service, c.base, err)
	}
	if err := provider.CheckStatus(service+" "+c.base, resp.StatusCode, body); err != nil {
		return nil, err
	}
	return body, nil
}
