package docker

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/clemuscle/symphony/internal/provider"
)

// TestRemoteDockerTLS : un vrai démon distant en --tlsverify (docker:dind),
// sauté sans SYMPHONY_TEST_DOCKER_TLS (tcp://<hôte>:<port>) et
// SYMPHONY_TEST_DOCKER_CERTS (dossier des certificats client : ca.pem,
// cert.pem, key.pem) :
//
//	docker run -d --name dind --privileged -e DOCKER_TLS_CERTDIR=/certs -p 22376:2376 docker:28-dind
//	docker cp dind:/certs/client ./certs
//	SYMPHONY_TEST_DOCKER_TLS=tcp://127.0.0.1:22376 SYMPHONY_TEST_DOCKER_CERTS=./certs go test -run TestRemoteDockerTLS ./internal/provider/runtime/docker/
func TestRemoteDockerTLS(t *testing.T) {
	addr, dir := os.Getenv("SYMPHONY_TEST_DOCKER_TLS"), os.Getenv("SYMPHONY_TEST_DOCKER_CERTS")
	if addr == "" || dir == "" {
		t.Skip("SYMPHONY_TEST_DOCKER_TLS et SYMPHONY_TEST_DOCKER_CERTS pour tester un démon distant en TLS")
	}
	read := func(f string) string {
		b, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	p, err := NewWithOptions("remote", addr, Options{TLSCA: read("ca.pem"), TLSCert: read("cert.pem"), TLSKey: read("key.pem"), PublicHost: "docker1.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if v, err := p.Check(); err != nil {
		t.Fatalf("Check : %v", err)
	} else {
		t.Log(v)
	}
	t.Cleanup(func() { p.Remove("tls-e2e") })
	d, err := p.Deploy(provider.DeployRequest{Name: "tls-e2e-staging", Project: "tls-e2e", Environment: "staging",
		Image: "nginx", Tag: "1.27-alpine", Port: 80})
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != "running" || d.Port == 0 || d.URL == "" || d.URL[:len("http://docker1.example.com:")] != "http://docker1.example.com:" {
		t.Errorf("déploiement : %+v", d)
	}
	if err := p.Remove("tls-e2e"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Status("tls-e2e-staging"); err == nil {
		t.Error("conteneur toujours là")
	}
}
