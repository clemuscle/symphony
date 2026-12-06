---
name: git-workflow
description: Branches, commits, versions, PR/MR, release en trunk-based. Utiliser avant toute création de branche, commit, PR/MR ou release.
---
# Git — trunk-based

```
<type>/[US-n-]<slug> (depuis main, ≤ 2 jours) ──PR──► main ──► non-prod     tag vX.Y.Z ──► prod (approbation)
```
- `main` toujours déployable. Push direct interdit (guard.sh). Pas de branche `dev`, `release/*`, `hotfix/*`.
- Travail plus long qu'une PR : découpe, ou feature flag (désactivé par défaut) pour livrer inachevé sans risque.
- Correctif de prod : `fix/…` depuis `main`, PR, tag patch. Rollback : redéployer le tag précédent ou `git revert`.

## Branches
`<type>/[US-n-]<slug-kebab>`, type = type Conventional Commits. Ex. `feat/US-12-export-csv`. Vérif : `just branch-check`.
Rebase sur `main` avant la PR si elle a divergé ; jamais de push forcé sur une branche partagée.

## Commits — Conventional Commits 1.0.0
```
feat(export): ajoute l'export csv des factures

- endpoint GET /invoices.csv, colonnes de la spec 004
- échappement RFC 4180 des champs

Refs: US-12
Agent: dev#1
Model: <identifiant exact du modèle>
Harness: claude
Requested-by: <humain : $AI_REQUESTED_BY sinon git config user.name>
```
- Sujet ≤ 72, impératif, minuscule, sans point. Un commit = un changement cohérent.
- Corps : puces courtes et techniques. Pas de prose. `!` ou `BREAKING CHANGE:` pour une rupture.
- Validé par `scripts/hooks/git-conventions.sh`.

## PR / MR
- Template : `.github/pull_request_template.md` / `.gitlab/merge_request_templates/Default.md`
  (source `.ai/templates/pull_request.md`). Toutes les sections remplies.
- Titre = sujet Conventional Commits. Une PR = une US ou un problème. Cible : `main`. Squash merge.
- L'agent pousse sa branche, ouvre la PR, suit la CI (`just ci-wait`) et corrige jusqu'au vert.
- Merge : humain, sauf `autonomy.merge: true` dans `.ai/config.json`.
- Refus (ne pas ouvrir) : problème non constaté, doublon (`board.mjs search`), traçabilité incomplète, dépendance sans accord.

## Versions et release — SemVer 2.0.0
- `fix`/`perf` → patch, `feat` → mineur, rupture → majeur (en 0.x : mineur).
- `just release-notes` → version + changelog. `CHANGELOG.md` mis à jour par PR `chore(release): x.y.z`.
- Tag `vX.Y.Z` sur `main` après merge : humain, sauf `autonomy.release: true`. Le tag déclenche la prod.
