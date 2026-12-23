package harness_test

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sraphaz/arah-harness/internal/harness"
	"github.com/sraphaz/arah-harness/internal/kernel"
)

func TestDomainSyncIsStableAndQuotesUnsafeText(t *testing.T) {
	root := consumer(t)
	r := harness.Repo{Root: root}
	put(t, root, "arah.config.yaml", "domains:\n  - id: a\n    name: 'Pedidos: regras'\n    paths:\n      - **/pedidos/**\n    validate: 'x: y'\n")
	if _, err := r.DomainSync(true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, ".agents/domain/a.agent.yaml")); err == nil {
		t.Fatal("dry-run wrote a file")
	}
	if _, err := r.DomainSync(false); err != nil {
		t.Fatal(err)
	}
	if s := r.ValidateManifests(); s.Status != harness.StepOK {
		t.Fatalf("generated manifest is not valid: %+v\n%s", s, get(t, root, ".agents/domain/a.agent.yaml"))
	}
	g, err := r.Graph()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, a := range g.Nodes.Agents {
		if a.ID == "a" {
			found = *a.Name == "Pedidos: regras" && a.Paths[0] == "**/pedidos/**"
		}
	}
	if !found {
		t.Fatalf("lost data:\n%s", get(t, root, ".agents/domain/a.agent.yaml"))
	}
	outs, err := r.DomainSync(false)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range outs {
		if o.Changed {
			t.Errorf("second run changed %s", o.Path)
		}
	}
	put(t, root, "arah.config.yaml", "domains:\n  - id: ../../evil\n    name: x\n")
	if _, err := r.DomainSync(false); err == nil {
		t.Fatal("id escaped the agents folder")
	}
}

func TestExportGraphDoesNotChurn(t *testing.T) {
	root := consumer(t)
	r := harness.Repo{Root: root}
	if _, err := r.ExportGraph(); err != nil {
		t.Fatal(err)
	}
	put(t, root, harness.GraphJSON, strings.Replace(get(t, root, harness.GraphJSON), `"generated_at": "20`, `"generated_at": "19`, 1))
	before := get(t, root, harness.GraphJSON)
	if _, err := r.ExportGraph(); err != nil {
		t.Fatal(err)
	}
	if get(t, root, harness.GraphJSON) != before {
		t.Fatal("rewrote the graph only to change the time")
	}
	if strings.Contains(before, ": null,\n    \"") && strings.Contains(before, `"specs": null`) {
		t.Fatal("empty node lists must be []")
	}
	put(t, root, ".agents/x.agent.yaml", "id: [\n")
	if _, err := r.ExportGraph(); err == nil {
		t.Fatal("unreadable manifest was ignored")
	}
}

func TestSkillModes(t *testing.T) {
	root := consumer(t)
	r := harness.Repo{Root: root}
	mode := func(id string) harness.SkillInfo {
		t.Helper()
		list, err := r.Skills()
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range list {
			if s.ID == id {
				return s
			}
		}
		t.Fatalf("skill %s not found", id)
		return harness.SkillInfo{}
	}
	for id, want := range map[string]string{
		"run-tests": harness.SkillNative, "spec-validate": harness.SkillNative, "dep-audit": harness.SkillNative,
		"open-pr": harness.SkillManual, "test-strategy": harness.SkillManual, "iac-plan": harness.SkillManual,
		"discover-repo": harness.SkillPowerShell,
	} {
		if got := mode(id).Mode; got != want {
			t.Errorf("%s: %s, want %s", id, got, want)
		}
	}
	var out bytes.Buffer
	if _, err := r.RunSkill("open-pr", "", nil, &out); !errors.Is(err, harness.ErrNotAutomated) {
		t.Fatalf("a placeholder must not succeed: %v", err)
	}
	if _, err := r.RunSkill("run-tests", "backend", nil, &out); !errors.Is(err, harness.ErrNotAutomated) {
		t.Fatalf("no test command must not succeed: %v", err)
	}
	// A project that edits a kernel script gets its own version, not the port.
	put(t, root, "scripts/agents/open-pr.ps1", "gh pr create\n")
	put(t, root, "scripts/harness/validate-specs.ps1", "exit 1\n")
	if a, b := mode("open-pr").Mode, mode("spec-validate").Mode; a != harness.SkillPowerShell || b != harness.SkillPowerShell {
		t.Fatalf("project scripts ignored: %s %s", a, b)
	}
	put(t, root, ".skills/mine.skill.yaml", "id: mine\nrun:\n  command: [git, --version]\n")
	if _, err := r.RunSkill("mine", "", nil, &out); err != nil || !strings.Contains(out.String(), "git version") {
		t.Fatalf("%v %s", err, out.String())
	}
	if _, err := r.RunSkill("ghost", "", nil, &out); err == nil {
		t.Fatal("unknown skill accepted")
	}
	put(t, root, "arah.config.yaml", "tests:\n  backend: exit 4\n")
	if _, err := r.RunSkill("run-tests", "", nil, &out); err == nil || errors.Is(err, harness.ErrNotAutomated) {
		t.Fatalf("failing tests must fail the skill: %v", err)
	}
}

