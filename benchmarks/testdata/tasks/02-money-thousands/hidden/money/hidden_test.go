package money

import "testing"

func TestHidden(t *testing.T) {
	if got := Format(123456); got != "R$ 1.234,56" {
		t.Errorf("Format(123456) = %v", got)
	}
	if got := Format(100000000); got != "R$ 1.000.000,00" {
		t.Errorf("Format(100000000) = %v", got)
	}
	if got := Format(99999); got != "R$ 999,99" {
		t.Errorf("Format(99999) = %v", got)
	}
	if got := Format(100000); got != "R$ 1.000,00" {
		t.Errorf("Format(100000) = %v", got)
	}
}
