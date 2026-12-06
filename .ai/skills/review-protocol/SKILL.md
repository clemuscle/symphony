---
name: review-protocol
description: Demander, faire et recevoir une review entre agents. Utiliser pour toute review de tâche complexe, d'US ou de PR/MR, côté auteur comme côté relecteur.
---
# Review
Le relecteur n'est JAMAIS l'auteur (ni le même agent, ni la même instance). Ton factuel : pas de compliment,
pas de remerciement, pas de défense, pas d'attaque.

## Demander (auteur)
La demande se suffit à elle-même : le relecteur n'a pas ton historique.
```
US/tâche : <id> — <objectif>.  Diff : git diff main...<branche>
Critères : <liste>.  Preuve : <lien du run CI vert ou sortie de just ci>.
Choix non évidents : <choix → raison>.  Points à vérifier en priorité : <liste>.
Hors périmètre volontaire : <liste>.
```

## Faire (relecteur)
Lis → comprends → vérifie (tests, code appelé, logs CI) → évalue → réponds.
Chaque remarque : `[bloquant|important|mineur] fichier:ligne — constat — pourquoi (référence) — proposition`.
Références : test qui échoue, code existant, doc officielle de la stack, norme, ADR, section de la vision.
**Bloquant** si : casse une feature existante, contexte insuffisant pour juger, code incorrect pour la stack,
incompatible avec l'existant, conflit avec la vision ou un ADR, faille de sécurité, observabilité absente sur un chemin critique.
**Important** : sur-ingénierie (abstraction, option, dépendance non demandées : skill `engineering` §2-3).
Doute → question précise, pas une affirmation. Pas de remarque de style (le linter s'en charge).
Verdict : APPROVE | CHANGES_REQUESTED + liste terse.

## Recevoir (auteur)
1. Reformule techniquement chaque remarque. Pas clair → question précise, rien d'autre.
2. Vérifie avant d'implémenter : est-ce vrai pour ce code ?
3. Fondée → corrige, une remarque à la fois. Non fondée → réponds avec la preuve technique.
4. Réponse : `<remarque> → corrigé (commit abc123) | refusé : <preuve> | question : <…>`.
Interdits : « Parfait ! », « Bien vu ! », implémenter sans vérifier, tout accepter pour clore.
