package install_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	arahharness "github.com/sraphaz/arah-harness"
	"github.com/sraphaz/arah-harness/internal/install"
)

func opts(dir string) install.Options {
	return install.Options{Target: dir, Name: "demo", Version: "9.9.9", Assets: arahharness.Assets}
}

func read(t *testing.T, dir, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func write(t *testing.T, dir, rel, body string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestInstallKeepsExistingFiles(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "AGENTS.md", "mine")
	write(t, dir, ".gitignore", "node_modules")
	o := opts(dir)
	o.Minimal = true
	if _, err := install.Install(o); err != nil {
		t.Fatal(err)
	}
	if read(t, dir, "AGENTS.md") != "mine" {
		t.Fatal("AGENTS.md overwritten")
	}
	cfg := read(t, dir, "arah.config.yaml")
	if strings.Contains(cfg, "{{") || !strings.Contains(cfg, `name: "demo"`) || !strings.Contains(cfg, "mode: minimal") {
		t.Fatal(cfg)
	}
	if gi := read(t, dir, ".gitignore"); !strings.HasPrefix(gi, "node_modules\n") || !strings.Contains(gi, ".arah/local/") {
		t.Fatal(gi)
	}
	if runtime.GOOS != "windows" && strings.Contains(read(t, dir, ".cursor/hooks.json"), `"powershell `) {
		t.Fatal("hooks call Windows PowerShell on this platform")
	}
	before := read(t, dir, ".gitignore")
	if _, err := install.Install(o); err != nil {
		t.Fatal(err)
	}
	if read(t, dir, ".gitignore") != before {
		t.Fatal("second install changed .gitignore")
	}
}

func TestUpdatePreservesProject(t *testing.T) {
	dir := t.TempDir()
	if _, err := install.Update(opts(dir)); err == nil {
		t.Fatal("update without install must fail")
	}
	o := opts(dir)
	o.Minimal = true
	if _, err := install.Install(o); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "arah.config.yaml", "mine")
	write(t, dir, ".agents/choreography.yaml", "edited")
	soft := opts(dir)
	soft.Version = "10.0.0"
	if _, err := install.Update(soft); err != nil {
		t.Fatal(err)
	}
	if pin := read(t, dir, ".arah-version"); !strings.Contains(pin, "version: 9.9.9") {
		t.Fatalf("old kernel files were kept, so the pin must not move: %s", pin)
	}
	u := opts(dir)
	u.Version = "10.0.0"
	u.Force = true
	if _, err := install.Update(u); err != nil {
		t.Fatal(err)
	}
	if read(t, dir, "arah.config.yaml") != "mine" || read(t, dir, ".agents/choreography.yaml") == "edited" {
		t.Fatal("update must keep config and restore the kernel")
	}
	if pin := read(t, dir, ".arah-version"); !strings.Contains(pin, "version: 10.0.0") || !strings.Contains(pin, "mode: minimal") {
		t.Fatal(pin)
	}
}

func TestRefusesHarnessRepoAndBadName(t *testing.T) {
	o := opts(t.TempDir())
	o.Name = "a\"\nharness: x"
	if _, err := install.Install(o); err == nil {
		t.Fatal("name could inject YAML")
	}
	if _, err := install.Install(opts(filepath.Join("..", ".."))); err == nil {
		t.Fatal("must refuse its own source tree")
	}
}

func TestIntegrateMergesSettings(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, ".mcp.json", `{"mcpServers":{"other":{"command":"x"}}}`)
	write(t, dir, ".claude/settings.json", `{"model":"m","hooks":{"PostToolUse":[{"hooks":[]}]}}`)
	for i := 0; i < 2; i++ { // idempotent
		if _, err := install.Integrate(dir, "claude"); err != nil {
			t.Fatal(err)
		}
	}
	var mcp struct{ McpServers map[string]any }
	if err := json.Unmarshal([]byte(read(t, dir, ".mcp.json")), &mcp); err != nil || len(mcp.McpServers) != 2 {
		t.Fatalf("%v %v", mcp, err)
	}
	var s struct {
		Model string
		Hooks map[string][]any
	}
	if err := json.Unmarshal([]byte(read(t, dir, ".claude/settings.json")), &s); err != nil {
		t.Fatal(err)
	}
	if s.Model != "m" || len(s.Hooks["PostToolUse"]) != 2 || len(s.Hooks["SessionStart"]) != 1 {
		t.Fatalf("%+v", s)
	}
	write(t, dir, ".cursor/mcp.json", "{broken")
	if _, err := install.Integrate(dir, "cursor"); err == nil || read(t, dir, ".cursor/mcp.json") != "{broken" {
		t.Fatal("invalid JSON must be left unchanged")
	}
}

func TestRefusesSymlinks(t *testing.T) {
	outside := t.TempDir()
	for _, link := range []string{".github", ".agents", ".gitignore"} {
		dir := t.TempDir()
		if err := os.Symlink(outside, filepath.Join(dir, link)); err != nil {
			t.Skip("symlinks not available")
		}
		if _, err := install.Install(opts(dir)); err == nil {
			t.Errorf("wrote through %s", link)
		}
	}
	dir := t.TempDir()
	_ = os.Symlink(outside, filepath.Join(dir, ".claude"))
	if _, err := install.Integrate(dir, "claude"); err == nil {
		t.Error("wrote through .claude")
	}
	dir = t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	nestedOutside := t.TempDir()
	if err := os.Symlink(nestedOutside, filepath.Join(dir, "scripts", "agents")); err != nil {
		t.Skip("symlinks not available")
	}
	if _, err := install.Install(opts(dir)); err == nil {
		t.Error("wrote through scripts/agents")
	}
	if left, _ := os.ReadDir(outside); len(left) != 0 {
		t.Fatalf("files escaped: %v", left)
	}
	if left, _ := os.ReadDir(nestedOutside); len(left) != 0 {
		t.Fatalf("files escaped through nested link: %v", left)
	}
}
