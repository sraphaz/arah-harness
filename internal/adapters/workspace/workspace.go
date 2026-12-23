// Package workspace implements core.Verifier and core.Workspace on a local repository.
//
// Checks come from arah.config.yaml and run without a shell:
//
//	verification:
//	  required: [test]        # every execution task must pass these
//	  timeout_seconds: 600
//	  checks:
//	    - id: test
//	      command: ["go", "test", "./..."]
package workspace

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/sraphaz/arah-harness/internal/yamlx"

	"github.com/sraphaz/arah-harness/internal/core"
)

const (
	defaultTimeout = 10 * time.Minute
	tailBytes      = 2000
	// exitNotStarted is recorded when the command could not start or timed out.
	exitNotStarted = 127
	exitTimeout    = 124
)

// Repo runs declared checks and inspects files under Root.
type Repo struct {
	Root string
	// config replaces arah.config.yaml when set.
	config []byte
	// deadline limits all checks together; zero means only the limit of each check.
	deadline time.Time
}

// WithConfig returns a copy that reads its checks from config instead of the working
// tree, so work under review cannot change the rules that judge it.
func (r *Repo) WithConfig(config []byte) *Repo {
	if config == nil {
		config = []byte{}
	}
	return &Repo{Root: r.Root, config: config}
}

// New returns a workspace adapter rooted at root.
func New(root string) *Repo { return &Repo{Root: root} }

type check struct {
	ID      string   `yaml:"id"`
	Command []string `yaml:"command"`
}

type config struct {
	Verification struct {
		Required       []string `yaml:"required"`
		TimeoutSeconds int      `yaml:"timeout_seconds"`
		ScopeCheck     string   `yaml:"scope_check"` // enforce (default), warn, off
		Checks         []check  `yaml:"checks"`
	} `yaml:"verification"`
}

func configError(msg string) error {
	return &core.DomainError{Code: "CONFIG.INVALID", Message: "arah.config.yaml: " + msg,
		Remediation: []string{"See docs/EXECUTION_CONTROL.md (verification)"}}
}

func (r *Repo) load() (*config, map[string]check, error) {
	var cfg config
	raw, err := r.config, error(nil)
	if raw == nil {
		raw, err = os.ReadFile(filepath.Join(r.Root, "arah.config.yaml"))
	}
	if errors.Is(err, os.ErrNotExist) {
		return &cfg, nil, nil
	}
	if err != nil {
		return nil, nil, configError(err.Error())
	}
	if err := yamlx.Unmarshal(raw, &cfg); err != nil {
		return nil, nil, configError(err.Error())
	}
	byID := map[string]check{}
	for _, c := range cfg.Verification.Checks {
		if c.ID == "" || len(c.Command) == 0 || c.Command[0] == "" {
			return nil, nil, configError("every verification check needs an id and a command list")
		}
		if _, dup := byID[c.ID]; dup {
			return nil, nil, configError("duplicate verification check " + c.ID)
		}
		byID[c.ID] = c
	}
	return &cfg, byID, nil
}

// Required implements core.Verifier.
func (r *Repo) Required() ([]string, error) {
	cfg, _, err := r.load()
	if err != nil {
		return nil, err
	}
	return cfg.Verification.Required, nil
}

// Validate implements core.Verifier.
func (r *Repo) Validate(ids []string) error {
	_, byID, err := r.load()
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, ok := byID[id]; !ok {
			return &core.DomainError{
				Code:        "EXECUTION.UNKNOWN_CHECK",
				Message:     fmt.Sprintf("verification check %q is not declared in arah.config.yaml", id),
				Details:     map[string]any{"check": id},
				Remediation: []string{"A human declares it under verification.checks"},
			}
		}
	}
	return nil
}

// Run implements core.Verifier.
func (r *Repo) Run(ids []string) ([]core.Receipt, error) {
	if err := r.Validate(ids); err != nil {
		return nil, err
	}
	cfg, byID, err := r.load()
	if err != nil {
		return nil, err
	}
	timeout := defaultTimeout
	if s := cfg.Verification.TimeoutSeconds; s > 0 {
		timeout = time.Duration(s) * time.Second
	}
	head := r.git("rev-parse", "HEAD")
	dirty := r.git("status", "--porcelain") != ""
	var out []core.Receipt
	for _, id := range ids {
		limit := timeout
		if !r.deadline.IsZero() {
			limit = max(0, min(timeout, time.Until(r.deadline).Round(time.Millisecond)))
		}
		rec := r.exec(byID[id], limit)
		rec.GitHead, rec.GitDirty = head, dirty
		out = append(out, rec)
		if !rec.Passed() {
			break
		}
	}
	return out, nil
}

func (r *Repo) exec(c check, timeout time.Duration) core.Receipt {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var buf bytes.Buffer
	cmd := exec.CommandContext(ctx, c.Command[0], c.Command[1:]...)
	cmd.Dir = r.Root
	// Output goes to the buffer only: stdout belongs to the MCP transport.
	cmd.Stdout, cmd.Stderr = &buf, &buf
	cmd.WaitDelay = 5 * time.Second // do not hang on orphaned grandchildren
	killTree(cmd)
	start := time.Now()
	err := cmd.Run()

	code := 0
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		code = exitTimeout
		fmt.Fprintf(&buf, "\narah: timed out after %s", timeout)
	case errors.As(err, &exit):
		code = exit.ExitCode()
		if code == 0 {
			code = 1
		}
	case errors.Is(err, exec.ErrWaitDelay):
		// The check exited with 0; a background child kept the output open.
	case err != nil:
		code = exitNotStarted
		fmt.Fprintf(&buf, "arah: %v", err)
	}
	sum := sha256.Sum256(buf.Bytes())
	tail := buf.Bytes()
	if len(tail) > tailBytes {
		tail = tail[len(tail)-tailBytes:]
	}
	return core.Receipt{
		ID:           c.ID,
		Command:      strings.Join(c.Command, " "),
		ExitCode:     code,
		OutputSHA256: hex.EncodeToString(sum[:]),
		DurationMS:   time.Since(start).Milliseconds(),
		StartedAt:    start.UTC().Format(time.RFC3339),
		OutputTail:   strings.ToValidUTF8(string(tail), "?"),
	}
}

// WithDeadline returns a copy whose checks must all finish before t.
func (r *Repo) WithDeadline(t time.Time) *Repo {
	c := *r
	c.deadline = t
	return &c
}

// PathKnown implements core.Workspace.
func (r *Repo) PathKnown(rel string) bool {
	if !filepath.IsLocal(filepath.FromSlash(rel)) {
		return false
	}
	if _, err := os.Stat(filepath.Join(r.Root, filepath.FromSlash(rel))); err == nil {
		return true
	}
	// Deleted files are legitimate evidence when git knew them.
	return r.git("log", "-1", "--format=%H", "--", rel) != ""
}

func (r *Repo) git(args ...string) string {
	cmd := exec.Command("git", args...)
	cmd.Dir = r.Root
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
