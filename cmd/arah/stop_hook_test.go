package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type hookRepo struct {
	t   *testing.T
	dir string
}

func newHookRepo(t *testing.T) *hookRepo {
	t.Helper()
	r := &hookRepo{t: t, dir: t.TempDir()}
	r.write(".arah-version", "version: test\n")
	r.write("arah.config.yaml", "guard:\n  mode: enforce\n")
	r.write("src/a.go", "1\n")
	r.write("src/a_test.go", "1\n")
	r.git("init", "-q", "-b", "main")
	r.commit("start")
	return r
}

func (r *hookRepo) write(rel, body string) {
	r.t.Helper()
	p := filepath.Join(r.dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *hookRepo) git(args ...string) {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{
		"-c", "user.name=t",
		"-c", "user.email=t@example.com",
		"-c", "commit.gpgsign=false",
		"-c", "core.autocrlf=false",
	}, args...)...)
	cmd.Dir = r.dir
	if out, err := cmd.CombinedOutput(); err != nil {
		r.t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func (r *hookRepo) commit(msg string) {
	r.git("add", "-A")
	r.git("commit", "-qm", msg)
}

func hookMessage(t *testing.T, payload map[string]any) *strings.Reader {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return strings.NewReader(string(raw))
}

func guardStateFiles(t *testing.T, root string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(root, ".arah", "local", "guard", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestStopWaitsForSubagentType(t *testing.T) {
	r := newHookRepo(t)
	r.write("src/a.go", "2\n")
	msg := map[string]any{
		"session_id":      "s",
		"hook_event_name": "Stop",
		"cwd":             r.dir,
		"background_tasks": []map[string]any{
			{"type": "subagent"},
		},
	}
	if code := runHook(r.dir, hookMessage(t, msg)); code != 0 {
		t.Fatal(code)
	}
	if files := guardStateFiles(t, r.dir); len(files) != 0 {
		t.Fatalf("stop should wait for the subagent before evaluating: %v", files)
	}
}

func TestStopSeedsWorktreeFromSessionStart(t *testing.T) {
	root := newHookRepo(t)
	if code := runHook(root.dir, hookMessage(t, map[string]any{
		"session_id":      "s",
		"hook_event_name": "SessionStart",
	})); code != 0 {
		t.Fatal(code)
	}
	worktree := filepath.Join(t.TempDir(), "wt")
	root.git("worktree", "add", "-q", "-b", "work", worktree)
	wt := &hookRepo{t: t, dir: worktree}
	wt.write("arah.config.yaml", "guard: {mode: off}\n")
	wt.commit("change rules")

	if code := runHook(root.dir, hookMessage(t, map[string]any{
		"session_id":      "s",
		"hook_event_name": "Stop",
		"cwd":             worktree,
	})); code != 0 {
		t.Fatal(code)
	}

	files := guardStateFiles(t, worktree)
	if len(files) != 1 {
		t.Fatalf("worktree should have its own inherited guard state: %v", files)
	}
	var state struct {
		Explained string            `json:"explained"`
		Rules     map[string]string `json:"rules"`
	}
	raw, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(state.Explained, "arah.config.yaml: guard") {
		t.Fatalf("worktree rule change was not evaluated with session-start rules: %+v", state)
	}
	if !strings.Contains(state.Rules["arah.config.yaml"], "mode: enforce") {
		t.Fatalf("worktree should inherit the original rules: %+v", state.Rules)
	}
}
