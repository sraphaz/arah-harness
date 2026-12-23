package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	arahharness "github.com/sraphaz/arah-harness"
	"github.com/sraphaz/arah-harness/internal/envelope"
	"github.com/sraphaz/arah-harness/internal/harness"
	"github.com/sraphaz/arah-harness/internal/install"
	"github.com/sraphaz/arah-harness/internal/kernel"
)

// exitNothingRun tells "nothing was verified" apart from success and failure.
const exitNothingRun = 3

// positional returns the arguments that are not flags; every flag here takes a value.
func positional(args []string) []string {
	var out []string
	args = stripGlobalFlags(args)
	for i := 0; i < len(args); i++ {
		if strings.HasPrefix(args[i], "-") {
			if !strings.Contains(args[i], "=") {
				i++
			}
			continue
		}
		out = append(out, args[i])
	}
	return out
}

func first(args []string) string {
	if p := positional(args); len(p) > 0 {
		return p[0]
	}
	return ""
}

func emitSteps(name string, steps []harness.Step, jsonOut bool) int {
	failed, ran := 0, 0
	for _, s := range steps {
		if s.Status == harness.StepFailed {
			failed++
		}
		if s.Status != harness.StepSkipped {
			ran++
		}
	}
	code := 0
	if failed > 0 {
		code = 1
	} else if ran == 0 {
		code = exitNothingRun
	}
	if jsonOut {
		env := envelope.OK(map[string]any{"steps": steps})
		if failed > 0 {
			env = envelope.Fail("VALIDATION.FAILED", fmt.Sprintf("%s: %d step(s) failed", name, failed), map[string]any{"steps": steps})
		} else if ran == 0 {
			env = envelope.Fail("VALIDATION.NOTHING_RUN", name+": nothing was checked", map[string]any{"steps": steps})
		}
		_ = envelope.WriteJSON(os.Stdout, env)
		return code
	}
	for _, s := range steps {
		fmt.Printf("%-8s %s", s.Status, s.Name)
		if s.Detail != "" {
			fmt.Printf(" (%s)", s.Detail)
		}
		fmt.Println()
		for _, e := range s.Errors {
			fmt.Printf("         ✗ %s\n", e)
		}
		for _, w := range s.Warnings {
			fmt.Printf("         ! %s\n", w)
		}
	}
	return code
}

func runValidate(root string, args []string, jsonOut bool) int {
	steps, err := harness.Repo{Root: root}.Validate(first(args))
	if err != nil {
		return failEnv(jsonOut, envelope.Fail(envelope.CodeUsage, err.Error(), nil))
	}
	return emitSteps("validate", steps, jsonOut)
}

func runGates(root string, args []string, jsonOut bool) int {
	steps, err := harness.Repo{Root: root}.Gates(first(args), flagValue(args, "-base", "--base", ""))
	if err != nil {
		return failEnv(jsonOut, envelope.Fail(envelope.CodeUsage, err.Error(), nil))
	}
	return emitSteps("gates", steps, jsonOut)
}

func runDomain(root string, args []string, jsonOut bool) int {
	if first(args) != "sync" {
		return failEnv(jsonOut, envelope.Fail(envelope.CodeUsage, "usage: arah domain sync [--dry-run] [--json]", nil))
	}
	dry := boolFlag(args, "--dry-run", "-dry-run")
	outs, err := harness.Repo{Root: root}.DomainSync(dry)
	if err != nil {
		return failEnv(jsonOut, envelope.Fail("DOMAIN.SYNC_FAILED", err.Error(), nil))
	}
	if jsonOut {
		return envelope.WriteJSON(os.Stdout, envelope.OK(map[string]any{"dry_run": dry, "files": outs}))
	}
	for _, o := range outs {
		verb := "unchanged"
		if o.Changed && dry {
			verb = "would write"
		} else if o.Changed {
			verb = "wrote"
		}
		fmt.Printf("%-11s %s\n", verb, o.Path)
	}
	return 0
}

func runExportGraph(root string, args []string, jsonOut bool) int {
	r := harness.Repo{Root: root}
	if boolFlag(args, "--mermaid", "-mermaid") {
		g, err := r.Graph()
		if err != nil {
			return failEnv(jsonOut, envelope.Fail("GRAPH.FAILED", err.Error(), nil))
		}
		fmt.Print(g.Mermaid())
		return 0
	}
	if jsonOut { // like the PowerShell command: raw graph on stdout, no file
		g, err := r.Graph()
		if err != nil {
			return failEnv(jsonOut, envelope.Fail("GRAPH.FAILED", err.Error(), nil))
		}
		raw, err := g.JSON()
		if err != nil {
			return failEnv(jsonOut, envelope.Fail(envelope.CodeInternal, err.Error(), nil))
		}
		_, _ = os.Stdout.Write(raw)
		return 0
	}
	g, err := r.ExportGraph()
	if err != nil {
		return failEnv(jsonOut, envelope.Fail("GRAPH.FAILED", err.Error(), nil))
	}
	fmt.Printf("agent graph: %s\n  diagram: %s\n  agents=%d skills=%d rules=%d specs=%d edges=%d\n",
		harness.GraphJSON, harness.GraphMermaid, g.Stats["agents"], g.Stats["skills"], g.Stats["rules"], g.Stats["specs"], g.Stats["edges"])
	return 0
}

