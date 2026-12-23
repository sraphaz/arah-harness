// Package cart holds what a customer wants to buy.
package cart

import "errors"

// ErrQuantity means the quantity is below one.
var ErrQuantity = errors.New("quantity must be at least 1")

// Cart maps SKU to quantity.
type Cart struct{ items map[string]int }

// New returns an empty cart.
func New() *Cart { return &Cart{items: map[string]int{}} }

// Add puts qty units of sku in the cart.
func (c *Cart) Add(sku string, qty int) error {
	if qty < 1 {
		return ErrQuantity
	}
	c.items[sku] += qty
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
