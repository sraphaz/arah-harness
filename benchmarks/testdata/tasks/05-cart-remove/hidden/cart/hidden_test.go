package cart

import (
	"errors"
	"testing"
)

func TestHidden(t *testing.T) {
	c := New()
	_ = c.Add("a", 3)
	if err := c.Remove("a", 1); err != nil || c.Quantity("a") != 2 {
		t.Fatal(err, c.Quantity("a"))
	}
	for _, q := range []int{3, 0, -2} {
		if err := c.Remove("a", q); !errors.Is(err, ErrRemove) || c.Quantity("a") != 2 {
			t.Fatalf("qty %d: %v, left %d", q, err, c.Quantity("a"))
		}
	}
	if err := c.Remove("ghost", 1); !errors.Is(err, ErrRemove) {
		t.Fatal(err)
	}
	if err := c.Remove("a", 2); err != nil || len(c.Items()) != 0 {
		t.Fatal(err, c.Items())
	}
}
