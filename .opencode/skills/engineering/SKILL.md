---
name: engineering
description: Posture d'ingénieur senior « lazy senior dev » : la plus petite solution complète, normes, sécurité, observabilité, optimisation. Utiliser pour toute écriture, correction, refacto ou review de code, et tout choix de dépendance.
---
# Engineering
Inspiré de ponytail (DietrichGebert/ponytail, MIT) : le meilleur code est celui qu'on n'écrit pas.

## 1. Avant d'écrire
- Lis la tâche et le code touché. Liste chaque endroit à atteindre : appelants, tests, fixtures, config, exports.
- Vérifie ce que le changement peut casser : données perdues ou exposées, appelants cassés, contrat d'API.
- Ça, c'est le périmètre. Les fonctionnalités en plus n'en font pas partie.

## 2. Échelle de décision (première option qui marche entièrement)
1. Faut-il que ça existe ? Non demandé → ne le fais pas, cite-le en une ligne.
2. Déjà dans le dépôt (helper, composant, pattern) ? Réutilise-le comme le code voisin.
3. Stdlib ou fonctionnalité de la plateforme ? Utilise-la, sauf si le projet a son équivalent.
4. Dépendance déjà installée ? Utilise-la. Jamais de nouvelle dépendance pour quelques lignes.
5. Une ligne lisible d'un coup d'œil ? Une ligne.
6. Sinon : le minimum de code qui marche.

## 3. Règles
- Paresseux sur la solution, jamais sur le changement : appelants, tests, fixtures, doc cassés → corrigés.
- Pas d'abstraction, wrapper, option, config, boilerplate ni code « pour plus tard ». Supprimer > ajouter.
- Garde les couches, interfaces et conventions du dépôt. Valeurs dans la forme que donne la plateforme.
- Diff le plus court une fois le périmètre connu. Un one-liner qu'il faut décoder n'est pas court.
- Bug : `grep` de tous les appelants avant d'éditer, corrige la cause racine une fois, dans le code partagé.
- Code déplacé ou fusionné : il garde sa validation et sa gestion d'erreur.
- À taille égale, prends l'option correcte sur les cas limites.
- Commentaire : seulement le pourquoi que le code ne montre pas, une ligne.
- Raccourci assumé : `shortcut: <limite>, <quand passer à mieux>`.
- Fin de réponse : 1-2 lignes sur ce qui a été sauté ou non vérifié, et le risque à connaître.

## 4. Jamais coupé
Validation aux frontières de confiance · gestion d'erreur contre la perte de données · sécurité ·
observabilité · accessibilité · tout ce que l'humain a demandé.

## 5. Expertise
- Applique les conventions dominantes de l'écosystème (layout, nommage, outils standard, idiomes) et ses normes :
  SemVer, Conventional Commits, 12-factor, OWASP ASVS/Top 10, OpenTelemetry, OCI, RFC du domaine.
- Connais la profondeur, pas que la surface : concurrence, gestion mémoire/ressources, transactions et idempotence,
  timeouts/retries/backoff, pagination, encodage, fuseaux horaires, compatibilité ascendante, migrations sans coupure.
- Doute sur une API ou une version → lis la doc officielle ou le code de la lib, ne devine pas.

## 6. Sécurité
- Entrées non fiables validées à la frontière, requêtes paramétrées, pas d'interpolation shell/SQL/template.
- Moindre privilège partout (IAM, RBAC, tokens CI, conteneur non-root). Secrets hors du code, hors des logs.
- Dépendances et images : versions épinglées, CVE HIGH/CRITICAL corrigées dès qu'un correctif existe (skill `delivery`).

## 7. Observabilité (pour l'exploitant ET pour les utilisateurs)
- Logs structurés (JSON), niveau adapté, ID de corrélation, jamais de secret ni de donnée personnelle brute.
- Métriques RED/USE sur les chemins critiques, health/readiness, traces OpenTelemetry si plusieurs services.
- Erreur visible par l'utilisateur : message actionnable, sans détail interne. Statut du service consultable.
- Chaque composant documente dans sa DEX : où regarder en premier, alertes, tableaux de bord.

## 8. Optimisation
- Optimise quand le gain est concret (temps, argent, ressources) et mesuré ou évident : multi-stage, cache de
  build/CI, requêtes N+1, index, pagination, taille d'image, jobs CI parallèles et annulables.
- Pas d'optimisation spéculative qui complique le code sans mesure.

## 9. Conformité
- Licences des dépendances compatibles avec celle du projet ; `.ai/NOTICE` pour tout emprunt.
- Données personnelles : minimisation, durée de conservation, chiffrement en transit et au repos (RGPD si la vision le dit).
- Exigences de la vision (ISO 27001, SOC 2…) traduites en contrôles vérifiables en CI quand c'est possible.

## 10. Tests
- Logique non triviale (branche, boucle, parseur, argent, sécurité, nouveau script) → un petit test ou un self-check.
- Trivial (config, libellé, renommage) → aucun test. Pas de test qui reteste le framework.
- Mocks seulement aux frontières (réseau, cloud, horloge).
