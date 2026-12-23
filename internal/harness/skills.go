package harness

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"

	"github.com/sraphaz/arah-harness/internal/kernel"
)

// How a skill runs on this machine.
const (
	SkillNative     = "native"     // implemented in arah, no other tool needed
	SkillCommand    = "command"    // run.command, or a script that is not PowerShell
	SkillPowerShell = "powershell" // still a .ps1 script
	SkillManual     = "manual"     // instructions for an agent or person; nothing to execute
)

// SkillInfo describes a skill for `arah skill list`.
type SkillInfo struct {
	ID          string `json:"id"`
	Description string `json:"description"`
	Mode        string `json:"mode"`
	Runnable    bool   `json:"runnable"`
	script      Skill
}

// ErrNotAutomated means there was nothing to run, so nothing was verified.
var ErrNotAutomated = errors.New("nothing to run")

func pwsh() string {
	for _, n := range []string{"pwsh", "powershell"} {
		if p, err := exec.LookPath(n); err == nil {
			return p
		}
	}
	return ""
}

// placeholder reports whether a script only prints OK. The kernel ships some of
// those as extension points; a project that edited one gets its version executed.
func (r Repo) placeholder(rel string) bool {
	raw, err := os.ReadFile(r.path(rel))
	if err != nil {
		return false
	}
	sc := bufio.NewScanner(bytes.NewReader(raw))
	for sc.Scan() {
		l := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff"))
		if l == "" || strings.HasPrefix(l, "#") || strings.HasPrefix(l, "$ErrorActionPreference") ||
			strings.HasPrefix(l, "Write-Host ") || l == "exit 0" {
			continue
		}
		return false
	}
	return true
}

// unedited reports whether the script is still the one the kernel ships.
func (r Repo) unedited(rel string) bool {
	want, err := kernel.EmbeddedFile(rel)
	if err != nil {
		return false
	}
	got, err := os.ReadFile(r.path(rel))
	return err == nil && kernel.SameText(want, got)
}

func (r Repo) describe(s Skill) SkillInfo {
	info := SkillInfo{ID: s.ID, Description: s.Description, script: s, Mode: SkillManual, Runnable: true}
	switch {
	case s.Run.FromConfig == "tests":
		info.Mode = SkillNative
	case len(s.Run.Command) > 0:
		info.Mode = SkillCommand
	case s.Run.Script == "":
		info.Runnable = false
	case native[s.Run.Script] != nil && (r.unedited(s.Run.Script) || !r.exists(s.Run.Script)):
		info.Mode = SkillNative
	case r.placeholder(s.Run.Script):
		info.Runnable = false
	case strings.HasSuffix(s.Run.Script, ".ps1"):
		info.Mode, info.Runnable = SkillPowerShell, pwsh() != ""
	default:
		info.Mode = SkillCommand
	}
	return info
}

// native maps kernel scripts to their implementation in Go.
var native = map[string]func(Repo) []Step{
	"scripts/harness/validate-specs.ps1": func(r Repo) []Step { return []Step{r.ValidateSpecs(), r.ValidateGraph()} },
	"scripts/agents/run-gates.ps1":       func(r Repo) []Step { s, _ := r.Gates("all", ""); return s },
}

