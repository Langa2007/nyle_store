# Location Route Authentication Contract

The legacy location endpoints use a distinct JWT cookie/header contract and do not enforce an administrator role.

## What Happened

For nyle_store T014, `routes/locationRoutes.js` applies `middleware/adminAuth.js#authMiddleware`, which reads the `adminAccessToken` cookie or a bearer token, validates the JWT, and does not require `is_admin`. Reusing the Go `UserAuth` middleware would have rejected the existing cookie and changed route behavior. The Go location module therefore receives a dedicated auth middleware while keeping location SQL and handlers in `internal/locations`.

## Takeaway

Before sharing authentication middleware across migrated route families, compare the exact source cookie/header lookup, authorization checks, and error response. Inject the compatible middleware into a bounded service module rather than silently broadening or narrowing access rules.

## History
- 2026-12-04 (nyle_store/T014): initial
