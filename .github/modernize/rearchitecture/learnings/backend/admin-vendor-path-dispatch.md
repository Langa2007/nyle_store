# Admin Vendor Path Dispatch

When Go ServeMux wildcard patterns overlap without one being more specific, route the mounted shapes through one guarded dispatcher instead of registering conflicting patterns.

## What Happened
For nyle_store T031.4, `GET /api/admin/vendors/details/{id}` and `GET /api/admin/vendors/{vendor_id}/products` overlapped at `/api/admin/vendors/details/products`; ServeMux panicked because neither pattern dominated the other. A single two-segment route dispatches `details/:id` and `:vendor_id/products` based on the literal segment, returning 404 for other matched shapes.

## Takeaway
Before adding method-aware ServeMux patterns, check intersections between literal and wildcard segments. If both routes are valid and incomparable, use one narrow dispatcher and set the expected path values before delegating to the established handlers.

## History
- 2026-12-04 (nyle_store/T031.4): initial
