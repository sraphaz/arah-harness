package core

import (
	"path"
	"regexp"
	"strings"
)

// Receipt proves that a declared check was executed by arah-core itself.
// It is never accepted from an agent: only Verifier implementations create it.
type Receipt struct {
	ID           string `yaml:"id" json:"id"`
	Command      string `yaml:"command" json:"command"`
	ExitCode     int    `yaml:"exit_code" json:"exit_code"`
	OutputSHA256 string `yaml:"output_sha256" json:"output_sha256"`
	DurationMS   int64  `yaml:"duration_ms" json:"duration_ms"`
	StartedAt    string `yaml:"started_at" json:"started_at"`
	GitHead      string `yaml:"git_head,omitempty" json:"git_head,omitempty"`
	GitDirty     bool   `yaml:"git_dirty" json:"git_dirty"`

	// OutputTail helps the caller fix a failure. It is never persisted.
	OutputTail string `yaml:"-" json:"-"`
}

// Passed reports whether the check exited with status 0.
func (r Receipt) Passed() bool { return r.ExitCode == 0 }

// Verifier runs the checks a human declared in arah.config.yaml (verification.checks).
// Agents refer to checks by id; they never supply the command line.
type Verifier interface {
	// Required lists check ids that every execution task must pass.
	Required() ([]string, error)
	// Validate fails when an id is not declared.
	Validate(ids []string) error
	// Run executes the checks in order and stops at the first failure.
	Run(ids []string) ([]Receipt, error)
}

// Workspace answers questions about files in the repository.
type Workspace interface {
	// PathKnown is true when a path exists or existed in git history (deletions).
	PathKnown(rel string) bool
}

// Evidence levels reported to humans and agents.
const (
	EvidenceNone     = "none"
	EvidenceDeclared = "declared" // stated by the agent; paths and scope checked
	EvidenceVerified = "verified" // at least one receipt, and all receipts passed
)

// EvidenceLevel tells how much the completion of a task can be trusted.
func (c *Contract) EvidenceLevel() string {
	if len(c.Receipts) > 0 {
		for _, r := range c.Receipts {
			if !r.Passed() {
				return EvidenceDeclared
			}
		}
		return EvidenceVerified
	}
	if len(filterNonEmpty(c.Execution.CompletionEvidence)) > 0 {
		return EvidenceDeclared
	}
	return EvidenceNone
}

// Keep the extension list in sync with $EcpPathPattern in scripts/agents/execution-lib.ps1.
var evidencePathRe = regexp.MustCompile(`[\w./\\-]*[\w-]\.(?:tsx|ts|jsx|json|js|mjs|cjs|go|mod|sum|ps1|psm1|py|rb|rs|java|kt|csproj|cs|fs|php|swift|dart|cpp|cc|hpp|c|h|sh|sql|html|scss|css|vue|svelte|yaml|yml|mdx|mdc|md|toml|xml|proto|tf|gradle|sln|svg|png|txt|lock)\b|(?:[\w./\\-]*[/\\])?(?:Dockerfile|Containerfile|Makefile|Justfile|Jenkinsfile|Procfile|Gemfile|Rakefile|LICENSE|CODEOWNERS)\b|(?:[\w./\\-]*[/\\])?\.[a-z][\w-]*(?:ignore|attributes|config|rc)\b`)

var urlRe = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://\S+`)

// EvidencePaths extracts repository-looking file paths from free-form evidence.
func EvidencePaths(evidence []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, e := range evidence {
		for _, m := range evidencePathRe.FindAllString(urlRe.ReplaceAllString(e, " "), -1) {
			p := path.Clean(strings.ReplaceAll(m, "\\", "/"))
			if !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	return out
}

// PathInScope applies allowed/forbidden globs. Everything before the first '*'
// is a prefix; a pattern without '*' matches the exact file or directory.
// Same rule as Test-EcpPathInScope in execution-lib.ps1.
func PathInScope(file string, allowed, forbidden []string) bool {
	file = path.Clean(strings.ReplaceAll(file, "\\", "/"))
	if file == ".." || strings.HasPrefix(file, "../") || strings.HasPrefix(file, "/") {
		return false
	}
	for _, p := range forbidden {
		if p != "" && scopeMatch(file, p) {
			return false
		}
	}
	if len(allowed) == 0 {
		return true
	}
	for _, p := range allowed {
		if scopeMatch(file, p) {
			return true
		}
	}
	return false
}

func scopeMatch(file, pattern string) bool {
	file = strings.ToLower(file)
	pattern = strings.ToLower(strings.ReplaceAll(pattern, "\\", "/"))
	if i := strings.Index(pattern, "*"); i >= 0 {
		return strings.HasPrefix(file, pattern[:i])
	}
	pattern = strings.TrimSuffix(pattern, "/")
	return file == pattern || strings.HasPrefix(file, pattern+"/")
}

func validScope(p string) bool {
	p = strings.ReplaceAll(p, "\\", "/")
	if strings.HasPrefix(p, "/") || strings.Contains(p, ":") {
		return false
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return false
		}
	}
	return true
}

// checkEvidence validates claims without running anything: concreteness, scope, existence.
// checksPending is true when receipts will be produced, so prose without paths is enough.
func (c *Contract) checkEvidence(evidence []string, ws Workspace, checksPending bool) error {
	if len(filterNonEmpty(evidence)) == 0 {
		return errf("EXECUTION.COMPLETION_EVIDENCE_REQUIRED",
			"A tarefa não pode ser concluída sem evidência.",
			map[string]any{"task_id": c.TaskID},
			"Informe arquivos alterados",
			"Registre os testes executados")
	}
	if !checksPending && !c.HasConcreteEvidence(evidence) {
		return errf("EXECUTION.COMPLETION_EVIDENCE_REQUIRED",
			"evidence is not concrete enough for intent_type=execution",
			map[string]any{"task_id": c.TaskID},
			"Name the files you changed (e.g. internal/core/x.go)",
			"Or attach a declared check: arah task create -verify <id>")
	}
	if c.IntentType != IntentExecution {
		return nil
	}
	var outside, unknown, prose []string
	real := 0
	for _, p := range EvidencePaths(evidence) {
		if ws != nil && !strings.Contains(p, "/") && !ws.PathKnown(p) {
			prose = append(prose, p) // "node.js" in a sentence looks like a file name
			continue
		}
		real++
		if !PathInScope(p, c.Scope.AllowedPaths, c.Scope.ForbiddenPaths) {
			outside = append(outside, p)
		} else if ws != nil && !ws.PathKnown(p) {
			unknown = append(unknown, p)
		}
	}
	if real == 0 && !checksPending {
		unknown = prose
	}
	if len(outside) > 0 {
		return errf("EXECUTION.PATH_OUT_OF_SCOPE",
			"evidence names files outside allowed_paths: "+strings.Join(outside, ", "),
			map[string]any{"task_id": c.TaskID, "paths": outside, "allowed_paths": c.Scope.AllowedPaths},
			"Create the task with the right area or explicit paths (-paths \"src/**\")",
			"Or block the task and ask a human to widen the scope")
	}
	if len(unknown) > 0 {
		return errf("EXECUTION.EVIDENCE_PATH_NOT_FOUND",
			"evidence names files that do not exist in this repository: "+strings.Join(unknown, ", "),
			map[string]any{"task_id": c.TaskID, "paths": unknown},
			"Use paths relative to the repository root")
	}
	return nil
}

func unionStrings(a, b []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range append(append([]string{}, a...), b...) {
		s = strings.TrimSpace(s)
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
