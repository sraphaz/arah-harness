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
awk '
  $0 == "  checks: []" {
    print "  checks:"
    print "    - id: whitespace"
    print "      command: [\"git\", \"diff\", \"--check\"]"
    next
  }
  { print }
' arah.config.yaml > cfg.tmp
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
arah task complete -task-id "$id" -evidence "src/app.txt updated" | tee out.txt
grep -q "evidence level: verified" out.txt
grep -q "exit=0" out.txt
arah evidence verify -task-id "$id" | grep -q '"confirmed": *true'
arah task timeline -task-id "$id"
echo "quickstart: OK"
