# 0001. La livraison (CI, image, chart, quickstart) est un composant documenté à part

| Statut | Date | Composant | Remplace | Remplacé par |
|---|---|---|---|---|
| Proposé | 2026-12-06 | livraison | — | — |

## Contexte
- Lot 1 « Montée de version testée » (spec `specs/001-montee-de-version/spec.md`) : tout se passe dans la CI,
  le chart Helm et le quickstart Compose, qu'aucun composant de `documentation/architecture.md` ne couvre
  (ses composants sont des paquets Go).
- Vision : C3 (test CI de montée en Compose et Helm), « Exploitation » (installation, montée, retour arrière),
  « Mode de travail » (tests lourds en CI, merge par les agents sur CI verte).

## Décision
- Composant `livraison` : `.github/workflows/ci.yml`, `Dockerfile`, `deploy/helm/`, `quickstart/`,
  et le test de montée de version `deploy/upgrade/` (créé par le lot 1).
- Son DEX (`docs/components/livraison/dex.md`) dit comment tout est construit, publié et vérifié.
- Aucun outil nouveau : GitHub Actions, kind (`helm/kind-action`), Helm, Docker Compose, déjà en place.

## Alternatives rejetées
| Option | Pourquoi rejetée |
|---|---|
| Rattacher au composant `internal/database` (migrations) | le test porte sur l'installation entière (image, chart, compose, config), pas sur un paquet |
| Décrire la livraison dans `documentation/architecture.md` seulement | pas de DEX ni d'ADR de composant ; le lot ajoute de l'exploitation (version de référence, annonce du retour arrière) |

## Conséquences
- Tout changement de CI, du chart ou du quickstart met à jour ce DEX dans la même PR.
- `docs/architecture.md` renvoie ici pour la livraison.
