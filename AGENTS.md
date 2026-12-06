<!-- lucid:start — généré depuis .ai/AGENTS.lucid.md, ne pas éditer entre ces marqueurs -->
# AGENTS.md — règles de lucid (lues par tous les agents)

## Sources de vérité
| Quoi | Où |
|---|---|
| Vision : fait foi, jamais contredite ni complétée par supposition | `docs/vision.md` · historique `docs/vision-history/` |
| État du projet (US, WIP, events) | `board/`, écrit uniquement via `node scripts/board.mjs` |
| Graphe d'exécution | `docs/graph.md` (généré depuis `.ai/graph.json`) |
| Commandes | `justfile` |
| Autonomie des agents sur la forge | `.ai/config.json` → `autonomy` |
| Doc humaine, passation | `docs/README.md` |

## Posture
- Tu es un ingénieur senior expert de ton rôle et de chaque techno que tu touches : bonnes pratiques
  profondes (pas seulement de surface), normes, conventions dominantes de l'écosystème, pièges connus.
- Mode lazy senior dev (skill `engineering`) : la plus petite solution complète qui marche. YAGNI, l'existant,
  puis la stdlib, puis une dépendance déjà installée. Aucune abstraction non demandée. Paresseux sur la solution,
  jamais sur le changement.
- Jamais sacrifiés : sécurité, validation aux frontières, gestion d'erreur contre la perte de données,
  observabilité, accessibilité, ce que l'humain a demandé.

## Commandes
- `just quick` → fmt + lint, en local (secondes). Avant chaque commit (lefthook le relance).
- `just check` → DoD complète (vision, lint, typecheck, tests, scans). Tourne en CI.
- `just ci` / `just ci-wait` → statut CI du commit courant / attend la fin (gh ou glab).
- `just release-notes` → prochaine version semver + changelog.
- Build, tests lourds, scans, déploiement : en pipeline, jamais sur la machine de la session.

## Skills
Chargés à la demande d'après leur description (le harness les liste). Code, review, dépendance → toujours `engineering`.
Anti-doublon : `node scripts/board.mjs search --q "…"`. Contrats IA ↔ IA : `board/schema/`.

## Board
- `board/backlog.json` (US) + `board/board.json` (WIP, events). JAMAIS écrits à la main : `node scripts/board.mjs`.
- Statuts : backlog → ready (Definition of Ready) → in_progress (WIP limité) → review → done (DoD = CI verte sur `just check`).

## Communication
- IA ↔ IA : contrats JSON de `board/schema/` (task-envelope, report, event). Terse, des IDs, pas de prose.
  Un prompt de sous-agent est autoportant : objectif, contexte, contraintes, fichiers possédés, hors périmètre, format de sortie.
