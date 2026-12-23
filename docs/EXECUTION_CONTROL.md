# Execution Control Protocol

> Tarefas explícitas são opcionais desde o 0.8. No dia a dia, o [modo automático](GUARD.md) confere o diff sozinho.

**Versão:** 1.0 · **Spec:** [`docs/specs/arah-execution-control.spec.yaml`](specs/arah-execution-control.spec.yaml)

## Problema resolvido

O ARAH já tinha agentes, coreografia, autonomia e gates, mas a sessão podia entrar em ciclos de análise → consulta → handoff → reanálise sem alteração concreta. O orquestrador roteia corretamente e não altera produto; a coreografia, porém, podia co-ativar vários agentes sem um **executor primário** canônico.

## Princípio central

> Uma tarefa pode possuir vários participantes, mas deve possuir **exatamente um** executor primário.

Consultores e revisores participam; só o executor conduz a entrega.

## Ciclo de vida

```text
intenção
  → roteamento (orquestrador)
  → contrato (routed)
  → executing (orquestrador encerra o comando da sessão)
  → consultas limitadas (parecer → executor)
  → alteração concreta
  → verifying
  → done | blocked
```

Estados: `intake` → `routed` → `executing` → `verifying` → `done` | `blocked`.

Após `executing`, **não** há retorno a `routed`.

## Contrato

Schema: [`schemas/arah-harness/execution-contract.schema.yaml`](../schemas/arah-harness/execution-contract.schema.yaml)

Ledger (quente, gitignored):

```text
.arah/local/execution/
  active/<task-id>.yaml
  completed/<task-id>.yaml
  blocked/<task-id>.yaml
  <task-id>/BRIEFING.md
  <task-id>/consultations/*.yaml
```

## Papéis

| Papel | Quem | Pode |
|-------|------|------|
| Router | orchestrator | classificar, resolver coreografia, criar contrato |
| Executor | um agente `can_execute` | alterar arquivos, evidenciar, concluir/bloquear |
| Consultant | domain / advisors | parecer estruturado ao executor |
| Reviewer | qa, pr-steward, security | revisar; não redefinir executor |

Parecer: [`consultation-result.schema.yaml`](../schemas/arah-harness/consultation-result.schema.yaml). Consultor **não** chama outro consultor.

## Classes de trabalho

| Classe | Consultas | Handoffs | Spec |
|--------|-----------|----------|------|
| trivial | 0 | 0 | não |
| standard | 1 | 1 | leve |
| architectural | 2 | 2 | completa |
| release | 2 | 1 | + human gate |

## Evidência e bloqueio

- `intent_type: execution` + `done` ⇒ a evidência cita ao menos um **arquivo real**, ou a tarefa passa por um check declarado. Frases como "tests pass" são afirmação, não evidência.
- Arquivos citados precisam existir (ou ter existido no git, no caso de remoção) e estar dentro de `allowed_paths`.
- `blocked` ⇒ `blocking_reason` específico (uma dependência ou decisão humana).

### Mudanças reais, não só as citadas

Ao criar a tarefa, o ARAH registra o commit atual e os arquivos que já estavam modificados.
No `complete`, ele compara com o `git`: commits novos, alterações e arquivos não rastreados.

- Mudança fora de `allowed_paths` ⇒ `CHANGES_OUT_OF_SCOPE`, mesmo que o agente não a cite.
- O que já estava modificado antes da tarefa não conta.
- Arquivos no escopo de outra tarefa simultânea e commits vindos de `origin/main` não contam.
- As mudanças no escopo ficam em `result.changed_files`.

`verification.scope_check` aceita `enforce` (padrão), `warn` ou `off`. Limites: arquivos
ignorados pelo `.gitignore` não aparecem; sem git não há comparação; tarefas concluídas pelo
CLI PowerShell não passam por ela; commits enviados direto para `origin/main` durante a tarefa
não contam (proteja a branch); arquivos gerados pelos checks também não.

### Checks e recibos

Um humano declara os comandos em `arah.config.yaml`. O agente só cita o `id`:

```yaml
verification:
  required: [test]          # exigido em toda tarefa de execução
  timeout_seconds: 600
  checks:
    - id: test
      command: ["go", "test", "./..."]   # lista de argumentos, sem shell
```

`arah task complete` executa os checks. Se algum falha, a tarefa continua em `executing`
e a timeline recebe `task.verification_failed`. Se todos passam, o contrato guarda um
**recibo** por check: comando, exit code, SHA-256 da saída, duração e commit.

| `evidence_level` | Significado |
|---|---|
| `declared` | O agente citou arquivos reais, no escopo. Nenhum comando foi executado pelo ARAH. |
| `verified` | O próprio ARAH executou os checks e todos passaram. |

