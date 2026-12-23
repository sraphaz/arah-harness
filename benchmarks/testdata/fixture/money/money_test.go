package money

import "testing"

func TestFormat(t *testing.T) {
	if got := Format(1234); got != "R$ 12,34" {
		t.Fatal(got)
	}
}
