# 001 — Montée de version testée
Vision : `docs/vision.md` — « Critères de succès » C3 ; « Exploitation » (Montée de version, Retour arrière) ; « Hypothèses » H3 ; « Risques » R2 ; « Exigences non fonctionnelles » ligne « Données » (hors périmètre sauf restauration) ; « Mode de travail ».

## Objectif
Un administrateur de plateforme passe de vN à vN+1 en changeant seulement le tag de l'image : les migrations s'appliquent seules, ses données sont intactes, 0 étape manuelle (C3). Une CI le prouve à chaque changement, en Compose et en Helm, pour que la montée de version ne casse jamais une installation (R2).
Le retour de vN+1 à vN par le seul tag est garanti pendant au moins une version ; sinon les notes de version l'annoncent et le retour passe par la restauration de la sauvegarde (Exploitation).

## Périmètre
- Test CI de montée : installer la version précédente de référence, monter vers la version courante, vérifier les données, en Compose (quickstart) ET en Helm (kind).
- Version précédente de référence = dernier tag publié (image sur GHCR). Constat : derniers tags v0.7, v0.8, v0.9 alors que la roadmap va jusqu'à v0.16 ; le test couvre donc d'emblée plusieurs versions de migrations.
- Spike H3 d'abord : son verdict (tenue ou non de H3) conditionne la suite.
- Retour arrière par le seul tag testé, et annonce des migrations incompatibles dans les notes de version (CHANGELOG).

## Non-objectifs
- Sauvegarde et restauration (lot 7) : le cas « sinon restauration » n'est que cité, pas implémenté ici.
- Contrat SemVer et retrait des anciens formats (lot 8).
- Haute disponibilité, montée sans interruption, instance hébergée (non-objectifs de la vision).
- Aucun code, outil ni plan de test choisi ici (le COMMENT revient à l'architecte).

## Contraintes
- Tests lourds en CI, jamais sur la machine de session (Mode de travail).
- Le job `helm` actuel (chart sur kind, PostgreSQL jetable) n'a pas de test de montée ; le quickstart Compose non plus.
- Migrations embarquées, appliquées au démarrage.
- La version précédente doit être une image réellement publiée.

## Critères d'acceptation (EARS)
Chaque critère est repris dans l'US correspondante (voir `node scripts/board.mjs list`).
- US spike (H3, R2, C3) : QUAND la CI s'exécute, le système DOIT installer par Helm sur kind l'image du dernier tag publié, la remplacer par l'image courante en changeant seulement le tag, et attendre que Symphony réponde prêt.
- US Compose (C3) : même parcours avec le quickstart Compose.
- US données (C3) : les données créées avant la montée DOIVENT être retrouvées après.
- US retour arrière (Exploitation) : retour vN+1 → vN par le seul tag, ou annonce dans le CHANGELOG.

## Décisions de l'humain (2026-12-06)
- Point de départ : la dernière image publiée sur GHCR (aujourd'hui `0.15`, tag sans `v` ; corrigé :
  « 0.9 » venait d'un tri alphabétique des tags, voir LSN-0002). Taguer l'état actuel reste une décision de release humaine.
- Données vérifiées : projets, audit, historique des déploiements (suffisant pour l'instant).
- Un échec du test de montée bloque le merge (job CI requis), pas seulement la release.
