package install

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/sraphaz/arah-harness/internal/kernel"
)

// Integrate registers the MCP server (and, for Claude Code, session hooks) in the
// client's project files. Existing settings are merged, never replaced.
func Integrate(target, client string) ([]string, error) {
	server := map[string]any{"command": "arah", "args": []any{"mcp", "serve"}}
	switch client {
	case "claude":
		if err := mergeJSON(target, ".mcp.json", func(m map[string]any) error {
			return setServer(m, server)
		}); err != nil {
			return nil, err
		}
		if err := mergeJSON(target, ".claude/settings.json", addClaudeHooks); err != nil {
			return nil, err
		}
		return []string{".mcp.json", ".claude/settings.json"}, nil
	case "cursor":
		if err := mergeJSON(target, ".cursor/mcp.json", func(m map[string]any) error {
			return setServer(m, server)
		}); err != nil {
			return nil, err
		}
		return []string{".cursor/mcp.json"}, nil
	}
	return nil, fmt.Errorf("unknown client %q (use claude or cursor)", client)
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

func addClaudeHooks(m map[string]any) error {
	hooks, err := object(m, "hooks")
	if err != nil {
		return err
	}
	for event, matcher := range map[string]string{
		"SessionStart": "", "SessionEnd": "", "PostToolUse": "Edit|Write|MultiEdit|NotebookEdit|Bash",
	} {
		list, ok := hooks[event].([]any)
		if hooks[event] != nil && !ok {
			return fmt.Errorf("hooks.%s is not a list", event)
		}
		if raw, _ := json.Marshal(list); strings.Contains(string(raw), `"arah hook"`) {
			continue
		}
		entry := map[string]any{"hooks": []any{map[string]any{"type": "command", "command": "arah hook", "timeout": 10}}}
		if matcher != "" {
			entry["matcher"] = matcher
		}
		hooks[event] = append(list, entry)
	}
	return nil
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