// Skills lists the skills and whether they can run here.
func (r Repo) Skills() ([]SkillInfo, error) {
	list, bad, err := r.skills()
	if err != nil {
		return nil, err
	}
	if len(bad) > 0 {
		return nil, fmt.Errorf("unreadable skills:\n  %s", strings.Join(bad, "\n  "))
	}
	out := make([]SkillInfo, 0, len(list))
	for _, s := range list {
		out = append(out, r.describe(s))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// RunSkill executes a skill. Steps is set for native ones.
func (r Repo) RunSkill(id, area string, args []string, out io.Writer) ([]Step, error) {
	list, err := r.Skills()
	if err != nil {
		return nil, err
	}
	for _, info := range list {
		if info.ID != id {
			continue
		}
		s := info.script
		switch info.Mode {
		case SkillManual:
			return nil, fmt.Errorf("%w: skill '%s' has no automated check; follow .skills/%s.skill.yaml", ErrNotAutomated, id, id)
		case SkillCommand:
			argv := s.Run.Command
			if len(argv) == 0 {
				argv = []string{r.path(s.Run.Script)}
				if strings.HasSuffix(s.Run.Script, ".sh") {
					argv = []string{"sh", argv[0]}
				}
			}
			return nil, r.run(out, append(append([]string{}, argv...), args...))
		case SkillPowerShell:
			p := pwsh()
			if p == "" {
				return nil, fmt.Errorf("skill '%s' still runs %s, which needs PowerShell 7 (pwsh); this port is in progress", id, s.Run.Script)
			}
			return nil, r.run(out, append([]string{p, "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", r.path(s.Run.Script)}, args...))
		}
		if s.Run.FromConfig == "tests" {
			return nil, r.runTests(area, out)
		}
		if id == "dep-audit" { // the script ran every gate; only this one is about dependencies
			return []Step{r.depAudit()}, nil
		}
		return native[s.Run.Script](r), nil
	}
	return nil, fmt.Errorf("skill '%s' not found in .skills/", id)
}

func (r Repo) runTests(area string, out io.Writer) error {
	cfg, err := r.config()
	if err != nil {
		return err
	}
	if area == "" {
		area = "backend"
	}
	areas := []string{area}
	ran := 0
	for _, a := range areas {
		line := strings.TrimSpace(cfg.Tests[a])
		if line == "" || strings.HasPrefix(line, "echo 'Configure ") { // text of older templates
			continue
		}
		ran++
		fmt.Fprintf(out, "Running (%s): %s\n", a, line)
		argv := testCommand(line, runtime.GOOS, pwsh())
		if err := r.run(out, argv); err != nil {
			return err
		}
	}
	if ran == 0 {
		return fmt.Errorf("%w: no test command for area '%s' in arah.config.yaml (tests.%s)", ErrNotAutomated, area, area)
	}
	return nil
}

func testCommand(line, goos, pwshPath string) []string {
	if goos != "windows" {
		return []string{"sh", "-c", line}
	}
	if pwshPath != "" {
		return []string{pwshPath, "-NoProfile", "-Command", line + "; exit $LASTEXITCODE"}
	}
	if strings.Contains(line, "&&") || strings.Contains(line, "||") {
		shell := os.Getenv("COMSPEC")
		if shell == "" {
			shell = "cmd.exe"
		}
		return []string{shell, "/D", "/S", "/C", line}
	}
	return []string{"powershell", "-NoProfile", "-Command", line + "; exit $LASTEXITCODE"}
}

func (r Repo) run(out io.Writer, argv []string) error {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = r.Root, out, out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(argv[0]), err)
	}
	return nil
}

// Gates runs the checks of run-gates.ps1. base is the git ref for the secret scan.
func (r Repo) Gates(gate, base string) ([]Step, error) {
	if gate == "" {
		gate = "all"
	}
	if !strings.Contains(" qa security release all ", " "+gate+" ") {
		return nil, fmt.Errorf("unknown gate %q (use all, qa, security or release)", gate)
	}
	var out []Step
	if gate == "qa" || gate == "all" {
		out = append(out, r.ValidateManifests(), r.ValidateGraph(), r.ValidateSpecs())
		for _, n := range []string{"sync-docs-check", "spec-gate-check", "craft-review-check"} {
			rel := "scripts/agents/" + n + ".ps1"
			if !r.exists(rel) {
				continue
			}
			s := Step{Name: n, Status: StepSkipped, Detail: "no automated check defined for this project"}
			if !r.placeholder(rel) {
				s.Detail = "project script needs PowerShell 7 (pwsh), which is not installed"
				if p := pwsh(); p != "" {
					s = r.command(n, p, "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", r.path(rel))
				} else {
					s.Status = StepFailed // the project defined it, so ignoring it would hide a gate
				}
			}
			out = append(out, s)
		}
	}
	if gate == "security" || gate == "all" {
		out = append(out, r.secretScan(base), r.depAudit())
	}
	if gate == "release" || gate == "all" {
		s := Step{Name: "build", Status: StepSkipped, Detail: "no .sln found"}
		if sln := r.solution(); sln != "" {
			s = r.command("build", "dotnet", "build", sln, "--configuration", "Release")
		}
		out = append(out, s)
	}
	return out, nil
}

