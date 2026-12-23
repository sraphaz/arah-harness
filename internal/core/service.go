package core

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/sraphaz/arah-harness/internal/envelope"
)

// TaskService is the application use-case layer over StateStore + choreography.
// CLI and MCP must call the same methods so decisions stay identical.
type TaskService struct {
	Store         StateStore
	Events        EventStore // optional; timeline when set
	Router        ChoreographyResolver
	Briefings     BriefingWriter     // optional; writes BRIEFING.md on create
	Consultations ConsultationWriter // optional; structured consultant opinions
	Verifier      Verifier           // optional; runs human-declared checks on Complete
	Workspace     Workspace          // optional; confirms that evidence paths exist
	Changes       ChangeTracker      // optional; compares real changes with the scope

	consultMu sync.Mutex // serializes consultation check+reserve within a process
}

// MutateOptions controls plan → validate → apply behaviour (H-14).
type MutateOptions struct {
	// DryRun plans and validates without persisting state or emitting events.
	DryRun bool
	// Verify lists declared check ids the task must pass (Create only).
	Verify []string
	// AllowedPaths replaces the scope that the area implies (Create only).
	AllowedPaths []string
}

func newEventID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("ev-%d-%s", time.Now().UnixNano(), hex.EncodeToString(b[:]))
}

func (s *TaskService) emit(taskID, kind string, payload map[string]any) error {
	return s.emitCorrelated(&Contract{TaskID: taskID}, kind, payload)
}

func (s *TaskService) emitCorrelated(c *Contract, kind string, payload map[string]any) error {
	return s.emitCorrelatedAs(c, c.PrimaryExecutor, kind, payload)
}

func (s *TaskService) emitCorrelatedAs(c *Contract, agentID, kind string, payload map[string]any) error {
	if s.Events == nil {
		return nil
	}
	if agentID == "" {
		agentID = c.PrimaryExecutor
	}
	ev := Event{
		ID:            newEventID(),
		TaskID:        c.TaskID,
		Kind:          kind,
		At:            time.Now().UTC().Format(time.RFC3339Nano),
		TraceID:       envelope.NewTraceID(),
		Payload:       payload,
		RunID:         runIDFor(c),
		CorrelationID: c.TaskID,
		AgentID:       agentID,
	}
	return s.Events.Append(ev)
}

func runIDFor(c *Contract) string {
	if c == nil || c.TaskID == "" {
		return ""
	}
	// Stable run id derived from task id (one run per execution contract in 0.5).
	return "run-" + strings.TrimPrefix(c.TaskID, "task-")
}

func (s *TaskService) mutationEvent(taskID, kind, fingerprint string, payload map[string]any) Event {
	return Event{
		ID:            mutationEventID(taskID, kind, fingerprint),
		TaskID:        taskID,
		Kind:          kind,
		At:            time.Now().UTC().Format(time.RFC3339Nano),
		TraceID:       envelope.NewTraceID(),
		Payload:       payload,
		RunID:         "run-" + strings.TrimPrefix(taskID, "task-"),
		CorrelationID: taskID,
	}
}

// persistTerminal saves the contract and appends the mutation event. When Store
// implements TerminalApplier and is the same object as Events, both happen in
// one adapter transaction.
func (s *TaskService) persistTerminal(c *Contract, ev Event) (string, error) {
	if at, ok := s.Store.(TerminalApplier); ok && s.Events != nil && sameConcrete(s.Store, s.Events) {
		path, err := at.ApplyTerminal(c, ev)
		if err != nil {
			return "", wrapStore(err)
		}
		return path, nil
	}
	path, err := s.Store.Save(c)
	if err != nil {
		return "", wrapStore(err)
	}
	if s.Events != nil {
		if err := s.Events.Append(ev); err != nil {
			return path, errf("STATE.EVENT_APPEND_FAILED", err.Error(), map[string]any{"task_id": c.TaskID, "kind": ev.Kind})
		}
	}
	return path, nil
}

