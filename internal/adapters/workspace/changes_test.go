package workspace_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/sraphaz/arah-harness/internal/adapters/choreography"
	"github.com/sraphaz/arah-harness/internal/adapters/fsstore"
	"github.com/sraphaz/arah-harness/internal/adapters/workspace"
	"github.com/sraphaz/arah-harness/internal/core"
)

type tree struct {
	t    *testing.T
	root string
}

func (w tree) git(args ...string) {
	w.t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com",
		"-c", "commit.gpgsign=false", "-c", "core.autocrlf=false"}, args...)...)
	cmd.Dir = w.root
	if out, err := cmd.CombinedOutput(); err != nil {
		w.t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func (w tree) write(rel, body string) {
	w.t.Helper()
	p := filepath.Join(w.root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		w.t.Fatal(err)
	}
}

func gitTree(t *testing.T) (tree, *core.TaskService) {
	t.Helper()
	w := tree{t, t.TempDir()}
	w.write("a/x.go", "1")
	w.write("b/y.go", "1")
	w.write("b/z.go", "1")
	w.git("init", "-q", "-b", "work")
	w.git("add", "-A")
	w.git("commit", "-qm", "start")
	ws := workspace.New(w.root)
	return w, &core.TaskService{Store: fsstore.New(w.root), Router: choreography.New(w.root), Verifier: ws, Workspace: ws, Changes: ws}
}

func start(t *testing.T, svc *core.TaskService, scope string) string {
	t.Helper()
	r, err := svc.Create("x", "backend", "", "", core.MutateOptions{AllowedPaths: []string{scope}})
	if err != nil {
		t.Fatal(err)
	}
	return r.Contract.TaskID
}

func outOfScope(t *testing.T, err error) []string {
	t.Helper()
	var de *core.DomainError
	if !errors.As(err, &de) || de.Code != "EXECUTION.CHANGES_OUT_OF_SCOPE" {
		t.Fatalf("want CHANGES_OUT_OF_SCOPE, got %v", err)
	}
	return de.Details["paths"].([]string)
}

func TestUndeclaredChangesAreFound(t *testing.T) {
	w, svc := gitTree(t)
	w.write("b/y.go", "user edit before the task")
	w.write("notes with space.txt", "before")
	id := start(t, svc, "a/**")
	done := func() error {
		_, err := svc.Complete(id, []string{"a/x.go"}, core.MutateOptions{})
		return err
	}

	w.write("a/x.go", "2")
	w.write("b/new.go", "untracked")
	w.write("b/z.go", "committed")
	w.write("notes with space.txt", "edited again")
	w.git("add", "b/z.go")
	w.git("commit", "-qm", "sneaky")
	if err := os.Remove(filepath.Join(w.root, "b", "y.go")); err != nil {
		t.Fatal(err)
	}
	// The agent names only a/x.go; git shows the rest.
	want := []string{"b/new.go", "b/y.go", "b/z.go", "notes with space.txt"}
	if got := outOfScope(t, done()); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q want %q", got, want)
	}

	// Undoing the extra changes is enough. Work from before the task never counts.
	w.write("b/y.go", "user edit before the task")
	w.write("notes with space.txt", "before")
	_ = os.Remove(filepath.Join(w.root, "b", "new.go"))
	w.git("reset", "-q", "--hard", "HEAD~1")
	w.write("b/y.go", "user edit before the task")
	w.write("a/x.go", "2")
	if err := done(); err != nil {
		t.Fatal(err)
	}
	c, _, _ := svc.Get(id)
	if !reflect.DeepEqual(c.Result.ChangedFiles, []string{"a/x.go"}) {
		t.Fatalf("changed_files=%v", c.Result.ChangedFiles)
	}
}

