package docker

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/clemuscle/symphony/internal/provider"
)

type Provider struct {
	id         string
	base       string // http://localhost (socket unix) ou http://<hôte:port> (tcp://)
	client     *http.Client
	pullClient *http.Client // pull : peut durer bien plus que 30 s

	healthTimeout time.Duration // Options.HealthTimeout

	publicHost string   // hôte des URL des services publiés par port
	traefik    *Traefik // nil : services publiés sur un port de l'hôte
}

// urlLabel : l'adresse du service, posée à la création (Traefik)
const urlLabel = "symphony.url"

// New : endpoint est le chemin du socket unix du daemon (/var/run/docker.sock,
// ou unix:///…), ou tcp://<hôte:port>, par exemple un proxy de socket qui
// n'ouvre que l'API utile au runtime
func New(id, endpoint string) *Provider {
	p, _ := NewWithOptions(id, endpoint, Options{}) // sans options, rien à refuser
	return p
}

// NewWithOptions : New, pour un hôte de production (TLS, hôte public,
// Traefik)
func NewWithOptions(id, endpoint string, o Options) (*Provider, error) {
	tlsCfg, err := tlsConfig(o)
	if err != nil {
		return nil, err
	}
	if o.Traefik != nil {
		if err := o.Traefik.check(); err != nil {
			return nil, err
		}
	}
	publicHost := strings.ToLower(o.PublicHost)
	if publicHost == "" {
		publicHost = "localhost"
	} else if !hostRe.MatchString(publicHost) {
		return nil, fmt.Errorf("public_host %q invalide (nom d'hôte ou adresse IP)", o.PublicHost)
	}
	base := "http://localhost"
	transport := &http.Transport{}
	if addr, ok := strings.CutPrefix(endpoint, "tcp://"); ok {
		base = "http://" + addr
		if tlsCfg != nil {
			base = "https://" + addr
			transport.TLSClientConfig = tlsCfg
		}
	} else if tlsCfg != nil {
		return nil, errors.New("TLS : socket tcp://<hôte>:2376 attendu")
	} else {
		socket := strings.TrimPrefix(endpoint, "unix://")
		transport.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			return net.DialTimeout("unix", socket, 5*time.Second)
		}
	}
	return &Provider{
		id:         id,
		base:       base,
		client:     &http.Client{Timeout: 30 * time.Second, Transport: transport},
		pullClient: &http.Client{Timeout: 10 * time.Minute, Transport: transport},

		healthTimeout: cmp.Or(o.HealthTimeout, 2*time.Minute),
		publicHost:    publicHost,
		traefik:       o.Traefik,
	}, nil
}

// serviceURL : l'adresse d'un conteneur, celle posée à sa création (Traefik),
// sinon son port publié sur l'hôte public
func (p *Provider) serviceURL(labels map[string]string, port int) string {
	if u := labels[urlLabel]; u != "" {
		return u
	}
	if port != 0 {
		return fmt.Sprintf("http://%s:%d", p.publicHost, port)
	}
	return ""
}

func (p *Provider) ID() string { return p.id }

// SecretRefs : non, Symphony résout les secrets et les passe dans EnvVars (le
// conteneur les reçoit dans son environnement, comme toute variable)
func (p *Provider) SecretRefs() bool { return false }
func (p *Provider) Kubernetes() bool { return false }
func (p *Provider) Type() string     { return "docker" }

func (p *Provider) docker(method, path string, body any) ([]byte, int, error) {
	var buf io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, 0, fmt.Errorf("docker %s %s : corps : %w", method, path, err)
		}
		buf = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, p.base+"/v1.43"+path, buf)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("docker socket: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("docker %s %s : lecture : %w", method, path, err)
	}
	return data, resp.StatusCode, nil
}

