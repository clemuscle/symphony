package loki

import "net/http"

// tenantTransport ajoute l'en-tête du tenant Loki à chaque requête
type tenantTransport struct{ tenant string }

func (t tenantTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("X-Scope-OrgID", t.tenant)
	return http.DefaultTransport.RoundTrip(r)
}
