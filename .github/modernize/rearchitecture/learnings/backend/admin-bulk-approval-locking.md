# Admin Bulk Approval Locking

Bulk product approvals must lock selected pending products and vendor quota rows before validating and updating counts in one transaction.

## What Happened
For nyle_store T031.4, the mounted bulk approval route checks each vendor's current approved-product count against its limit and approves several products in one request. The Go handler locks pending products, locks vendor rows in sorted ID order, validates the combined count, updates products and vendor counters, and commits atomically.

## Takeaway
Preserve the vendor product-limit invariant across concurrent single and bulk approvals: acquire product locks before vendor locks, order vendor locks deterministically, validate while locked, and update product state and vendor counters in the same transaction. Keep invalid IDs and over-limit cases explicit in HTTP tests.

## History
- 2026-12-04 (nyle_store/T031.4): initial
