# Mounted Support Route Contracts

The Express runtime's mounted report endpoints alias support issue handlers, so route imports—not similarly named unused controller exports—define the Go compatibility contract.

## What Happened

For nyle_store T025, `index.js` mounts `reportRoutes.js`, which imports create/list/resolve functions from `supportController.js`; it does not import `reportController.js`. The Go handlers therefore preserve report create/list/resolve as support issue flows, including category validation, duplicate-open checks, filtered admin reads, resolution updates, and receipt/resolution email effects. All 14 mounted paths were added to the existing public-content route registrar.

Review notifications are best-effort asynchronous sends. They must use a bounded context independent of `http.Request.Context()`, which is canceled after the response. Existing `faqs`, `reported_issues`, and `store_reviews` tables are queried without introducing schema changes.

## Takeaway

Before porting a route module, inspect its imports and runtime mount in `index.js`; don't infer active behavior from unused controller exports. Keep same-domain support routes in the public-content registrar, wrap admin routes with the established verifier, parameterize query filters, and detach asynchronous notifications from request lifetime.

## History
- 2026-12-04 (nyle_store/T025): initial
