# Admin Management Registrar

Implement admin management endpoints as an independently constructed `RouteRegistrar` with mandatory admin authorization and injected search/action limiters.

## What Happened
For nyle_store T022, vendor, user, category, order, and hero-slide CRUD routes were composed through `platform.NewHandler`. SQL-mocked HTTP tests verified route mounting and authorization without requiring production credentials. Dynamic hero-slide updates use a fixed field allowlist, and user deletion locks the record and performs token cleanup plus deletion in one transaction. Multipart image handling remains a separate integration concern owned by T028.

## Takeaway
Keep admin domains in `internal/admin`; require the verifier in the constructor, preserve source-level public exceptions such as category listing, and inject route-specific limiter middleware. Use `httptest` against the composed handler and SQL mocks for endpoint contracts. Do not treat adjacent `/api/admin/vendors/...` product paths as covered by vendor CRUD; verify their owning controllers and T031 manifest.

## History
- 2026-12-04 (nyle_store/T022): initial