// ensureMutationEvent reconciles a missing terminal timeline row on idempotent retry.
func (s *TaskService) ensureMutationEvent(ev Event) error {
	if s.Events == nil {
		return nil
	}
	if err := s.Events.Append(ev); err != nil {
		return errf("STATE.EVENT_APPEND_FAILED", err.Error(), map[string]any{"task_id": ev.TaskID, "kind": ev.Kind})
	}
	return nil
}

func resultOf(c *Contract, path string, before, after mutateSnapshot, opts MutateOptions, idempotent bool) *MutationResult {
	diff := ""
	if !idempotent {
		diff = formatMutationDiff(before, after)
	}
	return &MutationResult{
		Contract:   c,
		Path:       path,
		Diff:       diff,
		Idempotent: idempotent,
		DryRun:     opts.DryRun || strings.HasPrefix(path, "dry-run"),
	}
}

// Create builds a contract, starts execution, and optionally persists it.
// With DryRun=true the planned contract is returned without Save/emit (path "dry-run").
func (s *TaskService) Create(objective, area string, wc WorkClass, intent IntentType, opts MutateOptions) (*MutationResult, error) {
	if area == "" {
		area = "backend"
	}
	if wc == "" {
		wc = WorkStandard
	}
	if intent == "" {
		intent = IntentExecution
	}
	routing, err := s.Router.Resolve(area, "")
	if err != nil {
		return nil, err
	}
	c, err := NewContract(objective, area, wc, intent, routing)
	if err != nil {
		return nil, err
	}
	if paths := unionStrings(nil, opts.AllowedPaths); len(paths) > 0 {
		for _, p := range paths {
			if !validScope(p) {
				return nil, errf("EXECUTION.INVALID_SCOPE", "allowed path must be relative to the repository: "+p,
					map[string]any{"path": p}, "Use a path such as src/** or README.md")
			}
		}
		c.Scope.AllowedPaths = paths
	}
	if ids := unionStrings(nil, opts.Verify); len(ids) > 0 {
		if s.Verifier == nil {
			return nil, errf("EXECUTION.VERIFIER_UNAVAILABLE", "no verifier configured", nil)
		}
		if err := s.Verifier.Validate(ids); err != nil {
			return nil, err
		}
		c.Execution.VerificationCommands = ids
	}
	if s.Changes != nil && !opts.DryRun {
		if c.Baseline, err = s.Changes.Baseline(); err != nil {
			return nil, errf("EXECUTION.CHANGES_UNKNOWN", "could not record the working tree: "+err.Error(), nil)
		}
	}
	before := mutateSnapshot{} // create is additive from an empty prior
	if err := c.Start(); err != nil {
		return nil, err
	}
	after := snapContract(c)
	if opts.DryRun {
		return resultOf(c, "dry-run", before, after, opts, false), nil
	}
	path, err := s.Store.Save(c)
	if err != nil {
		return nil, wrapStore(err)
	}
	if s.Briefings != nil {
		if _, berr := s.Briefings.WriteBriefing(c); berr != nil {
			return nil, s.failCreate(c.TaskID, errf("STATE.BRIEFING_WRITE_FAILED", berr.Error(), map[string]any{"task_id": c.TaskID}))
		}
	}
	if err := s.emitCorrelated(c, "task.created", map[string]any{
		"primary_executor": c.PrimaryExecutor,
		"state":            string(c.State),
		"area":             area,
	}); err != nil {
		return nil, s.failCreate(c.TaskID, errf("STATE.EVENT_APPEND_FAILED", err.Error(), map[string]any{"task_id": c.TaskID, "kind": "task.created"}))
	}
	if err := s.emitCorrelated(c, "task.started", map[string]any{"state": string(c.State)}); err != nil {
		return nil, s.failCreate(c.TaskID, errf("STATE.EVENT_APPEND_FAILED", err.Error(), map[string]any{"task_id": c.TaskID, "kind": "task.started"}))
	}
	return resultOf(c, path, before, after, opts, false), nil
}

