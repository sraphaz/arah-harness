// Package harness reads the manifests of a repository (.agents, .skills, specs,
// arah.config.yaml) and implements the commands that used to need PowerShell:
// validation, domain sync, the Agent Graph, skills and gates.
package harness

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/sraphaz/arah-harness/internal/yamlx"
)

// Repo is a repository with the harness installed.
type Repo struct{ Root string }

func (r Repo) path(rel string) string { return filepath.Join(r.Root, filepath.FromSlash(rel)) }

func (r Repo) rel(p string) string {
	if out, err := filepath.Rel(r.Root, p); err == nil {
		return filepath.ToSlash(out)
	}
	return filepath.ToSlash(p)
}

func (r Repo) exists(rel string) bool {
	_, err := os.Stat(r.path(rel))
	return err == nil
}

// KV is one entry of an ordered mapping.
type KV struct{ Key, Value string }

type orderedMap []KV

func (m *orderedMap) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if v := n.Content[i+1]; v.Kind == yaml.ScalarNode {
			*m = append(*m, KV{n.Content[i].Value, v.Value})
		}
	}
	return nil
}

type agentFile struct {
	ID            string     `yaml:"id"`
	Name          string     `yaml:"name"`
	Type          string     `yaml:"type"`
	Checklist     string     `yaml:"checklist"`
	Skills        []string   `yaml:"skills"`
	Guardrails    orderedMap `yaml:"guardrails"`
	ExecutionRole *struct {
		Route   bool `yaml:"can_route"`
		Execute bool `yaml:"can_execute"`
		Consult bool `yaml:"can_consult"`
		Review  bool `yaml:"can_review"`
	} `yaml:"execution_role"`
	Scope struct {
		Paths []string `yaml:"paths"`
	} `yaml:"scope"`
	Consults struct {
		Domain      []string `yaml:"domain"`
		Specialists []string `yaml:"specialists"`
	} `yaml:"consults"`

	rel string
}

func (a agentFile) maxAutonomy() string {
	for _, g := range a.Guardrails {
		if g.Key == "max_autonomy" {
			return g.Value
		}
	}
	return ""
}

func (r Repo) find(dir, suffix string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(r.path(dir), func(p string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(d.Name(), suffix) {
			out = append(out, p)
		}
		return nil
	})
	sort.Strings(out)
	return out, err
}

// agents returns every readable manifest plus one problem per unreadable file.
func (r Repo) agents() (list []agentFile, problems []string, err error) {
	files, err := r.find(".agents", ".agent.yaml")
	if err != nil {
		return nil, nil, err
	}
	for _, f := range files {
		var a agentFile
		if err := yamlx.Read(f, &a); err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", r.rel(f), err))
			continue
		}
		a.rel = r.rel(f)
		list = append(list, a)
	}
	return list, problems, nil
}

// Skill is a .skills/*.skill.yaml manifest.
type Skill struct {
	ID          string `yaml:"id" json:"id"`
	Description string `yaml:"description" json:"description"`
	Run         struct {
		Script     string   `yaml:"script"`
		Command    []string `yaml:"command"`
		FromConfig string   `yaml:"from_config"`
		Consult    string   `yaml:"consult"`
	} `yaml:"run" json:"-"`

	rel string
}

func (r Repo) skills() (list []Skill, problems []string, err error) {
	files, err := r.find(".skills", ".skill.yaml")
	if err != nil {
		return nil, nil, err
	}
	for _, f := range files {
		var s Skill
		if err := yamlx.Read(f, &s); err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", r.rel(f), err))
			continue
		}
		s.Description = strings.TrimSpace(s.Description)
		s.rel = r.rel(f)
		list = append(list, s)
	}
	return list, problems, nil
}

type choreoAgent struct {
	ID       string   `yaml:"id"`
	Type     string   `yaml:"type"`
	Role     string   `yaml:"role"`
	Autonomy []string `yaml:"autonomy"`
	Skills   []string `yaml:"skills"`
}

type choreoRule struct {
	ID        string        `yaml:"id"`
	When      string        `yaml:"when"`
	Paths     []string      `yaml:"paths"`
	Agents    []choreoAgent `yaml:"agents"`
	Execution struct {
		PrimaryExecutor string `yaml:"primary_executor"`
	} `yaml:"execution"`
}

type choreography struct {
	Rules        []choreoRule `yaml:"rules"`
	CoActivation []struct {
		Primary string   `yaml:"primary"`
		With    []string `yaml:"with"`
	} `yaml:"co_activation"`
}

// rules merges the kernel choreography with local overlays, in file name order.
func (r Repo) rules() ([]choreoRule, error) {
	files, err := filepath.Glob(r.path(".agents/choreography*.yaml"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	var out []choreoRule
	for _, f := range files {
		var c choreography
		if err := yamlx.Read(f, &c); err != nil {
			return nil, fmt.Errorf("%s: %w", r.rel(f), err)
		}
		for i := range c.Rules {
			for j := range c.Rules[i].Agents {
				if c.Rules[i].Agents[j].Type == "" {
					c.Rules[i].Agents[j].Type = "operational"
				}
			}
		}
		out = append(out, c.Rules...)
	}
	return out, nil
}

type configItem struct {
	ID          string   `yaml:"id"`
	Name        string   `yaml:"name"`
	Description string   `yaml:"description"`
	Stack       string   `yaml:"stack"`
	Paths       []string `yaml:"paths"`
	Enrich      string   `yaml:"enrich"`
	Validate    string   `yaml:"validate"`
	References  []string `yaml:"references"`
}

type projectConfig struct {
	Tests       map[string]string `yaml:"tests"`
	Domains     []configItem      `yaml:"domains"`
	Specialists []configItem      `yaml:"specialists"`
	Runtime     struct {
		Path         string `yaml:"path"`
		Choreography string `yaml:"choreography"`
		Autonomy     string `yaml:"autonomy"`
	} `yaml:"runtime"`
}

func (r Repo) config() (projectConfig, error) {
	var c projectConfig
	err := yamlx.Read(r.path("arah.config.yaml"), &c)
	if errors.Is(err, fs.ErrNotExist) {
		return c, fmt.Errorf("arah.config.yaml not found; run `arah install`")
	}
	if err != nil {
		return c, fmt.Errorf("arah.config.yaml: %w", err)
	}
	return c, nil
}
