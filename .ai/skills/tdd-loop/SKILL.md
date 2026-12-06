---
name: tdd-loop
description: Boucle rouge-vert-refactor pour implémenter une tâche. Utiliser pour toute implémentation.
---
# Boucle TDD
Test seulement si besoin (skill `engineering` §10) : logique non triviale → test d'abord ; trivial → pas de test.

1. **Rouge** : test qui échoue pour la bonne raison (lis le message d'erreur).
2. **Vert** : code minimal, échelle de décision d'`engineering` §2. Pas d'abstraction anticipée.
3. **Refactor** : seulement si les tests restent verts, et seulement pour simplifier.
4. `just quick` en local, commit, push, `just ci-wait` : la tâche est finie quand la CI est verte.

Tests : rapides, déterministes, isolés, nommés par le comportement. Pas de sleep, pas d'ordre implicite.
Interdits : modifier l'assertion pour matcher le résultat ; `skip` silencieux ; attraper toutes les exceptions pour faire passer un test.
