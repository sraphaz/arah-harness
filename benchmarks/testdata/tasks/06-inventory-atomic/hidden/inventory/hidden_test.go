package inventory

import (
	"errors"
	"testing"
)

func TestHidden(t *testing.T) {
	for n := 0; n < 50; n++ { // map order is random
		i := New(map[string]int{"a": 5, "b": 5, "c": 1})
		_ = i.Reserve("a", 1)
		if err := i.ReserveAll(map[string]int{"a": 2, "b": 2, "c": 2}); !errors.Is(err, ErrStock) {
			t.Fatal(err)
		}
		if i.Free("a") != 4 || i.Free("b") != 5 || i.Free("c") != 1 {
			t.Fatal(i.Free("a"), i.Free("b"), i.Free("c"))
		}
		if err := i.ReserveAll(map[string]int{"a": 4, "b": 1}); err != nil || i.Free("a") != 0 {
			t.Fatal(err)
		}
	}
}
