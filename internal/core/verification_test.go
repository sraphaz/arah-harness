package core_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/sraphaz/arah-harness/internal/core"
)

type fakeVerifier struct {
	required []string
	exit     map[string]int
	runs     int
}

func (f *fakeVerifier) Required() ([]string, error) { return f.required, nil }
func (f *fakeVerifier) Validate(ids []string) error {
	for _, id := range ids {
		if _, ok := f.exit[id]; !ok {
			return &core.DomainError{Code: "EXECUTION.UNKNOWN_CHECK", Message: id}
		}
	}
	return nil
}
func (f *fakeVerifier) Run(ids []string) ([]core.Receipt, error) {
	f.runs++
	var out []core.Receipt
	for _, id := range ids {
		out = append(out, core.Receipt{ID: id, Command: "run " + id, ExitCode: f.exit[id], OutputSHA256: strings.Repeat("a", 64)})
		if f.exit[id] != 0 {
			break
		}
	}
	return out, nil
}

type fakeWorkspace map[string]bool

func (w fakeWorkspace) PathKnown(p string) bool { return w[p] }

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	var de *core.DomainError
	if !errors.As(err, &de) || de.Code != code {
		t.Fatalf("want %s, got %v", code, err)
	}
}

func newTask(t *testing.T, svc *core.TaskService, verify ...string) string {
	t.Helper()
	res, err := svc.Create("x", "backend", core.WorkStandard, core.IntentExecution, core.MutateOptions{Verify: verify})
	if err != nil {
		t.Fatal(err)
	}
	return res.Contract.TaskID
}