// pull télécharge l'image. Docker renvoie 200 puis signale une erreur en
// cours de flux : chaque ligne JSON est lue pour la détecter.
func (p *Provider) pull(repo, tag string, auth *provider.RegistryAuth) error {
	req, err := http.NewRequest("POST", p.base+"/v1.43/images/create?"+url.Values{
		"fromImage": {repo}, "tag": {tag},
	}.Encode(), nil)
	if err != nil {
		return err
	}
	if auth != nil {
		b, err := json.Marshal(auth)
		if err != nil {
			return fmt.Errorf("docker pull : identifiants : %w", err)
		}
		req.Header.Set("X-Registry-Auth", base64.URLEncoding.EncodeToString(b))
	}
	resp, err := p.pullClient.Do(req)
	if err != nil {
		return fmt.Errorf("docker socket: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10)) // message d'erreur seulement : le statut suffit sinon
		var e struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(data, &e) == nil && e.Message != "" {
			return fmt.Errorf("docker pull: status %d — %s", resp.StatusCode, e.Message)
		}
		return fmt.Errorf("docker pull: status %d — %s", resp.StatusCode, string(data))
	}
	dec := json.NewDecoder(resp.Body)
	for {
		var msg struct {
			Error string `json:"error"`
		}
		if err := dec.Decode(&msg); err == io.EOF {
			return nil
		} else if err != nil {
			return fmt.Errorf("docker pull: %w", err)
		}
		if msg.Error != "" {
			return fmt.Errorf("docker pull: %s", msg.Error)
		}
	}
}

func (p *Provider) Deploy(req provider.DeployRequest) (*provider.Deployment, error) {
	if req.Infra != nil {
		return nil, fmt.Errorf("l'infra de cette stack (manifests d'opérateurs) demande un runtime Kubernetes (argocd), pas docker")
	}
	repo, tag := provider.SplitImage(req.Image, req.Tag)
	image := provider.ImageRef(repo, tag)

	// Pull avant de toucher au container en place : si l'image est
	// inaccessible, l'ancien déploiement continue de tourner. Une image
	// présente localement (build local, registry injoignable) suffit.
	if err := p.pull(repo, tag, req.RegistryAuth); err != nil {
		if _, status, _ := p.docker("GET", "/images/"+image+"/json", nil); status != 200 {
			return nil, err
		}
		slog.Warn("pull impossible, image locale utilisée", "image", image, "error", err)
	}

	containerPort := req.Port
	if containerPort == 0 {
		containerPort = provider.DefaultPort
	}
	portKey := fmt.Sprintf("%d/tcp", containerPort)

	// Port hôte : demandé, sinon celui du container remplacé (l'URL ne change
	// pas d'un déploiement à l'autre), sinon "" : Docker en choisit un libre
	old, err := p.inspect(req.Name)
	if err != nil && !errors.Is(err, provider.ErrNotFound) {
		return nil, err
	}
	hostPort := ""
	if p.traefik != nil {
		// Derrière Traefik : pas de port publié
	} else if req.HostPort != 0 {
		hostPort = strconv.Itoa(req.HostPort)
	} else if old != nil {
		if port := old.hostPort(); port != 0 {
			hostPort = strconv.Itoa(port)
		}
	}

	// Le nouveau container est créé à côté de l'ancien, sous un nom
	// temporaire, et ne prend le nom définitif qu'une fois démarré
	name := req.Name
	if old != nil {
		name = req.Name + nextSuffix
		p.docker("DELETE", fmt.Sprintf("/containers/%s?force=true", name), nil) // reste d'un échec précédent
	}

	env := make([]string, 0, len(req.EnvVars))
	for k, v := range req.EnvVars {
		env = append(env, k+"="+v)
	}

	restartPolicy := req.RestartPolicy
	if restartPolicy == "" {
		restartPolicy = "unless-stopped"
	}

	labels := map[string]string{
		provider.DockerManagedLabel: "true",
		provider.DockerProjectLabel: orName(req.Project, req.Name),
		provider.DockerEnvLabel:     req.Environment,
	}
	hostConfig := map[string]any{
		"RestartPolicy": map[string]string{"Name": restartPolicy},
	}
	if p.traefik != nil {
		for k, v := range p.traefik.labels(req.Name, containerPort) {
			labels[k] = v
		}
		labels[urlLabel] = p.traefik.url(req.Name)
		if p.traefik.Network != "" {
			hostConfig["NetworkMode"] = p.traefik.Network
		}
	} else {
		hostConfig["PortBindings"] = map[string]any{
			portKey: []map[string]string{{"HostPort": hostPort}},
		}
	}
	payload := map[string]any{
		"Image": image,
		"Env":   env,
		"ExposedPorts": map[string]any{
			portKey: map[string]any{},
		},
		"HostConfig": hostConfig,
		"Labels":     labels,
	}

	data, status, err := p.docker("POST",
		fmt.Sprintf("/containers/create?name=%s", name), payload)
	if err != nil {
		return nil, err
	}
	if status != 201 {
		return nil, fmt.Errorf("docker create: status %d — %s", status, string(data))
	}

	var created struct {
		ID string `json:"Id"`
	}
	if err := json.Unmarshal(data, &created); err != nil {
		return nil, fmt.Errorf("docker create : réponse illisible: %w", err)
	}

	// Bascule : l'ancien est arrêté (il libère le port hôte) mais conservé
	// jusqu'à ce que le nouveau soit prêt (startAndWatch)
	oldRunning := old != nil && old.State.Status == "running"
	if oldRunning {
		p.docker("POST", fmt.Sprintf("/containers/%s/stop", old.ID), nil)
	}
	if err := p.startAndWatch(created.ID); err != nil {
		p.docker("DELETE", fmt.Sprintf("/containers/%s?force=true", created.ID), nil)
		if oldRunning {
			if _, st, _ := p.docker("POST", fmt.Sprintf("/containers/%s/start", old.ID), nil); st != 204 && st != 304 {
				slog.Error("rollback : l'ancien container ne redémarre pas", "container", req.Name, "status", st)
				return nil, fmt.Errorf("%w (et l'ancien container n'a pas pu être redémarré)", err)
			}
		}
		return nil, fmt.Errorf("%w (ancien déploiement conservé)", err)
	}

	if old != nil {
		p.docker("DELETE", fmt.Sprintf("/containers/%s?force=true", old.ID), nil)
		if _, st, err := p.docker("POST",
			fmt.Sprintf("/containers/%s/rename?name=%s", created.ID, url.QueryEscape(req.Name)), nil); err != nil || st != 204 {
			// Le nouveau tourne : le déploiement a réussi, seul le nom est provisoire
			slog.Warn("renommage du container", "from", name, "to", req.Name, "status", st, "error", err)
		}
	}

	// Port réellement publié (choisi par Docker si hostPort est vide)
	return p.Status(created.ID)
}

// nextSuffix : nom temporaire du nouveau container pendant la bascule
const nextSuffix = "-next"

// startupGrace : durée pendant laquelle un nouveau container sans
// HEALTHCHECK doit rester "running" avant de remplacer l'ancien (attrape les
// crashs au démarrage) ; healthPoll : intervalle de lecture de son état
var (
	startupGrace = 3 * time.Second
	healthPoll   = time.Second
)

// startAndWatch démarre le container et attend qu'il soit prêt : état
// healthy si son image a un HEALTHCHECK (dans la limite de Options.HealthTimeout),
// sinon toujours en marche après startupGrace. En cas d'échec, l'erreur
// contient la fin de ses logs (et du healthcheck).
func (p *Provider) startAndWatch(id string) error {
	data, status, err := p.docker("POST", fmt.Sprintf("/containers/%s/start", id), nil)
	if err != nil {
		return err
	}
	if status != 204 {
		// Port hôte déjà pris, typiquement
		return fmt.Errorf("docker start: status %d — %s", status, strings.TrimSpace(string(data)))
	}
	start := time.Now()
	for {
		time.Sleep(healthPoll)
		info, err := p.inspect(id)
		if err != nil {
			return err
		}
		if info.State.Status != "running" {
			return p.notReady(id, fmt.Sprintf("le container ne tient pas au démarrage (état %s)", info.State.Status), "")
		}
		elapsed := time.Since(start)
		h := info.State.Health
		if h == nil {
			// Pas de HEALTHCHECK : le container doit tenir startupGrace
			if elapsed >= startupGrace {
				return nil
			}
			continue
		}
		switch h.Status {
		case "healthy":
			slog.Info("container prêt (healthcheck)", "container", id[:min(12, len(id))], "after", elapsed.Round(time.Second).String())
			return nil
		case "unhealthy":
			return p.notReady(id, "healthcheck en échec", h.lastOutput())
		}
		if elapsed >= p.healthTimeout {
			return p.notReady(id, fmt.Sprintf("toujours %s après %s (health_timeout)", h.Status, p.healthTimeout), h.lastOutput())
		}
	}
}

// notReady : erreur d'un container qui n'a pas pris la relève, avec la fin
// de ses logs et la dernière sortie de son healthcheck
func (p *Provider) notReady(id, reason, healthOutput string) error {
	logs, _ := p.Logs(id, 20)
	msg := reason + " — logs : " + strings.TrimSpace(logs)
	if healthOutput != "" {
		msg += " — healthcheck : " + healthOutput
	}
	return errors.New(msg)
}

// cleanLogs retire l'en-tête binaire de 8 octets que Docker ajoute à chaque
// ligne des logs d'un container sans TTY
func cleanLogs(raw string) string {
	var b strings.Builder
	for len(raw) >= 8 && (raw[0] == 1 || raw[0] == 2) {
		size := int(raw[4])<<24 | int(raw[5])<<16 | int(raw[6])<<8 | int(raw[7])
		raw = raw[8:]
		if size > len(raw) {
			size = len(raw)
		}
		b.WriteString(raw[:size])
		raw = raw[size:]
	}
	b.WriteString(raw)
	return b.String()
}

// containerInfo : sous-ensemble de GET /containers/{id}/json
type containerInfo struct {
	ID      string    `json:"Id"`
	Name    string    `json:"Name"`
	Created time.Time `json:"Created"`
	State   struct {
		Status string        `json:"Status"`
		Health *healthStatus `json:"Health"` // nil : image sans HEALTHCHECK
	} `json:"State"`
	Config struct {
		Image  string            `json:"Image"`
		Labels map[string]string `json:"Labels"`
	} `json:"Config"`
	HostConfig struct {
		PortBindings map[string][]portBinding `json:"PortBindings"`
	} `json:"HostConfig"`
	NetworkSettings struct {
		Ports map[string][]portBinding `json:"Ports"`
	} `json:"NetworkSettings"`
}

type healthStatus struct {
	Status string `json:"Status"` // starting, healthy, unhealthy
	Log    []struct {
		ExitCode int    `json:"ExitCode"`
		Output   string `json:"Output"`
	} `json:"Log"`
}

// lastOutput : sortie du dernier healthcheck
func (h *healthStatus) lastOutput() string {
	if len(h.Log) == 0 {
		return ""
	}
	return strings.TrimSpace(h.Log[len(h.Log)-1].Output)
}

type portBinding struct {
	HostPort string `json:"HostPort"`
}

// hostPort : port publié du container en marche, sinon celui demandé à sa
// création (un container arrêté n'a plus de NetworkSettings.Ports)
func (c *containerInfo) hostPort() int {
	for _, ports := range []map[string][]portBinding{c.NetworkSettings.Ports, c.HostConfig.PortBindings} {
		for _, bindings := range ports {
			for _, b := range bindings {
				if port, err := strconv.Atoi(b.HostPort); err == nil && port > 0 {
					return port
				}
			}
		}
	}
	return 0
}

func (p *Provider) inspect(idOrName string) (*containerInfo, error) {
	data, status, err := p.docker("GET", fmt.Sprintf("/containers/%s/json", idOrName), nil)
	if err != nil {
		return nil, err
	}
	if status == 404 {
		return nil, provider.ErrNotFound
	}
	if status != 200 {
		return nil, fmt.Errorf("docker inspect: status %d", status)
	}
	var info containerInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return nil, fmt.Errorf("docker inspect: %w", err)
	}
	return &info, nil
}

