// Package yamlx decodes the YAML people write by hand in harness repositories.
package yamlx

import (
	"bytes"
	"os"
	"regexp"

	"gopkg.in/yaml.v3"
)

// Globs such as `- **/api/**` are common in manifests, but a plain scalar cannot
// start with '*'. The PowerShell reader accepted them, so quote them first.
var bareGlob = regexp.MustCompile(`(?m)^(\s*(?:-\s+)+)(\*[^\s'"#]*)([ \t]*(?:#.*)?\r?)$`)

// Unmarshal is yaml.Unmarshal with tolerance for a BOM and unquoted leading globs.
func Unmarshal(raw []byte, out any) error {
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	// Valid YAML is never touched: aliases and block text can also start with '*'.
	var probe yaml.Node
	if yaml.Unmarshal(raw, &probe) != nil {
		raw = bareGlob.ReplaceAll(raw, []byte(`$1"$2"$3`))
	}
	return yaml.Unmarshal(raw, out)
}

// Read decodes a file.
func Read(file string, out any) error {
	raw, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	return Unmarshal(raw, out)
}
