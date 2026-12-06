#!/usr/bin/env bash
# Definition of Done = `just check` vert en CI sur le commit courant. Fail-closed. Rien de lourd en local.
# Appelé par : hook SubagentStop (dev), /build, et manuellement.  Usage : dod-gate.sh [US-ID]
# Exit 2 = Claude Code bloque la fin du sous-agent et lui renvoie le message.
[ -t 0 ] || cat >/dev/null
US="${1:-$(git branch --show-current 2>/dev/null | grep -oE 'US-[0-9]+' | head -1)}"
ROOT="$(git rev-parse --show-toplevel)"
log(){ [ -n "$US" ] && node "$ROOT/scripts/board.mjs" event --type gate --actor dod --us "$US" --note "$1" >/dev/null 2>&1 || true; }
if [ -n "$(git -C "$ROOT" status --porcelain)" ]; then
  log "DoD échouée : changements non commités"; echo "Porte DoD : commit et push tes changements, puis just ci-wait." >&2; exit 2
fi
OUT="$(cd "$ROOT" && bash scripts/ci.sh)"; RC=$?
echo "$OUT" >&2
case $RC in
  0) log "DoD ok : $OUT"; exit 0;;
  1) log "DoD échouée : $OUT"; echo "Porte DoD : CI rouge. Lis les logs, corrige, pousse, puis just ci-wait. Ne rapporte pas 'done'." >&2; exit 2;;
  *) log "DoD en attente : $OUT"; echo "Porte DoD : CI pas encore verte. Lance just ci-wait avant de terminer." >&2; exit 2;;
esac
