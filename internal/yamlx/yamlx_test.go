package yamlx

import (
	"strings"
	"testing"
)

func TestUnmarshalKeepsAliasesAndBlockScalars(t *testing.T) {
	raw := []byte(`defaults: &defaults
  id: base
items:
  - *defaults
note: |
  - *note*
paths:
  - **/api/**
`)
	var got struct {
		Defaults map[string]string   `yaml:"defaults"`
		Items    []map[string]string `yaml:"items"`
		Note     string              `yaml:"note"`
		Paths    []string            `yaml:"paths"`
	}
	if err := Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 1 || got.Items[0]["id"] != "base" {
		t.Fatalf("alias decoded incorrectly: %+v", got.Items)
	}
	if !strings.Contains(got.Note, "- *note*") || strings.Contains(got.Note, `"- *note*"`) {
		t.Fatalf("block scalar changed: %q", got.Note)
	}
	if len(got.Paths) != 1 || got.Paths[0] != "**/api/**" {
		t.Fatalf("glob decoded incorrectly: %+v", got.Paths)
	}
}
