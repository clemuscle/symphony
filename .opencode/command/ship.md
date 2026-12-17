---
description: Pousse la branche, ouvre ou met à jour la PR/MR vers main et suit la CI jusqu'au vert
---
<!-- GÉNÉRÉ par scripts/ai-sync.mjs depuis .ai/ — ne pas éditer -->
Skill `git-workflow`. Vérifie, sinon arrête-toi et dis ce qui manque :
- branche conforme (`just branch-check`), à jour avec `main` ; problème réel et non dupliqué (US liée, `board.mjs search`) ;
- DEX/FEX/ADR à jour ; aucune dépendance sans accord humain.
Description depuis `.ai/templates/pull_request.md`, TOUTES les sections remplies, en puces techniques.
Traçabilité : humain demandeur (`$AI_REQUESTED_BY` ou `git config user.name`), chaque agent `rôle#n` avec ce qu'il a fait,
modèle exact, harness, relecteur. Titre = sujet Conventional Commits.
1. Push de la branche, puis PR/MR vers `main` : `gh pr create` (GitHub) ou `glab mr create` (GitLab). Existe déjà → mise à jour.
2. `just ci-wait`. Rouge → logs, correction, push, jusqu'au vert. Mets le lien du run vert dans la section « Preuve ».
3. Merge : humain. Si `autonomy.merge: true` dans `.ai/config.json` et review APPROVE : active l'auto-merge (squash).
