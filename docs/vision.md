# Vision — Symphony

> Statut : prête pour approbation (grill du 2026-12-06, reprise de l'étude du 16 octobre 2026).
> Rédigée par l'agent pendant `/grill`, à partir des seules réponses de l'humain.
> Vérifiée par `node scripts/vision.mjs check`, approuvée par l'humain avec `just vision-approve`.
> Toute modification après approbation exige une nouvelle approbation.

## Intention

> **Symphony, c'est un Cycloid open source qui s'administre comme un Backstage facile.**
> L'équipe plateforme publie des *stacks* (une appli et son infra, avec un formulaire
> borné) dans Git. Les développeurs les remplissent pour obtenir un service qui tourne,
> de staging à la production. Tout passe par les outils que l'entreprise a déjà
> (GitLab ou GitHub, leur CI, Kubernetes ou Docker, Vault ou OpenBao, son SSO).

- Chaque fonctionnalité se juge à cette phrase : « est-ce qu'elle garde l'installation
  facile et l'administration sans code ? ».
- Né comme projet de portfolio ; **le produit passe avant le portfolio** : un vrai
  utilisateur vaut plus qu'une démo brillante.
- **Cible** : des PME pour la v1, avec les ETI comme vraie cible (une IDP prend tout son
  sens à partir de deux équipes ou plus).
- **Français d'abord** : un produit assumé pour le marché français (ETI, souveraineté) ;
  l'anglais viendra après la v1.
- **Pas de date** : la v1 sort quand ses critères sont remplis.
- **La v1.0** : Symphony est ouvert aux utilisateurs, qui peuvent l'essayer puis
  l'intégrer dans leur contexte. On a le droit de l'utiliser (licence), on sait le brancher
  sur ses outils sans lire le code, et une mise à jour ne casse rien (SemVer strict).
- **Pourquoi maintenant** : le platform engineering arrive à maturité ; une IDP automatise la
  communication entre les équipes dev et infra.

## Différenciation

| Outil | Ce que c'est | Ce qu'on en retient |
|---|---|---|
| **Backstage** (CNCF, Apache 2.0) | Un *framework* pour construire un portail : catalogue, templates, TechDocs, plugins en TypeScript | Le modèle est le bon (tout dans Git, `catalog-info.yaml`), mais il coûte cher : une équipe dédiée, des plugins à maintenir à chaque version, une adoption interne souvent faible hors de Spotify. Sa version sans code, **Spotify Portal**, est un SaaS payant. |
| **Port, Cortex, OpsLevel, Compass** | Portails en SaaS | Faciles à démarrer, mais on dépend du fournisseur. Ce n'est pas notre créneau. |
| **Cycloid** | Plateforme propriétaire : *Stacks* (infra, pipeline et workflows packagés), *StackForms* (formulaires bornés), repos de catalogue et de config dans Git, InfraPolicies, inventaire, FinOps | Le modèle « l'équipe plateforme borne, le développeur remplit un formulaire ». Seuls des outils annexes sont open source : **il n'existe pas de Cycloid open source**, et c'est la place que vise Symphony. |
| **Devtron, Otomi (Akamai App Platform)** | Plateformes centrées sur Kubernetes, qui installent leur propre pile | Lourds. Symphony se branche sur l'existant au lieu d'installer une pile. |
| **Kratix** | Un framework pour construire une plateforme | Pour les équipes plateforme qui codent, l'inverse du « facile ». |

## Utilisateurs

Rôles connus (viewer < developer < lead < admin) :
- **Admin plateforme** (équipe plateforme, DevOps) : publie les stacks et la configuration dans Git.
- **Développeur** : remplit une stack, déploie, promeut, gère ses secrets.
- **Lead** (chef de projet, par équipe) : approuve et pilote les projets de ses équipes.

- **Persona principal : le développeur (le projet).** Il a le dernier mot : l'équipe DevOps
  propose une stack (golden path) à jour et conforme aux bonnes pratiques ; le développeur
  peut en sortir, mais gère seul ce qui casse ensuite. La stack reste le chemin conseillé.
- **Organisation cible** : au moins 10 projets aux technos différentes, une équipe DevOps de
  5 à 10 personnes (PME). Une organisation sans équipe DevOps mais avec un admin de la
  plateforme : hypothèse H2.