// failCreate aborts a partially persisted create. If Delete fails, surface
// CREATE_ABORT_FAILED so callers know the store may still contain the task.
func (s *TaskService) failCreate(taskID string, primary *DomainError) error {
	if aerr := s.Store.Delete(taskID); aerr != nil {
		details := map[string]any{"task_id": taskID, "abort_error": aerr.Error()}
		if primary != nil && primary.Details != nil {
			for k, v := range primary.Details {
				details[k] = v
			}
		}
		msg := aerr.Error()
		if primary != nil && primary.Message != "" {
			msg = primary.Message + "; create abort also failed: " + aerr.Error()
		}
		return errf("STATE.CREATE_ABORT_FAILED", msg, details,
			"Inspect .arah/local/execution and runtime.db for leftover task state",
			"Retry after removing the stale task_id manually if needed")
	}
	if primary != nil {
		return primary
	}
	return errf("STATE.CREATE_ABORT_FAILED", "create abort failed", map[string]any{"task_id": taskID})
}

// Context returns a budgeted progressive-disclosure view of a task.
func (s *TaskService) Context(taskID string, budget ContextBudget) (*TaskContext, error) {
	budget = ParseContextBudget(string(budget))
	c, _, err := s.Store.Get(taskID)
	if err != nil {
		return nil, err
	}
	var events []Event
	if s.Events != nil {
		var lerr error
		events, lerr = s.Events.ListByTask(taskID)
		if lerr != nil {
			return nil, errf("STATE.EVENT_STORE_UNAVAILABLE", lerr.Error(), map[string]any{"task_id": taskID})
		}
	}
	briefing := ""
	if budget == BudgetFull {
		briefing = RenderBriefing(c)
	}
	return BuildTaskContext(c, events, budget, briefing), nil
}

// ExplainRoute returns the choreography decision for an area (model-callable harness API).
func (s *TaskService) ExplainRoute(area, preferred string) (map[string]any, error) {
	if area == "" {
		area = "backend"
	}
	r, err := s.Router.Resolve(area, preferred)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"area":              area,
		"preferred":         preferred,
		"primary_executor":  r.PrimaryExecutor,
		"choreography_rule": r.ChoreographyRule,
		"consultants":       r.Consultants,
		"reviewers":         r.Reviewers,
		"subordinates":      r.Subordinates,
		"allowed_paths":     r.AllowedPaths,
	}, nil
}

// Get loads a contract by task_id from the StateStore.
func (s *TaskService) Get(taskID string) (*Contract, string, error) {
	c, path, err := s.Store.Get(taskID)
	if err != nil {
		return nil, "", err
	}
	return c, path, nil
}

