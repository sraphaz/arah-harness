# ADR-006 — Modo automático: o diff decide quando o ARAH aparece

- **Status:** Proposed — o merge humano é o ato de aceite
- **Date:** 2026-12-23
- **Relates:** ADR-005 (evidência verificável)

## Context

No [primeiro piloto](../../benchmarks/results/2026-12-23-pilot/README.md), nenhum dos 10 agentes com ARAH criou uma tarefa,
embora o `AGENTS.md` mandasse. As instruções custaram cerca de 5% a mais de tokens e não mudaram o resultado.

## Decision

1. O hook `Stop` do Claude Code avalia o diff desde o início da sessão. O agente não executa nenhum passo.
2. O risco sai dos caminhos alterados e de `arah.config.yaml`, por regras fixas.
3. As regras em vigor são as do início da sessão; no CI, as da branch de destino.
4. O agente recebe a falha no máximo `max_attempts` vezes. Depois, a decisão é da pessoa.
5. Se o próprio guard falha, ele não prende o agente, mas avisa a pessoa.
6. Tarefas explícitas passam a ser opcionais e o `AGENTS.md` instalado fica com poucas linhas.

## Alternatives

- **Um modelo classifica o risco:** rejeitado. Custa tokens, varia entre execuções e pode ser convencido pelo texto do agente.
- **Bloquear cada edição (`PreToolUse`):** rejeitado. Interrompe o trabalho normal, e um arquivo isolado diz pouco sobre o risco.
- **Só CI:** insuficiente. O agente descobriria a falha depois de encerrar a sessão.

## Consequences

- Terminar uma mudança de código demora o tempo dos checks obrigatórios.
- O ganho ainda não foi medido. `arah guard report` e uma nova rodada do benchmark respondem isso.
