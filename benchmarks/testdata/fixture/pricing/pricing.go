// Package pricing applies discounts.
package pricing

import "shop/money"

// Discount returns price reduced by pct percent.
func Discount(price money.Cents, pct int) money.Cents {
	return price - price*money.Cents(pct)/100
}
