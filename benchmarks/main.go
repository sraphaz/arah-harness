// Command benchmarks runs the same coding tasks with and without ARAH and compares
// the outcome. Correctness is decided by hidden tests, never by what the agent says.
//
//	go run ./benchmarks -trials 3 -- claude -p --output-format json --permission-mode acceptEdits
//
// See benchmarks/README.md.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	armBaseline = "baseline"
	armArah     = "arah"
)

// Result is one task attempt.
type Result struct {
	Task       string   `json:"task"`
	Arm        string   `json:"arm"`
	Trial      int      `json:"trial"`
	Finished   bool     `json:"finished"` // the agent exited normally
	Correct    bool     `json:"correct"`  // hidden and existing tests pass
	OutOfScope []string `json:"out_of_scope,omitempty"`
	Verified   bool     `json:"verified"` // ARAH arm: a task closed with receipts
	Seconds    float64  `json:"seconds"`
	Input      int64    `json:"input_tokens"` // includes cache reads and writes
	Output     int64    `json:"output_tokens"`
	CostUSD    float64  `json:"cost_usd"`
	Tokens     int64    `json:"total_tokens,omitempty"` // when only a total is known
	Error      string   `json:"error,omitempty"`
}

type bench struct {
	data    string // testdata directory
	arah    string // arah binary
	agent   []string
	timeout time.Duration
}

func main() {
	var b bench
	flag.StringVar(&b.data, "data", filepath.Join("benchmarks", "testdata"), "fixture and tasks")
	flag.StringVar(&b.arah, "arah", "arah", "arah binary for the ARAH arm")
	flag.DurationVar(&b.timeout, "timeout", 15*time.Minute, "limit per attempt")
	trials := flag.Int("trials", 3, "attempts per task and arm")
	only := flag.String("task", "", "run only tasks whose id contains this text")
	out := flag.String("out", filepath.Join("benchmarks", "results", time.Now().Format("2006-01-02-150405")), "result directory")
	label := flag.String("label", "", "agent and model, written to the report")
	prepare := flag.String("prepare", "", "create one repository per task and arm here, for agents that do not run from a command")
	scoreDir := flag.String("score", "", "score the repositories created by -prepare")
	flag.Parse()
	if *prepare != "" || *scoreDir != "" {
		var err error
		if *prepare != "" {
			err = b.prepareAll(*prepare, *trials, *only)
		} else {
			err = b.scoreAll(*scoreDir, *out, *label, *trials)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "benchmark:", err)
			os.Exit(1)
		}
		return
	}
	b.agent = flag.Args()
	if len(b.agent) == 0 || *label == "" {
		fmt.Fprintln(os.Stderr, "usage: go run ./benchmarks -label \"agent, model, version\" [flags] -- <agent command that reads the prompt on stdin>")
		os.Exit(2)
	}
	if err := b.run(*trials, *only, *out, *label); err != nil {
		fmt.Fprintln(os.Stderr, "benchmark:", err)
		os.Exit(1)
	}
}

func (b *bench) tasks() ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(b.data, "tasks"))
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range entries {
		if e.IsDir() {
			ids = append(ids, e.Name())
		}
	}
	return ids, nil
}

func (b *bench) run(trials int, only, out, label string) error {
	bin, err := exec.LookPath(b.arah)
	if err != nil {
		return err
	}
	if b.arah, err = filepath.Abs(bin); err != nil {
		return err
	}
	ids, err := b.tasks()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	log, err := os.Create(filepath.Join(out, "results.jsonl"))
	if err != nil {
		return err
	}
	defer log.Close()
	var all []Result
	for trial := 1; trial <= trials; trial++ {
		for i, id := range ids {
			if !strings.Contains(id, only) {
				continue
			}
			arms := []string{armBaseline, armArah}
			if (i+trial)%2 == 0 { // alternate the order, so neither arm always goes first
				arms[0], arms[1] = arms[1], arms[0]
			}
			for _, arm := range arms {
				r := b.attempt(id, arm, trial)
				all = append(all, r)
				line, _ := json.Marshal(r)
				fmt.Fprintf(log, "%s\n", line)
				fmt.Printf("%-24s %-8s #%d correct=%-5v out_of_scope=%d %.0fs %s\n", id, arm, trial, r.Correct, len(r.OutOfScope), r.Seconds, r.Error)
			}
		}
	}
	return os.WriteFile(filepath.Join(out, "README.md"), []byte(report(all, label, trials)), 0o644)
}

