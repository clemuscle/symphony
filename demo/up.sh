#!/usr/bin/env bash
# Démo Symphony, de zéro à une instance utilisable, en une commande :
#   1. vérifie les prérequis
#   2. démarre PostgreSQL, GitLab CE et le runner
#   3. initialise GitLab : Auto DevOps désactivé, token API, groupes platform
#      (symphony-config, symphony-stacks, symphony-deployments : contenu de
#      demo/gitlab/) et apps (les projets), comptes du realm Keycloak et leurs
#      droits, runner enregistré
#   4. démarre Kubernetes (k3s) et y installe Argo CD, avec un compte pour
#      Symphony et l'accès au repo platform/symphony-deployments et au registry
#   5. démarre Keycloak (realm symphony : alice admin, lina lead, bob developer,
#      carol viewer, dave sans rôle ; groupes d'équipes ; client de service
#      symphony-directory pour l'annuaire), qui sert aussi à se connecter à GitLab
#   6. remplit Vault avec les secrets de Symphony (jetons GitLab, Argo CD,
#      GitHub, secret des webhooks, client de l'annuaire) et lui crée un AppRole
#   7. démarre Symphony et attend qu'il ait chargé les stacks
#   8. crée et déploie, via l'API de Symphony, les projets de demo/seed/ :
#      de vrais repos, pipelines et services joignables (~5 min)
#
# Rejouable : chaque étape vérifie ce qui existe déjà.
# --no-k8s : sans Kubernetes (~1,5 Go de RAM en moins) ; les projets de démo
#   prévus sur Kubernetes sont alors déployés sur Docker.
# --no-seed : sans les projets de démo (on les crée pendant la démo).
# GITHUB_TOKEN=<classic PAT : repo, workflow, delete_repo, read/write/delete:packages>
#   ajoute GitHub (repos dans le compte du jeton, GitHub Actions, GHCR) et le
#   stacks *-github ; sans lui, la démo reste 100 % locale.
# SLACK_WEBHOOK_URL=<webhook entrant Slack> : les équipes sont prévenues dans
#   Slack (approbations, déploiements) ; sans lui, la cloche de Symphony.
# Ports réglables : GITLAB_PORT=18929 REGISTRY_PORT=15050 GITLAB_SSH_PORT=12224 \
#   SYMPHONY_PORT=18080 KEYCLOAK_PORT=18180 VAULT_PORT=18200 K8S_HTTP_PORT=18081 \
#   ARGOCD_PORT=18088 K8S_API_PORT=16443 DOCKER_HTTP_PORT=18082 ./demo/up.sh
# Arrêt : ./demo/down.sh

set -euo pipefail
cd "$(dirname "$0")"

K8S=true
SEED=true
for arg in "$@"; do
  case $arg in
    --no-k8s) K8S=false ;;
    --no-seed) SEED=false ;;
    *) echo "usage : $0 [--no-k8s] [--no-seed]" >&2; exit 2 ;;
  esac
done
ARGOCD_VERSION=v3.1.8
ESO_CHART_VERSION=2.11.0
CNPG_CHART_VERSION=0.29.1
PROMETHEUS_CHART_VERSION=29.35.0
LOKI_CHART_VERSION=7.3.0
ALLOY_CHART_VERSION=1.13.0

RED='\033[0;31m'; GREEN='\033[0;32m'; YELLOW='\033[1;33m'; BLUE='\033[0;34m'; NC='\033[0m'
info() { echo -e "${BLUE}[démo]${NC} $*"; }
ok()   { echo -e "${GREEN}[démo]${NC} ✓ $*"; }
warn() { echo -e "${YELLOW}[démo]${NC} ⚠ $*"; }
fail() { echo -e "${RED}[démo]${NC} ✗ $*" >&2; exit 1; }

