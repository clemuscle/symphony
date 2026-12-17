#!/usr/bin/env bash
# Statut CI du commit courant, lu sur la forge (rien n'est exécuté en local).
# Usage : ci.sh [wait]   Sortie : 0 vert · 1 rouge · 3 en cours, absent, tout ignoré ou non poussé.
# wait : attend jusqu'à CI_WAIT_MINUTES (30) ; sans aucun run après CI_NO_RUN_SECONDS (120), abandonne.
set -uo pipefail
SHA="$(git rev-parse HEAD)" BR="$(git branch --show-current)"
WAIT="${1:-}" DEADLINE=$((SECONDS + ${CI_WAIT_MINUTES:-30} * 60)) NORUN=$((SECONDS + ${CI_NO_RUN_SECONDS:-120}))
POLL="${CI_POLL_SECONDS:-20}"

if ! git branch -r --contains "$SHA" 2>/dev/null | grep -q .; then
  echo "⏳ $SHA n'est pas poussé : push la branche d'abord"; exit 3
fi

status() {  # → success | failure | pending | none, plus une URL
  case "$(git remote get-url origin 2>/dev/null)" in
    *github.com*)
      gh run list --commit "$SHA" --json status,conclusion,url -L 50 | node -e '
        const r = JSON.parse(require("fs").readFileSync(0, "utf8"));
        const ok = ["success", "skipped", "neutral"];
        const s = !r.length || r.every((x) => x.status === "completed" && x.conclusion === "skipped") ? "none"
          : r.some((x) => x.status !== "completed") ? "pending"
          : r.every((x) => ok.includes(x.conclusion)) ? "success" : "failure";
        console.log(s, (r.find((x) => !ok.includes(x.conclusion)) || r[0] || {}).url || "")';;
    *)  # GitLab (gitlab.com ou auto-hébergé). shortcut: suppose glab ≥ 1.40 (`ci get -F json`), testé avec un faux glab.
      glab ci get -b "$BR" -F json 2>/dev/null | node -e '
        let p = {}; try { p = JSON.parse(require("fs").readFileSync(0, "utf8")); } catch {}
        const st = p.sha === process.argv[1] ? p.status : "";
        // manual : jobs automatiques passés, pipeline en attente d un job manuel (ex. prod)
        const s = !st || st === "skipped" ? "none" : ["success", "manual"].includes(st) ? "success"
          : ["failed", "canceled"].includes(st) ? "failure" : "pending";
        console.log(s, p.web_url || "")' "$SHA";;
  esac
}

while :; do
  read -r S URL < <(status)
  case "$S" in
    success) echo "✓ CI verte ($SHA) $URL"; exit 0;;
    failure) echo "✗ CI rouge ($SHA) $URL"; exit 1;;
  esac
  if [ "$WAIT" != wait ] || (( SECONDS >= DEADLINE )) || { [ "$S" = none ] && (( SECONDS >= NORUN )); }; then
    [ "$S" = none ] && echo "⏳ aucun run CI exécuté pour $SHA (CI configurée ? jobs tous ignorés ?)" \
                    || echo "⏳ CI en cours ($SHA) $URL"
    exit 3
  fi
  sleep "$POLL"
done
