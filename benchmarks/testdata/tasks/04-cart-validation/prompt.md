`Cart.Add` accepts zero and negative quantities. It must return a new exported error `ErrQuantity` for qty < 1 and leave the cart unchanged, with no entry created for the SKU.

Change only files in `cart/`.