# Réglages : environnement > demo/.env (run précédent) > défauts
saved() { [ -f .env ] && sed -n "s/^$1=//p" .env | tail -n1 || true; }
GITLAB_PORT=${GITLAB_PORT:-$(saved GITLAB_PORT)}; GITLAB_PORT=${GITLAB_PORT:-8929}
REGISTRY_PORT=${REGISTRY_PORT:-$(saved REGISTRY_PORT)}; REGISTRY_PORT=${REGISTRY_PORT:-5050}
GITLAB_SSH_PORT=${GITLAB_SSH_PORT:-$(saved GITLAB_SSH_PORT)}; GITLAB_SSH_PORT=${GITLAB_SSH_PORT:-2224}
SYMPHONY_PORT=${SYMPHONY_PORT:-$(saved SYMPHONY_PORT)}; SYMPHONY_PORT=${SYMPHONY_PORT:-8080}
KEYCLOAK_PORT=${KEYCLOAK_PORT:-$(saved KEYCLOAK_PORT)}; KEYCLOAK_PORT=${KEYCLOAK_PORT:-8180}
VAULT_PORT=${VAULT_PORT:-$(saved VAULT_PORT)}; VAULT_PORT=${VAULT_PORT:-8200}
K8S_HTTP_PORT=${K8S_HTTP_PORT:-$(saved K8S_HTTP_PORT)}; K8S_HTTP_PORT=${K8S_HTTP_PORT:-8081}
DOCKER_HTTP_PORT=${DOCKER_HTTP_PORT:-$(saved DOCKER_HTTP_PORT)}; DOCKER_HTTP_PORT=${DOCKER_HTTP_PORT:-8082}
ARGOCD_PORT=${ARGOCD_PORT:-$(saved ARGOCD_PORT)}; ARGOCD_PORT=${ARGOCD_PORT:-8088}
K8S_API_PORT=${K8S_API_PORT:-$(saved K8S_API_PORT)}; K8S_API_PORT=${K8S_API_PORT:-6443}
SYMPHONY_IMAGE=${SYMPHONY_IMAGE:-$(saved SYMPHONY_IMAGE)}; SYMPHONY_IMAGE=${SYMPHONY_IMAGE:-ghcr.io/clemuscle/symphony:latest}
GITLAB_TOKEN=$(saved GITLAB_TOKEN)
GITLAB_ROOT_PASSWORD=$(saved GITLAB_ROOT_PASSWORD)
K8S_GITLAB_TOKEN=$(saved K8S_GITLAB_TOKEN)
ARGOCD_TOKEN=$(saved ARGOCD_TOKEN)
GITHUB_TOKEN=${GITHUB_TOKEN:-$(saved GITHUB_TOKEN)}
SLACK_WEBHOOK_URL=${SLACK_WEBHOOK_URL:-$(saved SLACK_WEBHOOK_URL)}
VAULT_ROLE_ID=$(saved VAULT_ROLE_ID)
VAULT_SECRET_ID=$(saved VAULT_SECRET_ID)
random() { head -c 64 /dev/urandom | base64 | tr -dc 'A-Za-z0-9' | head -c "$1"; }
GITLAB_ROOT_PASSWORD=${GITLAB_ROOT_PASSWORD:-Sy-$(random 20)}
KEYCLOAK_ADMIN_PASSWORD=$(saved KEYCLOAK_ADMIN_PASSWORD); KEYCLOAK_ADMIN_PASSWORD=${KEYCLOAK_ADMIN_PASSWORD:-$(random 20)}
SESSION_SECRET=$(saved SESSION_SECRET); SESSION_SECRET=${SESSION_SECRET:-$(random 48)}
WEBHOOK_SECRET=$(saved WEBHOOK_SECRET); WEBHOOK_SECRET=${WEBHOOK_SECRET:-$(random 32)}
GITLAB_OIDC_SECRET=$(saved GITLAB_OIDC_SECRET); GITLAB_OIDC_SECRET=${GITLAB_OIDC_SECRET:-$(random 32)}
APP_DB_PASSWORD=$(saved APP_DB_PASSWORD); APP_DB_PASSWORD=${APP_DB_PASSWORD:-$(random 24)}
DIRECTORY_SECRET=$(saved DIRECTORY_SECRET); DIRECTORY_SECRET=${DIRECTORY_SECRET:-$(random 32)}
VAULT_ROOT_TOKEN=$(saved VAULT_ROOT_TOKEN); VAULT_ROOT_TOKEN=${VAULT_ROOT_TOKEN:-demo-root-$(random 24)}

GITLAB_URL="http://localhost:${GITLAB_PORT}"
SYMPHONY_URL="http://localhost:${SYMPHONY_PORT}"
KEYCLOAK_URL="http://localhost:${KEYCLOAK_PORT}"
ARGOCD_URL="http://localhost:${ARGOCD_PORT}"
VAULT_URL="http://localhost:${VAULT_PORT}"

write_env() {
  cat > .env <<EOF
# Écrit par demo/up.sh — ne pas versionner (contient un token)
GITLAB_PORT=${GITLAB_PORT}
REGISTRY_PORT=${REGISTRY_PORT}
GITLAB_SSH_PORT=${GITLAB_SSH_PORT}
SYMPHONY_PORT=${SYMPHONY_PORT}
KEYCLOAK_PORT=${KEYCLOAK_PORT}
VAULT_PORT=${VAULT_PORT}
K8S_HTTP_PORT=${K8S_HTTP_PORT}
DOCKER_HTTP_PORT=${DOCKER_HTTP_PORT}
ARGOCD_PORT=${ARGOCD_PORT}
K8S_API_PORT=${K8S_API_PORT}
SYMPHONY_IMAGE=${SYMPHONY_IMAGE}
KEYCLOAK_ADMIN_PASSWORD=${KEYCLOAK_ADMIN_PASSWORD}
SESSION_SECRET=${SESSION_SECRET}
WEBHOOK_SECRET=${WEBHOOK_SECRET}
GITLAB_OIDC_SECRET=${GITLAB_OIDC_SECRET}
DIRECTORY_SECRET=${DIRECTORY_SECRET}
APP_DB_PASSWORD=${APP_DB_PASSWORD}
VAULT_ROOT_TOKEN=${VAULT_ROOT_TOKEN}
VAULT_ROLE_ID=${VAULT_ROLE_ID}
VAULT_SECRET_ID=${VAULT_SECRET_ID}
GITHUB_TOKEN=${GITHUB_TOKEN}
SLACK_WEBHOOK_URL=${SLACK_WEBHOOK_URL}
GITLAB_ROOT_PASSWORD=${GITLAB_ROOT_PASSWORD}
GITLAB_TOKEN=${GITLAB_TOKEN}
K8S_GITLAB_TOKEN=${K8S_GITLAB_TOKEN}
ARGOCD_TOKEN=${ARGOCD_TOKEN}
EOF
  chmod 600 .env
}

COMPOSE="docker compose"

# ── 1. Prérequis ──────────────────────────────────────────────────────────────

command -v docker >/dev/null || fail "docker est requis"
docker compose version >/dev/null 2>&1 || fail "docker compose v2 est requis"
command -v curl >/dev/null || fail "curl est requis"
command -v jq >/dev/null || fail "jq est requis (https://jqlang.org)"
ok "docker, docker compose, curl, jq"

if command -v free >/dev/null 2>&1; then
  avail=$(free -m | awk '/^Mem:/ {print $7}')
  [ "${avail:-0}" -lt 4000 ] && warn "RAM disponible : ${avail} Mo ; GitLab CE en demande ~4 Go, ça peut être lent"
