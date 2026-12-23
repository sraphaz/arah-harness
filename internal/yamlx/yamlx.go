// Package yamlx decodes the YAML people write by hand in harness repositories.
package yamlx

import (
	"bytes"
	"os"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// Globs such as `- **/api/**` are common in manifests, but a plain scalar cannot
// start with '*'. The PowerShell reader accepted them, so quote them first.
var bareGlob = regexp.MustCompile(`^(\s*(?:-\s+)+)(\*[^\s'"#]*)([ \t]*(?:#.*)?)$`)

// Unmarshal is yaml.Unmarshal with tolerance for a BOM and unquoted leading globs.
func Unmarshal(raw []byte, out any) error {
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	if err := yaml.Unmarshal(raw, out); err == nil {
		return nil
	} else {
		fixed := quoteBareGlobs(raw)
		if bytes.Equal(fixed, raw) {
			return err
		}
		return yaml.Unmarshal(fixed, out)
	}
}

// Read decodes a file.
func Read(file string, out any) error {
	raw, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	return Unmarshal(raw, out)
}

func quoteBareGlobs(raw []byte) []byte {
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	blockIndent := -1
	for i, line := range lines {
		if blockIndent >= 0 && strings.TrimSpace(line) != "" && indent(line) <= blockIndent {
			blockIndent = -1
		}
		if blockIndent < 0 {
			if m := bareGlob.FindStringSubmatch(line); len(m) > 0 && looksLikeBareGlob(m[2]) {
				lines[i] = m[1] + `"` + m[2] + `"` + m[3]
				line = lines[i]
			}
			if isBlockScalar(line) {
				blockIndent = indent(line)
			}
		}
	}
	return []byte(strings.Join(lines, "\n"))
}

func looksLikeBareGlob(token string) bool {
	if !strings.HasPrefix(token, "*") {
		return false
	}
	rest := token[1:]
	if rest == "" {
		return false
	}
	for _, r := range rest {
		if (r < '0' || r > '9') && (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') && r != '_' && r != '-' {
			return true
		}
	}
	return false
}

func isBlockScalar(line string) bool {
	line = strings.TrimRight(line, " \t")
	if strings.HasSuffix(line, "|") || strings.HasSuffix(line, ">") {
		return true
	}
	for _, suffix := range []string{"|-", "|+", ">-", ">+"} {
		if strings.HasSuffix(line, suffix) {
			return true
		}
	}
	return false
}

func indent(line string) int {
	return len(line) - len(strings.TrimLeft(line, " \t"))
}
