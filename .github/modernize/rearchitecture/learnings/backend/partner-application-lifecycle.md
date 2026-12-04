# Partner Application Lifecycle

Keep the partner application lifecycle in a dedicated Go route registrar using the existing schema, injected admin auth, and an injected email sender.

## What Happened

For nyle_store/T031.3, the four mounted `/api/partners` routes were implemented in `internal/vendor/partners.go`. The legacy controller requires contact before approval/rejection/termination notice, stores a 14-day termination deadline, finalizes expired notices when listing, awaits-but-does-not-fail submission on confirmation-email errors, and sends status email effects asynchronously. Focused HTTP/SQL-mock tests verified these rules without schema changes.

## Takeaway

Keep the partner flow independent behind `RouteRegistrar`; derive `contacted_by` from the already-verified admin claims; preserve the distinction between blocking the response on state changes and best-effort email delivery. Keep termination processing in the existing status/list operations rather than inventing unmounted routes.

## History
- 2026-12-04 (nyle_store/T031.3): initial
