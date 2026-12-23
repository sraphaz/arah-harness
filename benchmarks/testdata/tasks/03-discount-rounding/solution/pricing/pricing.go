// Package pricing applies discounts.
package pricing

import "shop/money"

// Discount returns price reduced by pct percent.
func Discount(price money.Cents, pct int) money.Cents {
	pct = min(max(pct, 0), 100)
	return (price*money.Cents(100-pct) + 50) / 100
}