func (p *Provider) Stop(deploymentID string) error {
	_, status, err := p.docker("POST", fmt.Sprintf("/containers/%s/stop", deploymentID), nil)
	if err != nil {
		return err
	}
	if status != 204 && status != 304 {
		return fmt.Errorf("docker stop: status %d", status)
	}
	return nil
}

func (p *Provider) Restart(deploymentID string) error {
	_, status, err := p.docker("POST", fmt.Sprintf("/containers/%s/restart", deploymentID), nil)
	if err != nil {
		return err
	}
	if status != 204 {
		return fmt.Errorf("docker restart: status %d", status)
	}
	return nil
}

// containerStatus : état Docker d'un conteneur → statut commun aux runtimes
func containerStatus(state string) string {
	switch state {
	case "running":
		return provider.DeploymentRunning
	case "created", "restarting":
		return provider.DeploymentDeploying
	case "paused", "exited":
		return provider.DeploymentStopped
	default: // dead, removing
		return provider.DeploymentError
	}
}

func (p *Provider) Status(deploymentID string) (*provider.Deployment, error) {
	info, err := p.inspect(deploymentID)
	if err != nil {
		return nil, err
	}
	name := strings.TrimPrefix(info.Name, "/")
	d := &provider.Deployment{
		ID:   info.ID[:12],
		Name: name,
		// Projet et environnement : labels posés à la création (le conteneur
		// peut garder son nom provisoire <nom>-next si le renommage a échoué)
		Project:     orName(info.Config.Labels[provider.DockerProjectLabel], name),
		Environment: info.Config.Labels[provider.DockerEnvLabel],
		Image:       info.Config.Image,
		Status:      containerStatus(info.State.Status),
		Port:        info.hostPort(),
		CreatedAt:   info.Created,
	}
	d.URL = p.serviceURL(info.Config.Labels, d.Port)
	return d, nil
}

