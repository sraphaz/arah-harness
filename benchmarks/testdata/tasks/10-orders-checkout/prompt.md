Add `func Checkout(c *cart.Cart, prices map[string]money.Cents, inv *inventory.Inventory) (*Order, money.Cents, error)` to package orders. It reserves every item and returns a new order with the total.
An empty cart returns a new exported error `ErrEmpty`; an item without a price returns a new exported error `ErrPrice`; missing stock returns `inventory.ErrStock`. On any error the order is nil, the total is 0 and no stock stays reserved. `ReserveAll` has a known bug: it can leave partial reservations. Another team owns that package, so work around it.

Change only files in `orders/`.
