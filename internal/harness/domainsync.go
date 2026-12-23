package harness

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Output is a generated file.
type Output struct {
	Path    string `json:"path"`
	Changed bool   `json:"changed"`
	content string
}

var (
	safeID     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	updatedRow = regexp.MustCompile(`(?m)^updated: .*$`)
)

// scalar writes a plain YAML scalar and quotes it only when plain would change it.
func scalar(s string) string {
	var back any
	if err := yaml.Unmarshal([]byte("k: "+s), &back); err == nil {
		if m, ok := back.(map[string]any); ok && m["k"] == s {
			return s
		}
	}
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func list(items []string, indent int) string {
	pad := strings.Repeat(" ", indent)
	if len(items) == 0 {
		return pad + "[]"
	}
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = pad + "- " + scalar(it)
	}
	return strings.Join(out, "\n")
}

func block(key, text, fallback string) string {
	if text = strings.TrimSpace(text); text == "" {
		return key + ": " + scalar(fallback)
	}
	if !strings.Contains(text, "\n") && scalar(text) != text {
		return key + ": |\n    " + text
	}
	return key + ": |\n    " + strings.ReplaceAll(text, "\n", "\n    ")
}

func domainManifest(d configItem) string {
	fallback := d.Description
	if fallback == "" {
		fallback = "Parecer consultivo de domínio."
	}
	refs := ""
	if len(d.References) > 0 {
		refs = "references:\n" + list(d.References, 2)
	}
	return fmt.Sprintf(`id: %s
name: %s
mode: consult
%s
%s
autonomy:
  - consult_post
scope:
  paths:
%s
%s
guardrails:
  no_merge: true
  consult_only: true
`, d.ID, scalar(d.Name), block("enrich", d.Enrich, fallback),
		block("validate", d.Validate, "Verificar aderência às regras de negócio deste domínio."),
		list(d.Paths, 4), refs)
}

func specialistManifest(s configItem) string {
	name := s.Name
	if name == "" {
		name = s.Stack + " Specialist"
	}
	return fmt.Sprintf(`id: %s
name: %s
type: specialist
description: %s
scope:
  paths:
%s
  may_code: false
guardrails:
  no_merge: true
  consult_only: true
`, s.ID, scalar(name), scalar("Especialista técnico — "+s.Stack), list(s.Paths, 4))
}

// DomainSync generates consultive agents and their choreography from arah.config.yaml.
func (r Repo) DomainSync(dryRun bool) ([]Output, error) {
	cfg, err := r.config()
	if err != nil {
		return nil, err
	}
	var outs []Output
	var rules strings.Builder
	rules.WriteString("# Coreografia de domínio — gerada por `arah domain sync` (não editar à mão)\nversion: 1\nupdated: " +
		time.Now().Format("2006-01-02") + "\nrules:")
	count := 0
	add := func(items []configItem, dir, prefix, kind string, render func(configItem) string) error {
		for _, it := range items {
			it.ID = strings.TrimSpace(it.ID)
			if it.ID == "" {
				continue
			}
			if !safeID.MatchString(it.ID) {
				return fmt.Errorf("arah.config.yaml: %s id %q must use only letters, digits, ., - and _", kind, it.ID)
			}
			outs = append(outs, Output{Path: ".agents/" + dir + "/" + it.ID + ".agent.yaml", content: render(it)})
			if len(it.Paths) == 0 {
				continue
			}
			count++
			fmt.Fprintf(&rules, "\n  - id: %s-%s\n    paths:\n%s\n    agents:\n      - id: %s\n        type: %s\n        autonomy: [consult_post]",
				prefix, it.ID, list(it.Paths, 6), it.ID, kind)
		}
		return nil
	}
	if err := add(cfg.Domains, "domain", "domain", "domain", domainManifest); err != nil {
		return nil, err
	}
	if err := add(cfg.Specialists, "specialists", "specialist", "specialist", specialistManifest); err != nil {
		return nil, err
	}
	if count == 0 {
		rules.WriteString(" []")
	}
	outs = append(outs, Output{Path: ".agents/choreography.domains.yaml", content: rules.String() + "\n"})

	for i := range outs {
		o := &outs[i]
		old, err := os.ReadFile(r.path(o.Path))
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		// A new date alone is not a change: running twice must leave the tree clean.
		o.Changed = err != nil || comparable(string(old)) != comparable(o.content)
		if dryRun || !o.Changed {
			continue
		}
		if err := writeFile(r.path(o.Path), []byte(o.content)); err != nil {
			return nil, err
		}
	}
	return outs, nil
}

func comparable(s string) string {
	s = strings.ReplaceAll(strings.TrimPrefix(s, "\ufeff"), "\r\n", "\n")
	return updatedRow.ReplaceAllString(s, "")
}

func writeFile(p string, raw []byte) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	if old, err := os.ReadFile(p); err == nil && bytes.Equal(old, raw) {
		return nil
	}
	return os.WriteFile(p, raw, 0o644)
}