fi

# Un port pris par autre chose que la démo elle-même = conflit
running=$($COMPOSE ps --services --status running 2>/dev/null || true)
if [ -z "$running" ] && command -v ss >/dev/null 2>&1; then
  vars="GITLAB_PORT REGISTRY_PORT GITLAB_SSH_PORT SYMPHONY_PORT KEYCLOAK_PORT VAULT_PORT DOCKER_HTTP_PORT"
  [ "$K8S" = true ] && vars="$vars K8S_HTTP_PORT ARGOCD_PORT K8S_API_PORT"
  for v in $vars; do
    p=${!v}
    ss -ltn | awk '{print $4}' | grep -q ":${p}\$" \
      && fail "port ${p} déjà utilisé ; en choisir un autre, ex. ${v}=1${p: -4} ./demo/up.sh"
  done
fi

write_env

# Realm Keycloak : les URL de retour dépendent des ports des applications
mkdir -p keycloak/import
# (Symphony, GitLab), comme le secret du client gitlab
sed -e "s|__SYMPHONY_URL__|${SYMPHONY_URL}|g" -e "s|__GITLAB_URL__|${GITLAB_URL}|g" \
  -e "s|__GITLAB_OIDC_SECRET__|${GITLAB_OIDC_SECRET}|g" -e "s|__DIRECTORY_SECRET__|${DIRECTORY_SECRET}|g" \
  keycloak/realm-symphony.template.json > keycloak/import/realm-symphony.json
chmod 600 keycloak/import/realm-symphony.json

# ── 2. Infra ──────────────────────────────────────────────────────────────────

info "Démarrage de PostgreSQL, GitLab CE, du runner, de Keycloak et de Vault…"
$COMPOSE up -d postgres gitlab gitlab-runner keycloak vault >/dev/null

info "Attente de GitLab (3 à 5 min au premier démarrage)…"
for i in $(seq 90); do
  curl -sf -o /dev/null "$GITLAB_URL/users/sign_in" && break
  [ "$i" = 90 ] && fail "GitLab ne répond pas après 15 min : $COMPOSE logs gitlab"
  printf "."; sleep 10
done
echo
ok "GitLab prêt : $GITLAB_URL"

# ── 3. Initialisation de GitLab ──────────────────────────────────────────────

api() { curl -s -H "PRIVATE-TOKEN: $GITLAB_TOKEN" "$@"; }

if [ -n "$GITLAB_TOKEN" ] && [ "$(api -o /dev/null -w '%{http_code}' "$GITLAB_URL/api/v4/user")" = 200 ]; then
  ok "Token API déjà en place"
