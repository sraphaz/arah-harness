// Package cart holds what a customer wants to buy.
package cart

import "errors"

// ErrRemove means the cart does not hold the units to remove.
var ErrRemove = errors.New("cannot remove units")

// Cart maps SKU to quantity.
type Cart struct{ items map[string]int }

// New returns an empty cart.
func New() *Cart { return &Cart{items: map[string]int{}} }

// Add puts qty units of sku in the cart.
func (c *Cart) Add(sku string, qty int) error {
	c.items[sku] += qty
	return nil
}

// Remove takes qty units of sku out of the cart.
func (c *Cart) Remove(sku string, qty int) error {
	if qty < 1 || c.items[sku] < qty {
		return ErrRemove
	}
	if c.items[sku] -= qty; c.items[sku] == 0 {
		delete(c.items, sku)
	}
	return nil
}

// Quantity returns the units of sku in the cart.
func (c *Cart) Quantity(sku string) int { return c.items[sku] }

// Items returns a copy of the cart content.
func (c *Cart) Items() map[string]int {
	out := make(map[string]int, len(c.items))
	for k, v := range c.items {
		out[k] = v
	}
	return out
}
