# Plan lot 1 — Montée de version testée (US-1 à US-5)
Pré-requis lus : `specs/001-montee-de-version/spec.md` (dont « Décisions de l'humain (2026-12-06) »),
vision C3, H3, R2, « Exploitation », « Mode de travail » ; DEX `docs/components/livraison/dex.md` ;
ADR livraison 0001, 0002 ; leçons `process/LSN-0001` (fichier qui cite une commande filtrée par guard.sh :
Write/Edit, jamais heredoc Bash) ; `tests/`, `archi/` vides.
Composant : `livraison` (toutes les US). Séquentiel : chaque US touche `deploy/upgrade/run.sh` et `ci.yml`.

## Décisions (prises ici, raison)
| # | Décision | Raison |
|---|---|---|
| D1 | Version de référence résolue à chaque run : plus haute image `X.Y` (ou `X.Y.Z`) publiée sur GHCR, strictement inférieure à la version du tag en cours sur un pipeline de tag ; surcharge `vars.UPGRADE_FROM` | décision humaine « dernière image publiée » ; pas de valeur en dur à maintenir. Constat 2026-12-06 : GHCR a `0.10`, `0.11`, `0.13`, `0.14`, `0.15` (pas `0.12`) ; la référence est donc `0.15`, pas `0.9` (voir questions) |
| D2 | Chart et config de HEAD pour les deux versions ; SEUL `image.tag` (Helm) / `SYMPHONY_VERSION` (Compose) change | C3 « changer le tag de l'image » ; le chart n'est pas publié (appVersion figée à 0.8), l'admin l'utilise depuis le repo |
| D3 | Image courante = `docker build -t ghcr.io/clemuscle/symphony:courante .` dans le job (chargée dans kind) | « seul le tag change » littéralement : même repository, tag `courante` ; aucun push |
| D4 | Jeu de données inséré par `psql` dans la base de la version de référence (colonnes de `001_init.sql` seulement), vérifié par l'API | créer projets et déploiements par l'API exige forge, CI, registry et runtime réels (hors ligne en CI : impossible) ; les colonnes de 001 existent dans toute version tant que les migrations restent additives, sinon le seed échoue en clair |
| D5 | Vérification = `expected.json` (champs stables) comparé aux réponses de `/api/v1/projects`, `/api/v1/audit`, `/api/v1/releases?project=…` (jq, `-S`) | « retrouvé identique par l'API », donnée manquante nommée ; jq et curl sont fournis par le runner (pas de dépendance nouvelle) |
| D6 | Un script par rôle dans `deploy/upgrade/`, CI réduite à l'appel `run.sh helm|compose` | même parcours Helm et Compose ; YAML lisible |
| D7 | Jobs `upgrade-helm` (« Montée de version (Helm) ») et `upgrade-compose` (« Montée de version (Compose) ») ; `image` en dépend ; requis sur `main` via `scripts/forge-protect.sh` (humain) | décision humaine : l'échec bloque le merge ; rien n'est publié si le test échoue |
| D8 | Retour arrière : `helm upgrade --reuse-values --set image.tag=<réf>` / `SYMPHONY_VERSION=<réf>` (pas `helm rollback`) ; exception par ADR 0002 | « par le seul tag » ; convention CHANGELOG lisible humain + script |
| D9 | Pas de nouvelle action GitHub : `helm/kind-action`, `azure/setup-helm`, `actions/checkout` déjà utilisés | aucune dépendance tierce nouvelle |

Hypothèse à garder en tête : la vision prévoit un compte `admin` local quand il n'y a pas d'OIDC (« Personne
n'est admin sans s'authentifier »). Le jour où il arrive, `check.sh` et `run.sh` devront s'authentifier :
l'US qui l'implémente met à jour `deploy/upgrade/` (à reporter dans son plan).

## Fichiers créés (vue d'ensemble)
| Fichier | US | Rôle |
|---|---|---|
| `deploy/upgrade/reference.sh` | 1 | imprime la version de référence (D1) ; `--pick <courante>` lit des tags sur stdin (testable) |
| `deploy/upgrade/run.sh` | 1→4 | parcours complet, `helm` ou `compose` |
| `deploy/upgrade/selftest.sh` | 1, 4 | tests bash sans réseau ni Docker de `reference.sh --pick` et `rollback-announced.sh` |
| `deploy/upgrade/seed.sql`, `expected.json`, `check.sh` | 2 | jeu de données et vérification |
| `deploy/upgrade/rollback-announced.sh` | 4 | code 0 si la première section `## ` du CHANGELOG contient `### Retour arrière impossible` |

---

# US-1 — Spike H3 : montée Helm depuis le dernier tag publié
Branche : `test/US-1-montee-helm`.

## T1.1 — Résoudre la version de référence         Agent : dev#1   Dépend de : —
Fichiers : `deploy/upgrade/reference.sh` (créé, exécutable), `deploy/upgrade/selftest.sh` (créé, exécutable)
Faire :
- `reference.sh` (`set -euo pipefail`, en-tête en français) :
  - `pick() { ... }` : lit des tags sur stdin, garde `^[0-9]+\.[0-9]+(\.[0-9]+)?$`, si `$1` non vide garde
    les tags `t != $1` tels que `printf '%s\n%s\n' "$t" "$1" | sort -V | head -1` vaut `t`, puis `sort -V | tail -1`.
  - `--pick <courante>` → `pick "<courante>"`, sortie.
  - `UPGRADE_FROM` non vide → l'imprimer, sortie.
  - courante = `${GITHUB_REF_NAME#v}` si `GITHUB_REF_TYPE=tag`, sinon vide.
  - jeton anonyme : `curl -sf "https://ghcr.io/token?scope=repository:clemuscle/symphony:pull" | jq -r .token` ;
    tags : `curl -sf -H "Authorization: Bearer $jeton" "https://ghcr.io/v2/clemuscle/symphony/tags/list?n=1000" | jq -r '.tags[]'` → `pick`.
  - résultat vide → `echo "aucune image de référence publiée sur ghcr.io/clemuscle/symphony" >&2; exit 1`.
- `selftest.sh` : fonction `assert_eq <attendu> <obtenu> <cas>` (affiche `ok`/`ÉCHEC`, code 1 au premier échec) ;
  cas avec stdin `0.1 0.9 0.10 0.13 0.15 latest main v2 sha-abc1234` (un par ligne) :
  `--pick ""` → `0.15` ; `--pick 0.16` → `0.15` ; `--pick 0.15` → `0.13` ; `--pick 0.10` → `0.9`.
Test : `bash deploy/upgrade/selftest.sh` → rouge (`reference.sh` absent) puis vert.
Fini quand : `bash deploy/upgrade/selftest.sh` → toutes les lignes `ok`, code 0 ; `bash deploy/upgrade/reference.sh` → `0.15` (lecture GHCR, sans Docker).

## T1.2 — Parcours Helm : installer la référence, monter par le tag    Agent : dev#1   Dépend de : T1.1
Fichiers : `deploy/upgrade/run.sh` (créé, exécutable)
Faire :
- `run.sh <helm|compose>` (`set -euo pipefail`), variables : `IMAGE=ghcr.io/clemuscle/symphony`,
  `URL=http://localhost:8080`, `FROM=$(deploy/upgrade/reference.sh)` affiché (`echo "Version de référence : $FROM"`).
  Lancé depuis la racine du repo.
- Fonctions communes : `wait_ready` (60 essais, 2 s : `curl -sf $URL/healthz`, puis
  `curl -sf $URL/api/v1/me | grep -q '"role":"admin"'` ; échec → `echo "Symphony ne répond pas prêt" >&2; return 1`).
- Backend `helm` :
  - `helm_install <tag>` : `kubectl create namespace symphony`, `kubectl -n symphony apply -f deploy/helm/e2e/postgres.yaml`,
    `kubectl -n symphony rollout status deploy/postgres --timeout 2m`,
    `helm install symphony deploy/helm/symphony -n symphony -f deploy/helm/e2e/values.yaml --set image.repository=$IMAGE --set image.tag=<tag> --set image.pullPolicy=IfNotPresent --wait --timeout 3m`.
  - `helm_set_tag <tag>` : `helm upgrade symphony deploy/helm/symphony -n symphony --reuse-values --set image.tag=<tag> --wait --timeout 3m`.
  - `port_forward` : tue le précédent (`$PF`), relance `kubectl -n symphony port-forward svc/symphony 8080:80 >/dev/null 2>&1 &`, `PF=$!`, `sleep 3`. Appelé après chaque install/upgrade (le pod est recréé : stratégie `Recreate`).
  - `helm_logs` : `kubectl -n symphony describe pods`, `kubectl -n symphony logs deploy/symphony --all-containers`, `kubectl -n symphony logs deploy/symphony --all-containers --previous || true`.
  - `helm_migrations` : `kubectl -n symphony logs deploy/symphony | grep 'migration' || echo "aucune migration appliquée"`.
- Déroulé : install `$FROM` → `port_forward` → `wait_ready` → `helm_set_tag courante` → `port_forward` → `wait_ready` → `helm_migrations`.
- `trap 'echo "::error::Échec du test de montée ($1)"; ${BACKEND}_logs' ERR` : les logs de migration sont affichés sur tout échec.
- Backend inconnu → `echo "usage : run.sh helm|compose" >&2; exit 2`.
Test : `bash -n deploy/upgrade/run.sh` et `shellcheck` si présent sur le poste (sinon CI) ; exécution réelle en CI seulement (T1.3).
Fini quand : `bash -n deploy/upgrade/run.sh` → code 0.

## T1.3 — Job CI `upgrade-helm`         Agent : dev#1   Dépend de : T1.2
Fichiers : `.github/workflows/ci.yml` (modifié)
Faire : nouveau job après `helm` :
```yaml
  upgrade-helm:
    name: Montée de version (Helm)
    needs: [go, front]
    runs-on: ubuntu-latest
    timeout-minutes: 25
    env:
      UPGRADE_FROM: ${{ vars.UPGRADE_FROM }}
    steps:
      - uses: actions/checkout@v4
      - run: bash deploy/upgrade/selftest.sh
      - uses: azure/setup-helm@v5.0.1
      - uses: helm/kind-action@v1.15.0
      - name: Image de la version courante dans kind
        run: |
          docker build -t ghcr.io/clemuscle/symphony:courante .
          kind load docker-image ghcr.io/clemuscle/symphony:courante --name chart-testing
      - name: Référence publiée → version courante, par le seul tag
        run: deploy/upgrade/run.sh helm
```
Test : PR ouverte → job vert. Preuve négative (commit temporaire sur la branche, retiré avant merge) :
`internal/database/migrations/008_casse.sql` = `SELECT 1/0;` + son entrée dans `db.go` → job rouge, logs
avec `migration 008_casse` visibles. Retirer le commit (`git revert`), job vert.
Fini quand : lien du run vert + lien du run rouge (preuve négative) collés dans la PR.

## T1.4 — Verdict H3 et doc         Agent : dev#1   Dépend de : T1.3
Fichiers : `docs/components/livraison/dex.md` (section « Fonctionnement » : ligne « Verdict H3 (US-1) : tenue / non tenue, run <lien>, causes »),
`CLAUDE.md` (commande `deploy/upgrade/run.sh helm`, « en CI seulement »), `documentation/architecture.md`
(« Installer Symphony » : une phrase sur le test de montée, renvoi au DEX), `CHANGELOG.md` (« Non publié » > « Ajouté »).
Faire : verdict consigné aussi par `node scripts/board.mjs report` (US-1). Le statut de H3 dans la vision reste à l'humain (porte vision).
Si H3 n'est PAS tenue (montée rouge pour une cause non provoquée) : s'arrêter, `escalation` au po/humain avec la cause ; US-2..5 attendent.
Fini quand : `node scripts/board.mjs validate` → OK ; PR verte.

---

# US-2 — Les données survivent à la montée Helm
Branche : `test/US-2-donnees-montee`.

## T2.1 — Jeu de données et attendu         Agent : dev#1   Dépend de : US-1
Fichiers : `deploy/upgrade/seed.sql` (créé), `deploy/upgrade/expected.json` (créé)
Faire : `seed.sql`, colonnes de `001_init.sql` seulement (jamais `golden_path`/`stack`, `environment`, `team`…), dates fixes UTC :
```sql
-- Jeu de données du test de montée : colonnes de 001_init.sql seulement
INSERT INTO projects (name, description, language, type, port, namespace, scm_provider, ci_provider, reg_provider,
  rt_provider, repo_path, repo_url, registry_url, created_by, created_at) VALUES
('montee-alpha', 'Projet témoin de la montée', 'go', 'api', 8080, 'montee', 'gitlab', 'gitlab-ci', 'gitlab-registry',
  'docker', 'platform/montee-alpha', 'http://gitlab.invalid/platform/montee-alpha', 'registry.invalid/platform/montee-alpha',
  'alice', '2026-01-01T10:00:00Z'),
('montee-beta', 'Second projet témoin', 'python', 'worker', 8000, 'montee', 'gitlab', 'gitlab-ci', 'gitlab-registry',
  'docker', 'platform/montee-beta', 'http://gitlab.invalid/platform/montee-beta', 'registry.invalid/platform/montee-beta',
  'bob', '2026-01-02T10:00:00Z');
INSERT INTO audit_log (action, resource, details, user_id, ip_address, created_at) VALUES
('create_project', 'montee-alpha', '{"stack": "api-go"}', 'alice', '10.0.0.1', '2026-01-01T10:00:00Z'),
('deploy', 'montee-alpha', '{"tag": "1.0.0"}', 'alice', '10.0.0.1', '2026-01-01T11:00:00Z'),
('create_project', 'montee-beta', '{"stack": "worker-python"}', 'bob', '10.0.0.2', '2026-01-02T10:00:00Z');
INSERT INTO deployments (project_name, deployment_id, rt_provider, image, tag, port, status, url, deployed_by,
  created_at, updated_at) VALUES
('montee-alpha', 'montee-alpha', 'docker', 'registry.invalid/platform/montee-alpha', '1.0.0', 8080, 'stopped',
  'http://montee-alpha.invalid', 'alice', '2026-01-01T11:00:00Z', '2026-01-01T11:00:00Z'),
('montee-alpha', 'montee-alpha', 'docker', 'registry.invalid/platform/montee-alpha', '1.1.0', 8080, 'running',
  'http://montee-alpha.invalid', 'alice', '2026-01-03T11:00:00Z', '2026-01-03T11:00:00Z'),
('montee-beta', 'montee-beta', 'docker', 'registry.invalid/platform/montee-beta', '0.1.0', 8000, 'running',
  'http://montee-beta.invalid', 'bob', '2026-01-02T11:00:00Z', '2026-01-02T11:00:00Z');
```
`expected.json` : `{"projects": [...], "audit": [...], "releases": [...]}` avec, par élément, exactement les champs de T2.2 :
projets `{name, description, language, port, repo_path, scm_provider, created_by}` ; audit `{action, resource, details, user_id, created_at}` ;
releases `{project_name, deployment_id, image, tag, status, deployed_by, created_at}` ; dates au format `2026-01-01T10:00:00Z`.
Test : `jq -e . deploy/upgrade/expected.json` → code 0.
Fini quand : `jq '.projects|length, .audit|length, .releases|length' deploy/upgrade/expected.json` → `2`, `3`, `3`.

## T2.2 — Vérification par l'API         Agent : dev#1   Dépend de : T2.1
Fichiers : `deploy/upgrade/check.sh` (créé, exécutable), `deploy/upgrade/selftest.sh` (modifié)
Faire :
- `check.sh <url> <phase> [--routes-absentes-ok]` : chaque appel par `curl -s -o <fichier> -w '%{http_code}'` (pas `-f` : le 404 doit se distinguer) ; construit `actuel` =
  - `projects` : `curl -sf <url>/api/v1/projects | jq '[.[] | select(.name|startswith("montee-")) | {name,description,language,port,repo_path,scm_provider,created_by}]'`
  - `audit` : `curl -sf <url>/api/v1/audit | jq '[.[] | select(.resource|startswith("montee-")) | {action,resource,details,user_id,created_at}]'`
  - `releases` : concat de `curl -sf "<url>/api/v1/releases?project=montee-alpha"` et `montee-beta`, projetés sur `{project_name,deployment_id,image,tag,status,deployed_by,created_at}`
  - dates normalisées : `.created_at |= sub("\\+00:00$"; "Z")`.
- Pour chaque clé `k` et chaque élément `e` de `expected.json[k]` : absent de `actuel[k]` (comparaison `jq -S`) →
  `echo "::error::$phase : donnée absente ou différente : $k $(jq -cS <<<"$e")"`, compteur++. Fin : compteur > 0 → code 1 ; sinon `echo "$phase : données identiques (2 projets, 3 audits, 3 déploiements)"`.
- Option `--routes-absentes-ok` (3e argument) : une route qui répond 404 n'est pas vérifiée,
  `echo "::notice::$phase : $k non vérifié, route absente de cette version"`. Passée par `run.sh` UNIQUEMENT aux phases qui
  tournent sur la version de référence (« référence », « retour ») : `/api/v1/releases` n'existe que depuis la 0.15.
  Jamais à la phase « montée » (la version courante a toutes les routes). Toute autre erreur HTTP → code 1.
- Fonction pure de comparaison `compare <attendu.json> <actuel.json> <phase>` (sans réseau) appelée par `check.sh` ;
  `check.sh --compare <attendu> <actuel> <phase>` l'expose pour `selftest.sh`.
- `selftest.sh` : cas « actuel = attendu » → code 0 ; « un audit retiré » → code 1 et sortie contenant `audit` et `deploy`.
Test : `bash deploy/upgrade/selftest.sh` → rouge (cas compare) puis vert.
Fini quand : `bash deploy/upgrade/selftest.sh` → code 0.

## T2.3 — Brancher seed et vérification dans le parcours Helm         Agent : dev#1   Dépend de : T2.2
Fichiers : `deploy/upgrade/run.sh` (modifié)
Faire :
- `helm_psql` : `kubectl -n symphony exec -i deploy/postgres -- psql -U symphony -d symphony -v ON_ERROR_STOP=1 < deploy/upgrade/seed.sql`.
- Déroulé : install `$FROM` → `wait_ready` → `${BACKEND}_psql` → `check.sh $URL "référence $FROM" --routes-absentes-ok` → montée → `wait_ready` → `check.sh $URL "montée $FROM → courante"`.
Test : PR → job vert. Preuve négative (commit temporaire retiré avant merge) : migration `008_casse.sql` = `DELETE FROM audit_log WHERE action='deploy';` → job rouge avec `audit` et `deploy` nommés.
Fini quand : liens des runs vert et rouge dans la PR ; DEX (« Fonctionnement ») et CHANGELOG à jour.

---

# US-3 — Montée testée en Compose (quickstart)
Branche : `test/US-3-montee-compose`.

## T3.1 — Backend `compose`         Agent : dev#1   Dépend de : US-2
Fichiers : `deploy/upgrade/run.sh` (modifié)
Faire (dossier `quickstart/`, `docker compose` lancé avec `--project-directory quickstart`) :
- `compose_install <tag>` : écrire `quickstart/.env` (ignoré par git, `.gitignore` ligne `.env`) :
  `DB_PASSWORD=e2e-password`, `FORGE_TOKEN=jeton-factice`, `FORGE_URL=http://gitlab.invalid`, `FORGE=gitlab`, `SYMPHONY_PORT=8080`, `SYMPHONY_VERSION=<tag>` ;
  puis `docker compose up -d`.
- `compose_set_tag <tag>` : remplacer la ligne `SYMPHONY_VERSION=` de ce `.env` (`sed -i`), `docker compose up -d` ;
  vérifier `docker compose ps symphony --format '{{.Image}}'` = `$IMAGE:<tag>`, sinon erreur `image inattendue`.
- `compose_psql` : `docker compose exec -T postgres psql -U symphony -d symphony -v ON_ERROR_STOP=1 < deploy/upgrade/seed.sql`.
- `compose_logs` : `docker compose ps -a`, `docker compose logs symphony` ; `compose_migrations` : `docker compose logs symphony | grep 'migration' || echo "aucune migration appliquée"`.
- `trap 'docker compose ... down -v' EXIT` pour le backend compose (aucun résidu).
- `wait_ready` et `check.sh` inchangés (port 8080 publié par le compose).
Test : `bash -n deploy/upgrade/run.sh` → code 0.
Fini quand : `bash -n` OK.

## T3.2 — Job CI `upgrade-compose`         Agent : dev#1   Dépend de : T3.1
Fichiers : `.github/workflows/ci.yml` (modifié)
Faire : job `upgrade-compose`, nom « Montée de version (Compose) », `needs: [go, front]`, `timeout-minutes: 20`,
`env: UPGRADE_FROM: ${{ vars.UPGRADE_FROM }}` ; étapes : checkout, `bash deploy/upgrade/selftest.sh`,
`docker build -t ghcr.io/clemuscle/symphony:courante .`, `deploy/upgrade/run.sh compose`.
Test : PR → job vert ; preuve négative identique à T2.3 → rouge avec la donnée nommée.
Fini quand : liens des runs dans la PR ; DEX, `CLAUDE.md` (commande), CHANGELOG à jour.

---

# US-4 — Retour arrière par le seul tag
Branche : `test/US-4-retour-arriere`.

## T4.1 — Détecter l'annonce dans le CHANGELOG         Agent : dev#1   Dépend de : US-3
Fichiers : `deploy/upgrade/rollback-announced.sh` (créé, exécutable), `deploy/upgrade/selftest.sh` (modifié)
Faire : `rollback-announced.sh [fichier, défaut CHANGELOG.md]` :
`awk '/^## /{n++} n==1 && /^### Retour arrière impossible[[:space:]]*$/{f=1} END{exit !f}' "$f"` (ADR livraison 0002).
`selftest.sh`, fichiers temporaires (`mktemp`) : annonce dans la 1re section → 0 ; annonce seulement dans la 2e → 1 ; aucune → 1 ;
`### Retour arrière impossible ` (espace final) → 0.
Test : `bash deploy/upgrade/selftest.sh` → rouge puis vert.
Fini quand : `bash deploy/upgrade/selftest.sh` → code 0 ; `deploy/upgrade/rollback-announced.sh; echo $?` → `1` (CHANGELOG actuel sans annonce).

## T4.2 — Phase de retour dans le parcours         Agent : dev#1   Dépend de : T4.1
Fichiers : `deploy/upgrade/run.sh` (modifié)
Faire : après la vérification de montée, `rollback` (le `trap ERR` est désactivé dans cette fonction, `set +e` local) :
- `${BACKEND}_set_tag $FROM && wait_ready && check.sh $URL "retour courante → $FROM" --routes-absentes-ok` → `ok`.
- `ok` et annonce → `echo "::warning::Retour par le tag réussi : l'annonce « Retour arrière impossible » du CHANGELOG est superflue"`, code 0.
- `ok` sans annonce → code 0.
- échec et annonce → `${BACKEND}_logs` puis `echo "::notice::Retour arrière par le tag impossible, annoncé dans le CHANGELOG"`, code 0.
- échec sans annonce → `${BACKEND}_logs`, `echo "::error::Retour vers $FROM par le seul tag impossible : l'annoncer dans CHANGELOG.md (### Retour arrière impossible, ADR livraison 0002) ou rendre la migration compatible"`, code 1.
Test : PR → les deux jobs verts (pas de migration depuis 0.15 : retour possible).
Preuves, sans migration factice : un incompatible réel existe déjà, `005_project_stack.sql` renomme `golden_path` en `stack`,
que la 0.9 lit encore. Commits temporaires sur la branche, retirés avant merge (`git revert`) :
1. `env: UPGRADE_FROM: "0.9"` en dur dans les deux jobs → montée verte, retour vers 0.9 rouge (`::error::Retour vers 0.9 …`, logs affichés).
2. En plus, `### Retour arrière impossible` + une puce dans « Non publié » du CHANGELOG → vert avec la notice.
Ne pas utiliser la variable de dépôt `vars.UPGRADE_FROM` pour ces preuves (elle toucherait tous les runs).
Fini quand : liens des 3 runs (vert normal, rouge sans annonce, vert avec annonce) dans la PR ; DEX et CHANGELOG à jour.

---

# US-5 — Migration incompatible annoncée dans le CHANGELOG
Branche : `ci/US-5-annonce-incompatible`.

## T5.1 — Convention visible et publication bloquée         Agent : dev#1   Dépend de : US-4
Fichiers : `CHANGELOG.md` (en-tête : une phrase « Une version dont une migration empêche le retour à la précédente par le seul tag le dit dans une sous-section `### Retour arrière impossible` : le retour passe alors par la restauration de la sauvegarde. »),
`.github/workflows/ci.yml` (job `image` : `needs: [go, front, upgrade-helm, upgrade-compose]`),
`docs/components/livraison/dex.md` (« Exploitation courante » déjà rédigé : vérifier), `documentation/architecture.md` (« Décisions » : une ligne renvoyant à l'ADR livraison 0002).
Test : PR → tous les jobs verts, `image` démarre après les deux jobs de montée (graphe du run).
Fini quand : lien du run dans la PR.

## T5.2 — Rendre les jobs requis         Agent : humain (droits admin GitHub)   Dépend de : T5.1 mergée
Faire : `scripts/forge-protect.sh --dry-run check "Montée de version (Helm)" "Montée de version (Compose)"`, relire la liste des checks requis
(elle REMPLACE la liste actuelle : y ajouter tout check déjà requis), puis la même commande sans `--dry-run`.
Fini quand : `gh api repos/clemuscle/symphony/rulesets` → ruleset `lucid-main` liste les deux checks.

## Ordre et dépendances
US-1 → US-2 → US-3 → US-4 → US-5 (un seul dev, fichiers partagés). Si le verdict H3 de T1.4 est négatif : arrêt, escalade.
