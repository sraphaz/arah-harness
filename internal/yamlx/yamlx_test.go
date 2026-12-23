package yamlx

import "testing"

func TestBareGlobs(t *testing.T) {
	var v struct {
		Paths []string
		Note  string
	}
	if err := Unmarshal([]byte("\xef\xbb\xbfpaths:\n  - **/api/**\r\n  - *.go # x\n"), &v); err != nil {
		t.Fatal(err)
	}
	if v.Paths[0] != "**/api/**" || v.Paths[1] != "*.go" {
		t.Fatalf("%q", v.Paths)
	}
	if err := Unmarshal([]byte("base: &b src\npaths:\n  - *b\nnote: |\n  - *keep*\n"), &v); err != nil {
		t.Fatal(err)
	}
	if v.Paths[0] != "src" || v.Note != "- *keep*\n" {
		t.Fatalf("valid YAML was rewritten: %+v", v)
	}
}