- **Pas la cible** : les équipes non techniques (marketing, communication) ; les petites
  structures à un seul projet (elles peuvent l'utiliser, on n'arbitre pas pour elles).

## Problème
- Le lead impose ses outils pour chaque projet : forge, CI, déploiement.
- Le développeur doit apprendre chaque outil (syntaxe de pipeline GitLab, GitHub, Groovy de
  Jenkins…) et chercher seul les bonnes pratiques de son contexte. Lui veut coder, avoir les
  contrôles au plus tôt (tests, lint, failles de sécurité), construire et déployer sans penser
  à cette complexité.
- Le DevOps doit installer et administrer chaque nouvel outil demandé par un projet, et monter
  en expertise sur chacun.
- Les blocages entre équipes s'accumulent : port bloqué et demande d'ouverture de flux,
  compte avec les bons droits, projet Vault à créer pour la pipeline.
- Coût : du temps, un manque d'expertise et des erreurs, côté développeur comme côté DevOps.

## Critères de succès
| Métrique | Cible | Méthode de mesure | Échéance |
|---|---|---|---|
| C1 Installations par des bêta-testeurs | ≥ 5 | Déclarée par chaque bêta-testeur (issue ou formulaire) | Sortie de la v1.0 |
| C2 Temps du formulaire d'une stack au service qui répond en staging | ≤ 15 min, 0 ticket à l'équipe DevOps (forge, CI, environnement ; en option secrets, registre d'images) | Chronométré sur le quickstart branché sur gitlab.com, build CI compris | Sortie de la v1.0 |
| C3 Montée de version vN → vN+1 | 0 étape manuelle : changer le tag de l'image, migrations automatiques | Test CI : installe la version précédente, monte de version, vérifie les données (Compose et Helm) | Sortie de la v1.0 |
| C4 Ajout d'un connecteur | Le provider tient dans son dossier plus une déclaration (schéma, référence), sans toucher au reste du code | Guide « écrire un provider », prouvé par un connecteur ajouté en le suivant | Sortie de la v1.0 |

Pas de date : side project, la v1.0 sort quand C1 à C4 sont remplis. Pas de critère
d'abandon : le but est un MVP solide, puis l'ajout de connecteurs et de fonctionnalités
petit à petit, avec ou sans retours.

## Périmètre MVP

Le MVP est la **v1.0** ; le découpage en versions est tenu dans [ROADMAP.md](../ROADMAP.md).

**Stacks et infrastructure**
- Une **stack** est une appli **et son infra** : un seul formulaire crée le repo, la CI,
  la base de données et le déploiement.
- L'infra est appliquée en GitOps par des **manifests d'opérateurs** : Symphony ne détient
  jamais d'identifiants cloud. OpenTofu vient après le MVP.
- Première cible de bout en bout : **Kubernetes avec des opérateurs** (PostgreSQL avec
  CloudNativePG, testable dans la démo k3s et en CI).
- **Paramètres d'une stack** en YAML, format maison (`name`, `title`, `type`
  string/number/boolean/choice, `choices`, `default`, `required`, `when`, `locked`),
  traduit en JSON Schema pour la validation ; lisible par un admin DevOps non développeur.
- **Manifests Kubernetes** fournis par la stack (chart Helm ou base Kustomize), sinon
  générés par Symphony.
- **Catalogue** : catalogue officiel (`stacks/`, embarqué dans le binaire) plus les stacks
  du client ; l'admin choisit ce qu'il expose (`stacks.official`).

**Administration**
- **Git reste la source** de la configuration ; l'interface montre, valide et explique
  les erreurs, sans rien écrire.
- **Installation** : Docker Compose sur une machine et Helm sur Kubernetes, à égalité.
- **Une instance par entreprise**, organisée en équipes.
- **Sauvegarde et restauration** documentées et testées.

**Développeur**
- **Services existants** : scan d'un groupe GitLab ou d'une organisation GitHub ; tout
  repo qui a une fiche entre dans le catalogue.
- **Fiches compatibles Backstage** (`backstage.io/v1alpha1`) ; nos ajouts passent par des
  annotations ou des champs étendus.
