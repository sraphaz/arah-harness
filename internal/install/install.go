// Package install bootstraps the harness in a repository without PowerShell.
// It mirrors cli/init.ps1; keep both in sync until the PowerShell CLI is retired.
package install

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/sraphaz/arah-harness/internal/kernel"
)

// Options controls Install and Update.
type Options struct {
	Target  string
	Name    string
	Version string
	Force   bool
	Minimal bool
	Assets  fs.FS
}

// Report lists what changed, relative to the target.
type Report struct {
	KernelFiles int      `json:"kernel_files"`
	Written     []string `json:"written"`
	Kept        []string `json:"kept"`
	Mode        string   `json:"mode"`
	Notes       []string `json:"notes,omitempty"`
}

var projectName = regexp.MustCompile(`^[^"\\\x00-\x1f]+$`)

// IsHarnessRepo reports whether dir is the arah-harness source tree.
func IsHarnessRepo(dir string) bool {
	_, a := os.Stat(filepath.Join(dir, filepath.FromSlash(kernel.ManifestRel)))
	_, b := os.Stat(filepath.Join(dir, "cmd", "arah", "main.go"))
	return a == nil && b == nil
}

func prepare(o *Options) error {
	st, err := os.Stat(o.Target)
	if err != nil {
		return err
	}
	if !st.IsDir() {
		return fmt.Errorf("%s is not a directory", o.Target)
	}
	if IsHarnessRepo(o.Target) {
		return fmt.Errorf("target is the arah-harness source tree; edit the sources and run `arah kernel sync`")
	}
	if o.Name == "" {
		o.Name = filepath.Base(o.Target)
	}
	if !projectName.MatchString(o.Name) {
		return fmt.Errorf("project name has characters that are not allowed in arah.config.yaml")
	}
	// kernel.Install checks only the final file, so refuse linked folders up front.
	for _, d := range []string{".agents", ".skills", ".cursor", ".arah", "scripts"} {
		if err := noSymlink(o.Target, d); err != nil {
			return err
		}
	}
	return nil
}

// noSymlink fails when rel, or any folder on the way to it, is a symbolic link:
// writing through it could change files outside the repository.
func noSymlink(root, rel string) error {
	p := root
	for _, seg := range strings.Split(path.Clean(filepath.ToSlash(rel)), "/") {
		p = filepath.Join(p, seg)
		fi, err := os.Lstat(p)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to write through symlink: %s", rel)
		}
	}
	return nil
}

// Install writes the kernel, templates, schemas and version pin.
// Existing files are kept unless Force is set.
func Install(o Options) (*Report, error) {
	if err := prepare(&o); err != nil {
		return nil, err
	}
	rep := &Report{Mode: "full"}
	if o.Minimal {
		rep.Mode = "minimal"
	}
	if err := o.kernelAndSchemas(rep); err != nil {
		return nil, err
	}
	files := [][2]string{
		{"templates/arah.config.yaml", "arah.config.yaml"},
		{"templates/AGENTS.md.tpl", "AGENTS.md"},
		{"templates/docs/specs/_template.spec.yaml", "docs/specs/_template.spec.yaml"},
		{"templates/github/workflows/agents-validate.yml", ".github/workflows/agents-validate.yml"},
		{"templates/github/workflows/harness-update-check.yml", ".github/workflows/harness-update-check.yml"},
	}
	for _, f := range files {
		src, dst := f[0], f[1]
		raw, err := fs.ReadFile(o.Assets, src)
		if err != nil {
			return nil, err
		}
		raw = bytes.ReplaceAll(raw, []byte("{{PROJECT_NAME}}"), []byte(o.Name))
		raw = bytes.ReplaceAll(raw, []byte("{{HARNESS_VERSION}}"), []byte(o.Version))
		if dst == "arah.config.yaml" && o.Minimal {
			raw = append(bytes.TrimRight(raw, "\n"), []byte(minimalBlock)...)
		}
		if err := o.write(rep, dst, raw, o.Force); err != nil {
			return nil, err
		}
	}
	for _, d := range []string{"docs/_meta", ".agents/domain", ".agents/specialists"} {
		if err := os.MkdirAll(filepath.Join(o.Target, filepath.FromSlash(d)), 0o755); err != nil {
			return nil, err
		}
	}
	return rep, o.finish(rep)
}

