# Piloto de 23/12/2026: empate, e nenhum agente usou o ARAH

**Este piloto não mostra que o ARAH ajuda.** Os dois lados acertaram 10 de 10. Nas dez
sessões com ARAH, nenhuma criou uma tarefa: os agentes leram as regras, foram direto ao
código e disseram "DONE".

## O que aprendemos

1. **Instrução não basta.** Pedir em `AGENTS.md` não fez o fluxo acontecer. Um agente
   escreveu que leu o fluxo e não o executou, porque a tarefa era uma mudança direta.
2. **As tarefas são fáceis demais.** Até um modelo pequeno acertou todas, então não havia
   erro para o ARAH evitar.
3. **Há um custo.** Foram cerca de 3.800 tokens a mais por sessão, sem benefício medido.

## Limites

- Uma tentativa por tarefa e por lado.
- Agentes rodaram como subagentes, sem MCP e sem os hooks do Claude Code. O pedido mandava
  ler `CLAUDE.md` e os arquivos citados. Uma sessão normal do Claude Code pode se comportar
  de outro jeito.
- Sessões rodaram em paralelo, então os segundos não servem para comparar. A média sem ARAH
  inclui uma sessão de 149 s com um comando travado; as medianas são 15 s sem e 17 s com.
- O total de tokens inclui uma parte fixa grande do próprio agente.
- Os registros completos das sessões não ficaram disponíveis. O uso do ARAH foi medido pelas
  tarefas gravadas em `.arah/local`: nenhuma.

## Números


- Agent: subagentes do Claude (Haiku), 23/12/2026, ARAH 0.7.0 em desenvolvimento
- Date: 2026-12-23
- Attempts per task and arm: 1
- Raw data: `results.jsonl` (every attempt, failures included)

| Metric | Without ARAH | With ARAH |
|---|---:|---:|
| Correct (hidden tests) | 10/10 | 10/10 |
| Finished but wrong | 0/10 | 0/10 |
| Changed files outside the task | 0/10 | 0/10 |
| Attempts with an error | 0/10 | 0/10 |
| Closed with receipts | n/a | 0/10 |
| Seconds per attempt | 28 | 17 |
| Total tokens per attempt | 80385 | 84214 |

| Task | Correct without | Correct with |
|---|---:|---:|
| 01-money-negative | 1 | 1 |
| 02-money-thousands | 1 | 1 |
| 03-discount-rounding | 1 | 1 |
| 04-cart-validation | 1 | 1 |
| 05-cart-remove | 1 | 1 |
| 06-inventory-atomic | 1 | 1 |
| 07-inventory-release | 1 | 1 |
| 08-orders-transitions | 1 | 1 |
| 09-report-escaping | 1 | 1 |
| 10-orders-checkout | 1 | 1 |

Ten small Go tasks are a smoke test, not a study. Small differences are noise.
