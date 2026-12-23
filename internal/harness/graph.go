package harness

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/sraphaz/arah-harness/internal/yamlx"
)

// Output files of the Agent Graph. Live Console and the IDE extension read them.
const (
	GraphJSON    = "docs/_meta/agent-graph.generated.json"
	GraphMermaid = "docs/_meta/agent-graph.generated.mmd"
)

// Graph follows .agents/agent-graph.schema.yaml.
type Graph struct {
	Schema      string         `json:"schema"`
	Version     int            `json:"version"`
	Generator   string         `json:"generator"`
	GeneratedAt string         `json:"generated_at"`
	Sources     []string       `json:"sources"`
	Stats       map[string]int `json:"stats"`
	Nodes       GraphNodes     `json:"nodes"`
	Edges       []GraphEdge    `json:"edges"`
}

// GraphNodes groups the nodes by kind.
type GraphNodes struct {
	Agents      []gAgent     `json:"agents"`
	Skills      []gSkill     `json:"skills"`
	Rules       []gRule      `json:"rules"`
	Paths       []gPath      `json:"paths"`
	Domains     []gDomain    `json:"domains"`
	Specs       []gSpec      `json:"specs"`
	Harnesses   []gHarness   `json:"harnesses"`
	Tests       []gTest      `json:"tests"`
	Guardrails  []gGuardrail `json:"guardrails"`
	Workflows   []gWorkflow  `json:"workflows"`
	ReviewGates []gGate      `json:"review_gates"`
}

// GraphEdge is a typed relation; Via names the rule, manifest or criterion behind it.
type GraphEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
	Type string `json:"type"`
	Via  string `json:"via,omitempty"`
}

type gAgent struct {
	ID         string            `json:"id"`
	Name       *string           `json:"name"`
	Kind       string            `json:"kind"`
	Manifest   string            `json:"manifest"`
	Skills     []string          `json:"skills"`
	Consults   gConsults         `json:"consults"`
	Paths      []string          `json:"paths"`
	Guardrails map[string]string `json:"guardrails"`
}
type gConsults struct {
	Domain      []string `json:"domain"`
	Specialists []string `json:"specialists"`
}
type gSkill struct {
	ID          string `json:"id"`
	Description string `json:"description"`
	Manifest    string `json:"manifest"`
}
type gRuleAgent struct {
	ID       string   `json:"id"`
	Type     string   `json:"type"`
	Role     *string  `json:"role"`
	Autonomy []string `json:"autonomy"`
	Skills   []string `json:"skills"`
}
type gRule struct {
	ID              string       `json:"id"`
	When            *string      `json:"when"`
	Paths           []string     `json:"paths"`
	Agents          []gRuleAgent `json:"agents"`
	PrimaryExecutor *string      `json:"primary_executor"`
}
type gPath struct {
	Pattern string   `json:"pattern"`
	Rules   []string `json:"rules"`
	Agents  []string `json:"agents"`
}
type gDomain struct {
	ID    string   `json:"id"`
	Agent string   `json:"agent"`
	Rules []string `json:"rules"`
}
type gAcceptance struct {
	ID        string  `json:"id"`
	Status    *string `json:"status"`
	CoveredBy *string `json:"covered_by"`
	Evidence  *string `json:"evidence"`
}
type gSpec struct {
	ID            string        `json:"id"`
	Status        *string       `json:"status"`
	Manifest      string        `json:"manifest"`
	HarnessAgents []string      `json:"harness_agents"`
	Guardrails    []string      `json:"guardrails"`
	Acceptance    []gAcceptance `json:"acceptance"`
}
type gHarness struct {
	ID     string   `json:"id"`
	Spec   string   `json:"spec"`
	Agents []string `json:"agents"`
}
type gTest struct {
	ID     string   `json:"id"`
	Covers []string `json:"covers"`
}
type gGuardrail struct {
	ID         string `json:"id"`
	Executable bool   `json:"executable"`
}
type gWorkflow struct {
	ID   string  `json:"id"`
	Path string  `json:"path"`
	Role *string `json:"role"`
}
type gGate struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Description string `json:"description"`
}

