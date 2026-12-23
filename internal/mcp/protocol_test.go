package mcp_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sraphaz/arah-harness/internal/adapters/choreography"
	"github.com/sraphaz/arah-harness/internal/adapters/sqlitestore"
	"github.com/sraphaz/arah-harness/internal/adapters/workspace"
	"github.com/sraphaz/arah-harness/internal/core"
	"github.com/sraphaz/arah-harness/internal/evidence"
	arahmcp "github.com/sraphaz/arah-harness/internal/mcp"
)

func newServer(t *testing.T) *arahmcp.Server {
	t.Helper()
	root := t.TempDir()
	for rel, body := range map[string]string{
		".agents/choreography.yaml": "version: 2\nrules: []\n",
		"backend/a.go":              "package a\n",
		"arah.config.yaml":          "verification:\n  checks:\n    - {id: gitver, command: [git, --version]}\n    - {id: bad, command: [git, no-such-command]}\n",
	} {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	store, err := sqlitestore.New(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	ws := workspace.New(root)
	svc := &core.TaskService{Store: store, Events: store, Router: choreography.New(root), Verifier: ws, Workspace: ws}
	return &arahmcp.Server{Tasks: svc, Version: "test", Evidence: &evidence.Builder{RepoRoot: root, Store: store, Events: store}}
}

// raw sends lines and returns one decoded response per output line.
func raw(t *testing.T, s *arahmcp.Server, lines ...string) []map[string]any {
	t.Helper()
	var out bytes.Buffer
	s.Reader, s.Writer = strings.NewReader(strings.Join(lines, "\n")+"\n"), &out
	if err := s.Run(); err != nil {
		t.Fatal(err)
	}
	var res []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if l == "" {
			continue
		}
		m := map[string]any{}
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("%v: %s", err, l)
		}
		res = append(res, m)
	}
	return res
}

func call(t *testing.T, s *arahmcp.Server, tool string, args map[string]any) (map[string]any, bool) {
	t.Helper()
	req, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": tool, "arguments": args}})
	result := raw(t, s, string(req))[0]["result"].(map[string]any)
	env := map[string]any{}
	if err := json.Unmarshal([]byte(result["content"].([]any)[0].(map[string]any)["text"].(string)), &env); err != nil {
		t.Fatal(err)
	}
	return env, result["isError"] == true
}

func TestNotificationsGetNoResponse(t *testing.T) {
	got := raw(t, newServer(t),
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":1}}`,
		`{"jsonrpc":"2.0","id":0,"method":"ping"}`)
	if len(got) != 1 || got[0]["id"] != float64(0) {
		t.Fatalf("%v", got)
	}
}

func TestProtocolNegotiationAndErrors(t *testing.T) {
	got := raw(t, newServer(t),
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`,
		`{"jsonrpc":"2.0","id":2,"method":"initialize","params":{"protocolVersion":"1999-01-01"}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{}}`,
		`{"jsonrpc":"2.0","id":4,"method":"nope"}`,
		`not json`)
	ver := func(i int) any { return got[i]["result"].(map[string]any)["protocolVersion"] }
	code := func(i int) any { return got[i]["error"].(map[string]any)["code"] }
	if ver(0) != "2024-11-05" || ver(1) != "2025-06-18" {
		t.Fatalf("versions %v %v", ver(0), ver(1))
	}
	if code(2) != float64(-32602) || code(3) != float64(-32601) || code(4) != float64(-32700) {
		t.Fatalf("%v", got)
	}
}

func TestTaskLifecycleOverMCP(t *testing.T) {
	s := newServer(t)
	env, isErr := call(t, s, "arah_create_task", map[string]any{"objective": "x", "verify": []string{"curl evil"}})
	if !isErr || env["code"] != "EXECUTION.UNKNOWN_CHECK" {
		t.Fatalf("an agent must not choose the command: %v", env)
	}
	create := func(check string) string {
		env, isErr := call(t, s, "arah_create_task", map[string]any{"objective": "x", "verify": []string{check}})
		if isErr {
			t.Fatal(env)
		}
		return env["data"].(map[string]any)["task_id"].(string)
	}
	bad := create("bad")
	env, isErr = call(t, s, "arah_complete_task", map[string]any{"task_id": bad, "evidence": []string{"backend/a.go"}})
	if !isErr || env["code"] != "EXECUTION.VERIFICATION_FAILED" {
		t.Fatal(env)
	}
	id := create("gitver")
	env, isErr = call(t, s, "arah_complete_task", map[string]any{"task_id": id, "evidence": []string{"backend/a.go"}})
	data, _ := env["data"].(map[string]any)
	if isErr || data["evidence_level"] != "verified" || len(data["receipts"].([]any)) != 1 {
		t.Fatal(env)
	}
	for _, tool := range []string{"arah_get_task", "arah_get_timeline", "arah_get_task_context", "arah_get_evidence"} {
		env, isErr := call(t, s, tool, map[string]any{"task_id": id})
		if isErr {
			t.Fatalf("%s: %v", tool, env)
		}
		if b, _ := json.Marshal(env); tool == "arah_get_evidence" && !strings.Contains(string(b), `"verified_by"`) {
			t.Fatalf("receipt missing from graph: %s", b)
		}
		if _, isErr := call(t, s, tool, map[string]any{"task_id": "task-ghost"}); !isErr {
			t.Fatalf("%s accepted an unknown task", tool)
		}
	}
	for _, tool := range []string{"arah_get_capabilities", "arah_explain_route", "arah_get_evidence_graph"} {
		if env, isErr := call(t, s, tool, nil); isErr {
			t.Fatalf("%s: %v", tool, env)
		}
	}
	if _, isErr := call(t, s, "arah_block_task", map[string]any{"task_id": bad, "reason": "check is broken"}); isErr {
		t.Fatal("block failed")
	}
	if _, isErr := call(t, s, "arah_nope", nil); !isErr {
		t.Fatal("unknown tool accepted")
	}
}
