package docker

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/clemuscle/symphony/internal/provider"
)

// pki : une CA, un certificat serveur (127.0.0.1) et un certificat client,
// comme ceux d'un dockerd --tlsverify
type pki struct {
	caPEM, certPEM, keyPEM string
	server                 tls.Certificate
	pool                   *x509.CertPool
}

func newPKI(t *testing.T) pki {
	t.Helper()
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "ca"}, IsCA: true,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageCertSign, BasicConstraintsValid: true}
	caDER, _ := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	caCert, _ := x509.ParseCertificate(caDER)
	issue := func(serial int64, usage x509.ExtKeyUsage, ip bool) (string, string) {
		key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		tmpl := &x509.Certificate{SerialNumber: big.NewInt(serial), Subject: pkix.Name{CommonName: "x"},
			NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), ExtKeyUsage: []x509.ExtKeyUsage{usage}}
		if ip {
			tmpl.IPAddresses = []net.IP{net.ParseIP("127.0.0.1")}
		}
		der, _ := x509.CreateCertificate(rand.Reader, tmpl, caCert, &key.PublicKey, caKey)
		keyDER, _ := x509.MarshalECPrivateKey(key)
		return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
			string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}))
	}
	srvCert, srvKey := issue(2, x509.ExtKeyUsageServerAuth, true)
	cliCert, cliKey := issue(3, x509.ExtKeyUsageClientAuth, false)
	server, _ := tls.X509KeyPair([]byte(srvCert), []byte(srvKey))
	pool := x509.NewCertPool()
	pool.AddCert(caCert)
	return pki{caPEM: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})),
		certPEM: cliCert, keyPEM: cliKey, server: server, pool: pool}
}

func TestRemoteTLS(t *testing.T) {
	k := newPKI(t)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"Version":"28.0.0"}`)
	}))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{k.server}, ClientCAs: k.pool, ClientAuth: tls.RequireAndVerifyClientCert}
	srv.StartTLS()
	defer srv.Close()
	addr := strings.TrimPrefix(srv.URL, "https://")

	p, err := NewWithOptions("prod", "tcp://"+addr, Options{TLSCA: k.caPEM, TLSCert: k.certPEM, TLSKey: k.keyPEM})
	if err != nil {
		t.Fatal(err)
	}
	if v, err := p.Check(); err != nil || v != "Docker 28.0.0" {
		t.Errorf("Check en TLS : %q, %v", v, err)
	}
	// Sans certificat client : refusé par le démon
	if _, err := New("prod", "tcp://"+addr).Check(); err == nil {
		t.Error("connexion sans TLS acceptée")
	}

	for _, c := range []struct {
		endpoint string
		o        Options
		want     string
	}{
		{"tcp://h:2376", Options{TLSCA: k.caPEM}, "vont ensemble"},
		{"/var/run/docker.sock", Options{TLSCA: k.caPEM, TLSCert: k.certPEM, TLSKey: k.keyPEM}, "tcp://"},
		{"tcp://h:2376", Options{TLSCA: "pas un pem", TLSCert: k.certPEM, TLSKey: k.keyPEM}, "tls_ca"},
		{"tcp://h:2376", Options{TLSCA: k.caPEM, TLSCert: k.certPEM, TLSKey: k.certPEM}, "tls_key"},
		{"tcp://h:2376", Options{PublicHost: "http://x"}, "public_host"},
		{"tcp://h:2376", Options{Traefik: &Traefik{Domain: "pas un domaine/"}}, "traefik_domain"},
	} {
		if _, err := NewWithOptions("x", c.endpoint, c.o); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v : %v, attendu %q", c.o, err, c.want)
		}
	}
}

// Derrière Traefik : labels de routage, réseau partagé, pas de port publié,
// URL du domaine ; sinon l'URL prend l'hôte public
func TestTraefikDeploy(t *testing.T) {
	var created map[string]any
	running := false
	p := fakeDocker(t, func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/v1.43")
		switch {
		case r.Method == "POST" && path == "/images/create":
			io.WriteString(w, `{"status":"ok"}`)
		case r.Method == "GET" && path == "/containers/api-production/json" && !running:
			w.WriteHeader(http.StatusNotFound)
		case r.Method == "POST" && path == "/containers/create":
			json.NewDecoder(r.Body).Decode(&created)
			w.WriteHeader(http.StatusCreated)
			io.WriteString(w, `{"Id":"cccccccccccc1"}`)
		case r.Method == "POST" && strings.HasSuffix(path, "/start"):
			running = true
			w.WriteHeader(http.StatusNoContent)
		case r.Method == "GET" && strings.HasSuffix(path, "/json"):
			labels, _ := json.Marshal(created["Labels"])
			io.WriteString(w, `{"Id":"cccccccccccc1","Name":"/api-production","State":{"Status":"running"},
				"Config":{"Image":"reg/api:1","Labels":`+string(labels)+`}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	p.traefik = &Traefik{Domain: "apps.example.com", Network: "traefik", TLS: true, CertResolver: "le"}
	if err := p.traefik.check(); err != nil {
		t.Fatal(err)
	}
	grace, poll := startupGrace, healthPoll
	startupGrace, healthPoll = 0, time.Millisecond
	t.Cleanup(func() { startupGrace, healthPoll = grace, poll })
	d, err := p.Deploy(provider.DeployRequest{Name: "api-production", Project: "api", Environment: "production", Image: "reg/api", Tag: "1", Port: 8080, HostPort: 9000})
	if err != nil {
		t.Fatal(err)
	}
	if d.URL != "https://api-production.apps.example.com" {
		t.Errorf("URL : %s", d.URL)
	}
	hc := created["HostConfig"].(map[string]any)
	if _, published := hc["PortBindings"]; published || hc["NetworkMode"] != "traefik" {
		t.Errorf("HostConfig : %v", hc)
	}
	labels := created["Labels"].(map[string]any)
	for k, want := range map[string]string{
		"traefik.enable": "true",
		"traefik.http.routers.api-production.rule":                      "Host(`api-production.apps.example.com`)",
		"traefik.http.routers.api-production.entrypoints":               "websecure",
		"traefik.http.routers.api-production.tls.certresolver":          "le",
		"traefik.http.services.api-production.loadbalancer.server.port": "8080",
		"traefik.docker.network":                                        "traefik",
		"symphony.project":                                              "api",
	} {
		if labels[k] != want {
			t.Errorf("label %s = %v, attendu %s", k, labels[k], want)
		}
	}

	local := &Traefik{Domain: "localhost", Port: 8082}
	if u := local.url("api-staging"); u != "http://api-staging.localhost:8082" {
		t.Errorf("URL derrière un Traefik local : %s", u)
	}
	q, _ := NewWithOptions("docker", "/tmp/x.sock", Options{PublicHost: "docker1.example.com"})
	if u := q.serviceURL(map[string]string{}, 32768); u != "http://docker1.example.com:32768" {
		t.Errorf("URL par port : %s", u)
	}
}
