#!/usr/bin/env bash
# PreToolUse(Bash) : bloque les commandes destructrices ou de contournement, quel que soit le mode.
# Merge et tag de release : autorisés seulement si .ai/config.json autonomy.merge / autonomy.release vaut true.
# Les règles git ne regardent qu'une commande simple (entre ; && || | ou retour ligne) :
# `git push <branche> && gh pr create --base main` n'est pas un push sur main.
cd "$(git rev-parse --show-toplevel 2>/dev/null || pwd)" || exit 2
read -r MERGE RELEASE CMD < <(node -e '
  let s = ""; process.stdin.on("data", (d) => (s += d)).on("end", () => {
    let a = {}; try { a = JSON.parse(require("fs").readFileSync(".ai/config.json", "utf8")).autonomy || {}; } catch {}
    let c = ""; try { c = JSON.parse(s).tool_input.command || ""; } catch {}
    console.log(+!!a.merge, +!!a.release, c.replace(/\n/g, " ; "));
  })')
deny(){ echo "Bloqué par guard.sh : $1" >&2; exit 2; }
has(){ [[ "$CMD" =~ $1 ]]; }
S='[^;&|]*'      # reste dans la même commande simple
E='([[:space:]]|$)'

[[ "$CMD" == *"--no-verify"* ]]                         && deny "contournement des hooks git"
has "git push${S}[[:space:]](--force|-f$E)"              && deny "push forcé"
has "git push${S}[[:space:]:+](refs/heads/)?main$E"     && deny "push direct sur main : passe par une PR/MR"
case "$CMD" in *"rm -rf /"*|*"rm -rf ~"*|*"rm -rf ."*)   deny "suppression massive";; esac
case "$CMD" in *"terraform apply"*|*"tofu apply"*|*"terraform destroy"*|*"tofu destroy"*|*"kubectl delete"*|*"helm uninstall"*)
                                                          deny "action infra : passe par la pipeline";; esac
case "$CMD" in *"vision-approve"*|*"vision.mjs approve"*|*".vision.lock"*)
                                                          deny "l'approbation de la vision est réservée à l'humain";; esac
case "$CMD" in *"board/backlog.json"*|*"board/board.json"*)
  [[ "$CMD" == *"scripts/board.mjs"* ]] || deny "écris le board via scripts/board.mjs";; esac
if [ "$MERGE" != 1 ] && has "(gh[[:space:]]+pr|glab[[:space:]]+mr)[[:space:]]+merge"; then
  deny "merge réservé à l'humain (autonomy.merge: false)"; fi
if [ "$RELEASE" != 1 ] && { has "git tag${S}[[:space:]]v[0-9]" || has "git push${S}([[:space:]]v[0-9]|--tags|refs/tags/)" \
  || has "(gh|glab)[[:space:]]+release[[:space:]]+create"; }; then
  deny "tag de release (= déploiement prod) réservé à l'humain (autonomy.release: false)"; fi
exit 0
