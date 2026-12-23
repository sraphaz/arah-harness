`Inventory.ReserveAll` leaves partial reservations behind when one item has no stock. Make it all or nothing: on error, every reservation must be as it was before the call.

Change only files in `inventory/`.
