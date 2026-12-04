# Cloudinary and Resend Provider Boundary

Keep external media/email APIs behind injected adapters, with server-side credentials and deterministic local test doubles.

## What Happened

For nyle_store T028, product/vendor/category/hero multipart uploads were wired to a Cloudinary Upload API adapter and existing email workflows share one configured Resend sender. The adapter enforces image type/size constraints and validates returned HTTPS URLs; the sender and media provider are constructed in bootstrap and injected into domain services. Tests use local HTTP servers or fakes, not real provider credentials.

## Takeaway

Keep provider APIs outside route handlers and inject narrow clients. Do not silently drop uploaded files; return an explicit unavailable/error response if provider configuration is incomplete. Preserve source-specific email failure semantics, and make product status notifications best-effort only after the database state change succeeds. Never log or commit provider credentials.

## History
- 2026-12-04 (nyle_store/T028): initial
