#!/usr/bin/env bash
# Sandbox : c'est ICI (et seulement ici) qu'on autorise l'agent en mode autonome.
set -euo pipefail
npm i -g @anthropic-ai/claude-code opencode-ai lefthook
# gitleaks pour le hook pre-commit ; trivy, build et tests tournent en CI.
curl -sSfL https://github.com/gitleaks/gitleaks/releases/download/v8.30.1/gitleaks_8.30.1_linux_x64.tar.gz | sudo tar xz -C /usr/local/bin gitleaks
lefthook install
node scripts/ai-sync.mjs
echo "✓ devcontainer prêt. Lance : claude  ou  opencode"
