---
description: Implémente une US (la prochaine ready si non précisée), CI verte, PR vers main
---
<!-- GÉNÉRÉ par scripts/ai-sync.mjs depuis .ai/ — ne pas éditer -->
US : $ARGUMENTS (sinon la première `in_progress`, puis la première `ready` par priorité, via `node scripts/board.mjs status`).
1. Si elle est `ready` : `node scripts/board.mjs move --us <id> --to in_progress --actor dev`.
   Crée ou reprends la branche `<type>/<id>-<slug>` depuis `main` (skill `git-workflow`).
2. US non triviale sans `specs/NNN-slug/plan.md` → plan d'abord (skill `planning`). Ensuite on exécute, sans replanifier.
3. Implémente toi-même (skills `engineering`, `tdd-loop`), dans le périmètre de l'US. Sous-agents `dev` en parallèle
   seulement pour des tâches du plan sans fichier en commun et assez grosses pour valoir leur coût (skill `delegation`).
4. `just quick`, commit, push, PR (`/ship`), `just ci-wait`. Rouge → logs, correction, push, jusqu'au vert. Colle le lien du run.
5. `bash scripts/hooks/dod-gate.sh <id>` puis `node scripts/board.mjs move --us <id> --to review --actor dev`.

**Mode boucle (`AI_LOOP=1`)** : aucune question, aucune attente de validation.
Bloqué (spec ambiguë, dépendance tierce nécessaire, 3 échecs CI d'affilée sur la même cause) :
`node scripts/board.mjs event --type escalation --actor dev --us <id> --note "<obstacle précis + preuve>"`,
puis `move --to blocked`, commit et push du travail en cours, arrêt.
Mode piloté : propose `/review` à la fin.
