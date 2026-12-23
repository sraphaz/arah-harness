# ADR-005 — Evidência verificável: checks declarados e recibos

- **Status:** Proposed — o merge humano é o ato de aceite
- **Date:** 2026-12-23
- **Relates:** ADR-001 (CLI Go), ADR-002 (runtime cohesion)

## Context

`task complete` prometia "evidência concreta", mas aceitava qualquer texto com ponto ou
barra: "Pronto.", "tests pass" e arquivos inexistentes concluíam uma tarefa.
`verification_commands` existia no contrato e nada o executava. O PowerShell checava
`allowed_paths`; o Go e o MCP não.

## Decision

1. Evidência de execução cita arquivos reais dentro de `allowed_paths`, ou a tarefa passa por um check.
2. Checks são declarados por um humano em `arah.config.yaml`, como lista de argumentos. Agentes citam o `id`.
3. O ARAH executa os checks no `complete` e grava recibos. Falhou, a tarefa continua aberta.
4. O resultado informa `evidence_level`: `declared` ou `verified`.

## Alternatives

- **Agente envia o comando:** rejeitado. Vira shell genérico no MCP, um não objetivo do contrato.
- **Agente envia o recibo:** rejeitado. Seria mais uma afirmação.
- **Assinar os recibos:** adiado. A chave ficaria no mesmo disco que o agente acessa.
- **Reimplementar checks no PowerShell:** rejeitado. Ele recusa e aponta para o CLI Go.

## Consequences

- Mudança de comportamento: evidências vagas, arquivos inexistentes ou fora do escopo passam a falhar.
- Projetos com pastas fora do padrão usam `-paths` / `paths`.
- `complete` pode demorar o tempo da suíte de testes. `timeout_seconds` limita cada check.
- O recibo não resiste a quem edita `.arah/local/`; `arah evidence verify` e o CI cobrem isso.
