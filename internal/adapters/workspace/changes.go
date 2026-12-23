package workspace

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sraphaz/arah-harness/internal/core"
)

const deleted = "deleted"

// Files the harness itself writes while a task runs.
func harnessState(rel string) bool {
	return strings.HasPrefix(rel, ".arah/") || strings.HasPrefix(rel, ".cursor/arah-live/")
}

func (r *Repo) gitZ(args ...string) ([]string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = r.Root
	var errOut bytes.Buffer
	cmd.Stderr = &errOut
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w %s", args[0], err, strings.TrimSpace(errOut.String()))
	}
	text := strings.TrimSuffix(string(out), "\x00")
	if text == "" {
		return nil, nil
	}
	return strings.Split(text, "\x00"), nil
}

// local turns a path relative to the git top level into one relative to Root.
func local(prefix, p string) string {
	if prefix == "" {
		return p
	}
	if rel, ok := strings.CutPrefix(p, prefix); ok {
		return rel
	}
	return strings.Repeat("../", strings.Count(prefix, "/")) + p
}

// dirty lists uncommitted files (staged, unstaged, untracked) with a content hash.
func (r *Repo) dirty() (map[string]string, error) {
	prefix := r.git("rev-parse", "--show-prefix")
	lines, err := r.gitZ("status", "--porcelain=v1", "-z", "--untracked-files=all", "--no-renames")
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, l := range lines {
		if len(l) < 4 {
			continue
		}
		p := local(prefix, l[3:])
		if !harnessState(p) {
			out[p] = r.hash(p)
		}
	}
	return out, nil
}

func (r *Repo) hash(rel string) string {
	p := filepath.Join(r.Root, filepath.FromSlash(rel))
	fi, err := os.Lstat(p)
	if err != nil {
		return deleted
	}
	h := sha256.New()
	switch {
	case fi.Mode()&os.ModeSymlink != 0:
		target, _ := os.Readlink(p)
		_, _ = io.WriteString(h, "link:"+target)
	case fi.IsDir(): // nested repository or submodule
		return "dir"
	default:
		f, err := os.Open(p)
		if err != nil {
			return "unreadable"
		}
		defer f.Close()
		if _, err := io.Copy(h, f); err != nil {
			return "unreadable"
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Baseline implements core.ChangeTracker.
func (r *Repo) Baseline() (*core.Baseline, error) {
	if r.git("rev-parse", "--is-inside-work-tree") != "true" {
		return nil, nil
	}
	d, err := r.dirty()
	if err != nil {
		return nil, err
	}
	return &core.Baseline{GitHead: r.git("rev-parse", "--verify", "--quiet", "HEAD"), Dirty: d}, nil
}

// ChangedSince implements core.ChangeTracker.
func (r *Repo) ChangedSince(b *core.Baseline) ([]string, error) {
	now, err := r.dirty()
	if err != nil {
		return nil, err
	}
	changed := map[string]bool{}
	for p, h := range now {
		if old, was := b.Dirty[p]; !was || old != h {
			changed[p] = true
		}
	}
	committed, err := r.committedSince(b.GitHead)
	if err != nil {
		return nil, err
	}
	for _, p := range committed {
		// Committing work that was already there before the task is not a change.
		if old, was := b.Dirty[p]; was && old == r.hash(p) {
			continue
		}
		changed[p] = true
	}
	out := make([]string, 0, len(changed))
	for p := range changed {
		out = append(out, p)
	}
	sort.Strings(out)
	return out, nil
}

// committedSince lists files in commits made after base. Merge commits and work that
// came from the default branch belong to other people, so they do not count.
func (r *Repo) committedSince(base string) ([]string, error) {
	head := r.git("rev-parse", "--verify", "--quiet", "HEAD")
	if head == "" || head == base {
		return nil, nil
	}
	args := []string{"log", "--no-relative", "--format=", "--name-only", "-z", "--no-merges", "--no-renames", "HEAD"}
	if base != "" {
		args = append(args, "^"+base)
	}
	for _, ref := range []string{"refs/remotes/origin/HEAD", "refs/remotes/origin/main", "refs/remotes/origin/master"} {
		if r.git("rev-parse", "--verify", "--quiet", ref) != "" {
			args = append(args, "^"+ref)
		}
	}
	files, err := r.gitZ(append(args, "--")...)
	if err != nil {
		return nil, err
	}
	// Reverted edits, and commits from before the task that a rebase rewrote, end with
	// the content the task started from. Only a real difference counts.
	var differs map[string]bool
	if base != "" {
		now, err := r.gitZ("diff", "--no-relative", "--no-ext-diff", "--name-only", "-z", "--no-renames", base, "HEAD", "--")
		if err != nil {
			return nil, err
		}
		differs = map[string]bool{}
		for _, f := range now {
			differs[f] = true
		}
	}
	prefix := r.git("rev-parse", "--show-prefix")
	var out []string
	for _, f := range files {
		if f = strings.TrimSpace(f); differs != nil && !differs[f] {
			continue
		}
		if f = local(prefix, f); f != "" && !harnessState(f) {
			out = append(out, f)
		}
	}
	return out, nil
}

// ScopeMode implements core.ChangeTracker.
func (r *Repo) ScopeMode() (string, error) {
	cfg, _, err := r.load()
	if err != nil {
		return "", err
	}
	switch m := cfg.Verification.ScopeCheck; m {
	case "":
		return core.ScopeEnforce, nil
	case core.ScopeEnforce, core.ScopeWarn, core.ScopeOff:
		return m, nil
	default:
		return "", configError("verification.scope_check must be enforce, warn or off")
	}
}

// Fingerprint identifies the current content of files.
func (r *Repo) Fingerprint(files []string) string {
	h := sha256.New()
	for _, f := range files {
		fmt.Fprintf(h, "%s\x00%s\x00", f, r.hash(f))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// At returns the content of a file, relative to Root, in a commit.
func (r *Repo) At(rev, rel string) (string, bool) {
	cmd := exec.Command("git", "show", rev+":./"+rel)
	cmd.Dir = r.Root
	out, err := cmd.Output()
	return string(out), err == nil
}

// WorktreeBase returns the commit and time recorded when this worktree's HEAD was
// first attached to a commit, or zero values when that cannot be read.
func (r *Repo) WorktreeBase() (string, time.Time) {
	cmd := exec.Command("git", "reflog", "show", "--format=%H%x00%ct", "HEAD")
	cmd.Dir = r.Root
	out, err := cmd.Output()
	if err != nil {
		return "", time.Time{}
	}
	lines := bytes.Split(bytes.TrimSpace(out), []byte{'\n'})
	if len(lines) == 0 {
		return "", time.Time{}
	}
	fields := bytes.SplitN(lines[len(lines)-1], []byte{0}, 2)
	if len(fields) != 2 {
		return "", time.Time{}
	}
	sec, err := strconv.ParseInt(string(fields[1]), 10, 64)
	if err != nil {
		return "", time.Time{}
	}
	return string(fields[0]), time.Unix(sec, 0).UTC()
}

// ForkPoint returns the commit where HEAD left rev, or "" without common history.
func (r *Repo) ForkPoint(rev string) string { return r.git("merge-base", rev, "HEAD") }