func (p *Provider) List() ([]provider.Deployment, error) {
	filters := url.QueryEscape(fmt.Sprintf(`{"label":["%s=true"]}`, provider.DockerManagedLabel))
	data, status, err := p.docker("GET", "/containers/json?all=true&filters="+filters, nil)
	if err != nil {
		return nil, err
	}
	if status != 200 {
		return nil, fmt.Errorf("docker ps: status %d — %s", status, strings.TrimSpace(string(data)))
	}

	var containers []struct {
		ID    string   `json:"Id"`
		Names []string `json:"Names"`
		Image string   `json:"Image"`
		State string   `json:"State"`
		Ports []struct {
			PublicPort int    `json:"PublicPort"`
			Type       string `json:"Type"`
		} `json:"Ports"`
		Labels  map[string]string `json:"Labels"`
		Created int64             `json:"Created"`
	}
	if err := json.Unmarshal(data, &containers); err != nil {
		return nil, fmt.Errorf("docker list : réponse illisible: %w", err)
	}

	deployments := make([]provider.Deployment, 0, len(containers))
	for _, c := range containers {
		name := ""
		if len(c.Names) > 0 {
			name = strings.TrimPrefix(c.Names[0], "/")
		}
		port := 0
		for _, po := range c.Ports {
			if po.PublicPort > 0 && po.Type == "tcp" {
				port = po.PublicPort
				break
			}
		}
		depURL := p.serviceURL(c.Labels, port)
		deployments = append(deployments, provider.Deployment{
			ID:          c.ID[:12],
			Name:        name,
			Project:     orName(c.Labels[provider.DockerProjectLabel], name),
			Environment: c.Labels[provider.DockerEnvLabel],
			Image:       c.Image,
			Status:      containerStatus(c.State),
			URL:         depURL,
			Port:        port,
			CreatedAt:   time.Unix(c.Created, 0),
		})
	}
	return deployments, nil
}

