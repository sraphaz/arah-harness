package inventory

import (
	"errors"
	"testing"
)

func TestHidden(t *testing.T) {
	i := New(map[string]int{"a": 5})
	_ = i.Reserve("a", 2)
	for _, q := range []int{3, 0, -1} {
		if err := i.Release("a", q); !errors.Is(err, ErrRelease) || i.Free("a") != 3 {
			t.Fatalf("qty %d: %v free %d", q, err, i.Free("a"))
		}
	}
	if err := i.Release("a", 2); err != nil || i.Free("a") != 5 {
		t.Fatal(err)
	}
}
