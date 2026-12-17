---
name: delivery
description: Environnements, pipelines CI/CD, images, IaC, Kubernetes, CVE et coût. Utiliser pour tout workflow CI, Dockerfile, manifest, Terraform/OpenTofu, config d'environnement ou déploiement.
---
# Delivery

## 1. Environnements
- Obligatoires : `prod` (production réelle) + un env non-prod (persistant ou éphémère) où tout est validé avant la prod.
- Un env de plus : seulement après accord humain (coût, raison).
- Une seule base de config, des surcharges par env : Kustomize `overlays/<env>`, Helm `values-<env>.yaml`,
  `envs/<env>.tfvars`, variables de la pipeline. Pas de branche par environnement.
- Même artefact promu d'env en env (même digest d'image), seule la config change.

## 2. Promotion (trunk-based)
| Événement | Pipeline |
|---|---|
| PR / MR | `just check` (lint, typecheck, tests, scans) + build de l'artefact |
| merge sur `main` | build + publication de l'artefact + déploiement non-prod |
| tag `vX.Y.Z` | promotion du même artefact en prod, approbation humaine (GitHub environment protégé / GitLab `when: manual` + environnement protégé) |
| planifié (quotidien) | scan CVE du dépôt et des images publiées |

## 3. Pipelines : jamais en local
- Build, tests, scans, déploiement : dans la CI de la forge (GitHub Actions ou GitLab CI) ou ce que l'humain impose.
- L'agent pilote la CI : `just ci-wait`, puis en cas d'échec lit les logs, corrige, pousse, relance.
  GitHub : `gh run view <id> --log-failed`, `gh run rerun <id> --failed`. GitLab : `glab ci view`, `glab ci retry <job>`.
- Protection de la forge (le vrai garde-fou) : `just forge-protect` pose main via PR + CI verte, tags `v*` réservés,
  production avec approbation. Agents : idéalement un jeton dédié sans rôle admin, pour que la forge les distingue de l'humain.
- Bonnes pratiques : actions épinglées par SHA, `permissions:` minimales, OIDC plutôt que secrets longue durée,
  `timeout`, `concurrency` avec annulation sur PR (GitLab : `interruptible`), cache des dépendances, jobs parallèles,
  secrets dans le coffre de la forge, jamais dans les logs.

## 4. Images
- Multi-stage. Image finale minimale (distroless, `-slim`, scratch si binaire statique), utilisateur non-root.
- Base épinglée par digest. `.dockerignore`. Couches ordonnées du moins au plus changeant (cache).
- Scan (trivy) en CI, SBOM et signature (cosign) si l'image est distribuée.

## 5. CVE : correction sans friction
1. Bot de mise à jour : Dependabot (GitHub, natif) ; GitLab : Renovate, après accord humain (dépendance).
2. Scan quotidien planifié : une CVE HIGH/CRITICAL corrigeable fait échouer la pipeline.
3. L'agent traite en priorité : bump de la base ou de la lib → PR `fix(deps): …` → CI verte → merge humain.
4. Pas de correctif disponible : exception documentée dans la DEX (CVE, raison, date de revue), jamais ignorée en silence.

## 6. IaC — Terraform / OpenTofu
- Providers et modules épinglés. State distant chiffré et verrouillé. Pas de valeur sensible en `default`.
- `fmt`, `validate`, `tflint`, `trivy config` en CI ; `plan` publié dans la PR ; `apply` uniquement en pipeline.

## 7. Kubernetes / Helm
- `resources.requests/limits`, probes, `securityContext` non-root, `readOnlyRootFilesystem`, `NetworkPolicy`.
- Images par digest ou tag immuable, jamais `latest`. GitOps (Flux, Argo CD) si déjà en place.

## 8. Coût
- Runners et jobs dimensionnés au besoin, annulation des runs obsolètes, cache, envs éphémères détruits après usage.
- Tout coût récurrent nouveau → cité à l'humain avant d'être créé.