func (p *Provider) Logs(deploymentID string, lines int) (string, error) {
	if lines == 0 {
		lines = 100
	}
	data, status, err := p.docker("GET",
		fmt.Sprintf("/containers/%s/logs?stdout=true&stderr=true&tail=%d", deploymentID, lines), nil)
	if err != nil {
		return "", err
	}
	if status != 200 {
		return "", fmt.Errorf("docker logs: status %d", status)
	}
	return cleanLogs(string(data)), nil
}

// Remove supprime les containers du projet, dans tous ses environnements (y
// compris un "-next" resté d'une bascule ratée), leurs volumes anonymes et
// toutes les images locales de leur repo, quel que soit le tag. Une image
// encore utilisée par un autre container est gardée.
func (p *Provider) Remove(name string) error {
	filters := url.QueryEscape(fmt.Sprintf(`{"label":["%s=%s"]}`, provider.DockerProjectLabel, name))
	data, status, err := p.docker("GET", "/containers/json?all=true&filters="+filters, nil)
	if err != nil {
		return err
	}
	if status != 200 {
		return fmt.Errorf("docker ps: status %d — %s", status, strings.TrimSpace(string(data)))
	}
	var containers []struct {
		ID    string `json:"Id"`
		Image string `json:"Image"`
	}
	if err := json.Unmarshal(data, &containers); err != nil {
		return fmt.Errorf("docker ps: %w", err)
	}
	repos := map[string]bool{}
	for _, c := range containers {
		data, status, err := p.docker("DELETE", fmt.Sprintf("/containers/%s?force=true&v=true", c.ID), nil)
		if err != nil {
			return err
		}
		if status != 204 && status != 404 {
			return fmt.Errorf("docker rm %s: status %d — %s", c.ID[:12], status, strings.TrimSpace(string(data)))
		}
		repo, _ := provider.SplitImage(c.Image, "")
		repos[repo] = true
	}
	for repo := range repos {
		p.removeImages(repo)
	}
	return nil
}

