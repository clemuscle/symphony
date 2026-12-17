# LSN-0002 — Trier les tags git par version (`git tag --sort=-v:refname`), jamais par ordre alphabétique
| Date | Session / US | Agent | Modèle | Harness |
|---|---|---|---|---|
| 2026-12-06 | /spec lot 1 (US-1 à US-5) | orchestrateur | claude-opus-5-5 | claude |
## Erreur
`git tag | tail -3` a donné v0.7, v0.8, v0.9 (tri alphabétique) : l'orchestrateur a annoncé « dernier tag v0.9 » à l'humain et au po.
## Problème
Décision humaine prise sur un fait faux (point de départ « 0.9 » dans la spec) ; l'architect a constaté sur GHCR que la dernière image est 0.15.
## Solution
Vérifié par `git tag --sort=-v:refname` et `docker manifest inspect` ; spec corrigée, humain notifié.
## Leçon
Pour « la dernière version » : `git tag --sort=-v:refname | head -1`, puis vérifier l'image publiée correspondante.
## Occurrences
- 2026-12-06 lot 1
