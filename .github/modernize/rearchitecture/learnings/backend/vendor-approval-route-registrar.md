# Vendor Approval Route Registrar

The mounted `/api/vendors` approval routes need a separate admin-authenticated registrar from the vendor-authenticated product service.

## What Happened

For nyle_store T031.2, the active `routes/vendorRoutes.js` declares a pending-vendor list and approve/reject updates behind `verifyAdmin`, with separate search/admin-action limiters and best-effort status email. The existing `internal/vendor.Service` is for vendor-authenticated product operations, so the approval paths were added through a dedicated `ApprovalService` composed by `cmd/api/main.go`. SQL-mocked HTTP tests preserve the active router response semantics.

## Takeaway

Use the mounted Express router as the contract source; don't port a similarly named unmounted `/api/vendors/me` route. Keep admin approval handlers separate from vendor-self-service handlers, inject admin auth, limiters, and the shared email sender, and preserve the source behavior that email-provider failures do not change the route response.

## History
- 2026-12-04 (nyle_store/T031.2): initial