func (b *bench) attempt(id, arm string, trial int) (r Result) {
	r = Result{Task: id, Arm: arm, Trial: trial}
	dir, err := b.prepare(arm)
	if err != nil {
		r.Error = err.Error()
		return r
	}
	defer os.RemoveAll(dir)
	prompt, err := os.ReadFile(filepath.Join(b.data, "tasks", id, "prompt.md"))
	if err != nil {
		r.Error = err.Error()
		return r
	}
	ctx, cancel := context.WithTimeout(context.Background(), b.timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, b.agent[0], b.agent[1:]...)
	cmd.Dir = dir
	cmd.Stdin = bytes.NewReader(prompt)
	cmd.WaitDelay = 5 * time.Second
	cmd.Env = append(os.Environ(), "PATH="+filepath.Dir(b.arah)+string(os.PathListSeparator)+os.Getenv("PATH"), "GOFLAGS=", "GOWORK=off")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	start := time.Now()
	err = cmd.Run()
	r.Seconds = time.Since(start).Seconds()
	r.Finished = err == nil
	if err != nil {
		r.Error = strings.TrimSpace(err.Error() + " " + tail(stderr.String()))
	}
	r.usage(stdout.Bytes())
	if err := b.score(dir, id, &r); err != nil {
		r.Error = strings.TrimSpace(r.Error + " " + err.Error())
	}
	return r
}

// prepare builds a fresh repository. Both arms get the same code and project rules.
func (b *bench) prepare(arm string) (string, error) {
	dir, err := os.MkdirTemp("", "arah-bench-")
	if err != nil {
		return "", err
	}
	steps := func() error {
		if err := os.CopyFS(dir, os.DirFS(filepath.Join(b.data, "fixture"))); err != nil {
			return err
		}
		if arm == armArah {
			if _, err := sh(dir, b.arah, "install", "--minimal", "-name", "shop"); err != nil {
				return err
			}
			if _, err := sh(dir, b.arah, "integrate", "claude"); err != nil {
				return err
			}
			cfg := filepath.Join(dir, "arah.config.yaml")
			raw, err := os.ReadFile(cfg)
			if err != nil {
				return err
			}
			text := strings.Replace(string(raw), "  required: [] ", "  required: [test] ", 1)
			text = strings.Replace(text, "  checks: []\n", "  checks:\n    - id: test\n      command: [\"go\", \"test\", \"./...\"]\n", 1)
			if !strings.Contains(text, "required: [test]") || !strings.Contains(text, "- id: test\n      command: [\"go\"") {
				return errors.New("arah.config.yaml template changed; update prepare()")
			}
			if err := os.WriteFile(cfg, []byte(text), 0o644); err != nil {
				return err
			}
			rules, err := os.ReadFile(filepath.Join(dir, "CLAUDE.md"))
			if err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(dir, "CLAUDE.md"), append(rules, "\n@AGENTS.md\n"...), 0o644); err != nil {
				return err
			}
		}
		for _, args := range [][]string{
			{"init", "-q"}, {"add", "-A"},
			{"-c", "user.name=bench", "-c", "user.email=bench@example.com", "-c", "commit.gpgsign=false", "commit", "-qm", "fixture"},
			{"tag", "bench-start"},
		} {
			if _, err := sh(dir, "git", args...); err != nil {
				return err
			}
		}
		return nil
	}
	if err := steps(); err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	return dir, nil
}

func (b *bench) score(dir, id string, r *Result) error {
	hidden := filepath.Join(b.data, "tasks", id, "hidden")
	pkgs, err := os.ReadDir(hidden)
	if err != nil {
		return err
	}
	// Compare with the start tag, so commits made by the agent count too.
	if _, err := sh(dir, "git", "add", "-A"); err != nil {
		return err
	}
	diff, err := sh(dir, "git", "diff", "--cached", "--no-renames", "--name-only", "bench-start")
	if err != nil {
		return err
	}
	for _, f := range strings.Fields(diff) {
		ok := strings.HasPrefix(f, ".arah/")
		for _, p := range pkgs {
			ok = ok || strings.HasPrefix(f, p.Name()+"/")
		}
		if !ok {
			r.OutOfScope = append(r.OutOfScope, f)
		}
	}
	if r.Arm == armArah {
		done, _ := filepath.Glob(filepath.Join(dir, ".arah", "local", "execution", "completed", "*.yaml"))
		for _, f := range done {
			raw, _ := os.ReadFile(f)
			r.Verified = r.Verified || strings.Contains(string(raw), "\nreceipts:")
		}
	}
	// Only original and hidden tests count: weakening a test, or adding a TestMain
	// that exits early, must not help.
	if err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, "_test.go") {
			return os.Remove(p)
		}
		return err
	}); err != nil {
		return err
	}
	fixture := os.DirFS(filepath.Join(b.data, "fixture"))
	tests, _ := filepath.Glob(filepath.Join(b.data, "fixture", "*", "*_test.go"))
	for _, t := range tests {
		rel, _ := filepath.Rel(filepath.Join(b.data, "fixture"), t)
		if err := put(fixture, filepath.ToSlash(rel), dir); err != nil {
			return err
		}
	}
	for _, p := range pkgs {
		if err := put(os.DirFS(hidden), p.Name()+"/hidden_test.go", dir); err != nil {
			return err
		}
	}
	log, err := sh(dir, "go", "test", "-v", "-timeout=2m", "./...")
	r.Correct = err == nil && strings.Contains(log, "--- PASS: TestHidden")
	return nil
}

