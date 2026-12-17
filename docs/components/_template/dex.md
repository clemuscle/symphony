# DEX — <composant>

> Dossier d'exploitation. Tenu à jour à chaque PR qui change la config, une version ou le fonctionnement.
> Dernière mise à jour : AAAA-MM-JJ (US-n)

## Rôle
<!-- 2-3 lignes : ce que fait le composant, pour qui, ce qu'il ne fait pas. Lien vision. -->

## Fonctionnement
<!-- Flux principal. Schéma Mermaid si plus clair qu'un texte. -->

## Dépendances et versions
| Élément | Version | Rôle | ADR / accord |
|---|---|---|---|
<!-- runtime, libs, base de données, image, services externes -->

## Configuration
<!-- Pas exhaustif : ce qu'il faut pour comprendre. Jamais de valeur secrète, seulement où elle est. -->
| Paramètre | Valeur / défaut | Où | Effet |
|---|---|---|---|

## Emplacements
| Quoi | Chemin / URL |
|---|---|
| Code |  |
| Config |  |
| Logs |  |
| Données / sauvegardes |  |
| Secrets (référence, pas la valeur) |  |

## Environnements
| Env | Déclencheur | Config (overlay) | Où | Accès |
|---|---|---|---|---|
| non-prod | merge sur main |  |  |  |
| prod | tag vX.Y.Z + approbation |  |  |  |

## Exploitation courante
<!-- Démarrer, arrêter, déployer, rollback, sauvegarde/restauration, rotation des secrets. Commandes exactes. -->

## Observabilité
<!-- Où regarder en premier, santé, logs, métriques, alertes, tableaux de bord, statut côté utilisateurs. -->

## Exceptions CVE
| CVE | Composant | Raison (pas de correctif…) | Revue le |
|---|---|---|---|

## Incidents connus
| FEX | Symptôme |
|---|---|

## Décisions
| ADR | Titre | Statut |
|---|---|---|