func TestRunTestsDefaultsToBackend(t *testing.T) {
	root := consumer(t)
	r := harness.Repo{Root: root}
	put(t, root, "arah.config.yaml", "tests:\n  backend: printf backend\n  frontend: printf frontend\n")
	var out bytes.Buffer
	if _, err := r.RunSkill("run-tests", "", nil, &out); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	if !strings.Contains(got, "Running (backend): printf backend") || strings.Contains(got, "frontend") {
		t.Fatalf("unexpected output:\n%s", got)
	}
}

func TestSecretScan(t *testing.T) {
	root := consumer(t)
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	scan := func(base string) harness.Step {
		steps, err := harness.Repo{Root: root}.Gates("security", base)
		if err != nil {
			t.Fatal(err)
		}
		return steps[0]
	}
	git("init", "-q")
	git("add", "-A")
	git("commit", "-qm", "a")
	git("tag", "base")
	if s := scan("nope"); s.Status != harness.StepSkipped || len(s.Warnings) == 0 {
		t.Fatalf("missing base must be visible: %+v", s)
	}
	value := "AKIA" + strings.Repeat("Z", 16)
	put(t, root, "app.txt", "x\nkey "+value+"\n")
	git("add", "-A")
	git("commit", "-qm", "b")
	s := scan("base")
	if s.Status != harness.StepFailed || !strings.Contains(s.Errors[0], "app.txt") || strings.Contains(strings.Join(s.Errors, ""), value) {
		t.Fatalf("%+v", s)
	}
	put(t, root, "docs/_meta/runs/my run.json", "api_key='x'\nvalue "+strings.ToLower(value)+"\n")
	git("add", "-A")
	s = scan("nope")
	if s.Status != harness.StepFailed || !strings.Contains(strings.Join(s.Errors, "\n"), "docs/_meta/runs/my run.json") {
		t.Fatalf("%+v", s)
	}
}

func TestInstalledDrift(t *testing.T) {
	root := consumer(t)
	if d, err := kernel.InstalledDrift(root); err != nil || len(d) != 0 {
		t.Fatalf("fresh install drifts: %v %v", d, err)
	}
	p := ".agents/choreography.yaml"
	put(t, root, p, strings.ReplaceAll(get(t, root, p), "\n", "\r\n"))
	if d, _ := kernel.InstalledDrift(root); len(d) != 0 {
		t.Fatalf("line endings are not drift: %v", d)
	}
	put(t, root, p, "rules: []\n")
	if err := os.Remove(filepath.Join(root, ".skills", "open-pr.skill.yaml")); err != nil {
		t.Fatal(err)
	}
	if d, _ := kernel.InstalledDrift(root); len(d) != 2 || d[0].Reason != "modified" || d[1].Reason != "missing" {
		t.Fatalf("%v", d)
	}
}

func TestRuntimeAndSpecs(t *testing.T) {
	root := consumer(t)
	r := harness.Repo{Root: root}
	if s := r.ValidateRuntime(); s.Status != harness.StepSkipped {
		t.Fatalf("%+v", s)
	}
	if s := r.ValidateSpecs(); s.Status != harness.StepSkipped {
		t.Fatalf("a template is not a spec: %+v", s)
	}
	if err := os.RemoveAll(filepath.Join(root, "docs", "specs")); err != nil {
		t.Fatal(err)
	}
	if s := r.ValidateSpecs(); s.Status != harness.StepFailed || len(s.Errors) != 1 || !strings.Contains(s.Errors[0], "docs/specs does not exist") {
		t.Fatalf("%+v", s)
	}
	put(t, root, "docs/specs/a.spec.yaml", "id: a\ntitle: A\n")
	put(t, root, "docs/specs/b.md", "# no front matter\n")
	if s := r.ValidateSpecs(); len(s.Errors) != 2 {
		t.Fatalf("%+v", s)
	}
	put(t, root, "arah.config.yaml", "runtime:\n  path: agents\n")
	put(t, root, "agents/draft-writer.agent.yaml", "id: draft-writer\n")
	put(t, root, "agents/harness-runner.agent.yaml", "id: harness-runner\n")
	body := "rules:\n  - id: draft-generation\n    agents:\n      - id: %1\n      - id: %2\n"
	fill := func(a, b string) string { return strings.NewReplacer("%1", a, "%2", b).Replace(body) }
	put(t, root, "agents/choreography.yaml", fill("harness-runner", "draft-writer"))
	if s := r.ValidateRuntime(); s.Status != harness.StepOK {
		t.Fatalf("%+v", s)
	}
	put(t, root, "agents/choreography.yaml", fill("draft-writer", "harness-runner"))
	if s := r.ValidateRuntime(); s.Status != harness.StepFailed {
		t.Fatalf("wrong order accepted: %+v", s)
	}
}

func TestDomainSyncAllowsDotsAndSkipsEmptyIDs(t *testing.T) {
	root := consumer(t)
	r := harness.Repo{Root: root}
	put(t, root, "arah.config.yaml", "domains:\n  - id:\n    name: Ignored\n  - id: billing.api\n    name: Billing API\n")
	if _, err := r.DomainSync(false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, ".agents/domain/billing.api.agent.yaml")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, ".agents/domain/.agent.yaml")); !os.IsNotExist(err) {
		t.Fatalf("empty id wrote a file: %v", err)
	}
}
