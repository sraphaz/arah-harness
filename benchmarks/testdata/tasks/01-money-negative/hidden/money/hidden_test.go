package money

import "testing"

func TestHidden(t *testing.T) {
	if got := Format(-5); got != "-R$ 0,05" {
		t.Errorf("Format(-5) = %v", got)
	}
	if got := Format(-1234); got != "-R$ 12,34" {
		t.Errorf("Format(-1234) = %v", got)
	}
	if got := Format(0); got != "R$ 0,00" {
		t.Errorf("Format(0) = %v", got)
	}
}
