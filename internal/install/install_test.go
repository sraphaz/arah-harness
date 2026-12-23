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

func TestUpdateWithoutForceKeepsPinnedVersion(t *testing.T) {
	dir := t.TempDir()
	o := opts(dir)
	if _, err := install.Install(o); err != nil {
		t.Fatal(err)
	}
	u := opts(dir)
	u.Version = "10.0.0"
	if _, err := install.Update(u); err != nil {
		t.Fatal(err)
	}
	if pin := read(t, dir, ".arah-version"); !strings.Contains(pin, "version: 9.9.9") {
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

func TestInstallRefusesSymlinkedGitignore(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink permissions vary on Windows")
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "outside.gitignore")
	write(t, dir, "outside.gitignore", "outside")
	if err := os.Symlink(target, filepath.Join(dir, ".gitignore")); err != nil {
		t.Fatal(err)
	}
	if _, err := install.Install(opts(dir)); err == nil || !strings.Contains(err.Error(), "refusing symlink destination: .gitignore") {
		t.Fatalf("got %v", err)
	}
	if got := read(t, dir, "outside.gitignore"); got != "outside" {
		t.Fatal(got)
	}
}
