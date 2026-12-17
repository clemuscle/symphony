#!/usr/bin/env bash
# Protège la forge : c'est le vrai garde-fou (guard.sh n'est qu'un filet côté agent).
#   main : PR obligatoire, CI verte, pas de push forcé ni de suppression
#   tags v* : création/modification réservées aux admins (le tag déclenche la prod)
#   environnement production : approbation humaine avant déploiement
# Idempotent. Usage : forge-protect.sh [--dry-run] [check-requis …]   (défaut : check, le job de lucid.yml)
# Variable : LUCID_REVIEWS=<n> approbations requises sur les PR (défaut 0 : un dev seul ne peut pas s'approuver).
set -uo pipefail
DRY=0; [ "${1:-}" = --dry-run ] && { DRY=1; shift; }
[ $# -eq 0 ] && set -- check
REVIEWS="${LUCID_REVIEWS:-0}"
warned=0
ERR="$(mktemp)"; trap 'rm -f "$ERR"' EXIT
step(){ echo "• $1"; }
warn(){ echo "  ⚠ $1"; warned=1; }

gh_call(){  # gh_call <label> <méthode> <chemin> <json>
  if [ $DRY = 1 ]; then echo "  [dry-run] gh api -X $2 $3 $4"; return 0; fi
  gh api -X "$2" "$3" --input - <<<"$4" >/dev/null 2>"$ERR" \
    && echo "  ✓ $1" || warn "$1 refusé : $(head -c 200 "$ERR") (plan GitHub, droits admin ?)"
}
gl_call(){  # gl_call <label> <méthode> <chemin> <champs -f…>
  local label="$1" m="$2" p="$3"; shift 3
  if [ $DRY = 1 ]; then echo "  [dry-run] glab api -X $m $p $*"; return 0; fi
  glab api -X "$m" "$p" "$@" >/dev/null 2>"$ERR" \
    && echo "  ✓ $label" || warn "$label refusé : $(head -c 200 "$ERR") (existe déjà, plan GitLab, droits ?)"
}

github(){
  local repo me checks id
  repo="$(gh repo view --json nameWithOwner -q .nameWithOwner)" || { echo "✗ gh non authentifié ou dépôt inconnu"; exit 1; }
  me="$(gh api user --jq .id)"
  checks="$(printf '%s\n' "$@" | node -e 'console.log(JSON.stringify(require("fs").readFileSync(0,"utf8").trim().split("\n").map((context)=>({context}))))')"
  step "GitHub $repo"
  upsert(){  # upsert <nom> <json>
    id="$(gh api "repos/$repo/rulesets" --jq ".[] | select(.name==\"$1\") | .id" 2>/dev/null || true)"
    if [ -n "$id" ]; then gh_call "ruleset $1 (mis à jour)" PUT "repos/$repo/rulesets/$id" "$2"
    else gh_call "ruleset $1 (créé)" POST "repos/$repo/rulesets" "$2"; fi
  }
  upsert lucid-main '{"name":"lucid-main","target":"branch","enforcement":"active",
    "conditions":{"ref_name":{"include":["~DEFAULT_BRANCH"],"exclude":[]}},
    "rules":[{"type":"deletion"},{"type":"non_fast_forward"},
      {"type":"pull_request","parameters":{"required_approving_review_count":'"$REVIEWS"',"dismiss_stale_reviews_on_push":true,
        "require_code_owner_review":false,"require_last_push_approval":false,"required_review_thread_resolution":true}},
      {"type":"required_status_checks","parameters":{"strict_required_status_checks_policy":false,"required_status_checks":'"$checks"'}}]}'
  upsert lucid-release-tags '{"name":"lucid-release-tags","target":"tag","enforcement":"active",
    "conditions":{"ref_name":{"include":["refs/tags/v*"],"exclude":[]}},
    "bypass_actors":[{"actor_id":5,"actor_type":"RepositoryRole","bypass_mode":"always"}],
    "rules":[{"type":"creation"},{"type":"update"},{"type":"deletion"}]}'
  gh_call "environnement production (approbation)" PUT "repos/$repo/environments/production" \
    '{"wait_timer":0,"reviewers":[{"type":"User","id":'"$me"'}],"deployment_branch_policy":{"protected_branches":false,"custom_branch_policies":true}}'
  gh_call "production : déploiement depuis les tags v* seulement" POST "repos/$repo/environments/production/deployment-branch-policies" \
    '{"name":"v*","type":"tag"}'
}

gitlab(){  # shortcut: branche par défaut supposée main (trunk-based) ; testé en dry-run seulement.
  step "GitLab (projet courant)"
  gl_call "main protégée (merge via MR, aucun push direct)" POST "projects/:id/protected_branches" \
    -f name=main -f push_access_level=0 -f merge_access_level=30 -f allow_force_push=false
  gl_call "merge seulement si pipeline verte" PUT "projects/:id" -f only_allow_merge_if_pipeline_succeeds=true
  gl_call "tags v* réservés aux maintainers" POST "projects/:id/protected_tags" -f "name=v*" -f create_access_level=40
  gl_call "environnement production (approbation, Premium)" POST "projects/:id/protected_environments" \
    -f name=production -f "deploy_access_levels[][access_level]=40" -f required_approval_count=1
}

case "$(git remote get-url origin 2>/dev/null)" in
  "") echo "✗ aucun remote origin"; exit 1;;
  *github.com*) github "$@";;
  *) gitlab;;
esac
[ $warned = 1 ] && echo "→ certaines protections n'ont pas pu être posées : voir ⚠ ci-dessus (à faire dans l'interface de la forge)."
echo "Note : les agents utilisent ton identité gh/glab, donc tes droits. Pour que la forge les distingue de toi,"
echo "       donne-leur un jeton dédié sans rôle admin (skill delivery §3)."