// Update re-applies the kernel and schemas and moves the pin.
// Project config, AGENTS.md and the install mode are preserved.
func Update(o Options) (*Report, error) {
	if err := prepare(&o); err != nil {
		return nil, err
	}
	pin, err := os.ReadFile(filepath.Join(o.Target, ".arah-version"))
	if err != nil {
		return nil, fmt.Errorf("no .arah-version in target; run `arah install` first")
	}
	rep := &Report{Mode: "full"}
	if m := regexp.MustCompile(`(?m)^mode:\s*(\S+)`).FindSubmatch(pin); m != nil {
		rep.Mode = string(m[1])
	}
	if err := o.kernelAndSchemas(rep); err != nil {
		return nil, err
	}
	if !o.Force {
		// The pin says which kernel is installed; old files were kept, so it must not move.
		if m := regexp.MustCompile(`(?m)^version:\s*(\S+)`).FindSubmatch(pin); m != nil {
			o.Version = string(m[1])
		}
		rep.Notes = append(rep.Notes, "only missing files were added and the version pin was kept; use --force to apply this version")
	}
	return rep, o.finish(rep)
}

func (o Options) kernelAndSchemas(rep *Report) error {
	hooks := filepath.Join(o.Target, ".cursor", "hooks.json")
	_, hadHooks := os.Stat(hooks)
	n, err := kernel.Install(o.Target, nil, kernel.InstallOptions{Force: o.Force})
	if err != nil {
		return err
	}
	rep.KernelFiles = n
	if runtime.GOOS != "windows" && (hadHooks != nil || o.Force) {
		if err := portableHooks(hooks, rep); err != nil {
			return err
		}
	}
	return fs.WalkDir(o.Assets, "schemas/arah-harness", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := fs.ReadFile(o.Assets, p)
		if err != nil {
			return err
		}
		return o.write(rep, p, raw, o.Force)
	})
}

// portableHooks points Cursor hooks at pwsh: `powershell` only exists on Windows.
func portableHooks(file string, rep *Report) error {
	raw, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	raw = bytes.ReplaceAll(raw, []byte(`"powershell -NoProfile`), []byte(`"pwsh -NoProfile`))
	if err := os.WriteFile(file, raw, 0o644); err != nil {
		return err
	}
	if _, err := exec.LookPath("pwsh"); err != nil {
		rep.Notes = append(rep.Notes, "Cursor hooks and TechOrganism commands need PowerShell 7 (pwsh), which was not found; tasks, evidence and MCP work without it")
	}
	return nil
}

func (o Options) write(rep *Report, rel string, raw []byte, overwrite bool) error {
	dst := filepath.Join(o.Target, filepath.FromSlash(rel))
	if err := noSymlink(o.Target, rel); err != nil {
		return err
	}
	if _, err := os.Lstat(dst); err == nil {
		if !overwrite {
			rep.Kept = append(rep.Kept, path.Clean(rel))
			return nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(dst, raw, 0o644); err != nil {
		return err
	}
	rep.Written = append(rep.Written, path.Clean(rel))
	return nil
}

func (o Options) finish(rep *Report) error {
	pin := fmt.Sprintf("harness: arah-harness\nversion: %s\ninstalled: %s\nmode: %s\n",
		o.Version, time.Now().Format("2006-01-02"), rep.Mode)
	if err := o.write(rep, ".arah-version", []byte(pin), true); err != nil {
		return err
	}
	if err := noSymlink(o.Target, ".gitignore"); err != nil {
		return err
	}
	gi := filepath.Join(o.Target, ".gitignore")
	raw, err := os.ReadFile(gi)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if regexp.MustCompile(`(?m)^\s*\.arah/local/`).Match(raw) {
		return nil
	}
	text := string(raw)
	if text != "" {
		text = strings.TrimRight(text, "\r\n") + "\n\n"
	}
	if err := os.WriteFile(gi, []byte(text+ignoreBlock), 0o644); err != nil {
		return err
	}
	rep.Written = append(rep.Written, ".gitignore")
	return nil
}

const ignoreBlock = `# ARAH hot state (do not version)
.arah/local/
.arah/audit/
.arah/observability/
.arah/bus/
.arah/organism/
.cursor/arah-live/
`

const minimalBlock = `

# Minimal install — manifests + gates only. Upgrade: remove this block and run
#   arah regenerate -UpdateKernel
# then arah discover && arah organism bootstrap
organism:
  enabled: false
  mode: minimal
`