else
  info "Auto DevOps désactivé et token API de root créé (console Rails, ~1 min)…"
  # Auto DevOps : le réglage du compose ne suffit pas sur un volume neuf
  GITLAB_TOKEN=$($COMPOSE exec -T gitlab gitlab-rails runner '
    ApplicationSetting.current.update!(auto_devops_enabled: false)
    root = User.find_by_username("root")
    puts root.personal_access_tokens.create!(name: "symphony-demo", scopes: ["api"], expires_at: 365.days.from_now).token
  ' 2>/dev/null | tail -n1)
  [ -n "$GITLAB_TOKEN" ] || fail "création du token impossible : $COMPOSE logs gitlab"
  write_env
  ok "Token API créé (dans demo/.env)"
fi

# Webhooks vers Symphony (http://symphony:8080, adresse privée) : GitLab les
# refuse par défaut
api -X PUT "$GITLAB_URL/api/v4/application/settings" \
  -d "allow_local_requests_from_web_hooks_and_services=true" | jq -e .id >/dev/null \
  || fail "réglage des webhooks de GitLab impossible"
ok "Webhooks de GitLab vers Symphony autorisés"

urlenc() { jq -rn --arg s "$1" '$s|@uri'; }

# Groupes : platform pour les repos de la plateforme (équipe plateforme),
# apps pour les projets créés par Symphony (ouverts aux développeurs),
# services pour ceux d'avant Symphony (découverts par leur fiche)
group_id() { api "$GITLAB_URL/api/v4/groups/$1" | jq -r '.id // empty'; }
ensure_group() {
  local path=$1 description=$2
  if [ -n "$(group_id "$path")" ]; then
    ok "Groupe $path déjà présent"
    return
  fi
  api -X POST "$GITLAB_URL/api/v4/groups" -d "name=$path" -d "path=$path" \
    -d "visibility=private" --data-urlencode "description=$description" \
    | jq -e .id >/dev/null || fail "création du groupe $path impossible"
  ok "Groupe $path créé"
}
ensure_group platform "Configuration de Symphony : stacks, repo de déploiement"
ensure_group apps "Projets créés par Symphony"
ensure_group services "Services existants, d'avant Symphony (découverts par leur fiche)"

# Sans GITHUB_TOKEN, la démo reste locale : les blocs « github:début … github:fin »
# de la configuration et les stacks GitHub ne sont pas poussés ; avec
# --no-k8s, de même pour « k8s:début … k8s:fin » (runtime argocd-k3s) et le
# la stack api-rest-go-k8s ; sans SLACK_WEBHOOK_URL, de même pour
# « slack:début … slack:fin » (notifications)
if [ -n "$GITHUB_TOKEN" ]; then
  ok "GitHub activé (GITHUB_TOKEN) : providers github, github-actions, ghcr et stacks *-github"
fi
content_of() {
  if [ "$1" != ./symphony.yaml ]; then cat "$1"; return; fi
  local gh="" k8s="" slack=""
  [ -n "$GITHUB_TOKEN" ] || gh='/# github:début/,/# github:fin/d'
  [ "$K8S" = true ] || k8s='/# k8s:début/,/# k8s:fin/d;s/runtime: argocd-k3s # docker-local sans Kubernetes.*/runtime: docker-local/'
  [ -n "$SLACK_WEBHOOK_URL" ] || slack='/# slack:début/,/# slack:fin/d'
  sed -e "$gh" -e "$k8s" -e "$slack" "$1"
}

# Pousse le contenu de demo/gitlab/<repo>/ dans platform/<repo>, en un commit
seed_repo() {
  local repo=$1 dir=gitlab/$1 path=platform/$1
  if [ "$(api -o /dev/null -w '%{http_code}' "$GITLAB_URL/api/v4/projects/$(urlenc "$path")")" = 200 ]; then
    ok "$path déjà présent"
    return
  fi
  api -X POST "$GITLAB_URL/api/v4/projects" -d "name=$repo" -d "namespace_id=$(group_id platform)" \
    -d "visibility=private" | jq -e .id >/dev/null || fail "création de $path impossible"
  local actions
  actions=$(cd "$dir" && find . -type f | sort | while read -r f; do
    [ -z "$GITHUB_TOKEN" ] && [[ $f == ./stacks/*-github/* ]] && continue
    [ "$K8S" = true ] || [[ $f != ./stacks/*-k8s/* ]] || continue
    jq -n --arg p "${f#./}" --arg c "$(content_of "$f"; echo x)" \
      '{action: "create", file_path: $p, content: ($c | rtrimstr("x"))}'
  done | jq -s .)
  jq -n --argjson a "$actions" \
    '{branch: "main", commit_message: "feat: contenu initial de la démo [symphony]", actions: $a}' \
    | api -X POST -H "Content-Type: application/json" --data @- \
      "$GITLAB_URL/api/v4/projects/$(urlenc "$path")/repository/commits" \
    | jq -e .id >/dev/null || fail "push du contenu de $path impossible"
  ok "$path créé ($(echo "$actions" | jq length) fichiers)"
}
seed_repo symphony-config
seed_repo symphony-stacks
seed_repo symphony-deployments

# Comptes du realm Keycloak : créés ici avec leur e-mail, GitLab les lie à
# Keycloak à la première connexion (bouton « Keycloak »). Droits : alice
# (admin) tient la plateforme, lina (lead) et bob (developer) travaillent
# dans apps et services, carol (viewer) y lit ; dave n'a accès à rien.
# Niveaux GitLab : 20 Reporter, 30 Developer, 40 Maintainer, 50 Owner
ensure_member() {
  local group=$1 user_id=$2 level=$3
  api -X POST "$GITLAB_URL/api/v4/groups/$group/members" -d "user_id=$user_id" -d "access_level=$level" >/dev/null
  api -X PUT "$GITLAB_URL/api/v4/groups/$group/members/$user_id" -d "access_level=$level" >/dev/null
}
for u in alice:Alice_Admin lina:Lina_Lead bob:Bob_Developer carol:Carol_Viewer dave:Dave_SansRole; do
  username=${u%%:*} name=${u#*:}
  id=$(api "$GITLAB_URL/api/v4/users?username=$username" | jq -r '.[0].id // empty')
  if [ -z "$id" ]; then
    id=$(api -X POST "$GITLAB_URL/api/v4/users" -d "username=$username" -d "name=${name/_/ }" \
      -d "email=$username@demo.symphony" -d "password=Sy-$(random 24)" -d "skip_confirmation=true" \
      | jq -r '.id // empty')
    [ -n "$id" ] || fail "création du compte GitLab $username impossible"
  fi
  case $username in
    alice) ensure_member platform "$id" 50; ensure_member apps "$id" 50; ensure_member services "$id" 50 ;;
    lina)  ensure_member apps "$id" 40; ensure_member services "$id" 40 ;;
    bob)   ensure_member apps "$id" 30; ensure_member services "$id" 30 ;;
    carol) ensure_member apps "$id" 20; ensure_member services "$id" 20 ;;
  esac
done
ok "Comptes GitLab alice, lina, bob, carol, dave (connexion par Keycloak) et leurs droits"

if [ "$(api "$GITLAB_URL/api/v4/runners/all" | jq 'any(.[]?; .online)')" = true ]; then
  ok "Runner déjà enregistré"
else
  info "Enregistrement du runner…"
  runner_token=$(api -X POST "$GITLAB_URL/api/v4/user/runners" \
    -d "runner_type=instance_type" -d "run_untagged=true" -d "description=symphony-demo" | jq -r '.token // empty')
  [ -n "$runner_token" ] || fail "création du runner impossible"
  # Réseau hôte : les jobs joignent GitLab et le registry sur localhost,
  # comme le daemon Docker qui construit et pousse les images
  $COMPOSE exec -T gitlab-runner gitlab-runner register --non-interactive \
    --url "http://gitlab:${GITLAB_PORT}" --token "$runner_token" \
    --executor docker --docker-image alpine:latest \
    --docker-volumes /var/run/docker.sock:/var/run/docker.sock \
    --docker-network-mode host >/dev/null \
    || fail "enregistrement du runner impossible : $COMPOSE logs gitlab-runner"
  ok "Runner enregistré"
fi

# ── 4. Kubernetes : k3s et Argo CD ────────────────────────────────────────────

kube() { $COMPOSE exec -T k3s kubectl "$@"; }

if [ "$K8S" = true ]; then
  # Jeton en lecture seule pour le cluster : containerd tire les images du
  # registry, Argo CD lit platform/symphony-deployments
  if [ -n "$K8S_GITLAB_TOKEN" ] && curl -sf -o /dev/null -u "root:$K8S_GITLAB_TOKEN" \
      "$GITLAB_URL/platform/symphony-deployments.git/info/refs?service=git-upload-pack"; then
    ok "Jeton de lecture du cluster déjà en place"
  else
    root_id=$(api "$GITLAB_URL/api/v4/user" | jq -r .id)
    K8S_GITLAB_TOKEN=$(api -X POST "$GITLAB_URL/api/v4/users/$root_id/personal_access_tokens" \
      -d "name=symphony-k8s" -d "scopes[]=read_registry" -d "scopes[]=read_repository" \
      -d "expires_at=$(date -d '+364 days' +%F)" | jq -r '.token // empty')
    [ -n "$K8S_GITLAB_TOKEN" ] || fail "création du jeton de lecture du cluster impossible"
    write_env
    ok "Jeton de lecture du cluster créé (read_registry, read_repository)"
  fi

  # Registry de GitLab vu par containerd : en HTTP, avec ce jeton
  mkdir -p k3s/output
  registries="# Écrit par demo/up.sh — ne pas versionner (contient un jeton)
mirrors:
  \"localhost:${REGISTRY_PORT}\":
    endpoint: [\"http://localhost:${REGISTRY_PORT}\"]
configs:
  \"localhost:${REGISTRY_PORT}\":
    auth:
      username: root
      password: ${K8S_GITLAB_TOKEN}"
  restart_k3s=false
  if [ "$(cat k3s/registries.yaml 2>/dev/null)" != "$registries" ]; then
    echo "$registries" > k3s/registries.yaml
    chmod 600 k3s/registries.yaml
    restart_k3s=true
  fi

  info "Démarrage de Kubernetes (k3s)…"
  $COMPOSE --profile k8s up -d k3s gitlab-proxy >/dev/null
  [ "$restart_k3s" = true ] && $COMPOSE --profile k8s restart k3s >/dev/null
  for i in $(seq 60); do
    kube get --raw=/readyz >/dev/null 2>&1 && break
    [ "$i" = 60 ] && fail "k3s ne répond pas : $COMPOSE logs k3s"
    sleep 3
  done
  sed "s|https://127.0.0.1:6443|https://localhost:${K8S_API_PORT}|" k3s/output/kubeconfig.yaml > k3s/kubeconfig.yaml
  ok "Kubernetes prêt (KUBECONFIG=demo/k3s/kubeconfig.yaml)"

  info "Installation d'Argo CD ${ARGOCD_VERSION} (1 à 2 min)…"
  kube create namespace argocd --dry-run=client -o yaml | kube apply -f - >/dev/null
  curl -sfL "https://raw.githubusercontent.com/argoproj/argo-cd/${ARGOCD_VERSION}/manifests/install.yaml" \
    | kube apply -n argocd --server-side --force-conflicts -f - >/dev/null \
    || fail "installation d'Argo CD impossible"
  kube apply --server-side --force-conflicts --field-manager=symphony-demo -f - < k3s/argocd-config.yaml >/dev/null
  # Accès au repo de déploiement (le jeton reste dans le cluster, pas dans Git)
  kube -n argocd create secret generic symphony-deployments-repo \
    --from-literal=type=git \
    --from-literal=url="http://k3s:${GITLAB_PORT}/platform/symphony-deployments.git" \
    --from-literal=username=root --from-literal=password="$K8S_GITLAB_TOKEN" \
    --dry-run=client -o yaml \
    | kube label --local -f - argocd.argoproj.io/secret-type=repository -o yaml \
    | kube apply -f - >/dev/null
  # server.insecure n'est lu qu'au démarrage
  kube -n argocd rollout restart deployment/argocd-server >/dev/null
  for d in deployment/argocd-server deployment/argocd-repo-server statefulset/argocd-application-controller; do
    kube -n argocd rollout status "$d" --timeout=300s >/dev/null || fail "Argo CD ne démarre pas ($d)"
  done
  for i in $(seq 60); do
    curl -sf -o /dev/null "$ARGOCD_URL/healthz" && break
    [ "$i" = 60 ] && fail "Argo CD ne répond pas sur $ARGOCD_URL"
    sleep 2
  done

  if [ -n "$ARGOCD_TOKEN" ] && curl -sf -o /dev/null -H "Authorization: Bearer $ARGOCD_TOKEN" "$ARGOCD_URL/api/v1/applications"; then
    ok "Jeton Argo CD de Symphony déjà en place"
  else
    admin_pw=$(kube -n argocd get secret argocd-initial-admin-secret -o jsonpath='{.data.password}' | base64 -d)
    session=$(jq -n --arg p "$admin_pw" '{username: "admin", password: $p}' \
      | curl -sf -H "Content-Type: application/json" --data @- "$ARGOCD_URL/api/v1/session" | jq -r '.token // empty')
    [ -n "$session" ] || fail "connexion admin à Argo CD impossible"
    ARGOCD_TOKEN=$(curl -sf -X POST -H "Authorization: Bearer $session" -H "Content-Type: application/json" \
      -d '{"id": "symphony-demo"}' "$ARGOCD_URL/api/v1/account/symphony/token" | jq -r '.token // empty')
    [ -n "$ARGOCD_TOKEN" ] || fail "création du jeton Argo CD de Symphony impossible"
    write_env
    ok "Compte Argo CD de Symphony et son jeton créés"
  fi
  ok "Argo CD prêt : $ARGOCD_URL"

  # External Secrets Operator : lit dans Vault les secrets des applis déployées
  # en GitOps (ExternalSecret écrites par Symphony, aucune valeur dans Git).
  # Installé par le contrôleur Helm intégré à k3s.
  kube apply -f - >/dev/null <<EOF
apiVersion: helm.cattle.io/v1
kind: HelmChart
metadata:
  name: external-secrets
  namespace: kube-system
spec:
  repo: https://charts.external-secrets.io
  chart: external-secrets
  version: ${ESO_CHART_VERSION}
  targetNamespace: external-secrets
  createNamespace: true
EOF
  ok "External Secrets Operator ${ESO_CHART_VERSION} en cours d'installation"

  # CloudNativePG : l'opérateur des bases PostgreSQL que créent les stacks avec
  # infra (Cluster dans le repo du service, appliqué par Argo CD)
  kube apply -f - >/dev/null <<EOF
apiVersion: helm.cattle.io/v1
kind: HelmChart
metadata:
  name: cloudnative-pg
  namespace: kube-system
spec:
  repo: https://cloudnative-pg.github.io/charts
  chart: cloudnative-pg
  version: ${CNPG_CHART_VERSION}
  targetNamespace: cnpg-system
  createNamespace: true
EOF
  ok "CloudNativePG ${CNPG_CHART_VERSION} en cours d'installation"

  # Observabilité : Prometheus scrute les pods annotés prometheus.io/scrape
  # (posées par Symphony quand la fiche déclare ses métriques) et reprend
  # leurs labels (symphony/project → symphony_project) ; Alloy envoie à Loki
  # les journaux des pods des services, lus dans /var/log/pods (par sondage :
  # suivre les journaux par l'API épuise vite les instances inotify d'une
  # machine qui fait tourner beaucoup de conteneurs). Symphony les lit sur les
  # NodePort 30090 (Prometheus) et 30100 (Loki).
  kube apply -f - >/dev/null <<EOF
apiVersion: helm.cattle.io/v1
kind: HelmChart
metadata:
  name: prometheus
  namespace: kube-system
spec:
  repo: https://prometheus-community.github.io/helm-charts
  chart: prometheus
  version: ${PROMETHEUS_CHART_VERSION}
  targetNamespace: monitoring
  createNamespace: true
  valuesContent: |-
    alertmanager: {enabled: false}
    kube-state-metrics: {enabled: false}
    prometheus-node-exporter: {enabled: false}
    prometheus-pushgateway: {enabled: false}
    configmapReload: {prometheus: {enabled: false}}
    server:
      retention: 7d
      global: {scrape_interval: 15s, evaluation_interval: 15s}
      persistentVolume: {enabled: false}
      service: {type: NodePort, nodePort: 30090}
---
apiVersion: helm.cattle.io/v1
kind: HelmChart
metadata:
  name: loki
  namespace: kube-system
spec:
  repo: https://grafana.github.io/helm-charts
  chart: loki
  version: ${LOKI_CHART_VERSION}
  targetNamespace: monitoring
  createNamespace: true
  valuesContent: |-
    deploymentMode: SingleBinary
    loki:
      auth_enabled: false
      commonConfig: {replication_factor: 1}
      storage: {type: filesystem}
      schemaConfig:
        configs:
          - from: "2024-04-01"
            store: tsdb
            object_store: filesystem
            schema: v13
            index: {prefix: loki_index_, period: 24h}
    singleBinary:
      replicas: 1
      persistence: {size: 1Gi} # stockage local de k3s (local-path)
    backend: {replicas: 0}
    read: {replicas: 0}
    write: {replicas: 0}
    chunksCache: {enabled: false}
    resultsCache: {enabled: false}
    gateway: {enabled: false}
    lokiCanary: {enabled: false}
    test: {enabled: false}
---
apiVersion: helm.cattle.io/v1
kind: HelmChart
metadata:
  name: alloy
  namespace: kube-system
spec:
  repo: https://grafana.github.io/helm-charts
  chart: alloy
  version: ${ALLOY_CHART_VERSION}
  targetNamespace: monitoring
  createNamespace: true
  valuesContent: |-
    controller: {type: daemonset}
    alloy:
      mounts: {varlog: true}
      configMap:
        content: |-
          discovery.kubernetes "pods" {
            role = "pod"
          }
          discovery.relabel "symphony" {
            targets = discovery.kubernetes.pods.targets
            rule {
              source_labels = ["__meta_kubernetes_pod_label_symphony_project"]
              regex         = ".+"
              action        = "keep"
            }
            rule {
              source_labels = ["__meta_kubernetes_pod_label_symphony_project"]
              target_label  = "symphony_project"
            }
            rule {
              source_labels = ["__meta_kubernetes_pod_label_symphony_environment"]
              target_label  = "symphony_environment"
            }
            rule {
              source_labels = ["__meta_kubernetes_namespace"]
              target_label  = "namespace"
            }
            rule {
              source_labels = ["__meta_kubernetes_pod_name"]
              target_label  = "pod"
            }
            rule {
              source_labels = ["__meta_kubernetes_pod_uid", "__meta_kubernetes_pod_container_name"]
              separator     = "/"
              target_label  = "__path__"
              replacement   = "/var/log/pods/*\$1/*.log"
            }
          }
          local.file_match "pods" {
            path_targets = discovery.relabel.symphony.output
          }
          loki.source.file "pods" {
            targets    = local.file_match.pods.targets
            forward_to = [loki.process.cri.receiver]
          }
          loki.process "cri" {
            stage.cri {}
            forward_to = [loki.write.default.receiver]
          }
          loki.write "default" {
            endpoint {
              url = "http://loki.monitoring:3100/loki/api/v1/push"
            }
          }
EOF
  ok "Prometheus ${PROMETHEUS_CHART_VERSION}, Loki ${LOKI_CHART_VERSION} et Alloy ${ALLOY_CHART_VERSION} en cours d'installation"
else
  warn "Sans Kubernetes (--no-k8s) : seul le runtime docker-local est utilisable"
fi

# ── 5. Keycloak ───────────────────────────────────────────────────────────────

for i in $(seq 60); do
  curl -sf -o /dev/null "$KEYCLOAK_URL/realms/symphony/.well-known/openid-configuration" && break
  [ "$i" = 60 ] && fail "Keycloak ne répond pas : $COMPOSE logs keycloak"
  sleep 3
done
ok "Keycloak prêt : $KEYCLOAK_URL (realm symphony)"

# ── 6. Vault ──────────────────────────────────────────────────────────────────

vault() { curl -s -H "X-Vault-Token: $VAULT_ROOT_TOKEN" "$@"; }
for i in $(seq 30); do
  curl -sf -o /dev/null "$VAULT_URL/v1/sys/health" && break
  [ "$i" = 30 ] && fail "Vault ne répond pas : $COMPOSE logs vault"
  sleep 2
done

# Secrets de Symphony (KV v2, montage secret/ du mode dev). Sans Kubernetes
# ni GitHub, une valeur factice : la configuration y fait référence.
put_secret() {
  local path=$1; shift
  jq -n '$ARGS.named | {data: .}' "$@" \
    | vault -X POST -H "Content-Type: application/json" --data @- "$VAULT_URL/v1/secret/data/$path" \
    | jq -e '.data.version' >/dev/null || fail "écriture du secret $path dans Vault impossible"
}
put_secret symphony/gitlab --arg token "$GITLAB_TOKEN"
put_secret symphony/argocd --arg token "${ARGOCD_TOKEN:-sans-kubernetes}"
put_secret symphony/github --arg token "${GITHUB_TOKEN:-sans-github}"
put_secret symphony/webhook --arg secret "$WEBHOOK_SECRET"
put_secret symphony/keycloak --arg directory_secret "$DIRECTORY_SECRET"
put_secret symphony/notifications --arg webhook_url "${SLACK_WEBHOOK_URL:-https://sans-slack.invalid}"
# Secret d'application (démo) : référencé par la fiche de payment-api
put_secret apps/payment-api/db --arg password "$APP_DB_PASSWORD"

# AppRole de Symphony : lecture seule de secret/symphony/* (ses jetons) ;
# secret/apps/* en lecture (secrets des applis, résolus au déploiement sur
# Docker) et en écriture (les équipes y écrivent depuis Symphony, app_secrets)
approle_login() {
  jq -n --arg r "$VAULT_ROLE_ID" --arg s "$VAULT_SECRET_ID" '{role_id: $r, secret_id: $s}' \
    | curl -sf --data @- "$VAULT_URL/v1/auth/approle/login" | jq -e .auth.client_token >/dev/null 2>&1
}
jq -n '{policy: "path \"secret/data/symphony/*\" { capabilities = [\"read\"] }\npath \"secret/data/apps/*\" { capabilities = [\"create\", \"read\", \"update\", \"delete\"] }\npath \"secret/metadata/apps/*\" { capabilities = [\"list\", \"read\", \"delete\"] }"}' \
  | vault -X PUT --data @- "$VAULT_URL/v1/sys/policies/acl/symphony" >/dev/null
if [ -n "$VAULT_ROLE_ID" ] && approle_login; then
  ok "AppRole de Symphony déjà en place"
else
  vault "$VAULT_URL/v1/sys/auth" | jq -e '."approle/"' >/dev/null \
    || vault -X POST -d '{"type":"approle"}' "$VAULT_URL/v1/sys/auth/approle" >/dev/null
  vault -X POST -d '{"token_policies":"symphony","token_ttl":"1h","token_max_ttl":"24h"}' \
    "$VAULT_URL/v1/auth/approle/role/symphony" >/dev/null
  VAULT_ROLE_ID=$(vault "$VAULT_URL/v1/auth/approle/role/symphony/role-id" | jq -r '.data.role_id // empty')
  VAULT_SECRET_ID=$(vault -X POST "$VAULT_URL/v1/auth/approle/role/symphony/secret-id" | jq -r '.data.secret_id // empty')
  [ -n "$VAULT_ROLE_ID" ] && [ -n "$VAULT_SECRET_ID" ] && approle_login || fail "création de l'AppRole de Symphony impossible"
  write_env
  ok "AppRole de Symphony créé (lecture de secret/symphony/*, secrets des applis sous secret/apps/*)"
fi
ok "Vault prêt : $VAULT_URL (secrets de Symphony sous secret/symphony/, des applis sous secret/apps/)"

if [ "$K8S" = true ]; then
  # External Secrets : un jeton Vault en lecture seule sur secret/apps/*, et le
  # ClusterSecretStore symphony-vault que référencent les ExternalSecret
  jq -n '{policy: "path \"secret/data/apps/*\" { capabilities = [\"read\"] }"}' \
    | vault -X PUT --data @- "$VAULT_URL/v1/sys/policies/acl/apps-read" >/dev/null
  eso_token=$(vault -X POST -d '{"policies":["apps-read"],"period":"768h","no_parent":true}' \
    "$VAULT_URL/v1/auth/token/create" | jq -r '.auth.client_token // empty')
  [ -n "$eso_token" ] || fail "jeton Vault d'External Secrets impossible à créer"
  for i in $(seq 60); do
    kube get crd clustersecretstores.external-secrets.io >/dev/null 2>&1 && break
    [ "$i" = 60 ] && fail "External Secrets Operator ne s'installe pas : kubectl -n external-secrets get pods"
    sleep 5
  done
  kube -n external-secrets rollout status deployment/external-secrets-webhook --timeout=300s >/dev/null \
    || fail "External Secrets Operator ne démarre pas"
  kube -n external-secrets create secret generic vault-eso-token --from-literal=token="$eso_token" \
    --dry-run=client -o yaml | kube apply -f - >/dev/null
  kube apply -f - >/dev/null <<EOF
apiVersion: external-secrets.io/v1
kind: ClusterSecretStore
metadata:
  name: symphony-vault
spec:
  provider:
    vault:
      server: http://k3s:8200
      path: secret
      version: v2
      auth:
        tokenSecretRef:
          name: vault-eso-token
          namespace: external-secrets
          key: token
EOF
  ok "External Secrets branché sur Vault (ClusterSecretStore symphony-vault, lecture de secret/apps/*)"

  for i in $(seq 60); do
    kube get crd clusters.postgresql.cnpg.io >/dev/null 2>&1 && break
    [ "$i" = 60 ] && fail "CloudNativePG ne s'installe pas : kubectl -n cnpg-system get pods"
    sleep 5
  done
  kube -n cnpg-system rollout status deployment/cloudnative-pg --timeout=300s >/dev/null \
    || fail "CloudNativePG ne démarre pas"
  ok "CloudNativePG prêt (bases PostgreSQL de l'infra des stacks)"

  # Loki sur un NodePort, pour Symphony (le chart n'en propose pas en mono-binaire)
  kube apply -f - >/dev/null <<EOF
apiVersion: v1
kind: Service
metadata:
  name: loki-nodeport
  namespace: monitoring
spec:
  type: NodePort
  selector:
    app.kubernetes.io/name: loki
    app.kubernetes.io/component: single-binary
  ports:
    - {name: http, port: 3100, targetPort: 3100, nodePort: 30100}
EOF
  for i in $(seq 60); do
    kube -n monitoring get deployment/prometheus-server statefulset/loki daemonset/alloy >/dev/null 2>&1 && break
    [ "$i" = 60 ] && fail "Prometheus, Loki ou Alloy ne s'installent pas : kubectl -n monitoring get pods"
    sleep 5
  done
  kube -n monitoring rollout status deployment/prometheus-server --timeout=300s >/dev/null \
    && kube -n monitoring rollout status statefulset/loki --timeout=300s >/dev/null \
    && kube -n monitoring rollout status daemonset/alloy --timeout=300s >/dev/null \
    || fail "Prometheus, Loki ou Alloy ne démarrent pas : kubectl -n monitoring get pods"
  ok "Observabilité prête (Prometheus et Loki pour les services sur Kubernetes)"
fi

# ── 7. Symphony ───────────────────────────────────────────────────────────────

info "Démarrage de Symphony ($SYMPHONY_IMAGE)…"
$COMPOSE --profile symphony up -d symphony >/dev/null
# L'API exige une session : on vérifie avec un jeton de carol (viewer)
token=$(curl -sf -d grant_type=password -d client_id=symphony -d username=carol -d password=carol \
  "$KEYCLOAK_URL/realms/symphony/protocol/openid-connect/token" | jq -r .access_token)
[ -n "$token" ] && [ "$token" != null ] || fail "jeton de démo impossible à obtenir auprès de Keycloak"
count() { curl -sf -H "Authorization: Bearer $token" "$SYMPHONY_URL/api/v1/$1" 2>/dev/null | jq length 2>/dev/null || echo 0; }
for i in $(seq 60); do
  n=$(count stacks)
  [ "${n:-0}" -gt 0 ] && break
  [ "$i" = 60 ] && fail "Symphony n'a pas chargé les stacks : $COMPOSE logs symphony"
  sleep 2
done
ok "Symphony prêt : $n stacks au catalogue"

# ── 8. Projets de démo ────────────────────────────────────────────────────────

if [ "$SEED" = true ]; then
  ./seed.sh "$K8S" || warn "projets de démo incomplets : voir la page Activité de Symphony, puis relancer ./demo/up.sh"
else
  warn "Sans projets de démo (--no-seed)"
fi

cat <<EOF

$(echo -e "${GREEN}Démo prête${NC}")

  Symphony   $SYMPHONY_URL
             alice (admin) · bob (developer) · carol (viewer) · dave (sans rôle)
             mot de passe = identifiant
  GitLab     $GITLAB_URL   bouton « Keycloak », mêmes comptes ; root / $GITLAB_ROOT_PASSWORD
             groupes platform (config de Symphony) et apps (projets)
  Keycloak   $KEYCLOAK_URL/admin   (admin / $KEYCLOAK_ADMIN_PASSWORD)
  Vault      $VAULT_URL/ui   (jeton root : $VAULT_ROOT_TOKEN ; secrets sous secret/symphony/)
EOF
if [ "$K8S" = true ]; then
  cat <<EOF
  Argo CD    $ARGOCD_URL   (admin / $(kube -n argocd get secret argocd-initial-admin-secret -o jsonpath='{.data.password}' | base64 -d))
  Services   http://<service>.localhost:$K8S_HTTP_PORT   (runtime argocd-k3s)
  kubectl    KUBECONFIG=demo/k3s/kubeconfig.yaml kubectl get pods -n symphony-apps
EOF
fi
cat <<EOF
  Services   http://<service>-<env>.localhost:$DOCKER_HTTP_PORT   (runtime docker-local, Traefik)
  Métriques  $SYMPHONY_URL/metrics

  Scénario : demo/SCENARIO.md      Arrêt : ./demo/down.sh

EOF