func TestClaimsAreNotEvidence(t *testing.T) {
	svc := testSvc(t)
	svc.Workspace = fakeWorkspace{"backend/a.go": true, "README.md": true}
	id := newTask(t, svc)
	for claim, code := range map[string]string{
		"":                          "EXECUTION.COMPLETION_EVIDENCE_REQUIRED",
		"Pronto.":                   "EXECUTION.COMPLETION_EVIDENCE_REQUIRED",
		"tests pass":                "EXECUTION.COMPLETION_EVIDENCE_REQUIRED",
		"updated and/or created":    "EXECUTION.COMPLETION_EVIDENCE_REQUIRED",
		"released v0.5.1":           "EXECUTION.COMPLETION_EVIDENCE_REQUIRED",
		"backend/ghost.go updated":  "EXECUTION.EVIDENCE_PATH_NOT_FOUND",
		"docs/a.md updated":         "EXECUTION.PATH_OUT_OF_SCOPE",
		"backend/../../etc/x.yaml":  "EXECUTION.PATH_OUT_OF_SCOPE",
		"backend/a.go and web/b.ts": "EXECUTION.PATH_OUT_OF_SCOPE",
	} {
		_, err := svc.Complete(id, []string{claim}, core.MutateOptions{})
		t.Run(claim, func(t *testing.T) { wantCode(t, err, code) })
	}
	res, err := svc.Complete(id, []string{"backend/a.go updated"}, core.MutateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Contract.EvidenceLevel(); got != core.EvidenceDeclared {
		t.Fatalf("no check ran, level=%s", got)
	}
}

func TestReceiptsMakeEvidenceVerified(t *testing.T) {
	svc := testSvc(t)
	v := &fakeVerifier{exit: map[string]int{"test": 0, "lint": 0}, required: []string{"lint"}}
	svc.Verifier = v
	id := newTask(t, svc, "test", "lint")

	dry, err := svc.Complete(id, []string{"all good"}, core.MutateOptions{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if v.runs != 0 || !reflect.DeepEqual(dry.PendingChecks, []string{"lint", "test"}) || dry.Contract.State == core.StateDone {
		t.Fatalf("dry-run must not run checks nor claim done: runs=%d pending=%v state=%s", v.runs, dry.PendingChecks, dry.Contract.State)
	}
	if _, err := svc.Complete(id, []string{"all good"}, core.MutateOptions{}); err != nil {
		t.Fatal(err)
	}
	got, _, err := svc.Get(id) // reload: receipts must survive persistence
	if err != nil {
		t.Fatal(err)
	}
	if got.EvidenceLevel() != core.EvidenceVerified || len(got.Receipts) != 2 {
		t.Fatalf("level=%s receipts=%v", got.EvidenceLevel(), got.Receipts)
	}
	rep, err := svc.Reverify(id)
	if err != nil || rep["confirmed"] != true {
		t.Fatalf("reverify: %v %v", rep, err)
	}
	v.exit["test"] = 1
	if rep, err = svc.Reverify(id); err != nil || rep["confirmed"] != false {
		t.Fatalf("a receipt that no longer holds must not be confirmed: %v %v", rep, err)
	}
}

func TestFailingCheckKeepsTaskOpen(t *testing.T) {
	svc := testSvc(t)
	svc.Verifier = &fakeVerifier{exit: map[string]int{"test": 3}}
	id := newTask(t, svc, "test")
	_, err := svc.Complete(id, []string{"backend/a.go updated, tests pass"}, core.MutateOptions{})
	wantCode(t, err, "EXECUTION.VERIFICATION_FAILED")
	got, _, _ := svc.Get(id)
	if got.State != core.StateExecuting || len(got.Receipts) != 0 {
		t.Fatalf("state=%s receipts=%v", got.State, got.Receipts)
	}
}

func TestDeclaredChecksCannotBeSkipped(t *testing.T) {
	svc := testSvc(t)
	svc.Verifier = &fakeVerifier{exit: map[string]int{"test": 0}}
	_, err := svc.Create("x", "backend", "", "", core.MutateOptions{Verify: []string{"rm -rf /"}})
	wantCode(t, err, "EXECUTION.UNKNOWN_CHECK")
	id := newTask(t, svc, "test")
	svc.Verifier = nil
	_, err = svc.Complete(id, []string{"backend/a.go updated"}, core.MutateOptions{})
	wantCode(t, err, "EXECUTION.VERIFIER_UNAVAILABLE")
}

func TestExplicitPathsReplaceAreaScope(t *testing.T) {
	svc := testSvc(t)
	res, err := svc.Create("x", "backend", "", "", core.MutateOptions{AllowedPaths: []string{"money/**"}})
	if err != nil {
		t.Fatal(err)
	}
	id := res.Contract.TaskID
	_, err = svc.Complete(id, []string{"backend/a.go"}, core.MutateOptions{})
	wantCode(t, err, "EXECUTION.PATH_OUT_OF_SCOPE")
	if _, err = svc.Complete(id, []string{"money/a.go"}, core.MutateOptions{}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"../x/**", "/etc/**", `C:\x`} {
		_, err = svc.Create("x", "backend", "", "", core.MutateOptions{AllowedPaths: []string{p}})
		wantCode(t, err, "EXECUTION.INVALID_SCOPE")
	}
}

func TestPathInScope(t *testing.T) {
	for _, tc := range []struct {
		file, pattern string
		want          bool
	}{
		{"backend/a.go", "backend/**", true},
		{"backend-old/a.go", "backend/**", false},
		{"Backend/a.go", "backend/**", true},
		{"src/x/api/a.ts", "src/**/api/**", true},
		{"README.md", "README.md", true},
		{"README.md.bak", "README.md", false},
		{"docs/a.md", "docs", true},
		{"any/file.go", "**", true},
		{"../a.go", "**", false},
	} {
		if got := core.PathInScope(tc.file, []string{tc.pattern}, nil); got != tc.want {
			t.Errorf("PathInScope(%q, %q)=%v", tc.file, tc.pattern, got)
		}
	}
	if core.PathInScope("a/secret/x.go", []string{"a/**"}, []string{"a/secret/**"}) {
		t.Error("forbidden must win")
	}
}

func TestEvidencePaths(t *testing.T) {
	got := core.EvidencePaths([]string{`src\a.ts, ./src/b.json:12 (docs/x.md) go test ./... v1.2.3 src/a.ts`})
	if want := []string{"src/a.ts", "src/b.json", "docs/x.md"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
}

func TestEvidencePathsIgnoreURLsAndKeepSpecialFiles(t *testing.T) {
	got := core.EvidencePaths([]string{
		`updated internal/core/domain.go after reading https://example.com/docs/a.md and Makefile`,
	})
	if want := []string{"internal/core/domain.go", "Makefile"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
}

func TestUnknownBareNamesDoNotBlockValidEvidence(t *testing.T) {
	svc := testSvc(t)
	svc.Workspace = fakeWorkspace{"backend/a.go": true}
	id := newTask(t, svc)
	if _, err := svc.Complete(id, []string{"backend/a.go updated while checking node.js"}, core.MutateOptions{}); err != nil {
		t.Fatal(err)
	}
}

func TestSpecialRootFilesCountAsConcreteEvidence(t *testing.T) {
	svc := testSvc(t)
	svc.Workspace = fakeWorkspace{"Makefile": true}
	res, err := svc.Create("x", "", core.WorkStandard, core.IntentExecution, core.MutateOptions{AllowedPaths: []string{"Makefile"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Complete(res.Contract.TaskID, []string{"Makefile updated"}, core.MutateOptions{}); err != nil {
		t.Fatal(err)
	}
}