**O que o recibo não garante.** O estado fica em `.arah/local/`, um diretório local que
um agente com acesso ao disco consegue editar, assim como o `arah.config.yaml`. Por isso:

- `arah evidence verify -task-id …` executa os checks de novo e compara;
- o CI continua sendo a prova independente;
- mudanças em `verification` devem ser revisadas no PR.

O CLI PowerShell aplica as mesmas regras de caminho e escopo, mas não executa checks:
ele recusa concluir tarefas que os exigem e aponta para o CLI Go.

## Limites

Configuráveis em `arah.config.yaml` → `execution_control.limits`. Ao atingir o limite: executor prossegue com o melhor disponível **ou** bloqueia com pergunta humana — nunca “mais uma análise genérica”.

## CLI

```bash
# CLI Go
arah task create -objective "…" -area backend -paths "src/**" -verify test
arah task complete -task-id task-… -evidence "src/x.ts updated"
arah evidence verify -task-id task-…
```

`-paths` substitui o escopo padrão da área. Use quando o projeto não segue pastas como `backend/`.

```powershell
# CLI PowerShell
arah task create -Objective "…" -Area backend -Class standard
arah task status -TaskId task-…
arah task validate -TaskId task-…
arah task complete -TaskId task-… -Evidence "src/x.ts updated; tests passed"
arah task block -TaskId task-… -Reason "Credencial X ausente"
```

Runtime: `./scripts/agents/execute-task.ps1` · Validator: `./scripts/harness/validate-execution-contract.ps1`

## Cursor / Claude Code

Rule: [`.cursor/rules/arah-execution-control.mdc`](../.cursor/rules/arah-execution-control.mdc)

O runtime **não** simula LLM: emite contrato + briefing; o agente executor aplica a mudança e chama `task complete|block`.

## Exceção controlada — fase de bootstrap (`assess-repo`)

A assessment experimental **Repo Perspective** (`arah assess-repo` / skill `repo-perspective-assess`) gera pareceres **em série** (um agent por vez) sob `.arah/visions/` — opinião, As-Is, Gaps, action plan, backlog e memory. Isso **não** é entrega de produto e **não** reabre handoffs livres:

| | Entrega (ECP) | Bootstrap assessment |
|--|---------------|----------------------|
| Objetivo | alterar código / evidenciar done\|blocked | observar + documentar As-Is/Gaps/To-Be |
| Executores | exatamente um `primary_executor` | nenhum (só artefatos de visão) |
| Consultas | limitadas no contrato | N pareceres seriais, isolados |
| Merge | via PR humano | opcional versionar visões |

Detalhes: [REPO_VISIONS.md](REPO_VISIONS.md).

## Exceção controlada — slice compose (`slice plan`)

Antes da entrega, `arah slice plan` (skill `slice-compose`) gera um plano em `docs/_arah/slice-plans/` cruzando backlog de produto, prioridades dos agent-BL e sugestões do usuário. Isso **ainda não** é execução:

| | Entrega (ECP) | Slice compose |
|--|---------------|---------------|
| Objetivo | alterar código / evidenciar done\|blocked | propor escopo da fatia |
| Executores | exatamente um `primary_executor` | nenhum (só artefato de plano) |
| Fonte | contrato | Product ∩ Agent-BL ∩ User |

Detalhes: [SLICE_COMPOSE.md](SLICE_COMPOSE.md).

## Compatibilidade

- Instalações novas: `execution_control.enabled: true`
- Consumidores sem bloco: `regenerate` / `init` migram defaults sem sobrescrever overlays
- `enabled: false` desliga o contrato formal (modo compat)

## Troubleshooting

| Sintoma | Causa provável |
|---------|----------------|
| `exactly_one_primary_executor_required` | regra sem executor elegível |
| `consultant_to_consultant_handoff_forbidden` | consultor tentou acionar outro consultor |
| `completion_evidence_required` | tentou `done` sem citar arquivo e sem check |
| `EVIDENCE_PATH_NOT_FOUND` | a evidência cita arquivo que não existe |
| `PATH_OUT_OF_SCOPE` | arquivo fora do escopo: recrie com `-paths` ou bloqueie |
| `CHANGES_OUT_OF_SCOPE` | o git mostra mudança fora do escopo; desfaça, ignore o artefato de build ou peça mais escopo |
| `VERIFICATION_FAILED` | um check falhou; veja `output_tail` |
| `verification_requires_arah_cli` | tarefa com checks: conclua pelo CLI Go |
| `invalid_state_transition` | ex.: executing → routed |
| `consultation_limit_exceeded` | prosseguir ou `task block` |
