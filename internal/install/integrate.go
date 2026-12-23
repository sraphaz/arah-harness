package install

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/sraphaz/arah-harness/internal/kernel"
	"github.com/sraphaz/arah-harness/internal/yamlx"
)

// Integrate registers the MCP server (and, for Claude Code, session hooks) in the
// client's project files. Existing settings are merged, never replaced.
func Integrate(target, client string, o Options) ([]string, error) {
	server := map[string]any{"command": "arah", "args": []any{"mcp", "serve"}}
	switch client {
	case "claude":
		if err := mergeJSON(target, ".mcp.json", func(m map[string]any) error {
			return setServer(m, server)
		}); err != nil {
			return nil, err
		}
		if err := mergeJSON(target, ".claude/settings.json", func(m map[string]any) error {
			return addClaudeHooks(target, m)
		}); err != nil {
			return nil, err
		}
		return []string{".mcp.json", ".claude/settings.json"}, nil
	case "ci":
		raw, err := fs.ReadFile(o.Assets, "templates/github/workflows/arah-guard.yml")
		if err != nil {
			return nil, err
		}
		rep := &Report{}
		o.Target = target
		const file = ".github/workflows/arah-guard.yml"
		if err := o.write(rep, file, bytes.ReplaceAll(raw, []byte("{{HARNESS_VERSION}}"), []byte(o.Version)), o.Force); err != nil {
			return nil, err
		}
		if len(rep.Kept) > 0 {
			return nil, fmt.Errorf("%s already exists; use --force to replace it", file)
		}
		return rep.Written, nil
	case "cursor":
		if err := mergeJSON(target, ".cursor/mcp.json", func(m map[string]any) error {
			return setServer(m, server)
		}); err != nil {
			return nil, err
		}
		return []string{".cursor/mcp.json"}, nil
	}
	return nil, fmt.Errorf("unknown client %q (use claude, cursor or ci)", client)
}

func setServer(m, server map[string]any) error {
	servers, err := object(m, "mcpServers")
	if err != nil {
		return err
	}
	if _, exists := servers["arah"]; !exists {
		servers["arah"] = server
	}
	return nil
}

func addClaudeHooks(target string, m map[string]any) error {
	hooks, err := object(m, "hooks")
	if err != nil {
		return err
	}
	for event, matcher := range map[string]string{
		"SessionStart": "", "SessionEnd": "", "Stop": "", "PostToolUse": "Edit|Write|MultiEdit|NotebookEdit|Bash",
	} {
		list, ok := hooks[event].([]any)
		if hooks[event] != nil && !ok {
			return fmt.Errorf("hooks.%s is not a list", event)
		}
		if raw, _ := json.Marshal(list); strings.Contains(string(raw), `"arah hook"`) {
			continue
		}
		timeout := 10
		if event == "Stop" {
			timeout = stopHookTimeout(target)
		}
		entry := map[string]any{"hooks": []any{map[string]any{"type": "command", "command": "arah hook", "timeout": timeout}}}
		if matcher != "" {
			entry["matcher"] = matcher
		}
		hooks[event] = append(list, entry)
	}
	return nil
}

func stopHookTimeout(target string) int {
	const (
		defaultHookTimeout = 1800
		defaultCheckTime   = 600
		bufferSeconds      = 300
	)
	raw, err := os.ReadFile(filepath.Join(target, "arah.config.yaml"))
	if err != nil {
		return defaultHookTimeout
	}
	var cfg struct {
		Verification struct {
			TimeoutSeconds int `yaml:"timeout_seconds"`
			Checks         []struct {
				ID string `yaml:"id"`
			} `yaml:"checks"`
		} `yaml:"verification"`
	}
	if err := yamlx.Unmarshal(raw, &cfg); err != nil {
		return defaultHookTimeout
	}
	perCheck := cfg.Verification.TimeoutSeconds
	if perCheck <= 0 {
		perCheck = defaultCheckTime
	}
	count := len(cfg.Verification.Checks)
	if count < 1 {
		count = 1
	}
	timeout := bufferSeconds + perCheck*count
	if timeout < defaultHookTimeout {
		return defaultHookTimeout
	}
	return timeout
}

func object(m map[string]any, key string) (map[string]any, error) {
	if m[key] == nil {
		m[key] = map[string]any{}
	}
	o, ok := m[key].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s is not an object", key)
	}
	return o, nil
}

func mergeJSON(target, rel string, edit func(map[string]any) error) error {
	if err := kernel.NoSymlink(target, rel); err != nil {
		return err
	}
	file := filepath.Join(target, filepath.FromSlash(rel))
	m := map[string]any{}
	raw, err := os.ReadFile(file)
	if err == nil && len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &m); err != nil {
			return fmt.Errorf("%s: %w (left unchanged)", file, err)
		}
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := edit(m); err != nil {
		return fmt.Errorf("%s: %w (left unchanged)", file, err)
	}
	out, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return os.WriteFile(file, append(out, '\n'), 0o644)
}
