`Inventory.Release` can release more units than were reserved, which creates stock out of nothing. It must return a new exported error `ErrRelease` when qty < 1 or qty is above the reserved units, and change nothing.

Change only files in `inventory/`.