// oneOrMany accepts a scalar or a list: specs use both for covered_by.
type oneOrMany []string

func (o *oneOrMany) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.SequenceNode {
		return n.Decode((*[]string)(o))
	}
	if n.Tag != "!!null" && n.Value != "" {
		*o = []string{n.Value}
	}
	return nil
}

type specFile struct {
	ID         string   `yaml:"id"`
	Title      string   `yaml:"title"`
	Status     string   `yaml:"status"`
	Guardrails []string `yaml:"guardrails"`
	Harness    struct {
		Agents []string `yaml:"agents"`
	} `yaml:"harness"`
	Acceptance []struct {
		ID        string    `yaml:"id"`
		Status    string    `yaml:"status"`
		CoveredBy oneOrMany `yaml:"covered_by"`
		Evidence  string    `yaml:"evidence"`
	} `yaml:"acceptance"`
}

// Guardrails that a gate checks by running something, not only by declaration.
var executableGuardrails = []string{
	"no-secrets-in-repo", "production-gate-human", "clean-architecture",
	"territory-data-stays-on-instance", "no-merge-automatic", "sync-docs-on-behavior-change",
}

var workflowRoles = map[string]string{
	"agents-validate.yml":   "Valida manifests de agentes/skills",
	"spec-harness.yml":      "Valida specs + roda harness SDD",
	"agents-gates.yml":      "Gates qa/security/release",
	"agents-pr-steward.yml": "PR Steward: bots + ready-for-merge",
	"agents.yml":            "Orquestração + pareceres de domínio",
	"ci.yml":                "Build + testes",
}

func orNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func addUnique(s []string, v string) []string {
	for _, x := range s {
		if x == v {
			return s
		}
	}
	return append(s, v)
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Graph links agents, skills, rules, paths, specs, guardrails and workflows.
// Unreadable manifests are an error: a graph with silent holes would mislead.
func (r Repo) Graph() (*Graph, error) {
	agents, bad, err := r.agents()
	if err != nil {
		return nil, err
	}
	skills, badSkills, err := r.skills()
	if err != nil {
		return nil, err
	}
	if bad = append(bad, badSkills...); len(bad) > 0 {
		return nil, fmt.Errorf("unreadable manifests:\n  %s", strings.Join(bad, "\n  "))
	}
	rules, err := r.rules()
	if err != nil {
		return nil, err
	}
	g := &Graph{
		Schema: ".agents/agent-graph.schema.yaml", Version: 1, Generator: "arah export-graph",
		GeneratedAt: time.Now().UTC().Format("2006-01-02T15:04:05Z"),
		Sources: []string{".agents/choreography.yaml", ".agents/**/*.agent.yaml", ".skills/*.skill.yaml",
			"docs/specs/**/*.spec.yaml", ".github/workflows/*.yml"},
	}
	n := &g.Nodes
	edge := func(from, to, kind, via string) {
		g.Edges = append(g.Edges, GraphEdge{From: from, To: to, Type: kind, Via: via})
	}

	pathRules, pathAgents := map[string][]string{}, map[string][]string{}
	domains := map[string][]string{}
	guards := map[string]bool{}
	for _, id := range executableGuardrails {
		guards[id] = true
	}
	declare := func(id string) {
		if _, ok := guards[id]; !ok {
			guards[id] = false
		}
	}

	known := map[string]bool{}
	for _, s := range skills {
		if s.ID == "" || known[s.ID] {
			continue
		}
		known[s.ID] = true
		n.Skills = append(n.Skills, gSkill{ID: s.ID, Description: s.Description, Manifest: s.rel})
	}
	sort.Slice(n.Skills, func(i, j int) bool { return n.Skills[i].ID < n.Skills[j].ID })

	kinds := map[string]string{}
	for _, a := range agents {
		if a.ID == "" {
			continue
		}
		kind := "operational"
		if strings.Contains(a.rel, "/domain/") {
			kind = "domain"
		} else if strings.Contains(a.rel, "/specialists/") {
			kind = "specialist"
		}
		kinds[a.ID] = kind
		node := gAgent{ID: a.ID, Name: orNil(a.Name), Kind: kind, Manifest: a.rel, Skills: nonNil(a.Skills),
			Consults: gConsults{Domain: nonNil(a.Consults.Domain), Specialists: nonNil(a.Consults.Specialists)},
			Paths:    nonNil(a.Scope.Paths), Guardrails: map[string]string{}}
		for _, p := range a.Scope.Paths {
			pathAgents[p] = addUnique(pathAgents[p], a.ID)
			edge("path:"+p, "agent:"+a.ID, "scopes_agent", "manifest")
		}
		for _, s := range a.Skills {
			if known[s] {
				edge("agent:"+a.ID, "skill:"+s, "may_invoke_skill", "manifest")
			}
		}
		for _, d := range a.Consults.Domain {
			edge("agent:"+a.ID, "agent:"+d, "consults_domain_agent", "manifest")
		}
		for _, kv := range a.Guardrails {
			node.Guardrails[kv.Key] = kv.Value
			declare(kv.Key)
			if kv.Value == "true" {
				edge("agent:"+a.ID, "guardrail:"+kv.Key, "blocked_by_guardrail", "manifest")
			}
		}
		n.Agents = append(n.Agents, node)
	}

	sdd := false
	for _, ru := range rules {
		node := gRule{ID: ru.ID, When: orNil(ru.When), Paths: nonNil(ru.Paths), Agents: []gRuleAgent{},
			PrimaryExecutor: orNil(ru.Execution.PrimaryExecutor)}
		sdd = sdd || ru.ID == "specs-sdd"
		for _, p := range ru.Paths {
			pathRules[p] = addUnique(pathRules[p], ru.ID)
			edge("path:"+p, "rule:"+ru.ID, "matches_rule", "")
		}
		for _, a := range ru.Agents {
			node.Agents = append(node.Agents, gRuleAgent{ID: a.ID, Type: a.Type, Role: orNil(a.Role),
				Autonomy: nonNil(a.Autonomy), Skills: nonNil(a.Skills)})
			if a.Type == "domain" {
				domains[a.ID] = addUnique(domains[a.ID], ru.ID)
				edge("rule:"+ru.ID, "agent:"+a.ID, "consults_domain_agent", "")
			} else {
				edge("rule:"+ru.ID, "agent:"+a.ID, "activates_agent", "")
			}
			for _, s := range a.Skills {
				edge("rule:"+ru.ID, "skill:"+s, "requires_skill", ru.ID)
				edge("agent:"+a.ID, "skill:"+s, "may_invoke_skill", ru.ID)
			}
		}
		n.Rules = append(n.Rules, node)
	}

	allPaths := map[string]bool{}
	for p := range pathRules {
		allPaths[p] = true
	}
	for p := range pathAgents {
		allPaths[p] = true
	}
	for _, p := range sortedKeys(allPaths) {
		n.Paths = append(n.Paths, gPath{Pattern: p, Rules: nonNil(pathRules[p]), Agents: nonNil(pathAgents[p])})
	}
	for _, d := range sortedKeys(domains) {
		n.Domains = append(n.Domains, gDomain{ID: d, Agent: d, Rules: domains[d]})
	}

	specs, bad, err := r.specs()
	if err != nil {
		return nil, err
	}
	if len(bad) > 0 {
		return nil, fmt.Errorf("unreadable specs:\n  %s", strings.Join(bad, "\n  "))
	}
	tests := map[string][]string{}
	for _, rel := range sortedKeys(specs) {
		s := specs[rel]
		if s.ID == "" {
			continue
		}
		node := gSpec{ID: s.ID, Status: orNil(s.Status), Manifest: rel, HarnessAgents: nonNil(s.Harness.Agents),
			Guardrails: nonNil(s.Guardrails), Acceptance: []gAcceptance{}}
		edge("spec:"+s.ID, "harness:"+s.ID, "requires_harness", "")
		if sdd {
			edge("rule:specs-sdd", "spec:"+s.ID, "requires_spec", "")
		}
		for _, a := range s.Harness.Agents {
			edge("harness:"+s.ID, "agent:"+a, "validated_by", "")
		}
		for _, gr := range s.Guardrails {
			declare(gr)
			edge("spec:"+s.ID, "guardrail:"+gr, "blocked_by_guardrail", "")
		}
		for _, ac := range s.Acceptance {
			node.Acceptance = append(node.Acceptance, gAcceptance{ID: ac.ID, Status: orNil(ac.Status),
				CoveredBy: orNil(strings.Join(ac.CoveredBy, ", ")), Evidence: orNil(ac.Evidence)})
			for _, t := range ac.CoveredBy {
				tests[t] = addUnique(tests[t], s.ID+":"+ac.ID)
				edge("spec:"+s.ID, "test:"+t, "verified_by_test", ac.ID)
			}
		}
		n.Specs = append(n.Specs, node)
		n.Harnesses = append(n.Harnesses, gHarness{ID: s.ID, Spec: s.ID, Agents: nonNil(s.Harness.Agents)})
	}
	for _, t := range sortedKeys(tests) {
		n.Tests = append(n.Tests, gTest{ID: t, Covers: tests[t]})
	}

	flows, _ := filepath.Glob(r.path(".github/workflows/*.yml"))
	sort.Strings(flows)
	enforcer := ""
	for _, f := range flows {
		id := filepath.Base(f)
		n.Workflows = append(n.Workflows, gWorkflow{ID: id, Path: r.rel(f), Role: orNil(workflowRoles[id])})
		if enforcer == "" && (id == "spec-harness.yml" || id == "agents-validate.yml") {
			enforcer = id
		}
	}
	for _, id := range sortedKeys(guards) {
		n.Guardrails = append(n.Guardrails, gGuardrail{ID: id, Executable: guards[id]})
		if guards[id] && enforcer != "" {
			edge("guardrail:"+id, "workflow:"+enforcer, "enforced_by_workflow", "")
		}
	}
	n.ReviewGates = []gGate{
		{"ci", "automated", "CI verde obrigatório (ci.yml + agents-gates.yml)"},
		{"qa", "automated", "QA ativado pela rule pr-always"},
		{"bot-review", "bot", "Apontamentos de bots resolvidos (CodeRabbit, CodeQL, ...)"},
		{"pr-steward", "automated", "Aplica ready-for-merge só com gates OK"},
		{"human-review", "human", "Merge humano obrigatório (guardrail no_merge)"},
	}
	for _, id := range []string{"ci", "qa", "bot-review"} {
		edge("gate:"+id, "gate:pr-steward", "requires_human_review", "")
	}
	edge("gate:pr-steward", "gate:human-review", "requires_human_review", "")

	sort.SliceStable(g.Edges, func(i, j int) bool {
		a, b := g.Edges[i], g.Edges[j]
		return a.Type+"|"+a.From+"|"+a.To+"|"+a.Via < b.Type+"|"+b.From+"|"+b.To+"|"+b.Via
	})
	g.Stats = map[string]int{
		"agents": len(n.Agents), "skills": len(n.Skills), "rules": len(n.Rules), "paths": len(n.Paths),
		"domains": len(n.Domains), "specs": len(n.Specs), "harnesses": len(n.Harnesses), "tests": len(n.Tests),
		"guardrails": len(n.Guardrails), "workflows": len(n.Workflows), "review_gates": len(n.ReviewGates),
		"edges": len(g.Edges),
	}
	return g, nil
}

func (r Repo) specs() (map[string]specFile, []string, error) {
	files, err := r.find("docs/specs", ".spec.yaml")
	if err != nil {
		return nil, nil, err
	}
	out := map[string]specFile{}
	var bad []string
	for _, f := range files {
		if path.Base(filepath.ToSlash(f)) == "_template.spec.yaml" {
			continue
		}
		var s specFile
		if err := yamlx.Read(f, &s); err != nil {
			bad = append(bad, fmt.Sprintf("%s: %v", r.rel(f), err))
			continue
		}
		out[r.rel(f)] = s
	}
	return out, bad, nil
}

// JSON renders the graph with empty lists instead of null.
func (g *Graph) JSON() ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(g); err != nil {
		return nil, err
	}
	return regexp.MustCompile(`(?m)^(    "[a-z_]+": )null(,?)$`).ReplaceAll(buf.Bytes(), []byte("${1}[]$2")), nil
}

