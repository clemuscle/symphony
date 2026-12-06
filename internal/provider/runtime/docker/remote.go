package docker

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Options : un hôte Docker de production. TLS : l'API distante en
// tcp://<hôte>:2376 avec certificat client (dockerd --tlsverify) ;
// PublicHost : l'hôte des URL des services publiés par port ; Traefik : les
// services sont exposés par un Traefik de l'hôte, qui lit leurs labels.
type Options struct {
	TLSCA, TLSCert, TLSKey string // PEM ; les trois ensemble
	PublicHost             string // défaut localhost
	Traefik                *Traefik
	// HealthTimeout : attente maximale de l'état healthy d'une image qui a un
	// HEALTHCHECK, à la bascule (défaut 2 min)
	HealthTimeout time.Duration
}

// Traefik : routage par labels vers https://<déploiement>.<Domain>
type Traefik struct {
	Domain       string // requis : apps.example.com
	Network      string // réseau Docker partagé avec Traefik ; vide : celui par défaut
	Entrypoints  string // défaut websecure
	TLS          bool   // routeur en HTTPS
	CertResolver string // certificats (Let's Encrypt…) ; vide : ceux de Traefik
	Port         int    // port public de l'entrypoint, dans les URL ; 0 : celui du schéma
}

var hostRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$`)

// tlsConfig : configuration client d'un démon Docker en --tlsverify
func tlsConfig(o Options) (*tls.Config, error) {
	set := 0
	for _, v := range []string{o.TLSCA, o.TLSCert, o.TLSKey} {
		if v != "" {
			set++
		}
	}
	if set == 0 {
		return nil, nil
	}
	if set != 3 {
		return nil, errors.New("tls_ca, tls_cert et tls_key vont ensemble (certificats client de dockerd --tlsverify)")
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM([]byte(o.TLSCA)) {
		return nil, errors.New("tls_ca : aucun certificat PEM lisible")
	}
	cert, err := tls.X509KeyPair([]byte(o.TLSCert), []byte(o.TLSKey))
	if err != nil {
		return nil, fmt.Errorf("tls_cert / tls_key : %w", err)
	}
	return &tls.Config{RootCAs: pool, Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}, nil
}

func (t *Traefik) check() error {
	t.Domain = strings.Trim(strings.ToLower(t.Domain), ".")
	if !hostRe.MatchString(t.Domain) {
		return fmt.Errorf("traefik_domain %q invalide (ex. apps.example.com)", t.Domain)
	}
	if t.Entrypoints == "" {
		t.Entrypoints = "websecure"
	}
	return nil
}

// url : l'adresse du déploiement name derrière Traefik
func (t *Traefik) url(name string) string {
	scheme := "http"
	if t.TLS {
		scheme = "https"
	}
	u := scheme + "://" + name + "." + t.Domain
	if t.Port != 0 {
		u += ":" + strconv.Itoa(t.Port)
	}
	return u
}

// labels : le routeur et le service Traefik du conteneur
func (t *Traefik) labels(name string, port int) map[string]string {
	router := "traefik.http.routers." + name
	l := map[string]string{
		"traefik.enable":        "true",
		router + ".rule":        "Host(`" + name + "." + t.Domain + "`)",
		router + ".entrypoints": t.Entrypoints,
		"traefik.http.services." + name + ".loadbalancer.server.port": fmt.Sprint(port),
	}
	if t.Network != "" {
		l["traefik.docker.network"] = t.Network
	}
	if t.TLS {
		l[router+".tls"] = "true"
		if t.CertResolver != "" {
			l[router+".tls.certresolver"] = t.CertResolver
		}
	}
	return l
}
