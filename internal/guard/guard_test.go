package guard_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"encoding/json"

	"github.com/sraphaz/arah-harness/internal/core"
	"github.com/sraphaz/arah-harness/internal/guard"
)

// The check passes while the file "state" says READY.
const config = `verification:
  required: [t]
  checks:
    - {id: t, command: [git, --no-pager, grep, --untracked, -q, READY, --, state]}
    - {id: pay, command: [git, --version]}
guard:
  sensitive:
    - {id: money, paths: ["src/pay/**"], checks: [pay]}
domains: []
`

type repo struct {
	t      *testing.T
	dir    string
	g      guard.Guard
	events []core.Event
}

func (r *repo) write(rel, body string) {
	r.t.Helper()
	p := filepath.Join(r.dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *repo) git(args ...string) {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com",
		"-c", "commit.gpgsign=false", "-c", "core.autocrlf=false"}, args...)...)
	cmd.Dir = r.dir
	if out, err := cmd.CombinedOutput(); err != nil {
		r.t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func (r *repo) commit(msg string) { r.git("add", "-A"); r.git("commit", "-qm", msg) }

func newRepo(t *testing.T, cfg string) *repo {
	t.Helper()
	r := &repo{t: t, dir: t.TempDir()}
	r.write("arah.config.yaml", cfg)
	r.write(".gitignore", ".arah/local/\n")
	r.write("state", "READY")
	r.write("src/a.go", "1")
	r.write("src/a_test.go", "1")
	r.git("init", "-q", "-b", "main")
	r.commit("start")
	at := time.Now()
	r.g = guard.Guard{Root: r.dir, Session: "s", Record: func(kind string, p map[string]any) {
		raw, _ := json.Marshal(p) // as the store returns it
		var back map[string]any
		_ = json.Unmarshal(raw, &back)
		at = at.Add(time.Second)
		r.events = append(r.events, core.Event{Kind: kind, SessionID: "s", At: at.Format(time.RFC3339Nano), Payload: back})
	}}
	if err := r.g.Start(); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *repo) stop(continuing bool) *guard.Verdict {
	r.t.Helper()
	v, err := r.g.Stop(continuing)
	if err != nil {
		r.t.Fatal(err)
	}
	return v
}

func silent(t *testing.T, v *guard.Verdict) {
	t.Helper()
	if v != nil && (v.SendBack != "" || v.Notice != "") {
		t.Fatalf("should be silent: %+v", v)
	}
}

func TestStaysOutOfTheWay(t *testing.T) {
	r := newRepo(t, config)
	if v := r.stop(false); v != nil {
		t.Fatalf("nothing changed: %+v", v)
	}
	r.write("docs/payment.md", "about payments")
	v := r.stop(false)
	silent(t, v)
	if v.Assessment.Risk != guard.RiskLow || len(v.Receipts) != 0 {
		t.Fatalf("%+v", v)
	}
	r.write("src/a.go", "2")
	v = r.stop(false)
	silent(t, v)
	if v.Outcome != guard.OutcomePassed || len(v.Receipts) != 1 {
		t.Fatalf("%+v", v)
	}
	if v := r.stop(false); v != nil {
		t.Fatalf("same work checked twice: %+v", v)
	}
}

func TestSendsBackThenCallsThePerson(t *testing.T) {
	r := newRepo(t, config)
	r.write("src/a.go", "2")
	r.write("state", "broken")
	for i := 0; i < 2; i++ {
		if v := r.stop(i > 0); v.SendBack == "" || !strings.Contains(v.SendBack, `"t"`) {
			t.Fatalf("attempt %d: %+v", i, v)
		}
	}
	v := r.stop(true)
	if v.SendBack != "" || v.Outcome != guard.OutcomeNeedsHuman || v.Notice == "" {
		t.Fatalf("must stop insisting: %+v", v)
	}
	// A new request starts counting again, and the fix is recognized.
	r.write("src/a.go", "3")
	if v := r.stop(false); v.SendBack == "" {
		t.Fatalf("%+v", v)
	}
	r.write("state", "READY")
	silent(t, r.stop(true))
	s := guard.Summarize(r.events, time.Now().Add(-time.Hour))
	if s.Recovered != 1 || s.Outcome[guard.OutcomeSentBack] != 3 || s.Outcome[guard.OutcomeNeedsHuman] != 1 || s.Sessions != 1 {
		t.Fatalf("%+v", s)
	}
}

func TestSensitiveArea(t *testing.T) {
	r := newRepo(t, config)
	r.write("src/pay/x.go", "1")
	v := r.stop(false)
	if v.Assessment.Risk != guard.RiskSensitive || len(v.Receipts) != 2 || !strings.Contains(v.Notice, "money") {
		t.Fatalf("%+v", v)
	}
	r.write("src/pay/x.go", "2")
	silent(t, r.stop(false)) // same message is not repeated

	r = newRepo(t, "version: 1\n")
	r.write("src/checkout/x.go", "1")
	if v := r.stop(false); v.Outcome != guard.OutcomeNeedsHuman || !strings.Contains(v.Notice, "no check") {
		t.Fatalf("unverified sensitive change must be visible: %+v", v)
	}
	r.write("src/plain.go", "1")
	if v := r.stop(false); v.Outcome == guard.OutcomePassed {
		t.Fatalf("nothing ran, so nothing passed: %+v", v)
	}
}

func TestProtectedChanges(t *testing.T) {
	r := newRepo(t, config)
	if err := os.Remove(filepath.Join(r.dir, "src", "a_test.go")); err != nil {
		t.Fatal(err)
	}
	v := r.stop(false)
	if v.Assessment.Risk != guard.RiskProtected || !strings.Contains(v.SendBack, "a_test.go") {
		t.Fatalf("%+v", v)
	}
	if v = r.stop(true); v.SendBack != "" || !strings.Contains(v.Notice, "a_test.go") {
		t.Fatalf("the person decides: %+v", v)
	}
	r.write("src/a.go", "9")
	silent(t, r.stop(false)) // already explained

	// Editing another test with the same name does not make the deletion a move.
	r = newRepo(t, config)
	r.write("src/users/index.test.ts", "1")
	r.write("src/orders/index.test.ts", "1")
	r.commit("tests")
	r.g.Session = "s2"
	if err := r.g.Start(); err != nil {
		t.Fatal(err)
	}
	r.write("src/users/index.test.ts", "2")
	_ = os.Remove(filepath.Join(r.dir, "src", "orders", "index.test.ts"))
	r.write("state", "broken")
	if v := r.stop(false); len(v.Assessment.DeletedTests) != 1 {
		t.Fatalf("%+v", v.Assessment)
	}
	for i := 0; i < 2; i++ { // the question above did not use an attempt
		if v := r.stop(true); !strings.Contains(v.SendBack, "failed") {
			t.Fatalf("attempt %d: %+v", i, v)
		}
	}

	r = newRepo(t, config) // moving a test is fine
	_ = os.Remove(filepath.Join(r.dir, "src", "a_test.go"))
	r.write("lib/a_test.go", "1")
	silent(t, r.stop(false))
}

func TestAgentCannotLoosenTheRules(t *testing.T) {
	r := newRepo(t, config)
	r.write("state", "broken")
	r.write("src/a.go", "2")
	r.write("arah.config.yaml", "guard:\n  mode: off\n")
	r.commit("turn it off")
	v := r.stop(false)
	if v == nil || !strings.Contains(v.SendBack, "guard") {
		t.Fatalf("%+v", v)
	}
	if v = r.stop(true); !strings.Contains(v.SendBack, "failed") {
		t.Fatalf("old check must still run: %+v", v)
	}

	r = newRepo(t, config) // other sections belong to the project
	r.write("arah.config.yaml", config+"project:\n  name: x\n")
	silent(t, r.stop(false))
}

func TestObserveOffAndNoGit(t *testing.T) {
	r := newRepo(t, strings.Replace(config, "guard:\n", "guard:\n  mode: observe\n", 1))
	r.write("state", "broken")
	r.write("src/a.go", "2")
	v := r.stop(false)
	silent(t, v)
	if len(r.events) != 1 || v.Outcome != guard.OutcomeNeedsHuman {
		t.Fatalf("%+v %+v", v, r.events)
	}
	r = newRepo(t, "guard: {mode: off}\n")
	r.write("src/a.go", "2")
	if v := r.stop(false); v != nil {
		t.Fatalf("%+v", v)
	}
	g := guard.Guard{Root: t.TempDir(), Session: "x"}
	if err := g.Start(); err != nil {
		t.Fatal(err)
	}
	if v, err := g.Stop(false); v != nil || err != nil {
		t.Fatalf("%v %v", v, err)
	}
	if _, err := guard.ParsePolicy([]byte("guard: {mode: maybe}")); err == nil {
		t.Fatal("invalid mode accepted")
	}
}

func TestCI(t *testing.T) {
	branch := func(t *testing.T, change func(*repo)) *repo {
		r := newRepo(t, config)
		r.git("checkout", "-qb", "work")
		change(r)
		r.commit("work")
		return r
	}
	run := func(r *repo, approved bool) *guard.CIResult {
		res, err := guard.CI(r.dir, "main", approved)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	for name, tc := range map[string]struct {
		change         func(*repo)
		pass, approved bool
	}{
		"docs":          {func(r *repo) { r.write("a.md", "x") }, true, true},
		"code":          {func(r *repo) { r.write("src/a.go", "2") }, true, true},
		"failing check": {func(r *repo) { r.write("src/a.go", "2"); r.write("state", "no") }, false, false},
		"deleted test":  {func(r *repo) { _ = os.Remove(filepath.Join(r.dir, "src", "a_test.go")) }, false, true},
		"rules off, check broken": {func(r *repo) {
			r.write("arah.config.yaml", "guard: {mode: off}\n")
			r.write("state", "no")
		}, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			r := branch(t, tc.change)
			if got := run(r, false); got.Pass != tc.pass {
				t.Errorf("without approval: %+v", got)
			}
			if got := run(r, true); got.Pass != tc.approved {
				t.Errorf("with approval: %+v", got)
			}
		})
	}
	// Rules tightened on main after the fork apply, and are not blamed on the branch.
	r := branch(t, func(r *repo) { r.write("src/a.go", "2") })
	r.git("checkout", "-q", "main")
	r.write("arah.config.yaml", strings.Replace(config, "git, --no-pager, grep", "git, no-such-command, grep", 1))
	r.commit("stricter")
	r.git("checkout", "-q", "work")
	if got := run(r, false); got.Pass || len(got.Assessment.RuleChanges) != 0 {
		t.Fatalf("%+v", got)
	}
	if _, err := guard.CI(r.dir, "nope", false); err == nil {
		t.Fatal("unknown base accepted")
	}

	r = newRepo(t, config)
	r.write("tests/helpers.go", "1")
	r.commit("test helper")
	r.git("checkout", "-qb", "work")
	_ = os.Remove(filepath.Join(r.dir, "tests", "helpers.go"))
	r.write("src/helpers.go", "1")
	r.commit("helper rewrite")
	if got := run(r, false); got.Pass || len(got.Assessment.DeletedTests) != 1 {
		t.Fatalf("deleted test must still need approval: %+v", got)
	}
	if got := run(r, true); !got.Pass {
		t.Fatalf("approval should unblock the deleted test: %+v", got)
	}
}

func TestWorktreeCreatedDuringTheSession(t *testing.T) {
	r := newRepo(t, config)
	dir := filepath.Join(t.TempDir(), "wt")
	r.git("worktree", "add", "-q", "-b", "side", dir)
	w := &repo{t: t, dir: dir, g: guard.Guard{Root: dir, Session: "s", Main: r.dir}}
	if v := w.stop(false); v != nil {
		t.Fatalf("nothing changed: %+v", v)
	}
	r.git("worktree", "add", "-q", "-b", "side2", dir+"2")
	w = &repo{t: t, dir: dir + "2", g: guard.Guard{Root: dir + "2", Session: "s", Main: r.dir}}
	w.write("src/a.go", "2")
	w.write("state", "broken")
	w.write("arah.config.yaml", "guard: {mode: off}\n")
	w.commit("before the first stop")
	if v := w.stop(false); v == nil || len(v.Assessment.RuleChanges) == 0 {
		t.Fatalf("%+v", v)
	}
	if v := w.stop(true); !strings.Contains(v.SendBack, "failed") {
		t.Fatalf("%+v", v)
	}
}

func TestWorktreeCreatedAfterMainAdvancedUsesItsOwnBase(t *testing.T) {
	r := newRepo(t, config)
	r.write("src/a.go", "2")
	r.commit("main change")

	dir := filepath.Join(t.TempDir(), "wt")
	r.git("worktree", "add", "-q", "-b", "side", dir)
	w := &repo{t: t, dir: dir, g: guard.Guard{Root: dir, Session: "s", Main: r.dir}}
	if v := w.stop(false); v != nil {
		t.Fatalf("main commits before the worktree existed must not count there: %+v", v)
	}
}

func TestExistingWorktreeDoesNotInheritSessionBase(t *testing.T) {
	r := newRepo(t, config)
	dir := filepath.Join(t.TempDir(), "wt")
	r.git("worktree", "add", "-q", "-b", "side", dir)
	w := &repo{t: t, dir: dir}
	w.write("src/a.go", "2")
	w.commit("existing branch work")

	r.g.Session = "s2"
	if err := r.g.Start(); err != nil {
		t.Fatal(err)
	}
	w.g = guard.Guard{Root: dir, Session: "s2", Main: r.dir}
	if v := w.stop(false); v != nil {
		t.Fatalf("pre-session worktree history must not count as new work: %+v", v)
	}
}

func TestDeadlineCountsAsFailure(t *testing.T) {
	r := newRepo(t, config)
	r.g.Deadline = time.Now().Add(-time.Second)
	r.write("src/a.go", "2")
	if v := r.stop(false); !strings.Contains(v.SendBack, "timed out") {
		t.Fatalf("%+v", v)
	}
}
