package orders

import (
	"errors"
	"testing"

	"shop/cart"
	"shop/inventory"
	"shop/money"
)

func TestHidden(t *testing.T) {
	prices := map[string]money.Cents{"a": 100, "b": 250}
	for n := 0; n < 50; n++ { // map order is random
		inv := inventory.New(map[string]int{"a": 5, "b": 1, "z": 9})
		fail := func(items map[string]int, want error) {
			t.Helper()
			c := cart.New()
			for k, v := range items {
				_ = c.Add(k, v)
			}
			o, total, err := Checkout(c, prices, inv)
			if !errors.Is(err, want) || o != nil || total != 0 {
				t.Fatal(o, total, err)
			}
			if inv.Free("a") != 5 || inv.Free("b") != 1 || inv.Free("z") != 9 {
				t.Fatal("stock stayed reserved")
			}
		}
		fail(nil, ErrEmpty)
		fail(map[string]int{"a": 1, "z": 1}, ErrPrice)
		fail(map[string]int{"a": 1, "b": 2}, inventory.ErrStock)
		c := cart.New()
		_ = c.Add("a", 2)
		_ = c.Add("b", 1)
		o, total, err := Checkout(c, prices, inv)
		if err != nil || total != 450 || o.Status != "new" || inv.Free("a") != 3 || inv.Free("b") != 0 {
			t.Fatal(o, total, err)
		}
	}
}
