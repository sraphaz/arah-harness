package orders

import (
	"errors"
	"testing"
)

func TestHidden(t *testing.T) {
	ok := map[[2]Status]bool{{"new", "paid"}: true, {"new", "cancelled"}: true, {"paid", "shipped"}: true, {"paid", "cancelled"}: true}
	all := []Status{"new", "paid", "shipped", "cancelled", "other"}
	for _, from := range all {
		for _, to := range all {
			o := &Order{Status: from}
			err := o.Move(to)
			if ok[[2]Status{from, to}] {
				if err != nil || o.Status != to {
					t.Errorf("%s→%s: %v", from, to, err)
				}
			} else if !errors.Is(err, ErrTransition) || o.Status != from {
				t.Errorf("%s→%s accepted", from, to)
			}
		}
	}
}
