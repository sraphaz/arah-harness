// Package orders controls the order lifecycle.
package orders

import (
	"errors"

	"shop/cart"
	"shop/inventory"
	"shop/money"
)

// ErrTransition means the status change is not allowed.
var ErrTransition = errors.New("transition not allowed")

// ErrEmpty means the cart has no items.
var ErrEmpty = errors.New("cart is empty")

// ErrPrice means an item has no price.
var ErrPrice = errors.New("item without price")

// Checkout reserves the cart and returns the new order with its total.
func Checkout(c *cart.Cart, prices map[string]money.Cents, inv *inventory.Inventory) (*Order, money.Cents, error) {
	items := c.Items()
	if len(items) == 0 {
		return nil, 0, ErrEmpty
	}
	var total money.Cents
	for sku, qty := range items {
		p, ok := prices[sku]
		if !ok {
			return nil, 0, ErrPrice
		}
		if inv.Free(sku) < qty {
			return nil, 0, inventory.ErrStock
		}
		total += p * money.Cents(qty)
	}
	if err := inv.ReserveAll(items); err != nil {
		return nil, 0, err
	}
	return New(), total, nil
}

// Status of an order: new, paid, shipped or cancelled.
type Status string

// Order is a customer order.
type Order struct{ Status Status }

// New returns an order that waits for payment.
func New() *Order { return &Order{Status: "new"} }

// Move changes the order status.
func (o *Order) Move(to Status) error {
	o.Status = to
	return nil
}
