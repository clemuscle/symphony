# LSN-0003 — Formater avec le gofmt de la toolchain du module (`$(go env GOROOT)/bin/gofmt`), pas celui du PATH
| Date | Session / US | Agent | Modèle | Harness |
|---|---|---|---|---|
| 2026-12-06 | PR #1 | orchestrateur | claude-opus-5-5 | claude |
## Erreur
`gofmt -l` local (PATH : `/usr/local/go`, plus ancien) ne voyait rien ; `go` bascule sur la toolchain 1.27.0 de `go.mod`, dont le gofmt formate autrement.
## Problème
CI rouge (job Go, étape gofmt) sur `cmd/symphony/compile.go`.
## Solution
`"$(go env GOROOT)/bin/gofmt" -w` sur le fichier.
## Leçon
Vérifier le format avec `"$(go env GOROOT)/bin/gofmt" -l cmd internal stacks`, comme la CI.
## Occurrences
- 2026-12-06 PR #1
