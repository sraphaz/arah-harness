// Package orders controls the order lifecycle.
package orders

import "errors"

// ErrTransition means the status change is not allowed.
var ErrTransition = errors.New("transition not allowed")

// Status of an order: new, paid, shipped or cancelled.
type Status string

// Order is a customer order.
type Order struct{ Status Status }

// New returns an order that waits for payment.
func New() *Order { return &Order{Status: "new"} }

// Move changes the order status.
func (o *Order) Move(to Status) error {
	switch [2]Status{o.Status, to} {
	case [2]Status{"new", "paid"}, [2]Status{"new", "cancelled"}, [2]Status{"paid", "shipped"}, [2]Status{"paid", "cancelled"}:
	default:
		return ErrTransition
	}
	o.Status = to
	return nil
}