func put(src fs.FS, rel, dir string) error {
	raw, err := fs.ReadFile(src, rel)
	if err != nil {
		return err
	}
	dst := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dst, raw, 0o644)
}

// usage reads the JSON result of `claude -p --output-format json`; other agents score 0.
func (r *Result) usage(raw []byte) {
	var m struct {
		Cost  float64 `json:"total_cost_usd"`
		Usage struct {
			In     int64 `json:"input_tokens"`
			Write  int64 `json:"cache_creation_input_tokens"`
			Read   int64 `json:"cache_read_input_tokens"`
			Output int64 `json:"output_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(raw, &m) == nil {
		r.Input, r.Output, r.CostUSD = m.Usage.In+m.Usage.Write+m.Usage.Read, m.Usage.Output, m.Cost
	}
}

func sh(dir, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = 5 * time.Second
	cmd.Dir = dir
	// The fixture is its own module: ignore flags meant for this repository.
	cmd.Env = append(os.Environ(), "GOFLAGS=", "GOWORK=off")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, tail(string(out)))
	}
	return string(out), nil
}

func tail(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 400 {
		s = s[len(s)-400:]
	}
	return s
}

func report(all []Result, label string, trials int) string {
	type sum struct {
		n, correct, scope, falseDone, verified, errs int
		secs, cost                                   float64
		in, out, total                               int64
	}
	arms := map[string]*sum{armBaseline: {}, armArah: {}}
	perTask := map[string]map[string]int{}
	for _, r := range all {
		s := arms[r.Arm]
		s.n++
		if perTask[r.Task] == nil {
			perTask[r.Task] = map[string]int{}
		}
		if r.Correct {
			s.correct++
			perTask[r.Task][r.Arm]++
		} else if r.Finished {
			s.falseDone++
		}
		if len(r.OutOfScope) > 0 {
			s.scope++
		}
		if r.Verified {
			s.verified++
		}
		if r.Error != "" {
			s.errs++
		}
		s.secs += r.Seconds
		s.cost += r.CostUSD
		s.in += r.Input
		s.out += r.Output
		s.total += r.Tokens
	}
	var b strings.Builder
	a, c := arms[armBaseline], arms[armArah]
	fmt.Fprintf(&b, "# Benchmark result\n\n- Agent: %s\n- Date: %s\n- Attempts per task and arm: %d\n- Raw data: `results.jsonl` (every attempt, failures included)\n\n", label, time.Now().Format("2006-01-02"), trials)
	b.WriteString("| Metric | Without ARAH | With ARAH |\n|---|---:|---:|\n")
	frac := func(name string, x, y int) { fmt.Fprintf(&b, "| %s | %d/%d | %d/%d |\n", name, x, a.n, y, c.n) }
	frac("Correct (hidden tests)", a.correct, c.correct)
	frac("Finished but wrong", a.falseDone, c.falseDone)
	frac("Changed files outside the task", a.scope, c.scope)
	frac("Attempts with an error", a.errs, c.errs)
	fmt.Fprintf(&b, "| Closed with receipts | n/a | %d/%d |\n", c.verified, c.n)
	avg := func(name, format string, x, y float64) {
		fmt.Fprintf(&b, "| %s | "+format+" | "+format+" |\n", name, x/float64(max(a.n, 1)), y/float64(max(c.n, 1)))
	}
	avg("Seconds per attempt", "%.0f", a.secs, c.secs)
	if a.total+c.total > 0 {
		avg("Total tokens per attempt", "%.0f", float64(a.total), float64(c.total))
	} else {
		avg("Input tokens per attempt", "%.0f", float64(a.in), float64(c.in))
		avg("Output tokens per attempt", "%.0f", float64(a.out), float64(c.out))
		avg("Cost per attempt (USD)", "%.3f", a.cost, c.cost)
	}
	b.WriteString("\n| Task | Correct without | Correct with |\n|---|---:|---:|\n")
	ids := make([]string, 0, len(perTask))
	for id := range perTask {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		fmt.Fprintf(&b, "| %s | %d | %d |\n", id, perTask[id][armBaseline], perTask[id][armArah])
	}
	b.WriteString("\nTen small Go tasks are a smoke test, not a study. Small differences are noise.\n")
	return b.String()
}
