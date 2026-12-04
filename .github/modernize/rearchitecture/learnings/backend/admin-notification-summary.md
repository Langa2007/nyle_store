# Admin Notification Summary

The Go admin summary belongs in `internal/admin` and should require injected admin authorization before performing count queries.

## What Happened
For nyle_store T023, the mounted Express route counted six open/pending work queues but had no route-level authorization. The project specification requires admin authorization, so the Go service requires middleware and uses the existing admin verifier; this source/spec contract difference was sent to the coordinator for explicit parity-test handling. A single PostgreSQL SELECT with scalar count subqueries preserves the response counts while keeping the route query-only.

## Takeaway
For additional Go admin routes, use `platform.RouteRegistrar` wiring, make the authorization dependency mandatory, preserve source JSON names/status/error text, and record any source-vs-spec access difference before the Express comparison tests.

## History
- 2026-12-04 (nyle_store/T023): initial
