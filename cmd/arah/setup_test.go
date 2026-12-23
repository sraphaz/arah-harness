package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/sraphaz/arah-harness/internal/adapters/sqlitestore"
	"github.com/sraphaz/arah-harness/internal/core"
)

func TestHookStoresOnlyToolAndPath(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	msg := `{"session_id":"s","hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"echo TOPSECRET"}}`
	if code := runHook(root, strings.NewReader(msg)); code != 0 {
		t.Fatal(code)
	}
	if _, err := os.Stat(filepath.Join(root, ".arah")); err == nil {
		t.Fatal("hook wrote to a repository without the harness")
	}
	if err := os.WriteFile(filepath.Join(root, ".arah-version"), []byte("version: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{msg, "garbage", `{"session_id":"s","hook_event_name":"PostToolUse","tool_name":"Edit","tool_input":{"file_path":"docs/a.md","new_string":"TOPSECRET"}}`} {
		if code := runHook(root, strings.NewReader(m)); code != 0 {
			t.Fatal("hook must fail open")
		}
	}
	store, err := sqlitestore.New(root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	evs, err := store.ListRecent(10)
	if err != nil || len(evs) != 2 {
		t.Fatalf("%v %v", evs, err)
	}
	if evs[0].Kind != "file.edited" || !reflect.DeepEqual(evs[0].Payload, map[string]any{"tool": "Edit", "path": "docs/a.md"}) {
		t.Fatalf("%+v", evs[0])
	}
	if !reflect.DeepEqual(evs[1].Payload, map[string]any{"tool": "Bash"}) {
		t.Fatalf("command leaked: %+v", evs[1])
	}
}

func TestFlagValues(t *testing.T) {
	got := flagValues([]string{"-verify", "a", "x", "--verify=b", "-verify"}, "-verify", "--verify")
	if !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatal(got)
	}
}

func TestEmitTaskJSONIncludesPendingChecks(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	old := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = old }()

	c := &core.Contract{TaskID: "task-1", State: core.StateExecuting, PrimaryExecutor: "backend"}
	done := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	if code := emitTask(true, c, "dry-run:path", nil, true, "", false, []string{"lint", "test"}); code != 0 {
		t.Fatalf("code=%d", code)
	}
	_ = w.Close()

	var env struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(<-done), &env); err != nil {
		t.Fatal(err)
	}
	got, ok := env.Data["pending_checks"].([]any)
	if !ok || !reflect.DeepEqual(got, []any{"lint", "test"}) {
		t.Fatalf("pending_checks=%v", env.Data["pending_checks"])
	}
}
