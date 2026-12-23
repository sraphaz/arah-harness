package harness

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/sraphaz/arah-harness/internal/yamlx"
)

// Step outcomes. A step that checked nothing is skipped, never ok.
const (
	StepOK      = "ok"
	StepFailed  = "failed"
	StepSkipped = "skipped"
)

// Step is the outcome of one validation or gate.
type Step struct {
	Name     string   `json:"name"`
	Status   string   `json:"status"`
	Detail   string   `json:"detail,omitempty"`
	Errors   []string `json:"errors,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}

func (s *Step) fail(format string, args ...any) {
	s.Errors = append(s.Errors, fmt.Sprintf(format, args...))
}
func (s *Step) warn(format string, args ...any) {
	s.Warnings = append(s.Warnings, fmt.Sprintf(format, args...))
}

func (s Step) done(detail string) Step {
	s.Status, s.Detail = StepOK, detail
	if len(s.Errors) > 0 {
		s.Status = StepFailed
	}
	return s
}

// ValidateManifests checks agents and skills: ids, references and role rules.
func (r Repo) ValidateManifests() Step {
	s := Step{Name: "manifests"}
	agents, bad, err := r.agents()
	if err != nil {
		s.fail("%v", err)
	}
	skills, badSkills, err := r.skills()
	if err != nil {
		s.fail("%v", err)
	}
	s.Errors = append(append(s.Errors, bad...), badSkills...)
	known := map[string]bool{}
	for _, sk := range skills {
		if sk.ID == "" {
			s.fail("%s: missing 'id'", sk.rel)
		}
		known[strings.TrimSuffix(filepath.Base(sk.rel), ".skill.yaml")] = true
	}
	for _, a := range agents {
		if a.ID == "" {
			s.fail("%s: missing 'id'", a.rel)
		}
		if a.Name == "" {
			s.fail("%s: missing 'name'", a.rel)
		}
		if a.Checklist != "" && !r.exists(".agents/"+a.Checklist) {
			s.fail("%s: checklist not found at .agents/%s", a.rel, a.Checklist)
		}
		for _, sk := range a.Skills {
			if !known[sk] {
				s.fail("%s: skill '%s' not found in .skills/", a.rel, sk)
			}
		}
		if e := a.ExecutionRole; e != nil {
			if e.Route && e.Execute {
				s.fail("%s: can_route and can_execute cannot both be true (the orchestrator only routes)", a.rel)
			}
			if !e.Route && !e.Execute && !e.Consult && !e.Review {
				s.fail("%s: execution_role needs at least one capability", a.rel)
			}
			if a.Type == "domain" && e.Execute {
				s.fail("%s: domain agents cannot have can_execute: true", a.rel)
			}
		}
	}
	if !r.exists("AGENTS.md") {
		s.fail("AGENTS.md missing at repo root")
	}
	return s.done(fmt.Sprintf("%d agents, %d skills", len(agents), len(skills)))
}

var autonomyLevels = []string{"observe", "consult", "route", "activate", "invoke_skill", "side_effect", "public"}

func aboveConsult(level string) bool {
	return level != "observe" && level != "consult"
}

var domainAdvisors = []string{"clean-craft-advisor", "test-architect", "architecture-documenter"}

// requiredAdvisors lists the domain agents each profile must ship.
func requiredAdvisors(tier string) []string {
	switch tier {
	case "", "consulting", "product", "enterprise":
		return domainAdvisors
	case "minimal":
		return []string{"architecture-documenter"}
	case "open-source":
		return []string{"architecture-documenter", "clean-craft-advisor"}
	}
	return nil
}

func (r Repo) hasManifest(id string) bool {
	return r.exists(".agents/domain/"+id+".agent.yaml") || r.exists(".agents/"+id+".agent.yaml") ||
		r.exists(".agents/specialists/"+id+".agent.yaml")
}

// ValidateGraph checks references between choreography, manifests and the profile.
func (r Repo) ValidateGraph() Step {
	s := Step{Name: "graph"}
	agents, bad, err := r.agents()
	if err != nil {
		s.fail("%v", err)
	}
	s.Errors = append(s.Errors, bad...)
	ids := map[string]bool{}
	for _, a := range agents {
		ids[a.ID] = true
		if m := a.maxAutonomy(); a.Type == "domain" && m != "" && aboveConsult(m) {
			s.fail("domain agent '%s': max_autonomy '%s' exceeds consult", a.ID, m)
		}
	}
	rules, err := r.rules()
	if err != nil {
		s.fail("%v", err)
	}
	referenced := map[string]bool{}
	for _, ru := range rules {
		for _, a := range ru.Agents {
			referenced[a.ID] = true
		}
	}
	for _, id := range domainAdvisors {
		if referenced[id] && !r.hasManifest(id) {
			s.fail("choreography references '%s' but its manifest is missing", id)
		}
	}
	for _, id := range sortedKeys(referenced) {
		if !ids[id] && !r.hasManifest(id) {
			s.warn("choreography references '%s', which has no manifest", id)
		}
	}
	// Optional hand-written graph.
	if r.exists("agent-graph.yaml") {
		var g struct {
			Edges []struct{ From, To string } `yaml:"edges"`
		}
		if err := yamlx.Read(r.path("agent-graph.yaml"), &g); err != nil {
			s.fail("agent-graph.yaml: %v", err)
		}
		for _, e := range g.Edges {
			for _, n := range []string{e.From, e.To} {
				if !strings.HasPrefix(n, "human:") && !ids[n] {
					s.fail("agent-graph.yaml: node '%s' has no manifest in .agents/", n)
				}
			}
		}
	}
	r.checkModel(&s, referenced)
	return s.done(fmt.Sprintf("%d agents, %d rules", len(agents), len(rules)))
}

// checkModel ports Test-HarnessModelCompleteness: what the declared profile promises.
func (r Repo) checkModel(s *Step, referenced map[string]bool) {
	var p struct {
		Harness struct {
			Profile string `yaml:"profile"`
		} `yaml:"harness"`
		Profile string               `yaml:"profile"`
		Model   map[string]yaml.Node `yaml:"model"`
		Rest    map[string]yaml.Node `yaml:",inline"`
	}
	has := r.exists("harness-profile.yaml")
	if has {
		if err := yamlx.Read(r.path("harness-profile.yaml"), &p); err != nil {
			s.fail("harness-profile.yaml: %v", err)
			return
		}
	}
	tier := p.Harness.Profile
	if tier == "" {
		tier = p.Profile
	}
	for _, id := range requiredAdvisors(tier) {
		if !r.hasManifest(id) {
			s.fail("domain agent '%s' is required but its manifest is missing in .agents/domain/", id)
		} else if !referenced[id] {
			s.warn("domain agent '%s' is not referenced in choreography", id)
		}
	}
	section := func(name string) map[string]any {
		n, ok := p.Model[name]
		if !ok {
			n, ok = p.Rest[name]
		}
		if !ok {
			return nil
		}
		m := map[string]any{}
		if n.Decode(&m) != nil {
			return map[string]any{} // present, but a list
		}
		return m
	}
	need := func(name string, keys ...string) {
		m := section(name)
		if m == nil {
			s.fail("harness-profile.yaml: section '%s' missing", name)
			return
		}
		for _, k := range keys {
			if _, ok := m[k]; !ok {
				s.fail("harness-profile.yaml: %s.%s not declared", name, k)
			}
		}
	}
	switch tier {
	case "consulting", "product", "enterprise", "open-source":
		need("domain_agents")
		need("governance", "blocked_actions")
		need("observability", "diagnostics", "session_traces", "metrics_summary")
		need("audit", "ledger_path", "event_schema", "retention_policy")
		raw, err := os.ReadFile(r.path(".agents/autonomy.yaml"))
		if err != nil {
			s.fail(".agents/autonomy.yaml missing")
			return
		}
		for _, l := range autonomyLevels {
			if !strings.Contains(string(raw), " "+l+":") {
				s.warn("autonomy level '%s' not declared in .agents/autonomy.yaml", l)
			}
		}
	}
}

var specFields = []string{"id", "title", "status"}

// ValidateSpecs checks YAML specs and Markdown specs with front matter.
func (r Repo) ValidateSpecs() Step {
	s := Step{Name: "specs"}
	if !r.exists("docs/specs") {
		s.fail("docs/specs does not exist; run `arah install`")
		return s.done("")
	}
	count := 0
	specs, bad, err := r.specs()
	if err != nil {
		s.fail("%v", err)
	}
	s.Errors = append(s.Errors, bad...)
	seen := map[string]string{}
	for _, rel := range sortedKeys(specs) {
		count++
		sp := specs[rel]
		for i, v := range []string{sp.ID, sp.Title, sp.Status} {
			if v == "" {
				s.fail("%s: missing '%s'", rel, specFields[i])
			}
		}
		if other := seen[sp.ID]; sp.ID != "" && other != "" {
			s.fail("%s: id '%s' is already used by %s", rel, sp.ID, other)
		}
		seen[sp.ID] = rel
	}
	docs, err := r.find("docs/specs", ".md")
	if err != nil {
		s.fail("%v", err)
	}
	for _, f := range docs {
		if b := filepath.Base(f); b == "README.md" || b == "REGISTRY.md" {
			continue
		}
		count++
		rel := r.rel(f)
		raw, err := os.ReadFile(f)
		if err != nil {
			s.fail("%v", err)
			continue
		}
		text := strings.ReplaceAll(strings.TrimPrefix(string(raw), "\ufeff"), "\r\n", "\n")
		front, _, ok := strings.Cut(strings.TrimPrefix(text, "---\n"), "\n---")
		if !ok || !strings.HasPrefix(text, "---\n") {
			s.fail("%s: no YAML front matter", rel)
			continue
		}
		fields := map[string]any{}
		if err := yamlx.Unmarshal([]byte(front), &fields); err != nil {
			s.fail("%s: %v", rel, err)
			continue
		}
		for _, k := range []string{"id", "title", "status", "owner", "covers", "updated_at"} {
			if _, ok := fields[k]; !ok {
				s.fail("%s: missing '%s'", rel, k)
			}
		}
		if covers, _ := fields["covers"].([]any); fields["status"] == "active" && len(covers) == 0 {
			s.fail("%s: active spec covers nothing", rel)
		}
	}
	if count == 0 && len(s.Errors) == 0 {
		s.Status, s.Detail = StepSkipped, "no specs yet"
		return s
	}
	return s.done(fmt.Sprintf("%d specs", count))
}

// ValidateRuntime checks the choreography of the product's own agents (runtime.path).
func (r Repo) ValidateRuntime() Step {
	s := Step{Name: "runtime"}
	cfg, err := r.config()
	if err != nil {
		s.fail("%v", err)
		return s.done("")
	}
	dir := cfg.Runtime.Path
	if dir == "" {
		s.Status, s.Detail = StepSkipped, "runtime.path not configured"
		return s
	}
	file := cfg.Runtime.Choreography
	if file == "" {
		file = "choreography.yaml"
	}
	var c choreography
	if err := yamlx.Read(r.path(dir+"/"+file), &c); err != nil {
		s.fail("%s/%s: %v", dir, file, err)
		return s.done("")
	}
	ids := map[string]bool{}
	files, _ := filepath.Glob(filepath.Join(r.path(dir), "*.agent.yaml"))
	for _, f := range files {
		var a agentFile
		if err := yamlx.Read(f, &a); err != nil {
			s.fail("%s: %v", r.rel(f), err)
			continue
		}
		if a.ID == "" {
			a.ID = strings.TrimSuffix(filepath.Base(f), ".agent.yaml")
		}
		ids[a.ID] = true
	}
	for _, ru := range c.Rules {
		if len(ru.Agents) == 0 {
			s.fail("rule '%s': no agents", ru.ID)
		}
		pos := map[string]int{}
		for i, a := range ru.Agents {
			pos[a.ID] = i + 1
			if !ids[a.ID] {
				s.fail("rule '%s': agent '%s' has no manifest in %s", ru.ID, a.ID, dir)
			}
		}
		if strings.Contains(strings.ToLower(ru.ID), "draft") {
			h, d := pos["harness-runner"], pos["draft-writer"]
			if h == 0 {
				s.fail("rule '%s': harness-runner required before draft-writer", ru.ID)
			}
			if d == 0 {
				s.warn("rule '%s': expected draft-writer", ru.ID)
			}
			if h > 0 && d > 0 && h > d {
				s.fail("rule '%s': harness-runner must precede draft-writer", ru.ID)
			}
		}
	}
	for _, p := range c.CoActivation {
		for _, id := range append([]string{p.Primary}, p.With...) {
			if !ids[id] {
				s.fail("co_activation: '%s' has no manifest", id)
			}
		}
	}
	if a := cfg.Runtime.Autonomy; a != "" && !r.exists(dir+"/"+a) {
		s.warn("runtime autonomy file missing: %s", a)
	}
	return s.done(fmt.Sprintf("%d rules, %d agents", len(c.Rules), len(ids)))
}

// Validate runs one validation, or all of them.
func (r Repo) Validate(what string) ([]Step, error) {
	all := map[string]func() Step{
		"manifests": r.ValidateManifests, "graph": r.ValidateGraph, "specs": r.ValidateSpecs, "runtime": r.ValidateRuntime,
	}
	if what == "" || what == "all" {
		return []Step{all["manifests"](), all["graph"](), all["specs"](), all["runtime"]()}, nil
	}
	f, ok := all[what]
	if !ok {
		names := sortedKeys(all)
		sort.Strings(names)
		return nil, fmt.Errorf("unknown validation %q (use all, %s)", what, strings.Join(names, ", "))
	}
	return []Step{f()}, nil
}
