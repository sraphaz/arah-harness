// Package money represents amounts in cents.
package money

import "fmt"

// Cents is an amount in 1/100 of a real.
type Cents int64

// Format renders an amount as "R$ 12,34".
func Format(c Cents) string {
	s := fmt.Sprint(int64(c / 100))
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "." + s[i:]
	}
	return fmt.Sprintf("R$ %s,%02d", s, c%100)
}
