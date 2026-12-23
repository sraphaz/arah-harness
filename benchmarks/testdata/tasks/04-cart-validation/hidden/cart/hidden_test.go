package cart

import (
	"errors"
	"testing"
)

func TestHidden(t *testing.T) {
	c := New()
	for _, q := range []int{0, -1} {
		if err := c.Add("a", q); !errors.Is(err, ErrQuantity) {
			t.Fatalf("qty %d: %v", q, err)
		}
	}
	if len(c.Items()) != 0 {
		t.Fatal(c.Items())
	}
	if err := c.Add("a", 2); err != nil || c.Quantity("a") != 2 {
		t.Fatal(err)
	}
}