func runSkill(root string, args []string, jsonOut bool) int {
	r := harness.Repo{Root: root}
	var extra []string // after --, passed to the skill
	for i, a := range args {
		if a == "--" {
			args, extra = args[:i], args[i+1:]
			break
		}
	}
	pos := positional(args)
	if len(pos) == 1 && pos[0] == "list" {
		list, err := r.Skills()
		if err != nil {
			return failEnv(jsonOut, envelope.Fail("SKILL.FAILED", err.Error(), nil))
		}
		if jsonOut {
			return envelope.WriteJSON(os.Stdout, envelope.OK(map[string]any{"skills": list}))
		}
		for _, s := range list {
			note := ""
			if s.Mode == harness.SkillPowerShell && !s.Runnable {
				note = "  [needs pwsh]"
			}
			fmt.Printf("%-26s %-10s%s  %.70s\n", s.ID, s.Mode, note, strings.Join(strings.Fields(s.Description), " "))
		}
		return 0
	}
	if len(pos) != 2 || pos[0] != "run" {
		return failEnv(jsonOut, envelope.Fail(envelope.CodeUsage, "usage: arah skill list | arah skill run ID [-area backend|frontend|all] [-- args]", nil))
	}
	out := os.Stdout
	if jsonOut {
		out = os.Stderr // keep stdout for the envelope
	}
	steps, err := r.RunSkill(pos[1], flagValue(args, "-area", "--area", ""), extra, out)
	if errors.Is(err, harness.ErrNotAutomated) {
		if jsonOut {
			_ = envelope.WriteJSON(os.Stdout, envelope.Fail("SKILL.NOT_AUTOMATED", err.Error(), map[string]any{"skill": pos[1]}))
		} else {
			fmt.Fprintln(os.Stderr, err)
		}
		return exitNothingRun
	}
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && !jsonOut {
			fmt.Fprintf(os.Stderr, "skill '%s' failed: %v\n", pos[1], err)
			return 1
		}
		return failEnv(jsonOut, envelope.Fail("SKILL.FAILED", err.Error(), map[string]any{"skill": pos[1]}))
	}
	if steps != nil {
		return emitSteps("skill "+pos[1], steps, jsonOut)
	}
	if jsonOut {
		return envelope.WriteJSON(os.Stdout, envelope.OK(map[string]any{"skill": pos[1]}))
	}
	fmt.Printf("skill '%s' completed\n", pos[1])
	return 0
}

func runHooks(root string, args []string, jsonOut bool) int {
	force := boolFlag(args, "--force", "-force")
	if sub := stripGlobalFlags(args); len(sub) == 0 || sub[0] != "install" {
		return failEnv(jsonOut, envelope.Fail(envelope.CodeUsage, "usage: arah hooks install [--force]", nil))
	}
	cmd := exec.Command("git", "rev-parse", "--git-path", "hooks")
	cmd.Dir = root
	raw, err := cmd.Output()
	if err != nil {
		return failEnv(jsonOut, envelope.Fail("HOOKS.FAILED", root+" is not a git repository", nil))
	}
	dir := strings.TrimSpace(string(raw))
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(root, dir)
	}
	dst := filepath.Join(dir, "pre-commit")
	if _, err := os.Lstat(dst); err == nil && !force {
		return failEnv(jsonOut, envelope.Fail("HOOKS.EXISTS", dst+" already exists", nil, "arah hooks install --force replaces it"))
	}
	body, err := arahharness.Assets.ReadFile("templates/git-hooks/pre-commit")
	if err == nil {
		if err = os.MkdirAll(dir, 0o755); err == nil {
			_ = os.Remove(dst) // replaces a symlink instead of writing through it
			err = os.WriteFile(dst, body, 0o755)
		}
	}
	if err != nil {
		return failEnv(jsonOut, envelope.Fail("HOOKS.FAILED", err.Error(), nil))
	}
	if jsonOut {
		return envelope.WriteJSON(os.Stdout, envelope.OK(map[string]any{"path": dst}))
	}
	fmt.Printf("installed %s\n", dst)
	return 0
}

// runSyncCheck compares the installed kernel with the one in this binary.
func runSyncCheck(root string, jsonOut bool) int {
	check := kernel.InstalledDrift
	if install.IsHarnessRepo(root) {
		check = kernel.Verify
	}
	drifts, err := check(root)
	if err != nil {
		return failEnv(jsonOut, envelope.Fail(envelope.CodeInternal, err.Error(), nil))
	}
	if len(drifts) == 0 {
		if jsonOut {
			return envelope.WriteJSON(os.Stdout, envelope.OK(map[string]any{"drift": false, "version": Version}))
		}
		fmt.Printf("sync-check: OK (kernel %s)\n", Version)
		return 0
	}
	if jsonOut {
		_ = envelope.WriteJSON(os.Stdout, envelope.Fail("SYNC.DRIFT", "sync-check: drift", map[string]any{"drifts": drifts},
			"arah update --force re-applies the kernel"))
		return 2
	}
	fmt.Printf("sync-check: drift in %d file(s) against kernel %s\n", len(drifts), Version)
	for i, d := range drifts {
		if i == 20 {
			fmt.Printf("  … and %d more\n", len(drifts)-i)
			break
		}
		fmt.Printf("  %-8s %s\n", d.Reason, d.Path)
	}
	fmt.Println("run: arah update --force")
	return 2
}