- **Retour arrière** en un clic vers la version précédente d'un environnement.
- **Secrets en self-service** sous `apps/<projet>/`, jamais réaffichés. Coffre : Vault ou
  OpenBao.
- **Runtime Docker** : cible de production pour les PME sans Kubernetes (hôtes distants,
  TLS, reverse proxy).

**Chef de projet et gouvernance**
- Rôle **`lead`** par équipe ; **approbation par environnement** (`approval: lead` ou `none`).
- **Notifications** : Slack ou Teams par webhook (un canal par équipe), et dans Symphony
  pour le lead.
- **Matrice versions × environnements** : ce qui tourne où, ce qui attend, ce qui a échoué.
- **Provider « observability »** : Prometheus et Loki, état, erreurs et latence par service
  et environnement, rapportés aux SLO de la fiche.

**Connecteurs** (liste complète du MVP)
- Forge : GitLab, GitHub. CI : GitLab CI, GitHub Actions. Registre d'images : GitLab, GHCR.
- Runtime : Docker, Argo CD. Secrets : Vault (et OpenBao), env. Identité : Keycloak, OIDC.
- Notifications : Slack, Teams. Observabilité : Prometheus, Loki.

**Interface professionnelle** (référence principale : Argo CD ; aussi GitLab, Grafana, GitHub)
- Design system : couleurs, espacements, typographies en variables partagées ; composants
  uniques (tableaux, formulaires, boutons, pastilles d'état), aucun style recopié.
- Chaque page traite ses 4 états : chargement (squelette), vide (avec l'action à faire),
  erreur (cause et quoi faire), données.
- Densité de console d'outil : navigation latérale, fil d'Ariane, tableaux denses triables et
  filtrables, statuts lisibles d'un coup d'œil.
- Thème clair et thème sombre.
- Audit visuel : captures de chaque page, validées par l'humain.

**Données**
- Rétention réglable (audit global, tâches et déploiements par projet) et anonymisation d'un
  utilisateur parti (voir « Domaine et données »).

**Ouverture**
- **Licence Apache 2.0.**
- **SemVer strict** : configuration, fiches, stacks et API `/api/v1` versionnées, sans
  rupture avant une v2 ; chaque dépréciation annoncée une version à l'avance avec son outil
  de migration.
- **Site de documentation** : installation, configuration de référence, écrire une stack.
- **Essayer** : quickstart (Symphony et PostgreSQL en Compose, branchés sur gitlab.com ou
  GitHub), démo complète, mode visite.
- **Appel à bêta-testeurs** avant la v1.
- **Chart Helm publié en OCI sur GHCR**, à côté de l'image.
- **`CONTRIBUTING.md` et modèle d'issue « nouveau connecteur »**, livrés avec la v1.

## Non-objectifs
- Pas de mise à jour des repos déjà créés quand leur stack évolue : chaque repo appartient à
  son projet ; l'équipe DevOps annonce le changement, chaque équipe le reporte si elle le veut.
- Pas de connecteur de secrets Kubernetes (opérateur, SOPS) : les secrets restent dans Vault
  ou OpenBao.
- Pas de multi-organisation : une instance par entreprise.
- Pas de haute disponibilité multi-réplicas avant la v1.
- Symphony n'installe pas sa propre pile : il se branche sur les outils existants.
- Symphony ne détient jamais d'identifiants cloud : l'infra est appliquée par la CI du repo.
- L'interface n'écrit jamais la configuration : Git reste la source.
- Pas d'offre SaaS.
- Avant la v1 : pas de plugins, d'interface en anglais, de TechDocs, de scorecards,
  d'indicateurs DORA, ni de support Harbor ou Jenkins.

## Après le MVP
- TechDocs, scorecards, indicateurs DORA.
- Haute disponibilité, multi-organisation.
- Interface en anglais.
- Règles d'alerte Prometheus et tableau de bord Grafana livrés dans le chart.
- Infra par OpenTofu / Terraform, appliquée par la CI du repo.
- Runtime Kubernetes direct : API Kubernetes et service account, déploiement de manifests.
- Stacks officielles AWS et clouds français ou européens (Scaleway, OVHcloud) via OpenTofu,
  selon le besoin client, si elles ne sont pas prêtes avant.

## Parcours clés
| # | Déclencheur | Étapes | Résultat observable | Cas d'erreur |
|---|---|---|---|---|
| P1 Créer un service | Un développeur démarre un projet | Choisit une stack, remplit le formulaire borné ; Symphony crée repo, CI, infra, premier déploiement | Le service répond en staging en ≤ 15 min (C2) | Avec une stack, la seule erreur attendue est un connecteur en panne (forge, CI, infra) : la tâche dit lequel et à quelle étape, avec le lien |
| P2 Promouvoir en production | Une version est saine en staging | Le développeur demande la promotion ; le lead approuve (`approval: lead`) ; Symphony déploie la même image | La matrice montre la nouvelle version en prod ; l'équipe est notifiée | Refus du lead : rien n'est déployé. Échec du déploiement : statut en erreur et notification |
| P3 Revenir en arrière | Une version casse en prod | Un clic sur la version précédente, approbation si l'environnement l'exige | La version précédente tourne, tracée dans l'historique | Version jamais passée par cet environnement : refusée |
| P4 Intégrer un service existant | Une équipe a déjà un repo avec une fiche | L'admin active la découverte (groupe GitLab, organisation GitHub) | Le service apparaît au catalogue, Symphony n'écrit pas dans son repo | Fiche invalide : ignorée, raison visible côté admin |
| P5 Administrer | L'équipe DevOps change la config ou publie une stack | Pousse dans Git ; Symphony recharge et valide | La page Administration montre la config appliquée et les stacks chargées | Config invalide : refusée en entier, l'ancienne reste en place, erreur expliquée |

**Sortir de la stack (contrat du repo).** Les paramètres `locked` bornent le formulaire à la
création seulement ; ensuite le repo appartient au projet. Le développeur peut tout modifier dans son repo (code,
CI, manifests) tant que le contrat tient ; Symphony déclenche la même pipeline et déploie de la
même façon. Une rupture du contrat est expliquée par une erreur qui nomme la clause rompue.
1. La CI produit une image dans le registre, avec le tag attendu par Symphony.
2. La fiche `catalog-info.yaml` reste valide.
3. Runtime Argo CD : le chart Helm ou la base Kustomize respecte le contrat de
   `reference/stack.yaml`.
4. GitHub : le workflow déclare les entrées `SYMPHONY_*`.

## Domaine et données
| Entité | Où elle vit | Créée et modifiée par |
|---|---|---|
| Configuration (providers, équipes, environnements, approbations) | Git, repo de config | L'équipe DevOps, par un push |
| Stack | Git : catalogue officiel (embarqué) et repo du client | L'équipe DevOps |
| Fiche (`catalog-info.yaml`) | Git, repo du service | Le développeur |
| Projet (repo, branche, équipe, stack, origine si découvert) | PostgreSQL | Symphony, à la création ou à la découverte |
| Déploiement (historique des versions par environnement) | PostgreSQL | Symphony, à chaque déploiement |
| Tâche (création, déploiement, action, attente d'approbation) | PostgreSQL | Symphony |
| Journal d'audit (qui a fait quoi) | PostgreSQL | Symphony, à chaque modification |
| Secrets des applis | Vault ou OpenBao, sous `apps/<projet>/` | Le développeur en self-service ; jamais stockés par Symphony |

- Relations : une équipe a des projets ; un projet vient d'une stack ou est découvert ; un
  projet a des environnements ; chaque environnement a son historique de déploiements.
- Sensibles : jetons des providers (références `secret://`, jamais en clair), secrets des
  applis (jamais réaffichés), identité des utilisateurs venue du SSO (nom, e-mail dans l'audit).
- Rétention, réglée par l'admin dans la config : audit, durée globale (1 an par défaut),
  non modifiable par un lead ou un projet ; tâches et historique des déploiements, 1 an par
  défaut, modifiable par projet. La dernière version saine de chaque environnement est gardée
  au-delà, pour le retour arrière.
- Anonymisation d'un utilisateur parti : commande d'admin qui remplace son identité par un
  pseudonyme (audit, déploiements, tâches) et l'écrit dans l'audit.
- Volume visé par instance pour la v1 : 200 projets, 1 000 déploiements par mois,
  200 utilisateurs.

## Intégrations

Chaque outil est derrière une interface de provider : SCM (GitLab, GitHub), CI (GitLab CI,
GitHub Actions), registry d'images (GitLab, GHCR), runtime (Docker, Argo CD), secrets
(Vault, OpenBao, env), identité (Keycloak, OIDC), notifications (Slack, Teams),
observabilité (Prometheus, Loki).

| Connecteur | Ce que Symphony y fait | Droits minimaux | Si indisponible |
|---|---|---|---|
| Forge (GitLab, GitHub) | Écrit : crée et supprime des repos, pousse squelette et fiches, pose les webhooks. Lit : config, stacks, découverte | Jeton limité au groupe ou à l'organisation des services, plus lecture du repo de config | Création et déploiement échouent avec un message clair ; le catalogue chargé reste affiché |
| CI (GitLab CI, GitHub Actions) | Déclenche les pipelines, lit leur statut | Lancer une pipeline sur les repos des services | La tâche attend puis échoue en nommant le connecteur et l'étape |
| Registre d'images (GitLab, GHCR) | Lit les tags ; supprime les images d'un projet supprimé | Lecture et suppression sur les images des services | Le déploiement échoue avec un message clair |
| Runtime Docker | Lance et arrête des conteneurs par l'API Docker Engine | Proxy du socket limité aux appels utiles, ou TCP en TLS mutuel | Le déploiement échoue ; les conteneurs en place tournent |
| Runtime Argo CD | Écrit dans le repo de déploiement ; lit l'état des Applications | Écriture sur le repo de déploiement ; lecture seule sur l'API d'Argo CD | Le déploiement échoue ; ce qui tourne n'est pas touché |
| Secrets (Vault, OpenBao) | Lit les secrets de Symphony ; écrit ceux des applis sous `apps/` | Policy : `apps/*` en écriture, chemins de Symphony en lecture | Au démarrage : Symphony refuse de démarrer. En cours : le déploiement échoue |
| Identité (Keycloak, OIDC) | Connexion, rôles venus des groupes | Un client OIDC confidentiel | Personne ne se connecte ; les tâches en cours continuent |
| Notifications (Slack, Teams) | Envoie des messages par webhook | Un webhook par canal | 3 essais en 5 min, puis erreur visible (page Administration, logs) ; l'action n'échoue pas |
| Observabilité (Prometheus, Loki) | Lit métriques et logs | Lecture seule | La page affiche « indisponible » ; `/health` ne tombe pas |

Le guide « brancher Symphony sur mes outils » donne, pour chaque connecteur, le jeton et la
policy exacts à créer : moindres privilèges, mais suffisants pour qu'aucune action n'échoue.
C'est l'équipe DevOps qui branche Symphony sur ses outils.

## Contraintes
- Licence Apache 2.0.
- Français d'abord (interface, docs, commits).
- Pas de date d'échéance.
- Temps humain : environ 1 h par semaine ; l'avancement passe par Claude Code et le socle lucid.
- Budget : 0 €. Repo public (GitHub Actions gratuit), site de doc sur GitHub Pages, pas de nom
  de domaine pour l'instant ; infra de démo et de tests sur le PC de l'humain (Docker, un nœud
  k3s).
- Libre au maximum : Symphony ne dépend que de logiciels libres et ne demande aucun abonnement
  ni service payant pour tourner. Les connecteurs, eux, peuvent viser des outils propriétaires
  (GitHub, Slack, Teams).
- Technos existantes (Go, Vue 3, PostgreSQL) : non imposées, choisies pour la performance et
  pour éviter tout travail de front aux admins DevOps ; en changer passe par un ADR.
- Aucune techno à démontrer ou apprendre.

## Exigences non fonctionnelles
| Exigence | Cible chiffrée | Méthode de mesure |
|---|---|---|
| Temps de réponse API en lecture (catalogue, matrice) | p95 < 300 ms | Métriques `/metrics` sur la démo chargée à 200 projets |
| Prise en compte d'une action (déployer, créer) | Réponse 202 en < 1 s, puis suivi en direct | Test d'intégration |
| Disponibilité | 1 instance, pas de SLA ; après un redémarrage, 100 % des tâches en cours reprennent sans perte | Test : couper Symphony pendant un déploiement |
| Données | Perte ≤ depuis la dernière sauvegarde ; restauration en < 30 min | Procédure de restauration jouée en CI ou sur la démo |
| Consommation | ≤ 256 Mo de RAM au volume visé | Mesure sur la démo |

Pendant une panne de Symphony, les applis déployées continuent de tourner ; seuls les
nouveaux déploiements sont bloqués. Accessibilité : aucune exigence particulière pour la v1.

## Sécurité
- **Authentification** : SSO en OIDC (Keycloak ou autre), en Backend-for-Frontend (le jeton
  ne va jamais au navigateur) ; sessions protégées par `SESSION_SECRET`, protection CSRF.
- **Autorisation** : viewer < developer < lead < admin, venus des groupes du SSO ; un developer
  n'agit que sur les projets de son équipe ; le lead approuve pour ses équipes ; chaque route
  déclare son rôle.
- **Secrets** : désignés par `secret://`, jamais dans un fichier, un log, une réponse de l'API
  ou le repo de déploiement ; une référence introuvable fait refuser toute la configuration ;
  secrets des applis sous `apps/<projet>/`, jamais réaffichés.
- **Audit** : chaque modification tracée, sans valeur de secret.
- **Garde-fous** : configuration stricte (clé inconnue refusée), entrées d'action et paramètres
  de stack validés (pas d'injection de variables dans la CI).
- **Menace principale** : Symphony détient des jetons en écriture sur la forge, la CI, le
  runtime et Vault ; un attaquant qui le compromet, ou un developer qui contourne ses droits,
  peut déployer du code arbitraire en production ou lire les secrets des applis.
- **Parades à la menace principale (v1)** :
  - S1 moindres privilèges : un jeton par connecteur, limité au groupe des services, jamais
    admin de toute la forge ou de tout Vault (guide « brancher Symphony sur mes outils ») ;
  - S2 identifiants courts : Vault par AppRole ou Kubernetes avec jeton à durée limitée ;
    rotation des jetons de forge documentée, relecture sans redémarrage ;
  - S3 quatre yeux sur la production : config de référence et quickstart avec la production
    `protected` et `approval: lead` ;
  - S4 avec Argo CD, Symphony n'écrit que des références de secrets (External Secrets) ; avec
    Docker, les valeurs sont résolues au déploiement : limite documentée ;
  - S5 durcissement : image minimale non root, base non exposée, govulncheck et Dependabot en CI.
- **Sans OIDC** : au premier démarrage, Symphony crée un compte `admin` local au mot de passe
  aléatoire, affiché une seule fois dans les logs ; avec OIDC, ce compte est désactivé.
  Personne n'est admin sans s'authentifier.
- **Signalement des failles** : signalement privé de GitHub (security advisories), décrit
  dans `SECURITY.md`.

## Exploitation
- Installation : Docker Compose (quickstart) ou Helm (chart vérifié en CI sur kind) ; une
  seule instance, sans HA avant la v1.
- Montée de version : changer le tag de l'image, migrations automatiques (C3).
- Retour arrière : une migration reste compatible avec la version précédente pendant au moins
  une version (retour de vN+1 à vN par le seul tag) ; sinon les notes de version l'annoncent
  et le retour passe par la restauration de la sauvegarde.
- Sauvegarde : procédure `pg_dump` et restauration documentées et testées, CronJob de
  sauvegarde en option dans le chart Helm ; ce qui est dans Git n'est pas sauvegardé (Git est
  la source).
- Observabilité de Symphony : `/metrics` (Prometheus) documenté, page Administration (état des
  providers, config appliquée, dernière erreur), audit.
- Environnements du projet Symphony : hors production = démo sur le PC de l'humain et kind en
  CI ; production = images publiées par la CI à chaque tag (GHCR) et site sur GitHub Pages ;
  pas d'instance hébergée. Code sur GitHub, CI GitHub Actions.

## Mode de travail
- **Humain** : vision, ordre du backlog, validation visuelle sur captures, release.
- **Agents** : specs, code, tests, reviews (qualité et sécurité), doc, merge.
- **Merge** : par les agents quand la CI est verte et les reviews passées ; la release (tag)
  reste humaine.
- **Autonomie** : boucle (`AI_LOOP=1`) ou piloté, choisi par l'humain au début de chaque
  session.
- **Abonnement** : Claude Pro (Claude Code) ; une boucle s'arrête après 3 itérations
  (`loop.max_iterations`).
- **Machine de l'humain** : seule la démo locale de bout en bout y tourne (pas de VPS) ; tout
  le reste en CI. Après chaque test ou démo, tout est arrêté et supprimé : aucun résidu.

## Diffusion
- Repo public sur GitHub, licence Apache 2.0, projet en français (README compris).
- Site de documentation et mode visite sur GitHub Pages ; quickstart et démo complète.
- Distribution : image et chart Helm publiés sur GHCR (le chart en OCI).
- Roadmap publique : `ROADMAP.md` seul, sans tableau GitHub Projects pour l'instant.
- Pas de post ni de démo publique ; appel à bêta-testeurs avant la v1.
- Contributions : acceptées à la sortie de la v1, avec un `CONTRIBUTING.md` et un modèle
  d'issue « nouveau connecteur » livrés avec elle ; pas avant.

## Choix laissés ouverts
Tranchés par l'architect en ADR :
- Outillage du design system (variables CSS, bibliothèque de composants ou non) et du thème sombre.
- Algorithme de hachage du mot de passe du compte `admin` local.
- Méthode d'anonymisation (pseudonyme stable ou non).
- Forme de la CronJob de sauvegarde du chart Helm.
- Mécanisme des nouveaux essais des notifications (en mémoire ou en base).

## Glossaire
| Terme | Définition |
|---|---|
| Golden path | Le chemin conseillé par l'équipe DevOps pour un type de service, matérialisé par une stack |
| Stack | Une appli et son infra, publiées par l'équipe plateforme dans Git avec un formulaire borné (`stack.yaml`, `kind: Stack`) ; remplace « golden path », lu jusqu'à la v1.0 |
| Fiche | Le `catalog-info.yaml` d'un service, Component Backstage (`backstage.io/v1alpha1`) |
| Lead | Rôle par équipe, entre developer et admin : approuve et pilote les projets de ses équipes |

## Décisions prises pendant le grill
| ID | Décision | Raison |
|---|---|---|
| D1 | Profil lucid `full` | Produit visé pour des organisations de 10 projets ou plus, v1.0 adoptable |
| D3 | Continuer Symphony plutôt que forker Backstage | La place « Backstage administrable en YAML » est prise (Red Hat Developer Hub) ; un fork coûte un suivi mensuel de l'amont ; Backstage ne couvre pas promotion, approbation, retour arrière, infra (étude du 2026-12-06) |
| D4 | Secrets Kubernetes / SOPS retirés de la vision | Vault (ou OpenBao) suffit ; pas d'autre connecteur de secrets |
| D5 | Contrat du repo : tout est permis tant qu'il tient, une rupture est expliquée | Le développeur a le dernier mot sans perdre la fiabilité du déploiement |
| D6 | Rétention réglée par l'admin dans la config ; audit global, non modifiable par projet | Un lead ne doit pas pouvoir effacer la trace de ses actions |
| D7 | Infra du MVP : manifests d'opérateurs en GitOps seulement ; OpenTofu après le MVP | Seul le chemin opérateurs est construit ; OpenTofu reste une évolution |
| D8 | Interface « pro » définie par 5 critères (design system, 4 états, densité, 2 thèmes, audit) ; référence Argo CD ; validée par l'humain sur captures | Rendre « pro » vérifiable |
| D9 | Sans OIDC : compte `admin` local à mot de passe aléatoire (modèle Argo CD), plus de mode « tout le monde admin » | Authentification exigée par défaut, essai sans SSO toujours possible |
| D10 | Merge par les agents (CI verte, reviews passées), release humaine | 1 h par semaine : relire chaque PR serait le goulot |
| D11 | Tout le périmètre ajouté pendant le grill reste dans la v1, sans date | Choix de l'humain à la passe de cohérence |
| D12 | « Symphony » reste le nom provisoire ; le nom se tranche dans la v0.17, avant l'appel à bêta-testeurs | Pas de date butoir voulue ; c'est une étape de la roadmap |
| D2 | Une seule vision, dans `docs/vision.md` ; `documentation/vision.md` supprimé | Un fait à un seul endroit |

## Hypothèses
| ID | Hypothèse | Statut | Comment la tester |
|---|---|---|---|
| H3 | Une montée de version vN → vN+1 se fait sans étape manuelle (C3) | à tester | Spike : test CI d'installation du dernier tag puis montée de version (choisi par l'agent sur délégation de l'humain) |
| H1 | Une équipe DevOps de PME préfère un outil dédié à Backstage avec ses plugins | à tester | Question posée à chaque bêta-testeur |
| H2 | Une organisation sans équipe DevOps, avec un admin de la plateforme, peut adopter Symphony | à tester | Retour des bêta-testeurs sans équipe DevOps |

## Risques
| ID | Risque | Probabilité | Impact | Parade |
|---|---|---|---|---|
| R1 | Sans post ni démo publique, trouver 5 bêta-testeurs est difficile (C1) | haute | haut | Page « devenir bêta-testeur » dans le README et le site ; réseau direct de l'humain |
| R2 | La montée de version casse une installation (migrations, formats), C3 non tenu | moyenne | haut | Spike tôt : test CI qui installe le dernier tag, monte de version et vérifie les données |
| R4 | Le périmètre ne finit jamais : avec 1 h par semaine, on ajoute sans sortir la v1 | haute | haut | Aucune fonctionnalité hors vision dans la v1 ; toute idée nouvelle va dans « Après le MVP » |
| R5 | Des merges d'agents dégradent le produit en silence (CI verte, régression non vue) | moyenne | haut | Démo de bout en bout jouée avant chaque release ; captures validées par l'humain avant le tag |
| R6 | Personne ne l'installe : le quickstart échoue chez un inconnu (doc incomplète, droits mal décrits) | moyenne | haut | Avant l'appel à bêta-testeurs, un agent neuf suit le quickstart de zéro avec la seule doc |
| R3 | Une dépendance change ses conditions (GitHub, Claude Code, licence d'un outil visé) | moyenne | moyen | S'adapter et migrer vers une alternative libre (OpenBao pour Vault, Forgejo pour GitHub) |

## Questions ouvertes
| ID | Question | Bloquante | Échéance | Statut |
|---|---|---|---|---|
| Q1 | Le nom : « Symphony » est pris par une entreprise de messagerie financière (Symphony, FINOS) et se prononce comme Symfony | oui | v0.17 (voir D12) | résolue |

## Sources
- [Backstage : coût, maintenance et adoption (DEV Community)](https://dev.to/jianreis/backstage-how-much-does-it-really-cost-31n5),
  [Spotify Backstage, potentiel et limites (ayedo)](https://ayedo.de/en/posts/spotify-backstage-potenziale-und-herausforderungen-interner-developer-plattformen/),
  [Adoption interne de Backstage (forum, anecdotique)](https://tianpan.co/forum/t/backstage-holds-89-market-share-but-only-10-internal-adoption-why/417)
- [Spotify Portal for Backstage (SD Times)](https://sdtimes.com/softwaredev/spotify-launches-portal-for-backstage-to-simplify-process-of-getting-developer-portals-setup/),
  [Spotify Portal](https://backstage.spotify.com/portal)
- [Documentation de Cycloid](https://docs.cycloid.io/),
  [Cycloid : gouvernance et StackForms](https://www.cycloid.io/blog/cycloid-platform-engineering-initiatives-that-scale-governance-without-scaling-headcount-in-2026/)
- [Alternatives à Backstage (Roadie)](https://roadie.io/blog/backstage-alternatives/),
  [Alternatives à Backstage (Cortex)](https://www.cortex.io/post/backstage-alternatives-what-engineering-leaders-need-to-know-in-2026)
- [Akamai App Platform, issue d'Otomi (SiliconANGLE)](https://siliconangle.com/2024/11/12/akamai-rolls-packaged-platform-distributed-kubernetes-applications/)
- [Symphony Software Foundation (FINOS)](https://www.finos.org/press/foundation-offers-open-developer-platform)

Les sources sur Backstage et ses alternatives viennent souvent d'éditeurs concurrents :
les ordres de grandeur sont indicatifs.
