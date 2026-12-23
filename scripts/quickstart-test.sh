#!/usr/bin/env bash
# Executa o fluxo do README em um repositório vazio. Precisa de `arah` e `git` no PATH.
set -euo pipefail

dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
cd "$dir"
git init -q .
mkdir src
echo "hello" > src/app.txt

arah install --minimal -name demo
arah integrate claude
arah doctor

# Declara um check que qualquer máquina com git consegue executar.
awk '/^  checks: \[\]$/ {
  print "  checks:"
  print "    - id: whitespace"
  print "      command: [\"git\", \"diff\", \"--check\"]"
  next
} { print }' arah.config.yaml > cfg.tmp
mv cfg.tmp arah.config.yaml

new_task() {
  arah task create -objective "Update greeting" -paths "src/**" "$@" --json |
    sed -n 's/.*"task_id": *"\([^"]*\)".*/\1/p' | head -1
}

id=$(new_task)
for claim in "Done." "tests pass" "src/ghost.txt updated" "README.md updated"; do
  if arah task complete -task-id "$id" -evidence "$claim"; then
    echo "FAIL: accepted \"$claim\""
    exit 1
  fi
done
arah task complete -task-id "$id" -evidence "src/app.txt updated" | grep "evidence level: declared"

id=$(new_task -verify whitespace)

# O agente altera um arquivo fora do escopo e não o cita: o git mostra.
echo "x" > stray.txt
if arah task complete -task-id "$id" -evidence "src/app.txt updated"; then echo "FAIL: missed an undeclared change"; exit 1; fi
rm stray.txt
arah task complete -task-id "$id" -evidence "src/app.txt updated" > .arah/local/out.txt
cat .arah/local/out.txt
grep -q "evidence level: verified" .arah/local/out.txt
grep -q "exit=0" .arah/local/out.txt
arah evidence verify -task-id "$id" | grep -q '"confirmed": *true'
arah task timeline -task-id "$id"

# Configuração de agentes, sem PowerShell.
arah sync-check
arah domain sync
if arah domain sync | grep "^wrote"; then echo "FAIL: second domain sync changed files"; exit 1; fi
arah export-graph
arah validate
arah hooks install
git -c user.name=t -c user.email=t@example.com add -A
git -c user.name=t -c user.email=t@example.com -c commit.gpgsign=false commit -qm "pre-commit aprova"
arah gates qa

# O hook barra um segredo mesmo no início de um diff grande.
{ echo 'token = "abcdefghijklmnop1234"'; seq 1 100000; } > src/leak.txt
git add src/leak.txt
if git -c user.name=t -c user.email=t@example.com commit -qm leak; then echo "FAIL: committed a secret"; exit 1; fi
git rm -q --cached src/leak.txt && rm src/leak.txt

# Sem comando de teste, "nada verificado" não pode parecer sucesso.
code=0; arah skill run run-tests || code=$?
[ "$code" = 3 ] || { echo "FAIL: run-tests without a command exited $code"; exit 1; }
sed 's/^  backend: ""/  backend: "git --version"/' arah.config.yaml > cfg.tmp && mv cfg.tmp arah.config.yaml
arah skill run run-tests -area backend

# Um manifest quebrado precisa ser barrado.
printf 'id: broken\n' > .agents/broken.agent.yaml
if arah validate manifests; then echo "FAIL: accepted a broken manifest"; exit 1; fi
rm .agents/broken.agent.yaml

# Modo automático: o que o Claude Code envia ao hook, sem nenhuma ação do agente.
git add -A && git -c user.name=t -c user.email=t@example.com -c commit.gpgsign=false commit -qm base
awk '/^  required: \[\]/ { print "  required: [whitespace]"; next } { print }' arah.config.yaml > cfg.tmp && mv cfg.tmp arah.config.yaml
git -c user.name=t -c user.email=t@example.com -c commit.gpgsign=false commit -qam check
hook() { printf '{"session_id":"s1","hook_event_name":"%s","stop_hook_active":%s}' "$1" "${2:-false}" | arah hook; }
hook SessionStart
[ -z "$(hook Stop)" ] || { echo "FAIL: spoke without changes"; exit 1; }
echo "notes" > notes.md
[ -z "$(hook Stop)" ] || { echo "FAIL: spoke about documentation"; exit 1; }
printf 'hello   \n' > src/app.txt.go # espaço no fim da linha: o check falha
git add -N src/app.txt.go
hook Stop | grep '"decision":"block"'
printf 'hello\n' > src/app.txt.go
[ -z "$(hook Stop true)" ] || { echo "FAIL: spoke after the fix"; exit 1; }
arah guard report | tee .arah/local/report.txt
grep -q "fixed after the warning: 1" .arah/local/report.txt
echo "quickstart: OK"
