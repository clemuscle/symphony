// Package forge : le client de l'API REST d'une forge (GitLab, GitHub),
// partagé par ses providers SCM, CI et registry : authentification, en-têtes,
// limite de corps, erreurs lisibles, pagination et utilisateur du jeton.
package forge

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/clemuscle/symphony/internal/provider"
)

// maxBody : taille maximale d'une réponse lue
const maxBody = 8 << 20

// perPage : taille des pages des listes (maximum des deux forges)
const perPage = 100

type Client struct {
	name      string // « gitlab https://… » : préfixe des erreurs
	base      string // racine de l'API
	header    func(*http.Request)
	http      *http.Client
	userField string // champ du nom de l'utilisateur dans GET /user
}

// GitLab : l'API v4 d'une instance GitLab, avec un jeton personnel ou de groupe
func GitLab(baseURL, token string) *Client {
	baseURL = strings.TrimRight(baseURL, "/")
	return &Client{
		name:   "gitlab " + baseURL,
		base:   baseURL + "/api/v4",
		header: func(r *http.Request) { r.Header.Set("PRIVATE-TOKEN", token) },
		http: &http.Client{
			Timeout: 15 * time.Second,
			// L'API redirige l'ancien chemin d'un projet renommé (ou planifié
			// pour suppression) vers son external_url, qui peut être injoignable
			// d'ici (localhost vu d'un conteneur) : la redirection est rendue telle quelle
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		userField: "username",
	}
}

// GitHubAPI : l'API publique de GitHub
const GitHubAPI = "https://api.github.com"

// GitHub : l'API REST de GitHub (apiURL : GitHubAPI, ou GitHub Enterprise)
func GitHub(apiURL, token string) *Client {
	return &Client{
		name: "github",
		base: strings.TrimRight(apiURL, "/"),
		header: func(r *http.Request) {
			r.Header.Set("Authorization", "Bearer "+token)
			r.Header.Set("Accept", "application/vnd.github+json")
			r.Header.Set("X-GitHub-Api-Version", "2022-11-28")
		},
		http:      &http.Client{Timeout: 15 * time.Second},
		userField: "login",
	}
}

// Do : un appel ; body (encodé en JSON) peut être nil. L'erreur ne couvre que
// l'appel lui-même : le statut est à lire par l'appelant.
func (c *Client) Do(method, path string, body any) ([]byte, int, error) {
	var buf io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, 0, fmt.Errorf("%s %s %s : corps : %w", c.name, method, path, err)
		}
		buf = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.base+path, buf)
	if err != nil {
		return nil, 0, err
	}
	c.header(req)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("%s %s %s : %w", c.name, method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("%s %s %s : lecture : %w", c.name, method, path, err)
	}
	return data, resp.StatusCode, nil
}

// Error : l'erreur d'une réponse inattendue, lisible (jeton refusé, droits,
// corps tronqué) ; what dit ce qui était demandé
func (c *Client) Error(what string, status int, body []byte) error {
	return provider.CheckStatus(c.name+" : "+what, status, body)
}

// Call : un appel dont la réponse attendue est un succès (2xx), décodée dans
// out s'il n'est pas nil ; ErrNotFound sur 404, Error sur un autre statut.
// what dit ce qui était demandé.
func (c *Client) Call(what, method, path string, body, out any) error {
	data, status, err := c.Do(method, path, body)
	switch {
	case err != nil:
		return err
	case status == http.StatusNotFound:
		return fmt.Errorf("%s : %w", what, provider.ErrNotFound)
	case status < 200 || status > 299:
		return c.Error(what, status, data)
	case out == nil || len(data) == 0:
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%s : %s : réponse illisible : %w", c.name, what, err)
	}
	return nil
}

// Get : Call d'un GET
func (c *Client) Get(what, path string, out any) error { return c.Call(what, "GET", path, nil, out) }

// User : l'utilisateur du jeton (GET /user), ce que vérifie Check
func (c *Client) User() (string, error) {
	var u map[string]any
	if err := c.Get("utilisateur du jeton", "/user", &u); err != nil {
		return "", err
	}
	name, _ := u[c.userField].(string)
	if name == "" {
		return "", fmt.Errorf("%s : utilisateur du jeton illisible", c.name)
	}
	return name, nil
}

// List : toutes les pages de path (qui a déjà des paramètres, ou aucun),
// décodées en éléments T
func List[T any](c *Client, what, path string) ([]T, error) {
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	var all []T
	for page := 1; ; page++ {
		var items []T
		if err := c.Get(what, fmt.Sprintf("%s%sper_page=%d&page=%d", path, sep, perPage, page), &items); err != nil {
			return nil, err
		}
		all = append(all, items...)
		if len(items) < perPage {
			return all, nil
		}
	}
}
