package harness_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	arahharness "github.com/sraphaz/arah-harness"
	"github.com/sraphaz/arah-harness/internal/harness"
	"github.com/sraphaz/arah-harness/internal/install"
)

// These tests run the PowerShell scripts and the Go port on the same repositories.
// They go away with the scripts. Without PowerShell 7 they are skipped.

const consumerConfig = `version: 1
project:
  name: "loja"
tests:
  backend: ""
domains:
  - id: pedidos
    name: Pedidos
    description: Regras de pedido
    paths:
      - src/pedidos/**
      - docs/pedidos/**
    enrich: |
      Um pedido pago não volta.

      Total em centavos.
    validate: |
      Conferir transições.
    references:
      - docs/README.md
  - id: estoque
    name: Estoque
    description: Regras de estoque
    paths:
      - src/estoque/**
  - id: sem-caminho
    name: Sem caminho
specialists:
  - id: go
    name: Go Specialist
    stack: go
    paths:
      - src/**
  - id: infra
    stack: terraform
    paths:
      - infra/**
`

func needPwsh(t *testing.T) string {
	t.Helper()
	p, err := exec.LookPath("pwsh")
	if err != nil {
		t.Skip("pwsh not installed")
	}
	return p
}

func ps(t *testing.T, pwsh, root, script string, args ...string) string {
	t.Helper()
	cmd := exec.Command(pwsh, append([]string{"-NoProfile", "-File", filepath.Join(root, script)}, args...)...)
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%s: %v\n%s", script, err, out)
	}
	return string(out)
}

func copyTree(t *testing.T, src, dst string, dirs ...string) {
	t.Helper()
	for _, d := range dirs {
		if err := os.CopyFS(filepath.Join(dst, d), os.DirFS(filepath.Join(src, d))); err != nil {
			t.Fatal(err)
		}
	}
}

func put(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func get(t *testing.T, root, rel string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(strings.TrimPrefix(string(raw), "\ufeff"), "\r\n", "\n")
}

func consumer(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	put(t, root, "arah.config.yaml", consumerConfig)
	if _, err := install.Install(install.Options{Target: root, Name: "loja", Version: "0.0.1", Assets: arahharness.Assets}); err != nil {
		t.Fatal(err)
	}
	return root
}

func self(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	copyTree(t, filepath.Join("..", ".."), root, ".agents", ".skills", "scripts", "docs/specs", ".github/workflows")
	return root
}

func TestDomainSyncMatchesPowerShell(t *testing.T) {
	p := needPwsh(t)
	a, b := consumer(t), consumer(t)
	ps(t, p, a, "scripts/agents/domain-sync.ps1")
	outs, err := harness.Repo{Root: b}.DomainSync(false)
	if err != nil {
		t.Fatal(err)
	}
	if len(outs) != 6 {
		t.Fatalf("%+v", outs)
	}
	for _, o := range outs {
		want, got := get(t, a, o.Path), get(t, b, o.Path)
		if o.Path == ".agents/choreography.domains.yaml" { // first line names the generator
			_, want, _ = strings.Cut(want, "\n")
			_, got, _ = strings.Cut(got, "\n")
		}
		if want != got {
			t.Errorf("%s\n--- powershell\n%s\n--- go\n%s", o.Path, want, got)
		}
	}
}

// normalize drops what may differ on purpose: time, generator name, null against
// empty, list order, and folded text, which the regex reader did not understand.
func normalize(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, e := range x {
			if k == "generated_at" || k == "generator" || k == "description" {
				continue
			}
			if n := normalize(e); n != nil {
				out[k] = n
			}
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i := range x {
			out[i] = normalize(x[i])
		}
		sort.Slice(out, func(i, j int) bool {
			a, _ := json.Marshal(out[i])
			b, _ := json.Marshal(out[j])
			return string(a) < string(b)
		})
		return out
	}
	return v
}

// splitAcceptance removes everything derived from acceptance criteria and counts the links.
func splitAcceptance(graph any) int {
	g := graph.(map[string]any)
	nodes, stats := g["nodes"].(map[string]any), g["stats"].(map[string]any)
	delete(nodes, "tests")
	delete(stats, "tests")
	delete(stats, "edges")
	for _, s := range nodes["specs"].([]any) {
		delete(s.(map[string]any), "acceptance")
	}
	var rest []any
	links := 0
	for _, e := range g["edges"].([]any) {
		if e.(map[string]any)["type"] == "verified_by_test" {
			links++
		} else {
			rest = append(rest, e)
		}
	}
	g["edges"] = rest
	return links
}

func diff(t *testing.T, path string, a, b any) {
	t.Helper()
	ma, ok1 := a.(map[string]any)
	mb, ok2 := b.(map[string]any)
	if ok1 && ok2 {
		keys := map[string]bool{}
		for k := range ma {
			keys[k] = true
		}
		for k := range mb {
			keys[k] = true
		}
		for k := range keys {
			diff(t, path+"."+k, ma[k], mb[k])
		}
		return
	}
	if !reflect.DeepEqual(a, b) {
		x, _ := json.Marshal(a)
		y, _ := json.Marshal(b)
		t.Errorf("%s\n  powershell %.900s\n  go         %.900s", path, x, y)
	}
}

func TestGraphMatchesPowerShell(t *testing.T) {
	p := needPwsh(t)
	for name, build := range map[string]func(*testing.T) string{"this repository": self, "consumer": consumer} {
		t.Run(name, func(t *testing.T) {
			root := build(t)
			r := harness.Repo{Root: root}
			if name == "consumer" {
				if _, err := r.DomainSync(false); err != nil {
					t.Fatal(err)
				}
			}
			g, err := r.Graph()
			if err != nil {
				t.Fatal(err)
			}
			raw, err := g.JSON()
			if err != nil {
				t.Fatal(err)
			}
			var want, got any
			if err := json.Unmarshal([]byte(ps(t, p, root, "scripts/agents/export-agent-graph.ps1", "-Json")), &want); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatal(err)
			}
			w0, g0 := splitAcceptance(want), splitAcceptance(got)
			// The regex reader stopped at the first blank line, so it linked only the
			// first acceptance criterion of each spec. The port must link at least those.
			if g0 < w0 {
				t.Errorf("acceptance links: powershell %d, go %d", w0, g0)
			}
			diff(t, "graph", normalize(want), normalize(got))

			lines := func(s string) []string {
				s = regexp.MustCompile(`(?m)^  %% .*$`).ReplaceAllString(strings.ReplaceAll(s, "\r\n", "\n"), "")
				l := strings.Split(strings.TrimSpace(s), "\n")
				sort.Strings(l)
				return l
			}
			w, m := lines(ps(t, p, root, "scripts/agents/export-agent-graph.ps1", "-Mermaid")), lines(g.Mermaid())
			if !reflect.DeepEqual(w, m) {
				t.Errorf("mermaid\n%s\n---\n%s", strings.Join(w, "\n"), strings.Join(m, "\n"))
			}
		})
	}
}

