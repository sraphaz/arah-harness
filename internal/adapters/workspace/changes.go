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
	"strings"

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

func (r *Repo) gitLines(args ...string) ([]string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = r.Root
	var errOut bytes.Buffer
	cmd.Stderr = &errOut
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w %s", args[0], err, strings.TrimSpace(errOut.String()))
	}
	return strings.Fields(strings.TrimSpace(string(out))), nil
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

func (r *Repo) snapshot() (map[string]string, error) {
	prefix := r.git("rev-parse", "--show-prefix")
	files, err := r.gitZ("ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, f := range files {
		if p := local(prefix, strings.TrimSpace(f)); p != "" && !harnessState(p) {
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
	files, err := r.snapshot()
	if err != nil {
		return nil, err
	}
	head := r.git("rev-parse", "--verify", "--quiet", "HEAD")
	patches, err := r.branchPatches(head)
	if err != nil {
		return nil, err
	}
	return &core.Baseline{GitHead: head, Dirty: d, Files: files, BranchPatches: patches}, nil
}

// ChangedSince implements core.ChangeTracker.
func (r *Repo) ChangedSince(b *core.Baseline) ([]string, error) {
	now, err := r.snapshot()
	if err != nil {
		return nil, err
	}
	if len(b.Files) == 0 {
		return r.changedSinceLegacy(b)
	}
	changed := map[string]bool{}
	dirtyNow, err := r.dirty()
	if err != nil {
		return nil, err
	}
	for p, h := range dirtyNow {
		if baselineHash(b.Files, p) != h {
			changed[p] = true
		}
	}
	committed, err := r.taskTouchedSince(b)
	if err != nil {
		return nil, err
	}
	for p := range committed {
		if baselineHash(b.Files, p) == baselineHash(now, p) {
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

func (r *Repo) changedSinceLegacy(b *core.Baseline) ([]string, error) {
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
// came from merge commits do not count as this task's own work.
func (r *Repo) committedSince(base string) ([]string, error) {
	head := r.git("rev-parse", "--verify", "--quiet", "HEAD")
	if head == "" || head == base {
		return nil, nil
	}
	args := []string{"log", "--format=", "--name-only", "-z", "--no-merges", "--no-renames", "--first-parent", "HEAD"}
	if base != "" {
		args = append(args, "^"+base)
	}
	files, err := r.gitZ(append(args, "--")...)
	if err != nil {
		return nil, err
	}
	prefix := r.git("rev-parse", "--show-prefix")
	var out []string
	for _, f := range files {
		if f = local(prefix, strings.TrimSpace(f)); f != "" && !harnessState(f) {
			out = append(out, f)
		}
	}
	return out, nil
}

func baselineHash(files map[string]string, path string) string {
	if h, ok := files[path]; ok {
		return h
	}
	return deleted
}

type commitInfo struct {
	PatchID string
	Files   []string
}

func (r *Repo) taskTouchedSince(b *core.Baseline) (map[string]bool, error) {
	if len(b.BranchPatches) == 0 {
		base := b.GitHead
		defaultHead := r.defaultHead()
		if defaultHead != "" {
			current := r.git("branch", "--show-current")
			if current != "" && current != r.defaultBranchName() {
				base = defaultHead
			}
		}
		files, err := r.committedSince(base)
		if err != nil {
			return nil, err
		}
		return fileSet(files), nil
	}
	commits, err := r.firstParentCommits()
	if err != nil {
		return nil, err
	}
	touched := map[string]bool{}
	expected := len(b.BranchPatches) - 1
	for _, c := range commits {
		if expected >= 0 && c.PatchID == b.BranchPatches[expected] {
			expected--
			if expected < 0 {
				break
			}
			continue
		}
		for _, f := range c.Files {
			touched[f] = true
		}
	}
	return touched, nil
}

func fileSet(files []string) map[string]bool {
	out := map[string]bool{}
	for _, f := range files {
		out[f] = true
	}
	return out
}

func (r *Repo) firstParentCommits() ([]commitInfo, error) {
	hashes, err := r.gitLines("rev-list", "--first-parent", "--no-merges", "HEAD")
	if err != nil {
		return nil, err
	}
	prefix := r.git("rev-parse", "--show-prefix")
	out := make([]commitInfo, 0, len(hashes))
	for _, hash := range hashes {
		hash = strings.TrimSpace(hash)
		if hash == "" {
			continue
		}
		patchID, err := r.patchID(hash)
		if err != nil {
			return nil, err
		}
		files, err := r.gitZ("diff-tree", "--no-commit-id", "--name-only", "-r", "-z", "--no-renames", hash)
		if err != nil {
			return nil, err
		}
		var touched []string
		for _, f := range files {
			if p := local(prefix, strings.TrimSpace(f)); p != "" && !harnessState(p) {
				touched = append(touched, p)
			}
		}
		out = append(out, commitInfo{PatchID: patchID, Files: touched})
	}
	return out, nil
}

func (r *Repo) branchPatches(head string) ([]string, error) {
	defaultHead := r.defaultHead()
	if head == "" || defaultHead == "" || head == defaultHead {
		return nil, nil
	}
	hashes, err := r.gitLines("rev-list", "--first-parent", "--reverse", head, "^"+defaultHead)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(hashes))
	for _, hash := range hashes {
		hash = strings.TrimSpace(hash)
		if hash == "" {
			continue
		}
		patchID, err := r.patchID(hash)
		if err != nil {
			return nil, err
		}
		out = append(out, patchID)
	}
	return out, nil
}

func (r *Repo) defaultHead() string {
	for _, ref := range []string{"refs/remotes/origin/HEAD", "refs/remotes/origin/main", "refs/remotes/origin/master"} {
		if head := r.git("rev-parse", "--verify", "--quiet", ref); head != "" {
			return head
		}
	}
	return ""
}

func (r *Repo) defaultBranchName() string {
	if ref := r.git("symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD"); strings.HasPrefix(ref, "origin/") {
		return strings.TrimPrefix(ref, "origin/")
	}
	for _, name := range []string{"main", "master"} {
		if r.git("rev-parse", "--verify", "--quiet", "refs/remotes/origin/"+name) != "" {
			return name
		}
	}
	return ""
}

func (r *Repo) patchID(hash string) (string, error) {
	show := exec.Command("git", "show", "--format=", "--no-ext-diff", "--patch", hash)
	show.Dir = r.Root
	patch := exec.Command("git", "patch-id", "--stable")
	patch.Dir = r.Root

	var errOut bytes.Buffer
	show.Stderr = &errOut
	patch.Stderr = &errOut
	pr, err := show.StdoutPipe()
	if err != nil {
		return "", err
	}
	var out bytes.Buffer
	patch.Stdin = pr
	patch.Stdout = &out
	if err := patch.Start(); err != nil {
		return "", err
	}
	if err := show.Start(); err != nil {
		return "", err
	}
	if err := show.Wait(); err != nil {
		_ = pr.Close()
		_ = patch.Wait()
		return "", fmt.Errorf("git show: %w %s", err, strings.TrimSpace(errOut.String()))
	}
	_ = pr.Close()
	if err := patch.Wait(); err != nil {
		return "", fmt.Errorf("git patch-id: %w %s", err, strings.TrimSpace(errOut.String()))
	}
	fields := strings.Fields(out.String())
	if len(fields) == 0 {
		return "", nil
	}
	return fields[0], nil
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
