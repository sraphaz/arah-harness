# Skills — kernel ARAH

Cada `.skill.yaml` encapsula **comando + guardrail + critério de sucesso**.
Comandos de teste são resolvidos via `arah.config.yaml` quando aplicável.

| Skill | Descrição |
|-------|-----------|
| run-tests | Suíte da área alterada |
| open-pr | Abre PR com template |
| spec-validate | Valida specs YAML |
| harness-run | Executa harness SDD |
| code-review | Revisão estrutural |
| craft-review | Revisão de craft/qualidade |
| sync-docs | Sincroniza documentação |
| spec-author | Autoria de spec |
| backlog-to-issue | Backlog → issue |
| release-cut | Corte de release |
| dep-audit | Auditoria de dependências |
| doc-taxonomy | Valida taxonomia doc |
| iac-plan | Plano de infra |
| register-adr | Registra ADR |
| architecture-review | Revisão arquitetural |
| address-bot-review | Endereça bots |
| respond-bot-review | Responde bots |
| next-phase | Avança fila de fases |
| discover-repo | Observa stack/domínio e propõe células |
| evolve-harness | Self-learning → propostas de evolução |
| regenerate-harness | Homeostase completa no consumidor |
| emit-execution-evidence | Emite ExecutionEvidence v1 (contrato da federação) |

Execução: `arah skill run run-tests -area backend` · lista e modo de cada uma: `arah skill list`

| Modo | Significado |
|------|-------------|
| `native` | roda no próprio `arah`, em qualquer sistema |
| `command` | `run.command` (lista de argumentos) ou script que não é PowerShell |
| `powershell` | ainda precisa de PowerShell 7 (`pwsh`) |
| `manual` | roteiro para o agente ou para uma pessoa; não há o que executar |

`arah skill run` de uma skill manual sai com código 3: nada foi verificado.
Para automatizar uma skill no seu projeto, prefira `run.command`:

```yaml
run:
  command: ["npm", "run", "docs:check"]
```
