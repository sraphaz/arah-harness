package guard

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sraphaz/arah-harness/internal/adapters/workspace"
	"github.com/sraphaz/arah-harness/internal/core"
)

// Outcomes recorded for each evaluated turn.
const (
	OutcomeRecorded   = "recorded"    // low risk, or nothing to verify with
	OutcomePassed     = "passed"      // checks ran and passed
	OutcomeSentBack   = "sent_back"   // the agent was asked to fix something
	OutcomeNeedsHuman = "needs_human" // the guard stopped insisting
)

type state struct {
	Baseline  *core.Baseline `json:"baseline"`
	Rules     Rules          `json:"rules"`
	StartedAt string         `json:"started_at,omitempty"`
	Attempts  int            `json:"attempts"`
	// Settled is the last set of changes with a final outcome. Unchanged work is not
	// checked or reported again in later turns.
	Settled string `json:"settled"`
	// Explained is the protected change the agent was already asked about, and Notice
	// the last message to the person: neither is repeated on every turn.
	Explained string `json:"explained"`
	Notice    string `json:"notice"`
}

// Guard follows one agent session in a repository.
type Guard struct {
	Root    string
	Session string
	// Record appends an event to the timeline; errors never reach the agent.
	Record func(kind string, payload map[string]any)
	// Main is where the session started, when Root is a worktree created later.
	Main string
	// Deadline is when the checks must have finished; the client kills the hook later
	// than that, and a killed hook would look like approval.
	Deadline time.Time
}

// Verdict is the answer to "may the agent stop?".
type Verdict struct {
	Outcome    string
	Assessment Assessment
	Receipts   []core.Receipt
	// SendBack is the instruction for the agent. Empty lets it stop.
	SendBack string
	// Notice is for the person, not for the agent.
	Notice string
}

func (g Guard) file() string {
	sum := sha256.Sum256([]byte(g.Session))
	return filepath.Join(g.Root, ".arah", "local", "guard", hex.EncodeToString(sum[:8])+".json")
}

func (g Guard) load() (*state, error) {
	raw, err := os.ReadFile(g.file())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var s state
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, nil // damaged state is the same as no state
	}
	return &s, nil
}

func (g Guard) save(s *state) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(g.file()), 0o755); err != nil {
		return err
	}
	tmp := g.file() + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, g.file())
}

// ReadRules loads the rule files of the working tree.
func ReadRules(root string) Rules {
	r := Rules{}
	for _, f := range RuleFiles {
		if raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f))); err == nil {
			r[f] = string(raw)
		}
	}
	return r
}

// Start records how the repository looks before the agent works. Resuming, clearing
// or compacting a session keeps the first record.
func (g Guard) Start() error {
	old, err := g.load()
	if err != nil || old != nil {
		return err
	}
	g.prune()
	b, err := workspace.New(g.Root).Baseline()
	if err != nil || b == nil {
		return err
	}
	return g.save(&state{
		Baseline:  b,
		Rules:     ReadRules(g.Root),
		StartedAt: time.Now().UTC().Format(time.RFC3339Nano),
	})
}

// prune removes records of old sessions.
func (g Guard) prune() {
	files, _ := filepath.Glob(filepath.Join(filepath.Dir(g.file()), "*.json"))
	for _, f := range files {
		if fi, err := os.Stat(f); err == nil && time.Since(fi.ModTime()) > 30*24*time.Hour {
			_ = os.Remove(f)
		}
	}
}

// inherit makes a worktree created during the session start from the commit where the
// worktree started, so later commits on the main tree or older branch history do not
// look like fresh work there.
func (g Guard) inherit(ws *workspace.Repo, s *state) error {
	if g.Main == "" {
		return nil
	}
	first, err := Guard{Root: g.Main, Session: g.Session}.load()
	if err != nil || first == nil {
		return err
	}
	started, err := time.Parse(time.RFC3339Nano, first.StartedAt)
	if err != nil {
		return nil
	}
	info, err := os.Lstat(filepath.Join(g.Root, ".git"))
	if err != nil || !info.Mode().IsRegular() || info.ModTime().Before(started) {
		return nil
	}
	base, _ := ws.WorktreeBase()
	if base == "" {
		return nil
	}
	s.Baseline.GitHead, s.Rules = base, rulesAt(ws, base)
	return nil
}

func rulesAt(ws *workspace.Repo, rev string) Rules {
	r := Rules{}
	for _, f := range RuleFiles {
		if text, ok := ws.At(rev, f); ok {
			r[f] = text
		}
	}
	return r
}

