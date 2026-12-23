package guard

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"

	"github.com/sraphaz/arah-harness/internal/adapters/workspace"
	"github.com/sraphaz/arah-harness/internal/core"
)

// CIResult is the outcome of the guard for a pull request.
type CIResult struct {
	Pass       bool           `json:"pass"`
	Assessment Assessment     `json:"assessment"`
	Receipts   []core.Receipt `json:"receipts,omitempty"`
	Problems   []string       `json:"problems,omitempty"`
	Notes      []string       `json:"notes,omitempty"`
	// OutputTail of the failed check, for the log only.
	OutputTail string `json:"-"`
}

func git(root string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = root
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// CI judges the commits between base and HEAD with the rules of base, so a pull
// request cannot loosen the rules that judge it. approved means that a person
// reviewed protected changes.
func CI(root, base string, approved bool) (*CIResult, error) {
	if strings.HasPrefix(base, "-") {
		return nil, fmt.Errorf("invalid base %q", base)
	}
	raw, err := git(root, "merge-base", base, "HEAD")
	if err != nil {
		return nil, fmt.Errorf("%w (fetch the full history: fetch-depth: 0)", err)
	}
	from := strings.TrimSpace(string(raw))
	raw, err = git(root, "diff", "--no-relative", "--no-ext-diff", "--no-renames", "--name-status", "-z", from, "HEAD", "--")
	if err != nil {
		return nil, err
	}
	var changes []Change
	parts := strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00")
	for i := 0; i+1 < len(parts); i += 2 {
		changes = append(changes, Change{Path: parts[i+1], Deleted: parts[i] == "D"})
	}
	// The rules in force are the ones at the tip of base, not at the fork point: a
	// branch must not keep old rules after the project tightened them.
	before, fork := Rules{}, Rules{}
	for _, f := range RuleFiles {
		if raw, err := git(root, "show", base+":"+f); err == nil {
			before[f] = string(raw)
		}
		if raw, err := git(root, "show", from+":"+f); err == nil {
			fork[f] = string(raw)
		}
	}
	after := ReadRules(root)
	res := &CIResult{}
	config, ok := before[ConfigFile]
	if !ok {
		config = after[ConfigFile]
		res.Notes = append(res.Notes, "the base branch has no "+ConfigFile+"; using the one in this pull request")
	}
	policy, err := ParsePolicy([]byte(config))
	if err != nil {
		return nil, err
	}
	if policy.Mode == ModeOff {
		res.Pass = true
		res.Notes = append(res.Notes, "guard.mode is off")
		return res, nil
	}
	res.Assessment = policy.Assess(changes, fork, after)
	a := res.Assessment
	if a.Risk == RiskProtected {
		if approved {
			res.Notes = append(res.Notes, "approved by a person: "+protectedList(a))
		} else {
			res.Problems = append(res.Problems, "needs approval of a person: "+protectedList(a))
		}
	}
	if len(a.Areas) > 0 {
		res.Notes = append(res.Notes, "sensitive area: "+strings.Join(a.Areas, ", ")+" — review with care")
	}
	ws := workspace.New(root).WithConfig([]byte(config))
	ids, err := Checks(ws, a)
	if err != nil {
		return nil, err
	}
	if len(ids) > 0 {
		if res.Receipts, err = ws.Run(ids); err != nil {
			return nil, err
		}
		for _, r := range res.Receipts {
			if !r.Passed() {
				res.Problems = append(res.Problems, fmt.Sprintf("check %q failed (exit %d): %s", r.ID, r.ExitCode, r.Command))
				res.OutputTail = r.OutputTail
			}
		}
	} else if a.Risk != RiskNone && a.Risk != RiskLow {
		msg := "no check is declared (verification.required), so nothing was verified"
		if len(a.Areas) > 0 && !approved {
			res.Problems = append(res.Problems, msg)
		} else {
			res.Notes = append(res.Notes, msg)
		}
	}
	res.Pass = len(res.Problems) == 0 || policy.Mode == ModeObserve
	return res, nil
}
