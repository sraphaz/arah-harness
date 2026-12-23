package workspace_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sraphaz/arah-harness/internal/adapters/workspace"
)

// The test binary doubles as the checked command, so tests need no external tools.
func TestMain(m *testing.M) {
	switch os.Getenv("ARAH_CHECK") {
	case "pass":
		os.Stdout.WriteString("ok")
		os.Exit(0)
	case "fail":
		os.Stdout.WriteString("boom $HOME")
		os.Exit(3)
	case "hang":
		time.Sleep(time.Minute)
	case "waitdelay":
		cmd := exec.Command(os.Args[0], "-test.run=TestMain")
		cmd.Env = append(os.Environ(), "ARAH_CHECK=waitdelay-child")
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Start(); err != nil {
			os.Stderr.WriteString(err.Error())
			os.Exit(1)
		}
		os.Stdout.WriteString("ok")
		os.Exit(0)
	case "waitdelay-child":
		time.Sleep(10 * time.Second)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func repo(t *testing.T, yaml string) *workspace.Repo {
	t.Helper()
	root := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	yaml = strings.ReplaceAll(yaml, "EXE", "'"+exe+"'")
	if err := os.WriteFile(filepath.Join(root, "arah.config.yaml"), []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	return workspace.New(root)
}

const twoChecks = "verification:\n  required: [a]\n  checks:\n    - {id: a, command: [EXE]}\n    - {id: b, command: [EXE, x]}\n"

func TestRunProducesReceipts(t *testing.T) {
	t.Setenv("ARAH_CHECK", "pass")
	r := repo(t, twoChecks)
	got, err := r.Run([]string{"a", "b"})
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %v", got, err)
	}
	// sha256("ok")
	if !got[0].Passed() || got[0].OutputSHA256 != "2689367b205c16ce32ed4200942b8b8b1e262dfc70d9bc9fbc77c49699a4f1df" {
		t.Fatalf("%+v", got[0])
	}
	req, err := r.Required()
	if err != nil || len(req) != 1 || req[0] != "a" {
		t.Fatalf("%v %v", req, err)
	}
}

func TestRunStopsAtFirstFailure(t *testing.T) {
	t.Setenv("ARAH_CHECK", "fail")
	got, err := repo(t, twoChecks).Run([]string{"a", "b"})
	if err != nil || len(got) != 1 || got[0].ExitCode != 3 || got[0].OutputTail != "boom $HOME" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestTimeoutAndMissingCommandFail(t *testing.T) {
	t.Setenv("ARAH_CHECK", "hang")
	got, err := repo(t, "verification:\n  timeout_seconds: 1\n  checks:\n    - {id: a, command: [EXE]}\n").Run([]string{"a"})
	if err != nil || got[0].ExitCode != 124 {
		t.Fatalf("%+v %v", got, err)
	}
	got, err = repo(t, "verification:\n  checks:\n    - {id: a, command: [arah-no-such-command]}\n").Run([]string{"a"})
	if err != nil || got[0].Passed() {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestWaitDelayAfterSuccessfulExitStillPasses(t *testing.T) {
	t.Setenv("ARAH_CHECK", "waitdelay")
	got, err := repo(t, "verification:\n  checks:\n    - {id: a, command: [EXE]}\n").Run([]string{"a"})
	if err != nil || len(got) != 1 || !got[0].Passed() {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestInvalidConfig(t *testing.T) {
	for name, y := range map[string]string{
		"string command": "verification:\n  checks:\n    - {id: a, command: go test}\n",
		"no command":     "verification:\n  checks:\n    - {id: a}\n",
		"duplicate":      "verification:\n  checks:\n    - {id: a, command: [x]}\n    - {id: a, command: [y]}\n",
	} {
		if err := repo(t, y).Validate([]string{"a"}); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
	if err := repo(t, twoChecks).Validate([]string{"zzz"}); err == nil {
		t.Error("undeclared check accepted")
	}
}

func TestPathKnown(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	r := repo(t, "")
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = r.Root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	gone := filepath.Join(r.Root, "gone.go")
	_ = os.WriteFile(gone, []byte("x"), 0o644)
	git("init", "-q")
	git("add", ".")
	git("commit", "-qm", "x")
	_ = os.Remove(gone)
	for p, want := range map[string]bool{
		"arah.config.yaml": true, "gone.go": true, "never.go": false, "../x.go": false, "/etc/passwd": false,
	} {
		if r.PathKnown(p) != want {
			t.Errorf("PathKnown(%q) != %v", p, want)
		}
	}
}
