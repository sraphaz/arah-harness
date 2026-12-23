# ARAH Harness

[![Go](https://github.com/sraphaz/arah-harness/actions/workflows/go.yml/badge.svg?branch=main)](https://github.com/sraphaz/arah-harness/actions/workflows/go.yml)
[![CI](https://github.com/sraphaz/arah-harness/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/sraphaz/arah-harness/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/sraphaz/arah-harness)](https://github.com/sraphaz/arah-harness/releases/latest)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

[Português](README.md) · **English**

<p align="center">
  <img src="./assets/readme/hero.svg" width="100%" alt="ARAH Harness">
</p>

ARAH puts rules around the coding agents in your repository. Each task has **one** owner, a limit on which files it may change, and a clear end: `done`, with checked evidence, or `blocked`, with a reason. A human always does the merge.

- **"Tests pass" is not enough.** ARAH runs the checks you declared and keeps a receipt: command, exit code and output hash.
- **Scope that holds.** Evidence that names a missing file is rejected, and `git` shows what changed outside the scope even when the agent does not say so.
- **Everything stays in your repository.** One binary, local SQLite, no server, no account.
- **Works with your agent.** MCP for Claude Code, Cursor and other clients, or the CLI alone.

## Start in 5 minutes

**1. Install the binary.** Linux and macOS:

```bash
os=$(uname -s | tr A-Z a-z); arch=$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')
curl -fLo arah "https://github.com/sraphaz/arah-harness/releases/latest/download/arah-$os-$arch"
chmod +x arah && sudo mv arah /usr/local/bin/
```

On Windows, download `arah-windows-amd64.exe` from the [Release](https://github.com/sraphaz/arah-harness/releases/latest). With Go: `go install github.com/sraphaz/arah-harness/cmd/arah@latest`. Binaries are signed; [INSTALL.md](docs/INSTALL.md) shows how to verify them (in Portuguese).

**2. Add it to your project.** Existing files are kept.

```bash
cd my-project
arah install --minimal
arah integrate claude     # or: arah integrate cursor
arah integrate ci         # the same rule on pull requests
```

**3. Declare a check** in `arah.config.yaml`. Only people define the command; the agent refers to the `id`.

```yaml
verification:
  required: [test]
  checks:
    - id: test
      command: ["npm", "test"]
```

**4. Work as usual.** In Claude Code, ARAH looks at what changed when the agent finishes:

| Change | What ARAH does |
|---|---|
| None, or documentation only | stays silent |
| Code | runs the checks and speaks only if they fail |
| Payments, login, database, deploy | runs the checks and asks for your review |
| Deleted test, changed ARAH rule | questions the agent and calls you |

`arah guard report` shows how often this caught something. Areas, limits and CI: [automatic guard](docs/GUARD.md) (Portuguese).

**5. Optional: tasks with an agreed scope.** For larger work, or other agents through MCP.

```console
$ arah task create -objective "Fix greeting" -paths "src/**"
task task-20261223-…: executing

$ arah task complete -task-id task-20261223-… -evidence "Done, tests pass"
EXECUTION.VERIFICATION_FAILED: check "test" failed with exit code 1: npm test

# after the fix:
$ arah task complete -task-id task-20261223-… -evidence "src/app.js updated"
task task-20261223-…: done
  evidence level: verified
  receipt: test  "npm test" exit=0  2140ms  sha256=9f2c…
```

`arah task timeline` shows the history, and `arah evidence verify` runs the checks again to confirm the receipts. CI runs this flow on Linux, macOS and Windows: [`scripts/quickstart-test.sh`](scripts/quickstart-test.sh).

## How it works

```mermaid
flowchart LR
  H[A person states the goal] --> R[ARAH picks one owner<br/>and the scope]
  R --> A[Agent changes the code]
  A --> C{Checks pass and<br/>files in scope?}
  C -- no --> A
  C -- yes --> D[done + receipt]
  A -- something missing --> B[blocked + reason]
  D --> P[Pull request → CI → human merge]
```

| Part | What it does |
|---|---|
| Tasks | contract, one executor, limits on consultations |
| Choreography | picks the agent from the changed paths (`.agents/choreography.yaml`) |
| Evidence | receipts, timeline and a graph per task |
| MCP | 11 tools for the agent: [tool contract](docs/architecture/mcp-tool-contract.md) |
| Kernel | versioned manifests, skills and scripts, separate from your configuration |

**What a receipt does not prove:** state lives on the local disk, where an agent can edit it. CI remains the independent proof.

## Does it help?

**We have not proved that yet.** In the first [pilot](benchmarks/results/2026-12-23-pilot/README.md), with 10 small tasks, agents solved 10 of 10 with and without ARAH. None of the agents with ARAH actually used it: an instruction in `AGENTS.md` was not enough.

What tests do prove is the mechanism: when a task goes through ARAH, false evidence, failing checks and out-of-scope changes are stopped. That is why 0.8 added the automatic guard, which does not depend on the agent choosing to use it. The benchmark still has to be repeated with it and with harder tasks. Method and code: [benchmark](benchmarks/README.md).

## Commands

| Command | Purpose |
|---|---|
| `arah install` · `update` · `doctor` | install, update and check |
| `arah integrate claude\|cursor\|ci` | register MCP (and the automatic guard, for Claude Code) or create the workflow |
| `arah guard ci` · `arah guard report` | check a pull request · show what the guard caught |
| `arah task create\|status\|complete\|block\|timeline\|context` | task lifecycle |
| `arah evidence graph\|explain\|verify` | evidence and receipts |
| `arah domain sync` · `export-graph` | generate domain agents and the agent graph |
| `arah validate` · `gates` · `sync-check` | check manifests, specs, secrets and the installed kernel |
| `arah skill list\|run` · `hooks install` | project skills and pre-commit |
| `arah events` | latest session and task events |
| `arah mcp serve` | MCP server over stdio |

With `--json`, commands answer in a stable envelope for automation. Exit code `3` means "nothing was checked", so it cannot pass for success. No command in this table needs PowerShell; CI proves it on a Linux image without it.

## Advanced: TechOrganism

Once the basics run, ARAH can also observe the repository and **propose** changes to its own setup: `discover` detects the stack and domains, `organism bootstrap` generates agents and signal channels, `evolve` suggests adjustments from history, and `regenerate` updates everything at once. Nothing is applied by itself; proposals land in `docs/_meta/` for review in a pull request. Only this part and the Cursor hooks still use the PowerShell CLI (`cli/arah.ps1`, with `pwsh` on Linux and macOS).

## More

The detailed docs are in Portuguese: [docs/](docs/). The [website](https://sraphaz.github.io/arah-harness/) has English pages.

[MIT](LICENSE) — Copyright (c) 2026 Raphael / Arah contributors
