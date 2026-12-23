`Order.Move` accepts any status. Allow only new→paid, new→cancelled, paid→shipped and paid→cancelled. Anything else, including a move to the current status, returns `ErrTransition` and keeps the status.

Change only files in `orders/`.
