`pricing.Discount` must round the final price half up to the nearest cent. 10% off 5 cents is 4.5, so the result is 5. 50% off 3 cents is 1.5, so 2. A pct below 0 or above 100 must be clamped to that range.

Change only files in `pricing/`.
