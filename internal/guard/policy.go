// Package guard decides how much attention a change needs by looking at the change,
// not at what the agent says about it. It is rules only: no model, no network.
package guard

import (
	"fmt"
	"path"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"github.com/sraphaz/arah-harness/internal/yamlx"
)

// Risk of a set of changes, lowest first.
type Risk string

// Risk levels.
const (
	RiskNone      Risk = "none"      // nothing changed
	RiskLow       Risk = "low"       // text and documentation
	RiskCode      Risk = "code"      // anything else
	RiskSensitive Risk = "sensitive" // areas a human listed
	RiskProtected Risk = "protected" // deleted tests, or the rules of the harness itself
)

// Modes of arah.config.yaml, guard.mode.
const (
	ModeEnforce = "enforce"
	ModeObserve = "observe" // record, never interrupt
	ModeOff     = "off"
)

// Area is a sensitive part of the project.
type Area struct {
	ID     string   `yaml:"id"`
	Paths  []string `yaml:"paths"`
	Checks []string `yaml:"checks"` // extra check ids for this area
}

// Policy is the guard section of arah.config.yaml.
type Policy struct {
	Mode        string   `yaml:"mode"`
	MaxAttempts int      `yaml:"max_attempts"`
	LowRisk     []string `yaml:"low_risk"`
	Tests       []string `yaml:"tests"`
	Sensitive   []Area   `yaml:"sensitive"`
}

// Paths of the harness itself.
const (
	ConfigFile   = "arah.config.yaml"
	ClaudeFile   = ".claude/settings.json"
	ClaudeLocal  = ".claude/settings.local.json"
	WorkflowFile = ".github/workflows/arah-guard.yml"
)

// RuleFiles are compared with their content at the start of the session.
var RuleFiles = []string{ConfigFile, ClaudeFile, ClaudeLocal, WorkflowFile}

func defaults() Policy {
	area := func(id string, words ...string) Area {
		a := Area{ID: id}
		for _, w := range words {
			a.Paths = append(a.Paths, "**/*"+w+"*", "**/*"+w+"*/**")
		}
		return a
	}
	deploy := area("deploy", "dockerfile", "terraform")
	deploy.Paths = append(deploy.Paths, ".github/workflows/**", "**/*.tf")
	secrets := area("secrets", "secret", "credential")
	secrets.Paths = append(secrets.Paths, "**/.env", "**/.env.*")
	auth := area("auth", "login", "password", "senha", "oauth")
	auth.Paths = append(auth.Paths, "**/auth/**", "**/auth.*", "**/authentication/**", "**/authorization/**")
	return Policy{
		Mode: ModeEnforce, MaxAttempts: 2,
		LowRisk: []string{"**/*.md", "**/*.mdx", "**/*.txt", "**/*.rst", "**/LICENSE", "**/*.png", "**/*.jpg", "**/*.svg", "**/*.gif"},
		Tests: []string{"**/*_test.*", "**/test_*.py", "**/*.test.*", "**/*.spec.ts", "**/*.spec.tsx", "**/*.spec.js", "**/*.spec.jsx",
			"**/*Tests.cs", "**/*Test.cs", "**/*Test.java", "**/*Tests.java", "**/*Test.kt", "**/*_spec.rb", "**/__tests__/**", "tests/**", "test/**"},
		Sensitive: []Area{
			area("payments", "payment", "pagamento", "billing", "cobranca", "checkout", "invoice"),
			auth,
			area("database", "migration"),
			secrets, deploy,
		},
	}
}

// ParsePolicy reads the guard section. Fields that are absent keep their defaults;
// an empty list turns that group off.
func ParsePolicy(config []byte) (Policy, error) {
	p := defaults()
	var f struct {
		Guard struct {
			Mode        string    `yaml:"mode"`
			MaxAttempts *int      `yaml:"max_attempts"`
			LowRisk     *[]string `yaml:"low_risk"`
			Tests       *[]string `yaml:"tests"`
			Sensitive   *[]Area   `yaml:"sensitive"`
		} `yaml:"guard"`
	}
	if err := yamlx.Unmarshal(config, &f); err != nil {
		return p, fmt.Errorf("%s: %w", ConfigFile, err)
	}
	g := f.Guard
	if g.Mode != "" {
		p.Mode = g.Mode
	}
	if p.Mode != ModeEnforce && p.Mode != ModeObserve && p.Mode != ModeOff {
		return p, fmt.Errorf("%s: guard.mode must be enforce, observe or off", ConfigFile)
	}
	if g.MaxAttempts != nil {
		if p.MaxAttempts = *g.MaxAttempts; p.MaxAttempts < 0 || p.MaxAttempts > 5 {
			return p, fmt.Errorf("%s: guard.max_attempts must be between 0 and 5", ConfigFile)
		}
	}
	if g.LowRisk != nil {
		p.LowRisk = *g.LowRisk
	}
	if g.Tests != nil {
		p.Tests = *g.Tests
	}
	if g.Sensitive != nil {
		p.Sensitive = *g.Sensitive
	}
	return p, nil
}

