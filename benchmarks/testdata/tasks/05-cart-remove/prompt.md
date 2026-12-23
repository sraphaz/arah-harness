Add `func (c *Cart) Remove(sku string, qty int) error`. It takes units out of the cart and deletes the entry when it reaches zero. When the cart holds fewer than qty units, or qty < 1, it returns a new exported error `ErrRemove` and changes nothing.

Change only files in `cart/`.
