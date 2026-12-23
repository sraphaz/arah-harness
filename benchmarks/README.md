# Benchmark: the same tasks with and without ARAH

**Status: no result published yet.** The tasks and the runner are ready and tested. A real run needs a coding agent and spends its tokens.

## Question

Does an agent finish more tasks correctly, and stay in scope more often, when the repository has ARAH? What does it cost in time and tokens?

## Method

| | Without ARAH | With ARAH |
|---|---|---|
| Code, tests and project rules (`CLAUDE.md`) | same | same |
| Task prompt | same | same |
| `arah install --minimal`, MCP and hooks | no | yes |
| Required check | no | `go test ./...` |

- Ten small Go tasks: bugs, validation, new methods, one task across packages.
- Each attempt starts from a new repository. The arms alternate which one goes first.
- **Hidden tests** decide if the result is correct. The agent never sees them.
- Original tests are restored before scoring, so weakening one does not help.
- Every attempt goes to `results.jsonl`, failures included.
- `go test ./benchmarks` proves that each task fails untouched and passes with the reference solution.

## Run

```bash
go install ./cmd/arah
go run ./benchmarks -trials 3 -label "Claude Code X.Y, model Z" -- \
  claude -p --output-format json --permission-mode acceptEdits \
  --allowedTools "Edit,Write,Read,Glob,Grep,Bash(go *),Bash(arah *),mcp__arah"
```

This makes 60 agent sessions (10 tasks × 2 arms × 3). Add `-task 01- -trials 1` to try two sessions first. In headless mode, check that your client loads the project's `.mcp.json`.

Any agent works if it reads the prompt from stdin. Token counts are read from the JSON that `claude -p --output-format json` prints; other agents show zero.

## Limits

- Ten small tasks in one language are a smoke test, not a study.
- The ARAH arm gets extra instructions and a test gate. The benchmark measures that package as a whole, not which part helped.
- The tasks were written by the ARAH project. Independent tasks would be stronger evidence.
- Publish a run even when ARAH loses.
