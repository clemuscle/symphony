---
name: delegation
description: Écrire le prompt d'un sous-agent et coordonner des agents en parallèle. Utiliser par l'orchestrateur avant TOUTE délégation.
---
# Déléguer
Un sous-agent n'a ni ton historique, ni ta réflexion. L'enveloppe (`board/schema/task-envelope.schema.json`)
évite les échecs classiques : périmètre trop large, pas de contexte, pas de contraintes, sortie vague.

## Coût d'abord
- Chaque agent repart de zéro : délègue seulement si le gain est réel (contexte isolé, parallélisme, regard indépendant).
- Tâche courte et liée à ton contexte → fais-la toi-même.
- Tier du modèle selon la tâche (`.ai/config.json`) : `fast` pour explorer, `mid` pour coder, `strong` pour planifier et relire.
- Retour borné (JSON, ≤ 20 lignes) : jamais un dump de fichiers.

## Le prompt
```
Rôle : <agent>#<n>. US : US-n. Plan : specs/NNN/plan.md tâche <k> (si existe).
Objectif : <une phrase, résultat observable>.
Contexte : <faits nécessaires> ; à lire : <chemins exacts : spec, DEX, ADR, leçons de la catégorie>.
Contraintes : <stack, versions, conventions, interdits>.
Fichiers possédés : <liste>. Tout autre fichier : lecture seule.
Hors périmètre : <ce qu'il ne doit PAS faire, même si tentant>.
Fini quand : <commande ou run CI> → <résultat attendu>.
Retour : <format exact, ex. JSON report.schema.json, ≤ 20 lignes>.
```
- Un objectif par agent. S'il faut « et », c'est deux tâches.
- Des chemins plutôt que des copies.
- Pas de « fais au mieux », « si besoin », « etc. » : chaque mot vague est une supposition déléguée.
- Enregistre : `node scripts/board.mjs delegate --us <id> --to <agent#n> --payload '<enveloppe>'`.

## Parallèle
- Indépendance obligatoire : aucun fichier possédé en commun, aucune ressource partagée en écriture. Sinon : séquentiel.
- Même feature : découpe par fichiers/couches, un worktree par agent, interfaces fixées AVANT.
- Collaboration : `board.mjs event --type peer_message --actor <a> --target <b> --us <id> --note "..."`.
- Plus de 3 agents ou tâche longue : préviens l'humain (coût) et attends l'accord (mode piloté).

## Retour
- Vérifie le rapport contre « Fini quand » (relance la commande, lis le run CI). Un rapport n'est pas une preuve.
- Trace qui a fait quoi : `rôle#n → fichiers/tâche`.
