# Point d'entrée UNIQUE pour humains, agents, hooks et CI.
# Ce fichier appartient au PROJET. Les recettes de lucid sont dans lucid.just (ne pas éditer).
set shell := ["bash", "-euo", "pipefail", "-c"]
import 'lucid.just'

default:
    @just --list

# Préparation de la CI avant `just check` (dépendances : npm ci, uv sync…). Rien à faire → laisse `@true`.
ci-setup:
    @true

# --- À configurer pour ta stack (supprime le `exit 1`). FAIL-CLOSED : `just check` échoue d'ici là ---
fmt:
    gofmt -w .
lint:
    go vet ./...
typecheck:
    go build ./...
test:
    go test ./...
