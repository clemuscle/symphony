# 0002. Un retour arrière impossible s'annonce par la sous-section « Retour arrière impossible » du CHANGELOG, vérifiée par le test de retour

| Statut | Date | Composant | Remplace | Remplacé par |
|---|---|---|---|---|
| Proposé | 2026-12-06 | livraison | — | — |

## Contexte
- Vision « Exploitation » : une migration reste compatible avec la version précédente au moins une version
  (retour vN+1 → vN par le seul tag) ; sinon les notes de version l'annoncent et le retour passe par la
  restauration de la sauvegarde. R2 : une montée casse une installation.
- US-4 : le test CI de retour par le tag échoue, sauf annonce dans le CHANGELOG. US-5 : une migration
  incompatible non annoncée fait échouer la CI avant la release.
- La vision ne dit ni la forme de l'annonce ni comment la CI détecte l'incompatibilité : il faut une
  convention lisible par un humain ET par un script.

## Décision
- Détecteur d'incompatibilité : le test de retour par le tag (US-4), en Helm et en Compose. Pas d'analyse
  statique des fichiers SQL.
- Annonce : dans la PREMIÈRE section `## ` de `CHANGELOG.md` (« Non publié » sur une PR, la version sur un
  tag), une sous-section exacte `### Retour arrière impossible`, suivie d'une puce qui nomme la migration
  et dit que le retour vers la version précédente passe par la restauration de la sauvegarde.
- Règle de la CI (`deploy/upgrade/rollback-announced.sh`) :

| Retour par le tag | Annonce présente | Résultat |
|---|---|---|
| réussi | non | vert |
| réussi | oui | vert + avertissement « annonce superflue » |
| échoué | oui | vert + notice « retour arrière impossible, annoncé » |
| échoué | non | rouge, logs de Symphony affichés |

- Les jobs de montée sont requis sur les PR (merge bloqué) et le job `image` en dépend : rien n'est publié
  sur GHCR si la règle échoue.

## Alternatives rejetées
| Option | Pourquoi rejetée |
|---|---|
| Analyse statique des migrations (`DROP`, `RENAME`, `NOT NULL` sans défaut) | faux positifs et faux négatifs (une migration additive peut casser l'ancien code) ; le test réel est déjà là |
| Fichier ou label dédié (`.rollback-breaking`, label de PR) | une seconde source de vérité ; l'administrateur lit le CHANGELOG, pas un label |
| Échouer seulement sur le tag de release | décision humaine du 2026-12-06 : l'échec bloque le merge |
| Bloquer toute migration incompatible | contredit la vision, qui prévoit le cas « sinon restauration » |

## Conséquences
- Une PR qui casse le retour ajoute la sous-section dans « Non publié » du CHANGELOG, sinon elle ne merge pas.
- La restauration elle-même relève du lot 7 (sauvegarde) : l'annonce y renvoie quand elle existera.
- Le DEX `livraison` décrit la convention (« Exploitation courante »).