func TestOtherPeoplesWorkIsNotAViolation(t *testing.T) {
	w, svc := gitTree(t)
	other := start(t, svc, "b/**")
	id := start(t, svc, "a/**")
	w.write("a/x.go", "2")
	w.write("b/y.go", "2") // belongs to the parallel task
	if _, err := svc.Complete(id, []string{"a/x.go"}, core.MutateOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Complete(other, []string{"b/y.go"}, core.MutateOptions{}); err != nil {
		t.Fatal(err)
	}
	w.git("add", "-A")
	w.git("commit", "-qm", "both")

	// Updating from the default branch brings files of others.
	id = start(t, svc, "a/**")
	w.git("branch", "-f", "upstream")
	w.git("checkout", "-q", "upstream")
	w.write("c/up.go", "1")
	w.git("add", "c")
	w.git("commit", "-qm", "upstream")
	w.git("update-ref", "refs/remotes/origin/main", "upstream")
	w.git("checkout", "-q", "work")
	w.git("merge", "-q", "upstream")
	w.write("a/x.go", "3")
	if _, err := svc.Complete(id, []string{"a/x.go"}, core.MutateOptions{}); err != nil {
		t.Fatal(err)
	}
}

func TestRevertAndRebaseAreNotChanges(t *testing.T) {
	w, svc := gitTree(t)
	w.git("branch", "trunk")
	w.write("b/before.go", "work from before the task")
	w.git("add", "-A")
	w.git("commit", "-qm", "before")
	id := start(t, svc, "a/**")
	w.write("b/z.go", "oops")
	w.git("commit", "-qam", "out of scope")
	w.git("revert", "--no-edit", "HEAD")

	w.git("checkout", "-q", "trunk")
	w.write("c/other.go", "1")
	w.git("add", "-A")
	w.git("commit", "-qm", "trunk moved")
	w.git("update-ref", "refs/remotes/origin/main", "trunk")
	w.git("checkout", "-q", "work")
	w.git("rebase", "-q", "trunk")
	w.write("a/x.go", "2")
	if _, err := svc.Complete(id, []string{"a/x.go"}, core.MutateOptions{}); err != nil {
		t.Fatal(err)
	}
}

func TestScopeModes(t *testing.T) {
	w, svc := gitTree(t)
	try := func(mode string) (*core.MutationResult, error) {
		w.write("arah.config.yaml", "verification:\n  scope_check: "+mode+"\n")
		id := start(t, svc, "a/**")
		w.write("a/x.go", mode)
		w.write("b/y.go", mode)
		res, err := svc.Complete(id, []string{"a/x.go"}, core.MutateOptions{})
		if err != nil {
			_, _ = svc.Block(id, "test", core.MutateOptions{})
		}
		return res, err
	}
	if _, err := try("enforce"); err == nil {
		t.Fatal("enforce accepted")
	}
	if res, err := try("warn"); err != nil || strings.Join(res.OutOfScope, ",") != "b/y.go" {
		t.Fatalf("%+v %v", res, err)
	}
	if res, err := try("off"); err != nil || len(res.OutOfScope) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if _, err := try("maybe"); err == nil {
		t.Fatal("invalid mode accepted")
	}
}

func TestSubfolderAndNoGit(t *testing.T) {
	w, _ := gitTree(t)
	sub := workspace.New(filepath.Join(w.root, "a"))
	base, err := sub.Baseline()
	if err != nil {
		t.Fatal(err)
	}
	w.write("a/x.go", "2")
	w.write("b/y.go", "2")
	got, err := sub.ChangedSince(base)
	if err != nil || !reflect.DeepEqual(got, []string{"../b/y.go", "x.go"}) {
		t.Fatalf("%v %v", got, err)
	}
	if b, err := workspace.New(t.TempDir()).Baseline(); b != nil || err != nil {
		t.Fatalf("%v %v", b, err)
	}
}

func TestSubfolderCommittedChangesIgnoreDiffRelative(t *testing.T) {
	w, _ := gitTree(t)
	w.git("config", "diff.relative", "true")
	sub := workspace.New(filepath.Join(w.root, "a"))
	base, err := sub.Baseline()
	if err != nil {
		t.Fatal(err)
	}
	w.write("b/y.go", "2")
	w.git("add", "b/y.go")
	w.git("commit", "-qm", "outside subfolder")
	got, err := sub.ChangedSince(base)
	if err != nil || !reflect.DeepEqual(got, []string{"../b/y.go"}) {
		t.Fatalf("%v %v", got, err)
	}
}
