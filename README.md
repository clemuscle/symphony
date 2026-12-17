# Symphony

[![CI](https://github.com/clemuscle/symphony/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/clemuscle/symphony/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/clemuscle/symphony)](https://github.com/clemuscle/symphony/releases)

**Une Internal Developer Platform en Go** : un développeur crée un service prêt pour la
production en un clic, à partir d'une *stack* validée par l'équipe plateforme. Repo,
code, CI, image, déploiement et fiche de catalogue : Symphony s'appuie sur les outils
existants (GitLab ou GitHub, leur CI, un registry, Docker, Argo CD, Vault, Keycloak) au lieu
de les remplacer.

![Démo : de la stack au service déployé](documentation/demo.gif)

## Ce que fait Symphony

- **Stacks** : un modèle de projet (squelette de code, Dockerfile, tests, pipeline CI,
  chart Helm ou base Kustomize) et son **formulaire borné** (choix, valeurs verrouillées
  par l'équipe plateforme, champs conditionnels, validés en JSON Schema) devient un repo
  GitLab ou GitHub qui se construit tout seul (GitLab CI ou GitHub Actions, image dans le
  registry GitLab ou sur GHCR). Une stack peut porter **son infra** : une base PostgreSQL
  par environnement (CloudNativePG), appliquée en GitOps avec le service et supprimée
  avec lui, sans qu'aucun identifiant ne passe par Symphony. Un **catalogue officiel** est embarqué (Go, Python,
  Node.js, worker) ; ajouter une stack à soi, c'est pousser un dossier dans un repo Git :
  elle est disponible en moins de 15 s, sans redémarrage.
- **Projets et leur fiche** : équipe, criticité, SLO, dépendances, liens et actions Day-2
  de chaque service, dans un `catalog-info.yaml` à la racine de son propre repo, que son
  équipe tient à jour comme le reste du code. La page Projets les réunit avec le repo, les
  pipelines et l'URL où chaque service répond.
- **Déploiement sur Kubernetes en GitOps** : Symphony commite les manifests du service dans
  un repo de déploiement et crée l'`Application` Argo CD ; Argo CD applique, corrige les
  dérives, et l'UI affiche son état (Synced, Healthy). Symphony n'a aucun accès au cluster.
- **Environnements et promotion** : staging, puis production protégée, où l'on ne fait que
  **promouvoir** l'image qui tourne saine en staging, d'un runtime à l'autre. Les variables
  de chaque environnement vivent dans la fiche du projet ; ses secrets viennent de Vault
  (External Secrets sur Kubernetes, jamais de valeur dans Git).
- **Déploiement Docker** pour aller vite en local : port stable d'une version à l'autre,
  bascule quand la nouvelle version est `healthy` (le `HEALTHCHECK` de l'image), retour
  automatique à l'ancienne sinon.
- **Opérations suivies en direct** : création, déploiement, suppression et actions Day-2
  sont des tâches qui survivent à un redémarrage ; l'UI montre chaque étape en temps réel
  (Server-Sent Events), poussée par les webhooks de pipeline de GitLab.
- **Plateforme pilotée par Git** : la configuration elle-même (providers, repos) est lue
  dans Git et appliquée à chaud ; une version invalide est refusée et l'ancienne reste en
  place. La page **Administration** dit ce qui est chargé, ce qui est refusé et pourquoi,
  et vérifie chaque provider ; `symphony validate` contrôle configuration et stacks
  avant le push, en local ou en CI.
- **Sécurisé** : connexion OIDC (Keycloak en démo, tout fournisseur OIDC), rôles
  `viewer` / `developer` / `lead` / `admin` déduits des groupes de l'annuaire, **droits par
  équipe** (on ne déploie que les projets de ses équipes), audit de qui a fait quoi. En démo, GitLab
  se connecte au même Keycloak : un seul compte pour les deux.
- **Exploiter** : les équipes écrivent les **secrets** de leurs applis sans accès au
  coffre ; chaque environnement montre son **trafic, ses erreurs, sa latence et ses SLO**
  (Prometheus) et ses **journaux** (Loki) ; un hôte **Docker** de production se pilote à
  distance en TLS, ses services derrière **Traefik**.
- **Gouvernance** : un environnement peut demander l'**accord d'un lead** de l'équipe ;
  l'équipe est prévenue dans **Slack ou Teams** ; la page **Versions** montre quelle version
  tourne où, et un clic **revient à la précédente**.
- **Aucun secret dans la configuration** : elle désigne ses jetons par référence
  (`secret://vault/symphony/gitlab#token`), lus dans Vault (AppRole) et relus à chaud
  après une rotation.
- **Tout est un provider** : SCM, CI, registry, runtime, secrets, identité et
  notifications ont chacun leur interface et leur section de configuration ; l'annuaire
  Keycloak propose les équipes propriétaires à la création d'un projet.
- **Observable** : `/metrics` Prometheus sur l'API, chaque appel à GitLab, GitHub ou Docker
  et chaque rechargement depuis Git.

## Essayer

**En une minute, sans rien installer** : le [mode visite](https://clemuscle.github.io/symphony/),
la vraie interface sur des données capturées en démo, en lecture seule.

**Sur ta forge**, en trois commandes : le [quickstart](quickstart/README.md) lance
Symphony et PostgreSQL en Docker Compose, branchés sur gitlab.com, une GitLab
auto-hébergée ou GitHub, avec les stacks officielles ; les projets créés tournent en
conteneurs sur la machine.

**La démo complète**, sur ta machine. Prérequis : Docker avec Compose v2, `curl`, `jq`, ~6 Go de RAM libres (GitLab, Keycloak,
Vault, k3s et Argo CD ; `--no-k8s` en économise 1,5 Go).

```bash
git clone https://github.com/clemuscle/symphony.git && cd symphony
./demo/up.sh        # GitLab CE, runner, Keycloak, Vault, PostgreSQL, k3s + Argo CD, Symphony, projets de démo (15 min la 1re fois)
```

Le script affiche les URL et identifiants. Comptes de démo, pour Symphony comme pour
GitLab (bouton « Keycloak ») et mot de passe = identifiant : `alice` (admin), `lina`
(lead de l'équipe de bob), `bob` (developer), `carol` (viewer), `dave` (sans rôle). Trois projets de trois équipes sont
déjà créés depuis les stacks, déployés en staging et, pour deux d'entre eux, promus
en production sur Kubernetes, avec leur repo, leurs pipelines et leur URL (`--no-seed`
pour partir de zéro). Suivre ensuite le [scénario de démo](demo/SCENARIO.md)
(15 min). Ports déjà pris ? `up.sh` dit lequel, et comment le changer
(`K8S_API_PORT=16443 ./demo/up.sh`, par exemple).
Avec `GITHUB_TOKEN=<jeton> ./demo/up.sh`, la démo ajoute GitHub et les stacks
`api-rest-go-github` et `api-rest-python-github` (repo dans ton compte, GitHub Actions, image sur GHCR) ; jeton
classique avec les droits `repo`, `workflow`, `delete_repo` et `read/write/delete:packages`.
Arrêt : `./demo/down.sh` (`--purge` pour tout effacer).

### Installer sur Kubernetes

```bash
kubectl create secret generic symphony \
  --from-literal=DB_PASSWORD=… --from-literal=SESSION_SECRET=… --from-literal=GITLAB_TOKEN=…
helm install symphony ./deploy/helm/symphony --set existingSecret=symphony \
  --set database.host=<postgres> --set-file bootstrap=symphony.yaml
```

Le chart ([deploy/helm/symphony](deploy/helm/symphony)) fait tourner Symphony en non-root,
sur un système de fichiers en lecture seule et sans jeton Kubernetes (il n'appelle jamais
l'API du cluster). PostgreSQL n'est pas fourni. La CI l'installe sur un cluster kind à
chaque commit.

## Architecture

```mermaid
flowchart LR
  UI[SPA Vue 3] -->|REST + cookie de session| API
  UI -.->|connexion| IDP[Keycloak / OIDC]
  API -->|code + PKCE, JWKS| IDP
  subgraph Symphony["Symphony — un binaire Go, ~15 Mo"]
    API[API chi] --> REG[Registry de providers]
    W[configWatcher] -->|remplace d'un bloc| REG
    S[Syncer des fiches]
    T[StackLoader]
  end
  REG --> SCM[GitLab / GitHub]
  REG --> CI[GitLab CI / Actions]
  REG --> IMG[Registry d'images]
  REG --> RT[Docker]
  REG --> ARGO[Argo CD] --> K8S[Kubernetes]
  REG --> SEC[Vault]
  REG --> IDP
  W -. 15 s .-> CFG[(symphony-config<br/>symphony.yaml)]
  S -. 15 s .-> SVC[(repo de chaque projet<br/>catalog-info.yaml)]
  T -. 15 s .-> TPL[(symphony-stacks<br/>stacks/)]
  T --> OFF[[catalogue officiel<br/>embarqué]]
  API --> DB[(PostgreSQL)]
```

L'API est décrite en OpenAPI 3.1 ([internal/api/openapi.yaml](internal/api/openapi.yaml),
servie sur `/api/openapi.yaml`) : chaque route, son rôle minimum et ses réponses ; un test
vérifie qu'elle couvre exactement les routes du serveur.

Chaque outil est derrière une interface Go (`SCMProvider`, `CIProvider`,
`RegistryProvider`, `RuntimeProvider`, `SecretsProvider`, `IdentityProvider`) : pas de
plugins dynamiques, ajouter un outil c'est
implémenter une interface. Détails, flux et décisions :
[documentation/architecture.md](documentation/architecture.md).

## Quelques choix techniques

| Sujet | Choix |
|---|---|
| Configuration à chaud | Un nouveau jeu de providers est construit à côté puis substitué d'un bloc ; les requêtes en cours finissent avec l'ancien. Les composants de longue durée résolvent leur provider à chaque appel. |
| Stacks invalides | Validées au chargement (schéma strict, chemins confinés au dossier de la stack, fichiers présents, CI compatible avec le SCM, paramètres traduits en JSON Schema) ; une stack cassée est refusée seule, raison affichée dans Administration. |
| Bascule de conteneur | Pull **avant** d'arrêter l'ancien ; le nouveau démarre à côté et ne remplace l'ancien qu'une fois `healthy` (`HEALTHCHECK` de l'image ; sans healthcheck, s'il tourne encore après 3 s). |
| Configuration stricte | `symphony.yaml` décodé sans tolérance : chaque type de provider déclare ses clés, une faute de frappe ou une clé requise absente fait refuser la configuration (la précédente reste en place), avec toutes les erreurs d'un coup. Les configurations livrées sont validées par la CI. |
| Erreurs | Le client reçoit l'opération en échec et l'identifiant de requête ; le détail (SQL, réponse brute d'un provider) ne quitte pas les logs. |
| Secrets | Références `secret://<provider>/<chemin>#<clé>` résolues dans une copie de la configuration, tout ou rien : un coffre injoignable laisse la configuration en place. L'empreinte de la configuration résolue détecte une rotation. |
| Authentification | Backend-for-Frontend : Symphony fait le flux OIDC (code + PKCE) et ne donne au navigateur qu'un cookie signé `HttpOnly` ; rôle recalculé à chaque requête depuis les groupes, CSRF bloqué par contrôle d'origine. Jetons `Bearer` pour les scripts. |
| Sécurité des actions | Les entrées d'une action Day-2 sont validées contre leur déclaration, les paramètres d'une stack contre son JSON Schema ; une clé non déclarée est refusée (pas d'injection de variables CI). Les identifiants du registry ne partent que vers le registry qui héberge l'image. |
| Dépendances | API Docker appelée directement sur le socket (pas de SDK), `database/sql` sans ORM, front embarqué avec `go:embed`, image `scratch`. |
| Tâches | Étapes enregistrées en base et rejouables : une création interrompue par un redémarrage reprend sans recréer le repo. L'attente d'une pipeline ne bloque aucun thread : un webhook (ou le sondage de secours) relance la tâche. |
| Métriques | Routes étiquetées par motif chi (séries bornées) ; appels aux providers mesurés par des décorateurs, sans toucher aux implémentations. |

## Développer

```bash
go test -race ./...
cd frontend && npm install && npm run build && cd ..   # front embarqué au prochain go build
go run ./cmd/symphony                                  # lit symphony.yaml (bootstrap) et .env
```

Le `symphony.yaml` local n'est qu'un bootstrap qui pointe vers le repo de configuration ;
sans section `config_source`, il est lu comme une configuration complète (hors ligne).

## Feuille de route

Le cap : [documentation/vision.md](documentation/vision.md), « un Cycloid open source qui
s'administre comme un Backstage facile ».

Fait : v0.1 (binaire unique, `/metrics`, CI et image publiée), v0.2 (démo), v0.3 (OIDC,
rôles, audit), v0.4 (Kubernetes en GitOps avec Argo CD), v0.5 (tâches asynchrones,
webhooks, temps réel), v0.6 (vrais projets de démo, fiche catalogue dans le repo du projet,
connexion unique à GitLab), v0.7 (secrets et identité en providers : Vault, Keycloak et
son annuaire ; GitHub de bout en bout ; bascule Docker sur le `HEALTHCHECK`),
v0.8 (chart Helm testé en CI, configuration stricte, droits par équipe, erreurs masquées),
v0.9 (secrets des applis, environnements et promotion, webhooks GitHub, OpenAPI, mode
visite), v0.10 (finitions), v0.11 (page Administration, `symphony validate`,
configuration de référence, quickstart, licence Apache 2.0), v0.12 (stacks
paramétrables, manifests Helm ou Kustomize fournis par la stack, catalogue officiel),
v0.13 (l'infra avec l'appli : PostgreSQL par CloudNativePG). À venir : import des
services existants, gouvernance par équipe, puis la v1.0, ouverte aux utilisateurs.
Détail : [ROADMAP.md](ROADMAP.md) et [CHANGELOG.md](CHANGELOG.md).

**Stack** : Go 1.27, chi, go-oidc, PostgreSQL, Prometheus client, Vue 3 + Vite, GitLab CE,
Keycloak, Vault, Docker, k3s, Argo CD.

## Licence

[Apache 2.0](LICENSE).