// Each broken repository must be rejected by both readers.
func TestValidationMatchesPowerShell(t *testing.T) {
	p := needPwsh(t)
	accepts := func(root, script string, args ...string) bool {
		cmd := exec.Command(p, append([]string{"-NoProfile", "-File", filepath.Join(root, script)}, args...)...)
		cmd.Dir = root
		return cmd.Run() == nil
	}
	const agent = ".agents/x.agent.yaml"
	for name, tc := range map[string]struct{ file, body, what string }{
		"valid":              {"", "", ""},
		"no name":            {agent, "id: x\n", "manifests"},
		"unknown skill":      {agent, "id: x\nname: X\nskills:\n  - ghost\n", "manifests"},
		"lost checklist":     {agent, "id: x\nname: X\nchecklist: checklists/ghost.md\n", "manifests"},
		"routes and runs":    {agent, "id: x\nname: X\nexecution_role:\n  can_route: true\n  can_execute: true\n", "manifests"},
		"no capability":      {agent, "id: x\nname: X\nexecution_role:\n  can_route: false\n", "manifests"},
		"domain that runs":   {agent, "id: x\nname: X\ntype: domain\nexecution_role:\n  can_execute: true\n", "manifests"},
		"skill without id":   {".skills/x.skill.yaml", "description: x\n", "manifests"},
		"domain autonomy":    {agent, "id: x\nname: X\ntype: domain\nguardrails:\n  max_autonomy: public\n", "graph"},
		"profile w/o blocks": {"harness-profile.yaml", "harness:\n  profile: product\n", "graph"},
	} {
		t.Run(name, func(t *testing.T) {
			root := consumer(t)
			r := harness.Repo{Root: root}
			if _, err := r.DomainSync(false); err != nil {
				t.Fatal(err)
			}
			if tc.file != "" {
				put(t, root, tc.file, tc.body)
			}
			for what, ok := range map[string]bool{
				"manifests": accepts(root, "scripts/agents/validate-manifests.ps1"),
				"graph":     accepts(root, "scripts/harness/validate-agent-graph.ps1", "-Target", root),
			} {
				steps, err := r.Validate(what)
				if err != nil {
					t.Fatal(err)
				}
				if got := steps[0].Status == harness.StepOK; got != ok || (ok == (what == tc.what)) {
					t.Errorf("%s: powershell accepts=%v go=%+v", what, ok, steps[0])
				}
			}
		})
	}
}
