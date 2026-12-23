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
	started := time.Time{}
	if len(c.History) > 0 {
		started = historyTime(c.History[0])
	}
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
			if n := len(o.History); bucket == "active" || (n > 0 && historyTime(o.History[n-1]).After(started)) {
				out = append(out, o)
			}
		}
	}
	return out, nil
}

func historyTime(h HistoryEntry) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, h.At)
	return t
}

func coveredBy(file string, tasks []*Contract) bool {
	for _, t := range tasks {
		if len(t.Scope.AllowedPaths) > 0 && PathInScope(file, t.Scope.AllowedPaths, t.Scope.ForbiddenPaths) {
			return true
		}
	}
	return false
}
