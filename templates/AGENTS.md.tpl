# AGENTS.md — Operação por agentes (ARAH)

**Projeto:** {{PROJECT_NAME}}  
**Harness:** ARAH {{HARNESS_VERSION}}

Fonte de verdade para agentes (Cursor, CI). Procedimentos em `.skills/`; operação profunda em `docs/ops/AGENT_OPERATION.md` (crie se necessário).

---

## Princípios

1. **Humano comanda, agente executa** — merge sempre humano  
2. **Tudo via Pull Request** — sem commit direto em `main`  
3. **Escopo mínimo** — cada agente só toca paths do seu manifest  
4. **Doc como código** — documentação no mesmo PR  
5. **Spec-before-code** — proporcional à classe de trabalho  
6. **Contexto sob demanda** — arquivo + CI + sinais tipados  
7. **Agentes propõem; humanos aplicam** — sem spawn silencioso  
8. **Um executor primário** — vários participantes, uma responsabilidade de entrega  

---

## Execution Control Protocol

Toda tarefa executável deve possuir exatamente um primary_executor. O orquestrador encerra o comando da sessão após criar o contrato (`routed` → `executing`). Consultores devolvem parecer estruturado ao executor; não conversam entre si. Conclusão só como `done` (com evidência) ou `blocked` (com motivo). Análise sozinha não fecha intenção executável.

```bash
arah task create -objective "…" -area backend -paths "src/**"   # paths: o que a tarefa pode alterar
arah task complete -task-id task-… -evidence "src/x.ts updated"
```

A evidência precisa citar arquivos reais dentro do escopo. Se `arah.config.yaml` declara checks em `verification.required`, o CLI os executa e só aceita `done` quando passam. Não edite a seção `verification` para fazer uma tarefa passar: isso é decisão humana. Pelo MCP, use `arah_create_task` e `arah_complete_task`.

---

## Fluxos

### Entrega

```text
Intenção → Orquestrador → contrato + executor → alteração → verificação → done|blocked → PR → CI → Merge
```

### Organismo (homeostase)

```text
discover → organism bootstrap → sinais → evolve → regenerate → PR
```

---

## Catálogo

| Tipo | Onde |
|------|------|
| Operacionais | `.agents/README.md` |
| Domínio | `.agents/domain/` (via `arah.config.yaml` + `domain sync`) |
| Specialists | `.agents/specialists/` |
| Coreografia | `.agents/choreography.yaml` (+ overlays locais) |
| Organismo | `docs/_meta/organism.manifest.yaml` |

---

## Skills

```bash
arah skill list
arah skill run <nome> [-area backend|frontend]   # código 3: nada foi verificado
arah validate
```

TechOrganism: `discover-repo` · `evolve-harness` · `regenerate-harness`

---

## Configuração

Edite `arah.config.yaml` (testes, domínios, specialists).

```bash
arah domain sync      # depois de editar domains ou specialists
arah export-graph
```

Estes ainda precisam de PowerShell 7 e do clone do arah-harness (`cli/arah.ps1`):

```powershell
arah discover
arah organism bootstrap
arah evolve
arah regenerate -UpdateKernel
```

Documentação do TechOrganism: no repositório upstream `docs/TECHORGANISM.md`.

---

## Referências

- Upstream: https://github.com/sraphaz/arah-harness  
- Specs: `docs/specs/`  
- Definition of Done: `docs/governance/DEFINITION_OF_DONE.md`  
