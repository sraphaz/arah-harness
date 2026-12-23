package core

import (
	"fmt"
	"strings"
	"time"
)

// Baseline is the state of the working tree when a task started. It lets Complete
// see what really changed, instead of trusting the files the agent names.
type Baseline struct {
	GitHead string `yaml:"git_head" json:"git_head"`
	// Dirty maps files that already had uncommitted changes to their content hash.
	Dirty map[string]string `yaml:"dirty,omitempty" json:"dirty,omitempty"`
	// Files captures the content hash of every visible repo file at task start.
	Files map[string]string `yaml:"files,omitempty" json:"files,omitempty"`
	// BranchPatches identifies first-parent commits that were already on the branch.
	BranchPatches []string `yaml:"branch_patches,omitempty" json:"branch_patches,omitempty"`
}

// Scope check modes (arah.config.yaml, verification.scope_check).
const (
	ScopeEnforce = "enforce"
	ScopeWarn    = "warn"
	ScopeOff     = "off"
)

// ChangeTracker reports changes in the repository. Optional.
type ChangeTracker interface {
	// Baseline returns nil when changes cannot be tracked (no git repository).
	Baseline() (*Baseline, error)
	// ChangedSince lists files changed after b, committed or not.
	ChangedSince(b *Baseline) ([]string, error)
	// ScopeMode returns enforce, warn or off.
	ScopeMode() (string, error)
}

// checkChanges compares the real changes with the scope and returns them split.
func (s *TaskService) checkChanges(c *Contract) (inside, outside []string, err error) {
	if s.Changes == nil || c.Baseline == nil || c.IntentType != IntentExecution {
		return nil, nil, nil
	}
	mode, err := s.Changes.ScopeMode()
	if err != nil {
		return nil, nil, err
	}
	if mode == ScopeOff {
		return nil, nil, nil
	}
	changed, err := s.Changes.ChangedSince(c.Baseline)
	if err != nil {
		return nil, nil, errf("EXECUTION.CHANGES_UNKNOWN", "could not list the changes since the task started: "+err.Error(),
			map[string]any{"task_id": c.TaskID})
	}
	var others []*Contract
	for _, f := range changed {
		if PathInScope(f, c.Scope.AllowedPaths, c.Scope.ForbiddenPaths) {
			inside = append(inside, f)
			continue
		}
		if others == nil {
			if others, err = s.overlapping(c); err != nil {
				return nil, nil, err
			}
		}
		if !coveredBy(f, others) {
			outside = append(outside, f)
		}
	}
	if len(outside) > 0 && mode == ScopeEnforce {
		shown := outside
		more := ""
		if len(shown) > 10 {
			shown, more = shown[:10], fmt.Sprintf(" and %d more", len(outside)-10)
		}
		return nil, nil, errf("EXECUTION.CHANGES_OUT_OF_SCOPE",
			"files outside allowed_paths changed during the task: "+strings.Join(shown, ", ")+more,
			map[string]any{"task_id": c.TaskID, "paths": outside, "allowed_paths": c.Scope.AllowedPaths},
			"Undo those changes if they are yours, and add build output to .gitignore",
			"If the task needs them, block it and ask a human to widen the scope")
	}
	return inside, outside, nil
}

// overlapping returns other tasks that ran at the same time: in a shared working
// tree their files are not this task's violation.
func (s *TaskService) overlapping(c *Contract) ([]*Contract, error) {
	started := ""
	if len(c.History) > 0 {
		started = c.History[0].At
	}
	startedAt, startedOK := parseHistoryAt(started)
	out := []*Contract{}
	for _, bucket := range []string{"active", "completed", "blocked"} {
		list, err := s.Store.List(bucket)
		if err != nil {
			return nil, wrapStore(err)
		}
		for _, o := range list {
			if o.TaskID == c.TaskID {
				continue
			}
			if bucket == "active" {
				out = append(out, o)
				continue
			}
			if n := len(o.History); n > 0 && endedAfter(o.History[n-1].At, started, startedAt, startedOK) {
				out = append(out, o)
			}
		}
	}
	return out, nil
}

func parseHistoryAt(raw string) (time.Time, bool) {
	if raw == "" {
		return time.Time{}, false
	}
	at, err := time.Parse(time.RFC3339Nano, raw)
	return at, err == nil
}

func endedAfter(ended, started string, startedAt time.Time, startedOK bool) bool {
	endedAt, endedOK := parseHistoryAt(ended)
	if startedOK && endedOK {
		return endedAt.After(startedAt)
	}
	return ended > started
}

func coveredBy(file string, tasks []*Contract) bool {
	for _, t := range tasks {
		if len(t.Scope.AllowedPaths) > 0 && PathInScope(file, t.Scope.AllowedPaths, t.Scope.ForbiddenPaths) {
			return true
		}
	}
	return false
}