func (r Repo) command(name string, argv ...string) Step {
	var buf bytes.Buffer
	s := Step{Name: name}
	if err := r.run(&buf, argv); err != nil {
		text := strings.TrimSpace(buf.String())
		if len(text) > 1500 {
			text = "…" + strings.ToValidUTF8(text[len(text)-1500:], "")
		}
		s.fail("%v\n%s", err, text)
	}
	return s.done("")
}

func (r Repo) solution() string {
	for _, p := range []string{"*.sln", "*/*.sln", "*/*/*.sln"} {
		if m, _ := filepath.Glob(filepath.Join(r.Root, p)); len(m) > 0 {
			return m[0]
		}
	}
	return ""
}

func (r Repo) depAudit() Step {
	s := Step{Name: "dep-audit", Status: StepSkipped, Detail: "no .sln or package.json found"}
	if sln := r.solution(); sln != "" {
		cmd := exec.Command("dotnet", "list", sln, "package", "--vulnerable", "--include-transitive")
		cmd.Dir = r.Root
		raw, err := cmd.CombinedOutput()
		if err != nil {
			s.fail("dotnet list package: %v", err)
		} else if strings.Contains(string(raw), "has the following vulnerable") {
			s.fail("vulnerable NuGet packages found")
		}
		s = s.done("dotnet")
	}
	if r.exists("package.json") {
		n := r.command("dep-audit", "npm", "audit", "--audit-level=high")
		s.Errors = append(s.Errors, n.Errors...)
		s = s.done("npm")
	}
	return s
}

var secretRes = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\bapi_key\s*=`),
	regexp.MustCompile(`(?i)\bpassword\s*=\s*['"][^'"]+`),
	regexp.MustCompile(`(?i)\bsecret\s*=\s*['"][^'"]+`),
	regexp.MustCompile(`(?i)(ghp_|sk-|AKIA)[A-Za-z0-9]{16,}`),
}

func looksSecret(line string) bool {
	for _, re := range secretRes {
		if re.MatchString(line) {
			return true
		}
	}
	return false
}

// secretScan looks at lines added since base and at versioned evidence.
// It reports where, never the value.
func (r Repo) secretScan(base string) Step {
	s := Step{Name: "secrets-scan"}
	git := func(args ...string) (string, error) {
		cmd := exec.Command("git", args...)
		cmd.Dir = r.Root
		out, err := cmd.Output()
		return string(out), err
	}
	if base == "" {
		base = "origin/main"
	}
	scope := "evidence files"
	if _, err := git("rev-parse", "--verify", "--quiet", "--end-of-options", base+"^{commit}"); err != nil {
		s.warn("base %q not found: the diff was not scanned (use -base REF)", base)
	} else if diff, err := git("diff", "--no-ext-diff", "--no-color", "--unified=0", base+"...HEAD"); err != nil {
		s.fail("git diff %s...HEAD: %v", base, err)
	} else {
		scope = "diff against " + base + " and evidence files"
		file := ""
		for _, l := range strings.Split(diff, "\n") {
			if f, ok := strings.CutPrefix(l, "+++ b/"); ok {
				file = f
			} else if strings.HasPrefix(l, "+") && looksSecret(l[1:]) {
				s.fail("possible secret in an added line of %s", file)
			}
		}
	}
	files, _ := git("ls-files", "-z", "--", "docs/_meta/runs", ".arah")
	for _, f := range strings.Split(strings.TrimSuffix(files, "\x00"), "\x00") {
		if f == "" {
			continue
		}
		raw, err := os.ReadFile(r.path(f))
		if err != nil {
			continue
		}
		for i, l := range strings.Split(string(raw), "\n") {
			if looksSecret(l) {
				s.fail("possible secret in %s:%d", f, i+1)
			}
		}
	}
	if len(s.Errors) == 0 && scope == "evidence files" {
		s.Status, s.Detail = StepSkipped, "no base to compare with"
		return s
	}
	return s.done(scope)
}
