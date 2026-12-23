# ARAH Harness

[![Go](https://github.com/sraphaz/arah-harness/actions/workflows/go.yml/badge.svg?branch=main)](https://github.com/sraphaz/arah-harness/actions/workflows/go.yml)
[![CI](https://github.com/sraphaz/arah-harness/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/sraphaz/arah-harness/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/sraphaz/arah-harness)](https://github.com/sraphaz/arah-harness/releases/latest)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

**Português** · [English](README.en.md)

<p align="center">
  <img src="./assets/readme/hero.svg" width="100%" alt="ARAH Harness">
</p>

O ARAH coloca regras em volta dos agentes de código do seu repositório. Cada tarefa tem **um** responsável, um limite de arquivos e um fim claro: `done`, com evidência conferida, ou `blocked`, com motivo. O merge é sempre humano.

- **"Os testes passam" não basta.** O ARAH executa os checks que você declarou e guarda um recibo: comando, exit code e hash da saída.
- **Escopo de verdade.** Evidência com arquivo inexistente é recusada, e o `git` mostra o que mudou fora do combinado, mesmo que o agente não conte.
- **Tudo no seu repositório.** Um binário, SQLite local, sem servidor e sem conta.
- **Funciona com o seu agente.** MCP para Claude Code, Cursor e outros clientes, ou só o CLI.

## Comece em 5 minutos

**1. Instale o binário.** Linux e macOS:

```bash
os=$(uname -s | tr A-Z a-z); arch=$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')
curl -fLo arah "https://github.com/sraphaz/arah-harness/releases/latest/download/arah-$os-$arch"
chmod +x arah && sudo mv arah /usr/local/bin/
```

No Windows, baixe `arah-windows-amd64.exe` do [Release](https://github.com/sraphaz/arah-harness/releases/latest). Com Go: `go install github.com/sraphaz/arah-harness/cmd/arah@latest`. Os binários são assinados: [como verificar](docs/INSTALL.md).

**2. Adicione ao seu projeto.** Arquivos existentes não são sobrescritos.

```bash
cd meu-projeto
arah install --minimal
arah integrate claude     # ou: arah integrate cursor
arah integrate ci         # a mesma regra no pull request
```

**3. Declare um check** em `arah.config.yaml`. Só pessoas definem o comando; o agente cita o `id`.

```yaml
verification:
  required: [test]
  checks:
    - id: test
      command: ["npm", "test"]
```

**4. Trabalhe normalmente.** No Claude Code, o ARAH olha o que mudou quando o agente termina:

| Mudança | O que o ARAH faz |
|---|---|
| Nenhuma, ou só documentação | fica em silêncio |
| Código | roda os checks e só fala se falharem |
| Pagamento, login, banco, deploy | roda os checks e pede sua revisão |
| Teste apagado, regra do ARAH alterada | questiona o agente e chama você |

`arah guard report` mostra quantas vezes isso pegou algo. Áreas, limites e CI: [modo automático](docs/GUARD.md).

**5. Opcional: tarefas com escopo combinado.** Para trabalhos maiores, ou outros agentes via MCP.

```console
$ arah task create -objective "Corrigir saudação" -paths "src/**"
task task-20261223-…: executing

$ arah task complete -task-id task-20261223-… -evidence "Pronto, os testes passam"
EXECUTION.VERIFICATION_FAILED: check "test" failed with exit code 1: npm test

# depois de corrigir:
$ arah task complete -task-id task-20261223-… -evidence "src/app.js updated"
task task-20261223-…: done
  evidence level: verified
  receipt: test  "npm test" exit=0  2140ms  sha256=9f2c…
```

`arah task timeline` mostra o histórico, e `arah evidence verify` executa os checks de novo para confirmar os recibos. Esse fluxo roda no CI em Linux, macOS e Windows: [`scripts/quickstart-test.sh`](scripts/quickstart-test.sh).

## Como funciona

```mermaid
flowchart LR
  H[Pessoa define a intenção] --> R[ARAH escolhe um responsável<br/>e o escopo]
  R --> A[Agente altera o código]
  A --> C{Checks passam e<br/>arquivos no escopo?}
  C -- não --> A
  C -- sim --> D[done + recibo]
  A -- falta algo --> B[blocked + motivo]
  D --> P[Pull request → CI → merge humano]
```

| Parte | O que faz | Onde |
|---|---|---|
| Tarefas | contrato, um executor, limites de consulta | [EXECUTION_CONTROL.md](docs/EXECUTION_CONTROL.md) |
| Coreografia | escolhe o agente pelos caminhos alterados | `.agents/choreography.yaml` |
| Evidência | recibos, timeline e grafo por tarefa | [EXECUTION_CONTROL.md](docs/EXECUTION_CONTROL.md#evidência-e-bloqueio) |
| MCP | 11 ferramentas para o agente | [mcp-tool-contract.md](docs/architecture/mcp-tool-contract.md) |
| Kernel | manifests, skills e scripts versionados; sua configuração fica à parte | [METHOD.md](docs/METHOD.md) |

**O que o recibo não garante:** o estado fica no disco local, onde um agente pode mexer. O CI continua sendo a prova independente. Detalhes no [ADR-005](docs/adr/005-verifiable-evidence.md).

## Ajuda mesmo?

**Ainda não provamos que sim.** No primeiro [piloto](benchmarks/results/2026-12-23-pilot/README.md), com 10 tarefas pequenas, os agentes acertaram 10 de 10 com e sem ARAH. Nenhum dos agentes com ARAH chegou a usá-lo: só a instrução no `AGENTS.md` não bastou.

O que está provado por testes é o mecanismo: quando a tarefa passa pelo ARAH, evidência falsa, check que falha e mudança fora do escopo são barrados. Por isso o 0.8 trouxe o modo automático, que não depende da iniciativa do agente. Falta repetir o benchmark com ele e com tarefas mais difíceis. Método e código: [benchmark](benchmarks/README.md).

## Comandos

| Comando | Função |
|---|---|
| `arah install` · `update` · `doctor` | instala, atualiza e confere |
| `arah integrate claude\|cursor\|ci` | registra o MCP (e o modo automático, no Claude Code) ou cria o workflow |
| `arah guard ci` · `arah guard report` | confere um pull request · mostra o que o modo automático pegou |
| `arah task create\|status\|complete\|block\|timeline\|context` | ciclo da tarefa |
| `arah evidence graph\|explain\|verify` | evidência e recibos |
| `arah domain sync` · `export-graph` | gera agentes de domínio e o grafo de agentes |
| `arah validate` · `gates` · `sync-check` | confere manifests, specs, segredos e o kernel instalado |
| `arah skill list\|run` · `hooks install` | skills do projeto e pre-commit |
| `arah events` | últimos eventos de sessão e de tarefa |
| `arah mcp serve` | servidor MCP por stdio |

Com `--json`, os comandos respondem em um envelope estável para automação. O código de saída `3` significa "nada foi verificado", para não se confundir com sucesso. Nenhum comando desta tabela precisa de PowerShell; o CI prova isso em um Linux sem ele.

## Passo avançado: TechOrganism

Quando o básico estiver rodando, o ARAH também pode observar o repositório e **propor** melhorias na própria configuração. Os nomes vêm da biologia:

| Nome | Em termos comuns | Comando |
|---|---|---|
| Percepção | detectar stack e domínios | `discover` |
| Organismo | gerar agentes e canais de aviso | `organism bootstrap` |
| Evolução | sugerir ajustes a partir do histórico | `evolve` |
| Homeostase | atualizar tudo de uma vez | `regenerate` |

Nada é aplicado sozinho: as propostas ficam em `docs/_meta/` para você revisar no PR. Só esta parte e os hooks do Cursor ainda usam o CLI PowerShell (`cli/arah.ps1`; no Linux e no macOS, com `pwsh`). Guia: [TECHORGANISM.md](docs/TECHORGANISM.md).

## Documentação

[Instalação](docs/INSTALL.md) · [Método](docs/METHOD.md) · [Governança](docs/GOVERNANCE.md) · [Comparação com outros projetos](docs/MARKET_REFERENCE.md) · [Roadmap](docs/ROADMAP.md) · [Changelog](CHANGELOG.md) · [Site](https://sraphaz.github.io/arah-harness/)

## Desenvolvimento

```bash
go test ./...                    # núcleo, CLI, MCP e validade do benchmark
pwsh ./scripts/self-test.ps1     # CLI PowerShell
go run ./cmd/arah kernel sync    # depois de editar .agents, .skills, .cursor ou scripts
```

`kernel/` é gerado: edite as fontes na raiz. Veja [CONTRIBUTING.md](CONTRIBUTING.md).

[MIT](LICENSE) — Copyright (c) 2026 Raphael / Arah contributors