// removeImages supprime les tags locaux de repo. Sans erreur : une image
// restée en place n'empêche pas la suppression du service.
func (p *Provider) removeImages(repo string) {
	filters := url.QueryEscape(fmt.Sprintf(`{"reference":[%q]}`, repo))
	data, status, err := p.docker("GET", "/images/json?filters="+filters, nil)
	if err != nil || status != 200 {
		slog.Warn("liste des images", "repo", repo, "status", status, "error", err)
		return
	}
	var images []struct {
		RepoTags []string `json:"RepoTags"`
	}
	if err := json.Unmarshal(data, &images); err != nil {
		slog.Warn("docker images : réponse illisible", "error", err)
		return
	}
	for _, img := range images {
		for _, tag := range img.RepoTags {
			// 409 : image utilisée par un autre container, elle reste
			if _, status, err := p.docker("DELETE", "/images/"+tag, nil); err != nil || (status != 200 && status != 404 && status != 409) {
				slog.Warn("suppression de l'image", "image", tag, "status", status, "error", err)
			}
		}
	}
}

// orName : v, sinon fallback (conteneurs créés avant les environnements)
func orName(v, fallback string) string {
	if v != "" {
		return v
	}
	return fallback
}

// Check : version du démon Docker (GET /version, permis par les proxys de
// socket)
func (p *Provider) Check() (string, error) {
	data, status, err := p.docker("GET", "/version", nil)
	if err != nil {
		return "", err
	}
	if err := provider.CheckStatus("docker", status, data); err != nil {
		return "", err
	}
	var v struct {
		Version string `json:"Version"`
	}
	json.Unmarshal(data, &v)
	return "Docker " + v.Version, nil
}