// Complete validates concrete evidence and transitions the task to done.
// Re-completing an already-done task with the same evidence is idempotent; a
// missing task.completed event is reconciled before success is returned.
func (s *TaskService) Complete(taskID string, evidence []string, opts MutateOptions) (*MutationResult, error) {
	load := s.Store.Get
	if opts.DryRun {
		load = s.Store.Peek
	}
	c, path, err := load(taskID)
	if err != nil {
		return nil, err
	}
	before := snapContract(c)
	fp := evidenceFingerprint(evidence)
	payload := map[string]any{"evidence": evidence, "state": string(StateDone)}
	ev := s.mutationEvent(taskID, "task.completed", fp, payload)
	ev.AgentID = c.PrimaryExecutor
	if c.State == StateDone && evidenceSameSet(c, evidence) {
		outPath := path
		if opts.DryRun {
			outPath = "dry-run:" + path
		} else if err := s.ensureMutationEvent(ev); err != nil {
			return nil, err
		}
		return resultOf(c, outPath, before, before, opts, true), nil
	}
	// Work on a copy so DryRun cannot mutate the store's in-memory view via shared pointers.
	planned := *c
	planned.Execution.CompletionEvidence = append([]string{}, c.Execution.CompletionEvidence...)
	planned.Result.Evidence = append([]string{}, c.Result.Evidence...)
	planned.History = append([]HistoryEntry{}, c.History...)
	if IsTerminal(planned.State) {
		return nil, planned.Complete(evidence) // immutable: never run checks for it
	}
	checks, err := s.checksFor(&planned)
	if err != nil {
		return nil, err
	}
	// Cheap validation first, so a bad path does not cost a full test run.
	if err := planned.checkEvidence(evidence, s.Workspace, len(checks) > 0); err != nil {
		return nil, err
	}
	if opts.DryRun {
		inside, outside, err := s.checkChanges(&planned)
		if err != nil {
			return nil, err
		}
		// Checks are not executed in dry-run; the caller sees which ones are pending.
		if len(checks) == 0 {
			if err := planned.finish(evidence); err != nil {
				return nil, err
			}
			planned.Result.ChangedFiles = unionStrings(planned.Result.ChangedFiles, inside)
		}
		res := resultOf(&planned, "dry-run:"+path, before, snapContract(&planned), opts, false)
		res.PendingChecks = checks
		res.OutOfScope = outside
		return res, nil
	}
	if len(checks) > 0 {
		receipts, err := s.runChecks(&planned, checks)
		if err != nil {
			return nil, err
		}
		// Checks can take minutes: someone may have blocked the task meanwhile.
		fresh, freshPath, err := s.Store.Get(taskID)
		if err != nil {
			return nil, err
		}
		if fresh.State == StateDone && evidenceSameSet(fresh, evidence) {
			snap := snapContract(fresh) // another caller finished it with the same evidence
			return resultOf(fresh, freshPath, snap, snap, opts, true), nil
		}
		if IsTerminal(fresh.State) {
			return nil, fresh.Complete(evidence)
		}
		planned = *fresh
		planned.Execution.CompletionEvidence = append([]string{}, fresh.Execution.CompletionEvidence...)
		planned.Result.Evidence = append([]string{}, fresh.Result.Evidence...)
		planned.History = append([]HistoryEntry{}, fresh.History...)
		planned.Receipts = receipts
		payload["receipts"] = receipts
	}
	inside, outside, err := s.checkChanges(&planned)
	if err != nil {
		return nil, err
	}
	if err := planned.finish(evidence); err != nil {
		return nil, err
	}
	planned.Result.ChangedFiles = unionStrings(planned.Result.ChangedFiles, inside)
	if len(inside) > 0 {
		payload["changed_files"] = inside
	}
	if len(outside) > 0 { // scope_check: warn
		payload["out_of_scope"] = outside
	}
	payload["evidence_level"] = planned.EvidenceLevel()
	after := snapContract(&planned)
	path, err = s.persistTerminal(&planned, ev)
	if err != nil {
		return resultOf(&planned, path, before, after, opts, false), err
	}
	res := resultOf(&planned, path, before, after, opts, false)
	res.OutOfScope = outside
	return res, nil
}

// checksFor returns the checks a task must pass: project-wide required + per-task.
func (s *TaskService) checksFor(c *Contract) ([]string, error) {
	if c.IntentType != IntentExecution {
		return nil, nil
	}
	if s.Verifier == nil {
		if len(c.Execution.VerificationCommands) > 0 {
			return nil, errf("EXECUTION.VERIFIER_UNAVAILABLE",
				"task declares verification checks but no verifier is configured",
				map[string]any{"task_id": c.TaskID, "checks": c.Execution.VerificationCommands})
		}
		return nil, nil
	}
	required, err := s.Verifier.Required()
	if err != nil {
		return nil, err
	}
	ids := unionStrings(required, c.Execution.VerificationCommands)
	if len(ids) > 0 {
		if err := s.Verifier.Validate(ids); err != nil {
			return nil, err
		}
	}
	return ids, nil
}