// Stop evaluates the work so far. continuing is true when the agent is only working
// because a previous Stop sent it back.
func (g Guard) Stop(continuing bool) (*Verdict, error) {
	ws := workspace.New(g.Root)
	s, err := g.load()
	if err != nil {
		return nil, err
	}
	if s == nil {
		// Hooks installed in the middle of a session, or a new worktree: compare with
		// the last commit, so the work is not waved through.
		b, err := ws.Baseline()
		if err != nil || b == nil {
			return nil, err
		}
		b.Dirty = nil
		s = &state{Baseline: b, Rules: ReadRules(g.Root)}
		if err := g.inherit(ws, s); err != nil {
			return nil, err
		}
	}
	// The rules in force are those from before the agent could touch them.
	policy, err := ParsePolicy([]byte(s.Rules[ConfigFile]))
	if err != nil {
		return nil, err
	}
	if policy.Mode == ModeOff {
		return nil, nil
	}
	files, err := ws.ChangedSince(s.Baseline)
	if err != nil {
		return nil, err
	}
	changes := make([]Change, 0, len(files))
	for _, f := range files {
		_, err := os.Lstat(filepath.Join(g.Root, filepath.FromSlash(f)))
		c := Change{Path: f, Deleted: errors.Is(err, fs.ErrNotExist)}
		if !c.Deleted && matches(f, policy.Tests) {
			_, committed := ws.At(s.Baseline.GitHead, f)
			_, dirty := s.Baseline.Dirty[f]
			c.Added = !committed && !dirty
		}
		changes = append(changes, c)
	}
	v := &Verdict{Assessment: policy.Assess(changes, s.Rules, ReadRules(g.Root))}
	if v.Assessment.Risk == RiskNone {
		return nil, nil
	}
	print := ws.Fingerprint(files) + strings.Join(v.Assessment.RuleChanges, "|")
	if print == s.Settled {
		return nil, nil
	}
	if !continuing {
		s.Attempts = 0
	}
	ids, err := g.checks(ws, s, v.Assessment)
	if err != nil {
		return nil, err
	}
	insist := policy.Mode == ModeEnforce
	if v.Assessment.Risk == RiskProtected && insist && policy.MaxAttempts > 0 && s.Explained != protectedList(v.Assessment) {
		s.Explained = protectedList(v.Assessment)
		v.Outcome, v.SendBack = OutcomeSentBack, protectedMessage(v.Assessment)
	} else {
		if len(ids) > 0 {
			if v.Receipts, err = ws.WithConfig([]byte(s.Rules[ConfigFile])).WithDeadline(g.Deadline).Run(ids); err != nil {
				return nil, err
			}
		}
		g.judge(v, len(ids), insist && s.Attempts < policy.MaxAttempts)
		if policy.Mode == ModeObserve {
			v.Notice = ""
		}
		if v.Notice == s.Notice && !failed(v.Receipts) {
			v.Notice = ""
		} else {
			s.Notice = v.Notice
		}
	}
	switch {
	case v.Outcome != OutcomeSentBack:
		s.Settled = print
	case failed(v.Receipts): // the question about protected changes is not an attempt
		s.Attempts++
	}
	if err := g.save(s); err != nil {
		return nil, err
	}
	g.record(v)
	return v, nil
}

// checks returns the check ids for the assessment, from the rules at session start.
func (g Guard) checks(ws *workspace.Repo, s *state, a Assessment) ([]string, error) {
	return Checks(ws.WithConfig([]byte(s.Rules[ConfigFile])), a)
}

// Checks lists what must run for an assessment: nothing for text, the required checks
// for code, plus the checks of each sensitive area.
func Checks(v core.Verifier, a Assessment) ([]string, error) {
	if a.Risk == RiskNone || a.Risk == RiskLow {
		return nil, nil
	}
	required, err := v.Required()
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var ids []string
	for _, id := range append(append([]string{}, required...), a.Checks...) {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	return ids, v.Validate(ids)
}

func (g Guard) judge(v *Verdict, checks int, insist bool) {
	a := v.Assessment
	for _, r := range v.Receipts {
		if r.Passed() {
			continue
		}
		if insist {
			v.Outcome = OutcomeSentBack
			v.SendBack = fmt.Sprintf("ARAH ran the check %q after your changes and it failed (exit %d): %s\n\n%s\n\n"+
				"Fix the cause and finish again. Do not weaken the check. If you cannot fix it, say so and explain why.",
				r.ID, r.ExitCode, r.Command, r.OutputTail)
			return
		}
		v.Outcome = OutcomeNeedsHuman
		v.Notice = fmt.Sprintf("ARAH: check %q still fails (%s). The work is not verified.", r.ID, r.Command)
		return
	}
	verified := checks > 0
	v.Outcome = OutcomeRecorded
	if verified {
		v.Outcome = OutcomePassed
	}
	switch a.Risk {
	case RiskProtected:
		v.Outcome = OutcomeNeedsHuman
		v.Notice = "ARAH: please review — " + protectedList(a) + "."
	case RiskSensitive:
		v.Notice = "ARAH: sensitive area changed (" + strings.Join(a.Areas, ", ") + "). Checks passed; please review before merging."
		if !verified {
			v.Outcome = OutcomeNeedsHuman
			v.Notice = "ARAH: sensitive area changed (" + strings.Join(a.Areas, ", ") + ") and no check is declared for it. Please review, and declare one in arah.config.yaml (verification)."
		}
	}
}

func failed(receipts []core.Receipt) bool {
	for _, r := range receipts {
		if !r.Passed() {
			return true
		}
	}
	return false
}

func protectedList(a Assessment) string {
	var parts []string
	if len(a.DeletedTests) > 0 {
		parts = append(parts, "tests deleted: "+strings.Join(a.DeletedTests, ", "))
	}
	if len(a.RuleChanges) > 0 {
		parts = append(parts, "harness rules changed: "+strings.Join(a.RuleChanges, ", "))
	}
	return strings.Join(parts, "; ")
}

func protectedMessage(a Assessment) string {
	return "ARAH: " + protectedList(a) + ".\n\nIf the user did not ask for this, undo it. " +
		"If the user did ask, keep it, tell them exactly what changed and why, and finish again. The user will be asked to review it."
}

func (g Guard) record(v *Verdict) {
	if g.Record == nil {
		return
	}
	files := v.Assessment.Files
	p := map[string]any{"outcome": v.Outcome, "risk": v.Assessment.Risk, "file_count": len(files)}
	if len(files) > 20 {
		files = files[:20]
	}
	p["files"] = files
	if len(v.Assessment.Areas) > 0 {
		p["areas"] = v.Assessment.Areas
	}
	if s := protectedList(v.Assessment); s != "" {
		p["protected"] = s
	}
	if len(v.Receipts) > 0 {
		p["receipts"] = v.Receipts
	}
	g.Record("guard."+v.Outcome, p)
}
