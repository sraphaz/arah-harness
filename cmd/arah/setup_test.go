package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/sraphaz/arah-harness/internal/adapters/sqlitestore"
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