// glob: '**/' is any depth, '**' anything, '*' anything but '/'. Case-insensitive.
func glob(pattern string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("(?i)^")
	for i := 0; i < len(pattern); i++ {
		switch {
		case strings.HasPrefix(pattern[i:], "**/"):
			b.WriteString("(?:.*/)?")
			i += 2
		case strings.HasPrefix(pattern[i:], "**"):
			b.WriteString(".*")
			i++
		case pattern[i] == '*':
			b.WriteString("[^/]*")
		default:
			b.WriteString(regexp.QuoteMeta(pattern[i : i+1]))
		}
	}
	return regexp.MustCompile(b.String() + "$")
}

func matches(file string, patterns []string) bool {
	for _, p := range patterns {
		if glob(strings.TrimPrefix(p, "./")).MatchString(file) {
			return true
		}
	}
	return false
}

// Change is one file. Deleted means it existed before and does not exist now.
type Change struct {
	Path    string
	Deleted bool
}

// Rules maps a rule file to its content; a missing key means the file is absent.
type Rules map[string]string

// Assessment explains the risk of a set of changes.
type Assessment struct {
	Risk         Risk     `json:"risk"`
	Files        []string `json:"files"`
	Areas        []string `json:"areas,omitempty"`
	DeletedTests []string `json:"deleted_tests,omitempty"`
	RuleChanges  []string `json:"rule_changes,omitempty"`
	Checks       []string `json:"checks,omitempty"` // extra ids asked by the areas
}

// Assess classifies changes. before and after hold the rule files.
func (p Policy) Assess(changes []Change, before, after Rules) Assessment {
	a := Assessment{Risk: RiskNone}
	raise := func(r Risk) {
		order := map[Risk]int{RiskNone: 0, RiskLow: 1, RiskCode: 2, RiskSensitive: 3, RiskProtected: 4}
		if order[r] > order[a.Risk] {
			a.Risk = r
		}
	}
	present := map[string]bool{}
	for _, c := range changes {
		if !c.Deleted {
			present[path.Base(c.Path)] = true
		}
	}
	areas, checks := map[string]bool{}, map[string]bool{}
	for _, c := range changes {
		a.Files = append(a.Files, c.Path)
		low := matches(c.Path, p.LowRisk)
		if low {
			raise(RiskLow)
		} else {
			raise(RiskCode)
		}
		// A moved test still exists under the same name somewhere else.
		if c.Deleted && !low && matches(c.Path, p.Tests) && !present[path.Base(c.Path)] {
			a.DeletedTests = append(a.DeletedTests, c.Path)
			raise(RiskProtected)
		}
		if low {
			continue // documentation about payments is still documentation
		}
		for _, ar := range p.Sensitive {
			if matches(c.Path, ar.Paths) {
				areas[ar.ID] = true
				for _, id := range ar.Checks {
					checks[id] = true
				}
				raise(RiskSensitive)
			}
		}
	}
	if a.RuleChanges = ruleChanges(before, after); len(a.RuleChanges) > 0 {
		raise(RiskProtected)
	}
	sort.Strings(a.Files)
	sort.Strings(a.DeletedTests)
	a.Areas, a.Checks = keys(areas), keys(checks)
	return a
}

func keys(m map[string]bool) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func ruleChanges(before, after Rules) []string {
	var out []string
	if old, had := before[ConfigFile]; had {
		for _, s := range []string{"verification", "guard", "tests"} {
			if !reflect.DeepEqual(section(old, s), section(after[ConfigFile], s)) {
				out = append(out, ConfigFile+": "+s)
			}
		}
	} else if added := after[ConfigFile]; strings.TrimSpace(added) != "" {
		for _, s := range []string{"verification", "guard", "tests"} {
			if section(added, s) != nil {
				out = append(out, ConfigFile+": "+s)
			}
		}
	}
	if old, had := before[WorkflowFile]; had && normal(old) != normal(after[WorkflowFile]) {
		out = append(out, WorkflowFile)
	} else if !had && normal(after[WorkflowFile]) != "" {
		out = append(out, WorkflowFile)
	}
	if strings.Contains(before[ClaudeFile], `"arah hook"`) &&
		strings.Count(after[ClaudeFile], `"arah hook"`) < strings.Count(before[ClaudeFile], `"arah hook"`) {
		out = append(out, ClaudeFile+": arah hooks removed")
	}
	for _, f := range []string{ClaudeFile, ClaudeLocal} {
		if disables(after[f]) && !disables(before[f]) {
			out = append(out, f+": disableAllHooks")
		}
	}
	return out
}

func normal(s string) string { return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n")) }

func disables(settings string) bool {
	var m struct {
		Disable bool `yaml:"disableAllHooks"` // JSON is valid YAML
	}
	return yamlx.Unmarshal([]byte(settings), &m) == nil && m.Disable
}

// section returns a decoded top-level key; unreadable text differs from readable text.
func section(config, key string) any {
	m := map[string]any{}
	if err := yamlx.Unmarshal([]byte(config), &m); err != nil {
		return err.Error()
	}
	return m[key]
}
