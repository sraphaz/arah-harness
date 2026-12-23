// Package money represents amounts in cents.
package money

import "fmt"

// Cents is an amount in 1/100 of a real.
type Cents int64

// Format renders an amount as "R$ 12,34".
func Format(c Cents) string {
	if c < 0 {
		return "-" + Format(-c)
	}
	return fmt.Sprintf("R$ %d,%02d", c/100, c%100)
}
