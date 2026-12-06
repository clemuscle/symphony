# Recettes de LUCID (mises à jour par `npx github:clemuscle/lucid update`). Ne pas éditer :
# les recettes du projet (fmt, lint, typecheck, test) sont dans `justfile`, qui importe ce fichier.
# --- Sécurité ---
scan:
    gitleaks detect --no-banner --redact
    trivy fs --scanners vuln,misconfig,secret --exit-code 1 --severity HIGH,CRITICAL --skip-dirs .worktrees .

# --- Local rapide (avant commit) ---
quick: fmt lint

# --- Definition of Done : exécutée par la CI (lucid.yml), pas en local ---
check: merge-check vision ai-check board-check lint typecheck test scan
# Échoue tant qu'une mise à jour de lucid attend une fusion (.lucid-merge/, voir la sortie de l'update)
merge-check:
    @if [ -d .lucid-merge ]; then echo "✗ .lucid-merge/ : fusionne ces fichiers de lucid dans les tiens, puis supprime le dossier"; find .lucid-merge -type f; exit 1; fi

# --- CI de la forge (gh ou glab) : statut du commit courant / attente de la fin ---
ci:
    bash scripts/ci.sh
ci-wait:
    bash scripts/ci.sh wait
# Protège la forge : main via PR + CI verte, tags v* réservés, production avec approbation. Voir : just forge-protect --dry-run
forge-protect *args:
    bash scripts/forge-protect.sh {{args}}

# --- Vision (porte d'entrée du projet) ---
# Vérifie la vision (structure, marqueurs, tableaux, questions bloquantes)
vision-check:
    node scripts/vision.mjs check
# Approuve la vision : HUMAIN UNIQUEMENT (terminal interactif requis)
vision-approve:
    node scripts/vision.mjs approve
# Échoue si la vision n'est pas approuvée ou a changé depuis
vision:
    node scripts/vision.mjs status

# --- Boucle autonome (devcontainer uniquement) ---
# Exécute le graphe sur les US ready, un agent neuf par itération : just loop / just loop 5
loop max="10":
    node scripts/loop.mjs --max {{max}}
# Montre ce que la boucle ferait, sans rien lancer
loop-dry:
    node scripts/loop.mjs --dry-run
# Arrête proprement la boucle à la fin de l'itération en cours
loop-stop:
    touch .loop-stop

# --- IA ---
ai-sync:
    node scripts/ai-sync.mjs
    node scripts/board.mjs graph
ai-check:
    node scripts/ai-sync.mjs --check
board-check:
    node scripts/board.mjs validate
board:
    node scripts/board.mjs render && echo "→ ouvre board/board.html"

# --- Git trunk-based : <type>/* → PR → main ; tag vX.Y.Z → prod ---
# Prochaine version semver + changelog depuis les commits (n'écrit rien)
release-notes:
    node scripts/release.mjs
# Vérifie le nom de la branche courante
branch-check:
    bash scripts/hooks/git-conventions.sh branch

# Worktree manuel depuis main (le mode auto crée les siens) : just wt feat US-3-export-csv
wt type name:
    git worktree add .worktrees/{{name}} -b {{type}}/{{name}} main
wt-rm name:
    git worktree remove .worktrees/{{name}}
