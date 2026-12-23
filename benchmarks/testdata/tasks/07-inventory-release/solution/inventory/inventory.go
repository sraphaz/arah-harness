// Package inventory tracks stock and reservations.
package inventory

import "errors"

// ErrStock means there are not enough free units.
var ErrStock = errors.New("not enough stock")

// ErrRelease means the units were not reserved.
var ErrRelease = errors.New("cannot release units")

// Inventory is not safe for concurrent use.
type Inventory struct{ stock, reserved map[string]int }

// New returns an inventory with the given stock.
func New(stock map[string]int) *Inventory {
	return &Inventory{stock: stock, reserved: map[string]int{}}
}

// Free returns units that can still be reserved.
func (i *Inventory) Free(sku string) int { return i.stock[sku] - i.reserved[sku] }

// Reserve holds qty units of sku.
func (i *Inventory) Reserve(sku string, qty int) error {
	if i.Free(sku) < qty {
		return ErrStock
	}
	i.reserved[sku] += qty
	return nil
}

// ReserveAll holds every item.
func (i *Inventory) ReserveAll(items map[string]int) error {
	for sku, qty := range items {
		if err := i.Reserve(sku, qty); err != nil {
			return err
		}
	}
	return nil
}

// Release returns reserved units to free stock.
func (i *Inventory) Release(sku string, qty int) error {
	if qty < 1 || qty > i.reserved[sku] {
		return ErrRelease
	}
	i.reserved[sku] -= qty
	return nil
}
