# DEX — livraison

> Dossier d'exploitation. Tenu à jour à chaque PR qui change la config, une version ou le fonctionnement.
> Dernière mise à jour : 2026-12-06 (lot 1, plan US-1..US-5)

## Rôle
- Construire, vérifier et publier Symphony : CI GitHub Actions, image GHCR, chart Helm, quickstart Compose.
- Prouver la montée de version (C3, R2) et le retour arrière par le seul tag (vision « Exploitation »).
- Ne fait pas : sauvegarde/restauration (lot 7), contrat SemVer (lot 8), déploiement d'une instance hébergée.

## Fonctionnement
| Job (`.github/workflows/ci.yml`) | Quoi | Bloque |
|---|---|---|
| `go`, `front` | tests, lint, build | merge |
| `helm` | chart installé sur kind avec l'image du commit | merge |
| `upgrade-helm` / `upgrade-compose` (lot 1) | version de référence → version courante → retour, données vérifiées | merge (requis) et `image` |
| `image` | image construite ; poussée sur GHCR au push (`main`, `sha-*`, et au tag `vX.Y` → `X.Y` + `latest`) | — |

Test de montée (`deploy/upgrade/run.sh helm|compose`) :
1. Version de référence = plus haute image `X.Y` publiée sur GHCR, inférieure à la version du tag en cours s'il y en a un (`reference.sh`).
2. Installation avec ce tag, jeu de données (`seed.sql`), vérification par l'API (`check.sh`, `expected.json`).
3. Seul le tag change vers l'image du commit (`ghcr.io/clemuscle/symphony:courante`, construite dans le job) ; migrations au démarrage ; vérification.
4. Retour au tag de référence ; vérification ; règle de l'ADR 0002 si échec.

## Dépendances et versions
| Élément | Version | Rôle | ADR / accord |
|---|---|---|---|
| GitHub Actions `ubuntu-latest` (docker, compose, curl, jq fournis) | runner | exécution | existant |
| `helm/kind-action` | v1.15.0 | cluster kind (`chart-testing`) | existant |
| `azure/setup-helm` | v5.0.1 | Helm | existant |
| `postgres` | 16-alpine | base jetable (kind, compose) | existant |
| `tecnativa/docker-socket-proxy` | v0.5.0 | proxy Docker du quickstart | existant |

## Configuration
| Paramètre | Valeur / défaut | Où | Effet |
|---|---|---|---|
| `UPGRADE_FROM` | vide : résolu sur GHCR | variable de dépôt `vars.UPGRADE_FROM` | force la version de référence (ex. `0.9`) |
| `image.tag` (Helm) / `SYMPHONY_VERSION` (Compose) | tag de référence puis `courante` | `run.sh` | le seul paramètre changé à la montée et au retour |
| Config Symphony du test | `deploy/helm/e2e/values.yaml`, `quickstart/symphony.gitlab.yaml` (forge `gitlab.invalid`, sans `auth`) | repo | hors ligne, authentification désactivée |
| Secrets du test | valeurs factices, `deploy/helm/e2e/postgres.yaml`, `.env` généré dans le job | runner | aucun vrai secret |

## Emplacements
| Quoi | Chemin / URL |
|---|---|
| Code | `.github/workflows/ci.yml`, `Dockerfile`, `deploy/helm/`, `quickstart/`, `deploy/upgrade/` |
| Config | `deploy/helm/e2e/`, `quickstart/*.yaml` |
| Logs | logs des jobs GitHub Actions (étape « Logs en cas d'échec ») |
| Données / sauvegardes | aucune : base jetable détruite avec le runner |
| Secrets (référence, pas la valeur) | `secrets.GITHUB_TOKEN` (push GHCR, job `image`) |

## Environnements
| Env | Déclencheur | Config (overlay) | Où | Accès |
|---|---|---|---|---|
| non-prod | PR et merge sur main | `deploy/helm/e2e/values.yaml`, `.env` du job | kind / Docker du runner | CI |
| prod | tag `vX.Y` (humain) | — | image `ghcr.io/clemuscle/symphony:X.Y` | public |

## Exploitation courante
- Relancer un test : « Re-run jobs » sur le run GitHub Actions.
- Forcer la version de départ : variable de dépôt `UPGRADE_FROM` (Settings > Variables), lue par les jobs de montée.
- Migration qui casse le retour vers la version précédente : ajouter dans la première section `## ` de
  `CHANGELOG.md` une sous-section `### Retour arrière impossible` (ADR 0002).
- Rendre un job requis : `scripts/forge-protect.sh --dry-run check "<nom de job>" …` puis sans `--dry-run` (humain, droits admin).

## Observabilité
- Résumé : statut des jobs `Montée de version (Helm)` / `Montée de version (Compose)` sur la PR.
- Sur succès : lignes `migration appliquée` des logs de Symphony affichées (preuve de C3).
- Sur échec : logs de Symphony (`--previous` en Helm), `describe pods`, donnée manquante nommée par `check.sh`.

## Exceptions CVE
| CVE | Composant | Raison (pas de correctif…) | Revue le |
|---|---|---|---|

## Incidents connus
| FEX | Symptôme |
|---|---|

## Décisions
| ADR | Titre | Statut |
|---|---|---|
| [0001](adr/0001-composant-livraison.md) | La livraison est un composant documenté à part | Proposé |
| [0002](adr/0002-annonce-retour-arriere-impossible.md) | Retour arrière impossible annoncé dans le CHANGELOG, vérifié par le test de retour | Proposé |
