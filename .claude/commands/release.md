---
description: Prépare une release depuis main (semver + changelog). Le tag déclenche la prod ; il reste humain par défaut.
---
<!-- GÉNÉRÉ par scripts/ai-sync.mjs depuis .ai/ — ne pas éditer -->
Skill `git-workflow`. Précondition : CI verte sur `main`, non-prod validé.
1. `just release-notes` → version proposée + changelog. Montre-les-moi.
2. Après mon accord : branche `chore/release-<x.y.z>`, `CHANGELOG.md` mis à jour, commit `chore(release): <x.y.z>`, `/ship`.
3. Après le merge : tag `v<x.y.z>` sur ce commit de `main`.
   - `autonomy.release: false` (défaut) : donne-moi la commande exacte (`git tag v<x.y.z> <sha>` puis push du tag).
   - `autonomy.release: true` : pose et pousse le tag toi-même, puis suis la pipeline de prod (`just ci-wait`).
Correctif urgent : `fix/…` depuis `main`, même chemin, version patch.