func (s *TaskService) runChecks(c *Contract, ids []string) ([]Receipt, error) {
	receipts, err := s.Verifier.Run(ids)
	if err != nil {
		return nil, err
	}
	for _, r := range receipts {
		if r.Passed() {
			continue
		}
		// The task stays open; the failed attempt is part of its timeline.
		if err := s.emitCorrelated(c, "task.verification_failed", map[string]any{"receipt": r}); err != nil {
			return nil, errf("STATE.EVENT_APPEND_FAILED", err.Error(), map[string]any{"task_id": c.TaskID})
		}
		return nil, errf("EXECUTION.VERIFICATION_FAILED",
			fmt.Sprintf("check %q failed with exit code %d: %s", r.ID, r.ExitCode, r.Command),
			map[string]any{"task_id": c.TaskID, "receipt": r, "output_tail": r.OutputTail},
			"Fix the failure and complete the task again",
			"Or block the task with a concrete reason")
	}
	if len(receipts) != len(ids) {
		return nil, errf("EXECUTION.VERIFICATION_FAILED", "not every check produced a receipt",
			map[string]any{"task_id": c.TaskID, "checks": ids})
	}
	return receipts, nil
}

// Reverify runs the checks recorded in a task again and compares the outcome.
// Hot state is a local file an agent could edit, so an auditor should not trust it alone.
func (s *TaskService) Reverify(taskID string) (map[string]any, error) {
	c, _, err := s.Store.Get(taskID)
	if err != nil {
		return nil, err
	}
	if len(c.Receipts) == 0 {
		return nil, errf("EXECUTION.NO_RECEIPTS", "task has no receipts to verify again",
			map[string]any{"task_id": taskID, "evidence_level": c.EvidenceLevel()})
	}
	if s.Verifier == nil {
		return nil, errf("EXECUTION.VERIFIER_UNAVAILABLE", "no verifier configured", nil)
	}
	ids := make([]string, 0, len(c.Receipts))
	for _, r := range c.Receipts {
		ids = append(ids, r.ID)
	}
	if err := s.Verifier.Validate(ids); err != nil {
		return nil, err
	}
	now, err := s.Verifier.Run(ids)
	if err != nil {
		return nil, err
	}
	confirmed := len(now) == len(c.Receipts)
	for i := range now {
		if !now[i].Passed() || now[i].Command != c.Receipts[i].Command {
			confirmed = false
		}
	}
	return map[string]any{"task_id": taskID, "confirmed": confirmed, "recorded": c.Receipts, "current": now}, nil
}

// Block records a concrete blocking reason and moves the task to blocked.
// Re-blocking with the same reason is idempotent; a missing task.blocked event
// is reconciled before success is returned.
func (s *TaskService) Block(taskID, reason string, opts MutateOptions) (*MutationResult, error) {
	load := s.Store.Get
	if opts.DryRun {
		load = s.Store.Peek
	}
	c, path, err := load(taskID)
	if err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	before := snapContract(c)
	payload := map[string]any{"reason": reason, "state": string(StateBlocked)}
	ev := s.mutationEvent(taskID, "task.blocked", reason, payload)
	ev.AgentID = c.PrimaryExecutor
	if c.State == StateBlocked && c.Result.BlockingReason != nil && *c.Result.BlockingReason == reason && reason != "" {
		outPath := path
		if opts.DryRun {
			outPath = "dry-run:" + path
		} else if err := s.ensureMutationEvent(ev); err != nil {
			return nil, err
		}
		return resultOf(c, outPath, before, before, opts, true), nil
	}
	planned := *c
	planned.History = append([]HistoryEntry{}, c.History...)
	if err := planned.Block(reason); err != nil {
		return nil, err
	}
	after := snapContract(&planned)
	if opts.DryRun {
		return resultOf(&planned, "dry-run:"+path, before, after, opts, false), nil
	}
	path, err = s.persistTerminal(&planned, ev)
	if err != nil {
		return resultOf(&planned, path, before, after, opts, false), err
	}
	return resultOf(&planned, path, before, after, opts, false), nil
}

// Timeline returns append-only events for an existing task.
func (s *TaskService) Timeline(taskID string) ([]Event, error) {
	if s.Events == nil {
		return nil, errf("STATE.EVENT_STORE_UNAVAILABLE", "event store not configured", nil)
	}
	if _, _, err := s.Store.Get(taskID); err != nil {
		return nil, err
	}
	return s.Events.ListByTask(taskID)
}

func wrapStore(err error) error {
	return errf("STATE.STORE_ERROR", err.Error(), nil)
}

func sameConcrete(a, b any) bool {
	return a != nil && b != nil && a == b
}
