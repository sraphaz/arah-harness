package kernel

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
)

// SameText compares ignoring line endings, a BOM and the PowerShell binary name,
// which `arah install` adapts to the platform.
func SameText(a, b []byte) bool { return bytes.Equal(normalize(a), normalize(b)) }

func normalize(raw []byte) []byte {
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	raw = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
	return bytes.ReplaceAll(raw, []byte(`"powershell -NoProfile`), []byte(`"pwsh -NoProfile`))
}

// EmbeddedFile returns one file of the kernel in this binary.
func EmbeddedFile(name string) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(embeddedZip), int64(len(embeddedZip)))
	if err != nil {
		return nil, err
	}
	f, err := zr.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

// InstalledDrift compares the kernel files of a project with this binary.
func InstalledDrift(target string) ([]Drift, error) {
	zr, err := zip.NewReader(bytes.NewReader(embeddedZip), int64(len(embeddedZip)))
	if err != nil {
		return nil, fmt.Errorf("embedded kernel: %w", err)
	}
	var out []Drift
	for _, f := range zr.File {
		if f.Name == "manifest.json" || f.FileInfo().IsDir() {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		want, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			return nil, err
		}
		got, err := os.ReadFile(filepath.Join(target, filepath.FromSlash(f.Name)))
		if os.IsNotExist(err) {
			out = append(out, Drift{Path: f.Name, Reason: "missing"})
		} else if err != nil {
			return nil, err
		} else if !SameText(want, got) {
			out = append(out, Drift{Path: f.Name, Reason: "modified"})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}
