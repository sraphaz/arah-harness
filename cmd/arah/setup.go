package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	arahharness "github.com/sraphaz/arah-harness"
	"github.com/sraphaz/arah-harness/internal/adapters/sqlitestore"
	"github.com/sraphaz/arah-harness/internal/core"
	"github.com/sraphaz/arah-harness/internal/envelope"
	"github.com/sraphaz/arah-harness/internal/install"
)

func installOptions(root string, args []string) install.Options {
	return install.Options{
		Target: root, Version: Version, Assets: arahharness.Assets,
		Name:    flagValue(args, "-name", "--name", ""),
		Force:   boolFlag(args, "--force", "-force"),
		Minimal: boolFlag(args, "--minimal", "-minimal"),
	}
}

func runInstall(root string, args []string, jsonOut bool) int {
	rep, err := install.Install(installOptions(root, args))
	return emitReport(root, "install", rep, err, jsonOut)
}

func runUpdate(root string, args []string, jsonOut bool) int {
	rep, err := install.Update(installOptions(root, args))
	return emitReport(root, "update", rep, err, jsonOut)
}

func emitReport(root, verb string, rep *install.Report, err error, jsonOut bool) int {
	if err != nil {
		return failEnv(jsonOut, envelope.Fail("INSTALL.FAILED", err.Error(), map[string]any{"target": root}))
	}
	if jsonOut {
		return envelope.WriteJSON(os.Stdout, envelope.OK(rep))
	}
	fmt.Printf("arah %s %s → %s (mode=%s)\n", verb, Version, root, rep.Mode)
	fmt.Printf("  kernel: %d files written\n", rep.KernelFiles)
	for _, f := range rep.Written {
		if !strings.HasPrefix(f, "schemas/") {
			fmt.Printf("  wrote %s\n", f)
		}
	}
	for _, f := range rep.Kept {
		if !strings.HasPrefix(f, "schemas/") {
			fmt.Printf("  kept  %s (already exists)\n", f)
		}
	}
	for _, n := range rep.Notes {
		fmt.Printf("  note: %s\n", n)
	}
	if verb == "install" {
		fmt.Print("\nNext:\n  1. Declare a check in arah.config.yaml (verification.checks)\n  2. arah integrate claude   (automatic guard) and arah integrate ci\n  3. arah task create -objective \"…\" -paths \"src/**\"\n")
	}
	return 0
}

func runIntegrate(root string, args []string, jsonOut bool) int {
	sub := stripGlobalFlags(args)
	if len(sub) == 0 {
		return failEnv(jsonOut, envelope.Fail(envelope.CodeUsage, "usage: arah integrate <claude|cursor|ci> [-target path]", nil))
	}
	files, err := install.Integrate(root, sub[0], installOptions(root, args))
	if err != nil {
		return failEnv(jsonOut, envelope.Fail("INTEGRATE.FAILED", err.Error(), nil))
	}
	if jsonOut {
		return envelope.WriteJSON(os.Stdout, envelope.OK(map[string]any{"client": sub[0], "files": files}))
	}
	fmt.Printf("integrated %s: %s\n", sub[0], strings.Join(files, ", "))
	return 0
}

// worktreeOf returns the top of the git tree around dir when it has the harness.
func worktreeOf(dir string) string {
	for dir != "" {
		if _, err := os.Stat(filepath.Join(dir, ".arah-version")); err == nil {
			if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
				return dir
			}
		}
		up := filepath.Dir(dir)
		if up == dir {
			break
		}
		dir = up
	}
	return ""
}

func sameDir(a, b string) bool {
	x, errA := os.Stat(a)
	y, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(x, y)
}

// runHook records a client session event. It is fail-open: telemetry must never
// stop the agent. Prompts, commands and file contents are not stored.
func runHook(root string, in io.Reader) int {
	var h struct {
		SessionID string `json:"session_id"`
		Event     string `json:"hook_event_name"`
		Cwd       string `json:"cwd"`
		ToolName  string `json:"tool_name"`
		Active    bool   `json:"stop_hook_active"`
		Tasks     []struct {
			Type  string `json:"type"`
			Agent string `json:"agent_type"`
		} `json:"background_tasks"`
		ToolInput struct {
			FilePath     string `json:"file_path"`
			NotebookPath string `json:"notebook_path"`
		} `json:"tool_input"`
	}
	if json.NewDecoder(io.LimitReader(in, 16<<20)).Decode(&h) != nil || h.Event == "" {
		return 0
	}
	if dir := os.Getenv("CLAUDE_PROJECT_DIR"); dir != "" {
		root = dir
	}
	if _, err := os.Stat(filepath.Join(root, ".arah-version")); err != nil {
		return 0 // not a harness repository
	}
	switch h.Event {
	case "SessionStart":
		_ = sessionGuard(root, h.SessionID).Start()
	case "Stop":
		for _, t := range h.Tasks {
			if t.Type == "subagent" || t.Agent != "" {
				return 0 // subagents still work; the turn that collects them is evaluated
			}
		}
		roots := []string{root}
		if top := worktreeOf(h.Cwd); top != "" && !sameDir(top, root) {
			_ = sessionGuard(top, h.SessionID).SeedFrom(sessionGuard(root, h.SessionID))
			roots = append(roots, top) // a worktree created during the session
		}
		guardStop(roots, h.SessionID, h.Active)
		return 0
	}
	kinds := map[string]string{"SessionStart": "session.started", "SessionEnd": "session.ended", "PostToolUse": "tool.used"}
	kind, ok := kinds[h.Event]
	if !ok {
		return 0
	}
	payload := map[string]any{}
	if h.ToolName != "" {
		payload["tool"] = h.ToolName
	}
	file := h.ToolInput.FilePath
	if file == "" {
		file = h.ToolInput.NotebookPath
	}
	if file != "" {
		if filepath.IsAbs(file) {
			if rel, err := filepath.Rel(root, file); err == nil {
				file = rel
			}
		}
		if filepath.IsLocal(file) {
			payload["path"] = filepath.ToSlash(file)
		} else {
			payload["path"] = "(outside repository)"
		}
		kind = "file.edited"
	}
	store, err := sqlitestore.New(root)
	if err != nil {
		return 0
	}
	defer store.Close()
	_ = store.Append(core.Event{Kind: kind, SessionID: h.SessionID, AgentID: "claude-code", Payload: payload})
	return 0
}

func runEvents(root string, args []string, jsonOut bool) int {
	limit, _ := strconv.Atoi(flagValue(args, "-limit", "--limit", "20"))
	store, err := sqlitestore.New(root)
	if err != nil {
		return failEnv(jsonOut, envelope.Fail(envelope.CodeStore, err.Error(), nil))
	}
	defer store.Close()
	evs, err := store.ListRecent(limit)
	if err != nil {
		return failEnv(jsonOut, envelope.Fail(envelope.CodeStore, err.Error(), nil))
	}
	if jsonOut {
		return envelope.WriteJSON(os.Stdout, envelope.OK(map[string]any{"events": evs}))
	}
	for _, e := range evs {
		detail, _ := json.Marshal(e.Payload)
		fmt.Printf("%s  %-26s agent=%s task=%s %s\n", e.At, e.Kind, e.AgentID, e.TaskID, detail)
	}
	return 0
}

// flagValues collects every occurrence of a repeatable flag.
func flagValues(args []string, names ...string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		for _, n := range names {
			if args[i] == n && i+1 < len(args) {
				out = append(out, args[i+1])
				i++
				break
			}
			if v, ok := strings.CutPrefix(args[i], n+"="); ok {
				out = append(out, v)
				break
			}
		}
	}
	return out
}
