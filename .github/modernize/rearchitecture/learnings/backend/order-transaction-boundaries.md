# Order Transaction Boundaries

Keep stock locking, order creation, item persistence, and inventory decrement in the same PostgreSQL transaction when porting customer checkout.

## What Happened
For nyle_store T015, the Express model locks products with `FOR UPDATE`, calculates totals, inserts the order and items, decrements stock, and commits as one unit. The Go port retained this ordering and tests rollback on insufficient stock. The customer list source queried `total` although the model stores `total_amount`; the Go query aliases `total_amount AS total` to retain the intended response key.

## Takeaway
Use parameterized SQL, lock each product before validating its available stock, and rollback on any failure before commit. Preserve existing tables; do not introduce order schema migrations merely to accommodate a handler. Register the routes through the shared `platform.RouteRegistrar` wiring.

## History
- 2026-12-04 (nyle_store/T015): initial
