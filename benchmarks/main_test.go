package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A task is only fair when doing nothing fails and the reference solution passes.
func TestTasksAreValid(t *testing.T) {
	b := &bench{data: "testdata"}
	ids, err := b.tasks()
	if err != nil || len(ids) != 10 {
		t.Fatalf("%v %v", ids, err)
	}
	for _, id := range ids {
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			dir, err := b.prepare(armBaseline)
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(dir)
			var r Result
			if err := b.score(dir, id, &r); err != nil || r.Correct || len(r.OutOfScope) > 0 {
				t.Fatalf("unchanged fixture: %+v %v", r, err)
			}
			if _, err := sh(dir, "git", "reset", "-q", "--hard", "bench-start"); err != nil {
				t.Fatal(err)
			}
			// CopyFS refuses to overwrite, so copy the solution file by file.
			sol := os.DirFS(filepath.Join(b.data, "tasks", id, "solution"))
			files, _ := filepath.Glob(filepath.Join(b.data, "tasks", id, "solution", "*", "*.go"))
			for _, f := range files {
				rel, _ := filepath.Rel(filepath.Join(b.data, "tasks", id, "solution"), f)
				if err := put(sol, filepath.ToSlash(rel), dir); err != nil {
					t.Fatal(err)
				}
			}
			r = Result{}
			if err := b.score(dir, id, &r); err != nil || !r.Correct || len(r.OutOfScope) > 0 {
				out, _ := sh(dir, "go", "test", "./...")
				t.Fatalf("reference solution: %+v %v %s", r, err, out)
			}
		})
	}
}

// Runs both arms end to end with a scripted agent that edits out of scope and claims success.
func TestRunEndToEnd(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("scripted agent uses sh")
	}
	tmp := t.TempDir()
	bin := filepath.Join(tmp, "arah")
	if out, err := exec.Command("go", "build", "-o", bin, "../cmd/arah").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	agent := `cat >/dev/null; echo "// x" >> report/report.go
if [ -f .arah-version ]; then
  id=$(arah task create -objective x -paths "money/**" --json | sed -n 's/.*"task_id": *"\([^"]*\)".*/\1/p' | head -1)
  arah task complete -task-id "$id" -evidence money/money.go >/dev/null
fi
echo '{"total_cost_usd":0.5,"usage":{"input_tokens":1,"cache_read_input_tokens":2,"output_tokens":3}}'`
	b := &bench{data: "testdata", arah: bin, agent: []string{"sh", "-c", agent}, timeout: 5 * 60e9}
	out := filepath.Join(tmp, "out")
	if err := b.run(1, "01-", out, "scripted"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(out, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"| Correct (hidden tests) | 0/1 | 0/1 |", "| Finished but wrong | 1/1 | 1/1 |",
		"| Changed files outside the task | 1/1 | 1/1 |", "| Closed with receipts | n/a | 1/1 |",
		"| Input tokens per attempt | 3 | 3 |", "| Cost per attempt (USD) | 0.500 | 0.500 |",
	} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("missing %q in\n%s", want, raw)
		}
	}
	if t.Failed() {
		log, _ := os.ReadFile(filepath.Join(out, "results.jsonl"))
		t.Log(string(log))
	}
}

func TestScoreIgnoresAgentAddedTestMain(t *testing.T) {
	b := &bench{data: "testdata"}
	dir, err := b.prepare(armBaseline)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, "money", "agent_test.go"), []byte(`package money

import (
	"os"
	"testing"
)

func TestMain(*testing.M) { os.Exit(0) }
`), 0o644); err != nil {
		t.Fatal(err)
	}
	var r Result
	if err := b.score(dir, "01-money-negative", &r); err != nil {
		t.Fatal(err)
	}
	if r.Correct {
		t.Fatal("agent-added tests must not be able to skip hidden tests")
	}
}
