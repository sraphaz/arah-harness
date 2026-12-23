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
	o.Status = to
	return nil
}