var notWord = regexp.MustCompile(`[^A-Za-z0-9]`)

// Mermaid renders the readable overview: rules, their agents and the review chain.
func (g *Graph) Mermaid() string {
	var b strings.Builder
	id := func(prefix, s string) string { return prefix + "_" + notWord.ReplaceAllString(s, "_") }
	b.WriteString("flowchart LR\n  %% Gerado por arah export-graph — não editar à mão\n")
	kind := map[string]string{}
	for _, a := range g.Nodes.Agents {
		kind[a.ID] = a.Kind
	}
	ruleIDs, used := map[string]bool{}, map[string]bool{}
	for _, r := range g.Nodes.Rules {
		ruleIDs[r.ID] = true
		for _, a := range r.Agents {
			used[a.ID] = true
		}
	}
	b.WriteString("  subgraph CHOREOGRAPHY[\"Coreografia (paths -> rules)\"]\n")
	for _, r := range sortedKeys(ruleIDs) {
		fmt.Fprintf(&b, "    %s[\"%s\"]\n", id("rule", r), r)
	}
	b.WriteString("  end\n  subgraph OPERATIONAL[\"Agentes operacionais\"]\n")
	for _, a := range sortedKeys(used) {
		if kind[a] != "domain" {
			fmt.Fprintf(&b, "    %s([\"%s\"])\n", id("agent", a), a)
		}
	}
	b.WriteString("  end\n  subgraph DOMAIN[\"Agentes de domínio (consultivos)\"]\n")
	for _, a := range sortedKeys(used) {
		if kind[a] == "domain" {
			fmt.Fprintf(&b, "    %s{{\"%s\"}}\n", id("agent", a), a)
		}
	}
	b.WriteString("  end\n")
	for _, e := range g.Edges {
		from, ok := strings.CutPrefix(e.From, "rule:")
		to, isAgent := strings.CutPrefix(e.To, "agent:")
		if !ok || !isAgent {
			continue
		}
		arrow := "-->"
		if e.Type == "consults_domain_agent" {
			arrow = "-. consulta .->"
		}
		fmt.Fprintf(&b, "  %s %s %s\n", id("rule", from), arrow, id("agent", to))
	}
	b.WriteString("  subgraph REVIEW[\"Pipeline de revisão (termina em humano)\"]\n")
	for _, gt := range g.Nodes.ReviewGates {
		if gt.Kind == "human" {
			fmt.Fprintf(&b, "    %s[[\"%s\"]]\n", id("gate", gt.ID), gt.ID)
		} else {
			fmt.Fprintf(&b, "    %s[\"%s\"]\n", id("gate", gt.ID), gt.ID)
		}
	}
	b.WriteString("  end\n")
	for _, e := range g.Edges {
		if e.Type == "requires_human_review" {
			fmt.Fprintf(&b, "  %s --> %s\n", id("gate", strings.TrimPrefix(e.From, "gate:")), id("gate", strings.TrimPrefix(e.To, "gate:")))
		}
	}
	return b.String()
}

// ExportGraph writes both files. When only generated_at differs, nothing is written.
func (r Repo) ExportGraph() (*Graph, error) {
	g, err := r.Graph()
	if err != nil {
		return nil, err
	}
	var old Graph
	if raw, err := os.ReadFile(r.path(GraphJSON)); err == nil && json.Unmarshal(raw, &old) == nil {
		stamp := g.GeneratedAt
		g.GeneratedAt = old.GeneratedAt
		if same, _ := g.JSON(); !bytes.Equal(same, bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))) {
			g.GeneratedAt = stamp
		}
	}
	raw, err := g.JSON()
	if err != nil {
		return nil, err
	}
	if err := writeFile(r.path(GraphJSON), raw); err != nil {
		return nil, err
	}
	return g, writeFile(r.path(GraphMermaid), []byte(g.Mermaid()))
}
