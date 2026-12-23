package pricing

import "testing"

func TestHidden(t *testing.T) {
	if got := Discount(5, 10); got != 5 {
		t.Errorf("Discount(5, 10) = %v", got)
	}
	if got := Discount(3, 50); got != 2 {
		t.Errorf("Discount(3, 50) = %v", got)
	}
	if got := Discount(999, 33); got != 669 {
		t.Errorf("Discount(999, 33) = %v", got)
	}
	if got := Discount(100, 150); got != 0 {
		t.Errorf("Discount(100, 150) = %v", got)
	}
	if got := Discount(100, -5); got != 100 {
		t.Errorf("Discount(100, -5) = %v", got)
	}
	if got := Discount(1000, 10); got != 900 {
		t.Errorf("Discount(1000, 10) = %v", got)
	}
}