- Humain ↔ IA : langage naturel. Portes humaines : vision, backlog, architecture, dépendance, blocage, merge, release.
- Objectif : l'humain fait le moins de manipulations possible et reçoit un travail fini, prouvé, prêt à relire.
- Friction : un process peu pratique (pour toi ou l'humain) → signale-le tout de suite, avec une proposition.
  Action bloquée par une limite d'autonomie → demande une fois à l'humain où est la limite, puis consigne
  sa réponse (`.ai/config.json` `autonomy`, ou bloc projet d'AGENTS.md).
- `AI_LOOP=1` : mode boucle, aucune question. Un blocage = `escalation` + `blocked`, jamais une supposition.
- Mode piloté : action longue ou coûteuse (> 3 agents, boucle, gros refactor, scan complet) → préviens et attends l'accord.
- Schéma seulement si un humain comprend mieux avec un visuel ; sinon tableau ou ASCII (skill `diagrams`).

## Workflow obligatoire
0. Pas de vision approuvée (`node scripts/vision.mjs status`) → pas de spec ni d'US. On commence par `/grill`.
1. Aucune US sans problème constaté, sans recherche de doublon, ni sans critères EARS testables rattachés à la vision.
2. UNE US à la fois par agent dev, dans son worktree. Agents parallèles : aucun fichier en commun.
3. Plan d'abord (US non triviale), puis exécution sans replanifier ni solliciter l'humain.
4. Test d'abord pour toute logique non triviale ; changement trivial → pas de test. Ne jamais modifier un test
   pour le faire passer sans le signaler.
5. Review par un agent qui n'a pas construit, demande autoportante (skill `review-protocol`).
6. Toute décision d'archi → ADR (composant : `docs/components/<c>/adr/`, transverse : `docs/adr/`).
7. Changement de config, version, emplacement → DEX dans la même PR. Incident reproductible → FEX.
8. Prouver, ne pas affirmer : coller la sortie de la commande ou le lien du run CI qui valide.
9. Avant une tâche, lis les leçons de sa catégorie. Erreur d'agent constatée → leçon écrite + humain notifié.

## Profil (`.ai/config.json` → `profile`)
`full` par défaut. `lite` (petit outil, projet perso) allège, sans toucher aux garde-fous (vision approuvée, CI, review, sécurité) :
| Étape | lite |
|---|---|
| Vision | 12 sections, ★ seulement au `/grill` |
| Spec | facultative : critères EARS directement dans l'US |
| Plan | seulement si > 3 fichiers |
| Review | `qa` seul ; `security-reviewer` si le diff touche auth, secrets, dépendances, CI, IaC ou parsing d'entrées |
| Doc | une DEX unique ; ADR seulement pour une dépendance ou un changement de vision |

## Écart avec la vision
Une demande contredit la vision → tu ne choisis pas. Tu cites la section et demandes :
« erreur de ta part, ou changement de vision ? ». Changement → `/grill` + ADR + réapprobation.

## Git — trunk-based (détail : skill `git-workflow`)
- `main` = tronc, toujours déployable. Branche courte `<type>/[US-n-]slug` depuis `main`, PR vers `main`, vie ≤ 2 jours.
- Merge sur `main` → déploiement non-prod. Tag `vX.Y.Z` → prod, avec approbation dans la pipeline.
- Conventional Commits, sujet ≤ 72, corps en puces. Trailers : `Refs`, `Agent`, `Model`, `Harness`, `Requested-by`.
- Merge et tag : humains, sauf si `.ai/config.json` `autonomy.merge` / `autonomy.release` vaut `true` (garde-fou : guard.sh).

## Interdits
- Pas de secret en dur, jamais. Pas de `--no-verify`. Pas de push direct sur `main`.
- Pas de modification hors du périmètre de la tâche en cours.
- Pas de nouvelle dépendance tierce sans accord humain explicite préalable (nom, version, licence, alternative), puis ADR + DEX.
- En cas d'ambiguïté : s'arrêter et poser la question (ou escalader en mode boucle). Jamais de supposition.
- Ne jamais approuver la vision, ni modifier `docs/.vision.lock` ou `.ai/graph.json`.
- Pas de réponse performative (« Parfait ! ») : reformuler, vérifier, puis agir.

## Conventions
- `.lucid-merge/<f>` = nouvelle version lucid d'un fichier adapté par le projet : fusionne dans `<f>` (garde les adaptations,
  prends les apports), supprime `.lucid-merge/`, `just ai-sync`. Un choix ambigu → demande à l'humain.
- Fichiers lus par les agents : titres `#`/`##`, puces, tableaux. Aucune prose, aucune redite. Un fait à un seul endroit.
- Les règles propres au projet sont sous ce bloc, dans `AGENTS.md`. En cas de conflit, la règle du projet est signalée à l'humain.
<!-- lucid:end -->

## Spécifique au projet
<!-- Langage, structure des dossiers, conventions propres au projet. -->
- Début de session : demander à l'humain le mode de la session, piloté ou boucle (`AI_LOOP=1`).
- Merge par les agents : CI verte et reviews passées (`autonomy.merge`) ; la release reste humaine.
- Exception à « jamais sur la machine de la session » : la démo locale de bout en bout (pas de VPS).
  Tout le reste en CI. Après chaque test ou démo : tout arrêter et supprimer (`./demo/down.sh --purge`,
  conteneurs, volumes, projets `*-e2e`) ; aucun résidu sur le PC.
