## [T023] Port admin notifications and summary routes
- Codebase/domain discoveries: The mounted admin summary source is `GET /api/admin/notifications/summary` and aggregates pending vendors, pending/termination-notice partners, pending orders, open support messages, open reported issues, and pending reviews. The vendor notification summary was already ported by T008.
- Wrong assumptions and corrections: The Express admin summary has no route-level authorization despite the spec's admin authorization requirement; Go uses the established admin verifier and the difference is escalated for T032 contract resolution.
- Debugging dead-ends and what actually worked: A first focused verification command ran from the repository root and failed because Go's module is under `backend-go/`; rerunning with `cd backend-go` passed. The focused admin tests/vet still pass; the full Go snapshot is blocked by in-progress `internal/content` / `internal/publiccontent` compilation, escalated without editing those packages.
- Techniques/patterns worth reusing: Inject route registration services into `platform.NewHandler`; require authorization middleware at service construction; aggregate count-only summary metrics in one scalar-subquery SELECT and exercise the mounted route through `httptest` + SQL mocks.
- Learnings consumed: [(none)]

## [T015] Port customer order APIs and transaction boundaries
- Codebase/domain discoveries: The mounted order routers expose eight method/path pairs across `/api/orders` and `/api/customer/orders`; order creation must retain row-level stock locks and atomic item/stock writes.
- Wrong assumptions and corrections: The customer list controller asks for `total`, while the existing order model stores `total_amount`; the Go query aliases the stored column to the intended response key. The customer create route lacks explicit Express auth middleware but dereferences `req.user`; the Go route uses completed T006 authentication and the difference was escalated for parity review.
- Debugging dead-ends and what actually worked: Package test/build/vet pass; whole-module validation currently fails because concurrent `internal/content` and `internal/publiccontent` code references undefined service/middleware symbols.
- Techniques/patterns worth reusing: Keep lock → validate → insert order → insert lines/decrement stock → commit in one transaction; assert rollback with SQL mocks and test every mounted order method/path through the registered HTTP handler.
- Learnings consumed: [backend/admin-notification-summary] (initial preflight scan found none; the concurrent learning appeared during execution).

## [T014] Port saved locations and preserve cookie preferences
- Codebase/domain discoveries: `locationRoutes.js` mounts POST/GET/DELETE at `/api/location`; its auth middleware reads `adminAccessToken` or bearer JWT and does not check the admin role. Location ownership is user-scoped in SQL. Cookie preferences had already been implemented under T006 and accepted a body `user_id`.
- Wrong assumptions and corrections: the existing Go `UserAuth` uses a different cookie name, so location endpoints require their own legacy-compatible middleware rather than reusing it unchanged.
- Debugging dead-ends and what actually worked: full `go test -race ./...`, `go build ./...`, and `go vet ./...` are blocked by concurrent compile errors in `internal/content`, `internal/vendor`, and `internal/publiccontent`; focused location/auth tests and focused build/vet passed.
- Techniques/patterns worth reusing: isolate location SQL/routes in `internal/locations`, inject authentication middleware, register through the shared HTTP handler, and use SQL mocks to exercise all mounted methods without reading environment secrets.
- Learnings consumed: [(none)]

## [T014] Re-verify location routes and cookie preference compatibility
- Codebase/domain discoveries: T014 source was already implemented and mounted; T014.1 had resolved the prior full-module compile failures. The shared handler tests can validate the `adminAccessToken` cookie and user-role behavior without database credentials.
- Wrong assumptions and corrections: the historical T014 report still said full checks failed and should not be used as current evidence; the current full suite/build/vet pass and the implementation plan/checkpoint already record T014 complete.
- Debugging dead-ends and what actually worked: run Go commands from `backend-go/`; omit `NYLE_TEST_DATABASE_URL` so external-DB cases skip rather than contacting configured services. The composed HTTP handler plus SQL mocks gives successful 201/200 endpoint responses and preserves negative/ownership assertions.
- Techniques/patterns worth reusing: test legacy cookie auth as a first-class mounted contract, not just bearer auth; record top-level test-function pass/skip counts separately from package/no-test-file counts.
- Learnings consumed: [backend/location-route-auth-contract, backend/route-registrar-pattern]

## [T025] Port FAQ, support, reports, and reviews
- Codebase/domain discoveries: `index.js` mounts 14 FAQ/support/report/review method-path pairs. `reportRoutes.js` imports `createSupportMessage`, `listSupportMessages`, and `updateSupportStatus` from `supportController.js`; `reportController.js` is not the active report route contract.
- Wrong assumptions and corrections: the project had no common Go content package at preflight; a concurrent T026 implementation established `internal/publiccontent`, so T025 handlers were integrated there rather than creating duplicate route registrars. Review email notifications must detach from the HTTP request context or the response cancellation can suppress sends.
- Debugging dead-ends and what actually worked: early focused tests uncovered route-guard ordering expectations, SQLmock mismatch from a static SQL literal, and concurrent duplicate limiter wiring; corrected the test assumptions and removed duplicate fields. Final focused tests, full PostgreSQL-enabled race suite, build, and vet all passed.
- Techniques/patterns worth reusing: enumerate mounted route aliases from `index.js` plus route imports before porting; use method-aware `ServeMux` patterns and a registration test; parameterize filters; preserve existing table/schema behavior; use a detached bounded context for best-effort async mail.
- Learnings consumed: [(none)]

## [T017] Port vendor product workflows
- Codebase/domain discoveries: The mounted vendor product router has eight route pairs; the vendor profile `/me` handler is only in the explicitly unmounted `routes/vendors.js`. Product creation also depends on vendor quota fields and optional media/variant behavior.
- Wrong assumptions and corrections: Do not add a Go profile route just because a controller exists; runtime mounts define parity. T028 owns the Cloudinary adapter, so file uploads must not be silently accepted by T017.
- Debugging dead-ends and what actually worked: The T017 httptest/sqlmock suite and package vet pass. Full Go tests and vet fail to compile in concurrent `internal/publiccontent/publiccontent_test.go:248`; all-package build succeeds.
- Techniques worth reusing: Use a dedicated `internal/vendor` registrar with injected `VendorAuth`, derive owner IDs from verified claims, constrain CRUD statements by owner, and register both collection slash forms with ServeMux `{$}`.
- Learnings consumed: [(none)]

## [T026] Port newsletter and public hero routes
- Codebase/domain discoveries: Newsletter has three mounted routes, and only `/api/hero/active` is public; hero slide management belongs to the admin route task. All three saved-location routes are already implemented and mounted by T014, so duplicating them in this batch would panic the shared `ServeMux`.
- Wrong assumptions and corrections: The task wording includes location routes, but `locationRoutes.js` protects all of them and T014 already owns those route pairs. Reuse its implementation and contract evidence instead of adding a second registrar.
- Debugging dead-ends and what actually worked: A concurrent T025 test-file syntax error temporarily blocked the full Go test/vet commands; after the file was repaired, the focused route tests and full `go test ./...`, `go build ./...`, and `go vet ./...` all passed.
- Techniques/patterns worth reusing: Keep public-content SQL additive; seed default hero slides only when the table is empty; inject the email sender and rate-limit/auth middleware; test mounted route behavior with `httptest` and SQL mocks. Keep full route parity claims behind T031's manifest.
- Learnings consumed: [(none)]

## [T013] Port wishlist and recently viewed routes
- Codebase/domain discoveries: Wishlist and recently viewed records require exactly one owner (`user_id` or `session_id`); deployed user IDs may be non-string SQL types. Reads hide unapproved products while counts include stored rows. Recent history is capped at 24.
- Wrong assumptions and corrections: Full Go validation is not clean just because focused commerce/platform tests pass; concurrent edits introduced duplicate vendor route-option fields in `cmd/api/main.go`.
- Debugging dead-ends and what actually worked: An earlier full-suite attempt hit transient syntax errors in commerce/content tests. Focused `go test -race ./internal/commerce ./internal/platform` isolates T013 and currently passes; the latest full run fails at main bootstrap compilation.
- Techniques/patterns worth reusing: Mount services through the `platform.RouteRegistrar` interface; exercise endpoints through `httptest.Server` with SQL mocks; resolve generic user IDs using the existing users table rather than assuming a schema type.
- Learnings consumed: [(none)]

## [T013.1] Resolve shared API bootstrap compile findings
- Codebase/domain discoveries: `backend-go` is the Go module root; the shared bootstrap composes route registrar services in `cmd/api/main.go`. The current `publiccontent.RouteOptions` literal has a single `Search`, `Contact`, and `Report` limiter entry.
- Wrong assumptions and corrections: The duplicate-field compile errors recorded by T013 no longer reproduced in this verification snapshot; no additional source edit was needed. Running a Go package test from the repository root fails module discovery, so run checks from `backend-go/`.
- Debugging dead-ends and what actually worked: Focused commerce/platform race tests, full race tests, all-package build, and all-package vet passed from the module root.
- Techniques/patterns worth reusing: Verify the exact compile failure against current shared bootstrap before editing concurrent route wiring; report T031 as the remaining route coverage gate rather than conflating it with compilation.
- Learnings consumed: [backend/route-registrar-pattern, backend/saved-items-owner-semantics, backend/vendor-product-route-wiring]

## [T014.1] Resolve shared content compile findings and verify Go checks
- Codebase/domain discoveries: The current public support implementation lives in `backend-go/internal/publiccontent`; its `publiccontent.go` defines the service/middleware and `truthy` helper while `support.go` registers T025 routes. The old `internal/content` compile report was stale after T025 integration.
- Wrong assumptions and corrections: Historical compile diagnostics in T014/T015/T017/T023 artifacts did not describe the current shared worktree. Inspect the present package tree and run module-wide checks before making speculative changes.
- Debugging dead-ends and what actually worked: Running `go test` from the repository root failed Go module discovery; running from `backend-go/` passed. Final race suite, all-package build, and vet passed. Five external-DB-dependent tests were skipped after unsetting the test database URL.
- Techniques/patterns worth reusing: Keep the consolidated public-support routes in `internal/publiccontent`; maintain focused SQL-mock route tests, then verify the entire module to catch cross-package wiring regressions.
- Learnings consumed: [backend/mounted-support-route-contracts, backend/route-registrar-pattern, backend/admin-notification-summary]

## [T015] Reverify customer order APIs after shared-package integration
- Codebase/domain discoveries: The order registrar and transaction tests remained integrated; the earlier `internal/content` / `internal/publiccontent` compiler diagnostics were stale after T014.1.
- Wrong assumptions and corrections: T015's old artifact still said pending even though the plan/checkpoint had marked it complete. Current focused and module-wide gates pass, so the artifact was aligned with verified state; T016 live persistence read-back remains separate.
- Debugging dead-ends and what actually worked: `go test -race -count=1 ./internal/commerce`, module-wide `go test -race -count=1 ./...`, `go build ./...`, and `go vet ./...` all pass from `backend-go/`; 10 PostgreSQL-backed cases skip because the test DB variable is unset.
- Techniques/patterns worth reusing: Verify current integrated state before trusting historical compiler errors; keep the mounted eight-route order tests distinct from the pending T031 all-route manifest.
- Learnings consumed: [backend/order-transaction-boundaries, backend/route-registrar-pattern, backend/shared-content-compile-followups]

## [T023] Verify admin summary and assess expanded migration scope
- Codebase/domain discoveries: The current checkpoint still records T023 completed; current full-suite output supersedes T023's old failed shared-package snapshot. The current plan/checkpoint mark T013/T014/T015/T023 complete while the read-only board still labels some as in progress.
- Wrong assumptions and corrections: The request to execute T011–T034 is much broader than this T023 assignment; don't infer current route gaps from T017's earlier 77-pair snapshot because later route work changed coverage.
- Debugging dead-ends and what actually worked: Running Go commands from repository root fails module discovery; `cd backend-go` is required. Focused admin race tests passed (3 tests); final full race suite passed (90, 10 skipped), build and vet passed. One intermediate full JSON test run reported failures that were not reproduced in two subsequent runs; details were not captured.
- Techniques/patterns worth reusing: Keep the Express fallback and T034 docs unchanged until T033/T033.1 pass; treat T031 as the source of truth for current 144-route coverage rather than relying on stale static comparisons.
- Learnings consumed: [backend/admin-notification-summary, backend/route-registrar-pattern, backend/shared-content-compile-followups, backend/order-transaction-boundaries, backend/vendor-product-route-wiring, backend/mounted-support-route-contracts]

## [T013] Reverify wishlist and recently viewed parity
- Codebase/domain discoveries: The existing commerce registrar mounts all eight saved-item routes in the shared application handler; the 24-item recently-viewed cap and text-based `users.id` lookup preserve deployment schema variation.
- Wrong assumptions and corrections: Historical T013 report failures from duplicate shared bootstrap fields were stale; the current full test/build/vet run passes. Source behavior also accepts `product_id: true` as numeric ID 1 and returns a database error for negative recently-viewed limits.
- Debugging dead-ends and what actually worked: Running `gofmt` from repository root failed because paths are module-relative; `cd backend-go` fixed the invocation. Focused contract tests passed (15 test/subtest events); full tests passed 10 packages with 10 DB-backed skips, and full build/vet passed.
- Techniques/patterns worth reusing: Re-run full validation against the current shared worktree instead of treating old compiler reports as current; use mounted HTTP tests to verify route registration and SQL boundaries. Keep T031's 144-route manifest as the authority for global route gaps.
- Learnings consumed: [backend/saved-items-owner-semantics, backend/route-registrar-pattern]

## [T017] Add vendor product variant persistence
- Codebase/domain discoveries: The mounted vendor product router has eight method/path declarations; the product controller writes `product_variants` during create and replacement update, but file upload remains a separate T028 integration. The vendor profile handler is only included by the excluded, unmounted `routes/vendors.js`.
- Wrong assumptions and corrections: Existing artifact language said variants were still missing; current worktree confirmed this was a real gap, so variant writes were added inside the existing product transactions. Old 77-route global gap list was stale and not reused; T031 remains the authority for route-wide coverage.
- Debugging dead-ends and what actually worked: Running Go commands from repository root failed module discovery; `cd backend-go` fixed the invocation. New variant tests failed before implementation, then focused tests passed. Full race suite/build/vet now pass; PostgreSQL-backed test events remain skipped when `NYLE_TEST_DATABASE_URL` is unset.
- Techniques/patterns worth reusing: Parse `variant_data` from either JSON form text or JSON arrays; keep variant deletion/inserts in the same SQL transaction as the product update and verify through mounted HTTP handlers plus SQL mocks.
- Learnings consumed: [backend/vendor-product-route-wiring, backend/route-registrar-pattern, backend/shared-content-compile-followups]

## [T023] Reverify admin notification route and bound broad migration request
- Codebase/domain discoveries: T023 is already implemented and mounted; the plan/checkpoint records seven completed tasks in T011–T034, with T017 partial because media upload remains delegated to T028. The current route-manifest gap list is not available until T031.
- Wrong assumptions and corrections: The older T023 artifact incorrectly said T017 product-variant writes were missing; current T017 evidence/checkpoint confirms those writes are present, so the artifact was corrected. A request to execute all T011–T034 exceeds this T023 backend assignment and spans dependent implementation, tester, and architect tasks; no incomplete task was marked complete.
- Debugging dead-ends and what actually worked: Initial Go commands from repository root failed module discovery; rerun from `backend-go/` succeeded. The fresh focused admin suite (3/3), full race suite (91 passed, 10 DB-dependent skipped), build, and vet all passed.
- Techniques/patterns worth reusing: Treat T031 as the route-gap source of truth; do not reuse prior static unmatched-route snapshots after route additions. Keep T034 cutover docs gated on the still-pending parity and startup tasks.
- Learnings consumed: [backend/admin-notification-summary, backend/location-route-auth-contract, backend/mounted-support-route-contracts, backend/newsletter-public-hero-routes, backend/order-transaction-boundaries, backend/route-registrar-pattern, backend/saved-items-owner-semantics, backend/shared-content-compile-followups, backend/vendor-product-route-wiring]

## [T023.1] Verify admin notification summary route tests and evidence
- Codebase/domain discoveries: The route is exercised via `platform.NewHandler`, not by calling the handler directly; current summary contract tests cover auth denials, all six counts, aggregate total, database failure, and constructor dependencies.
- Wrong assumptions and corrections: Historical full-suite counts are time-bound; the current race run reports 91 passing test events and 10 PostgreSQL-backed skips, with no failures. This verifies the route package and full Go build/test/vet, not the global 144-route manifest.
- Debugging dead-ends and what actually worked: Run Go commands from `backend-go/`; `go test -race -count=1 -v ./internal/admin` confirms three focused cases, and `go test -json` makes conditional skipped integration cases explicit.
- Techniques/patterns worth reusing: Keep endpoint evidence tied to the composed router; distinguish route-level test completeness from T031 global parity and T032 source-versus-Go authorization review.
- Learnings consumed: [backend/admin-notification-summary, backend/route-registrar-pattern, backend/shared-content-compile-followups]

## [T023] Revalidate admin summary and reconcile broader migration scope
- Codebase/domain discoveries: T023 remains complete in the task checkpoint; latest focused admin tests, full Go race tests, build, and vet pass. The route manifest still records 19 uncovered unique method/path pairs across catalog, vendor approval, partner, and admin-vendor operations.
- Wrong assumptions and corrections: Green Go tests/build/vet do not satisfy the all-route assertion, Express parity, end-to-end workflows, startup verification, or the cutover documentation gate. The read-only board and the plan/checkpoint contain status discrepancies; the plan/checkpoint are the task-level evidence updated here.
- Debugging dead-ends and what actually worked: `go test -json` lets test/subtest event counts and database skips be counted without relying on package totals. Run Go commands from `backend-go/`; omit the test DB variable to skip external PostgreSQL cases without accessing application secrets.
- Techniques/patterns worth reusing: Keep Express fallback and T034 docs unchanged until T031–T033.1 prerequisites pass; report current manifest gaps with their audit provenance and do not infer that a checked task box establishes route parity.
- Learnings consumed: [backend/admin-notification-summary, backend/route-registrar-pattern]

## [T012] Port cart read/write/sync behavior
- Codebase/domain discoveries: Five cart route pairs are mounted under `/api/cart`; user/session IDs are client supplied, unknown user IDs fall back to the session cart, and the handlers return product fields joined from the existing schema.
- Wrong assumptions and corrections: A first integration helper used POST for an item update; the mounted contract requires PUT, so the test was corrected and the live PostgreSQL journey rerun.
- Debugging dead-ends and what actually worked: Run Go commands from `backend-go/`; focused race tests, full module race tests/build/vet, and `git diff --check` all pass. The isolated PostgreSQL journey verifies persisted add/read-back/sync/update/delete, then Compose services are removed.
- Techniques worth reusing: Mount new commerce routes through the existing `RouteRegistrar`; inject configured middleware instead of constructing a second limiter; exercise handler behavior with SQL mocks and a disposable-schema PostgreSQL test.
- Learnings consumed: [backend/saved-items-owner-semantics, backend/route-registrar-pattern]

## [T021] Port administrator product operations
- Codebase/domain discoveries: `routes/adminRoutes.js` mounts 11 T021 product method/path pairs. Product approval increments vendor quota state and must remain transactional; admin media uploads and notification email belong to T028.
- Wrong assumptions and corrections: Initial Go package compilation caught transient missing helpers in concurrently edited T022 `operations.go`; the shared worktree resolved them before final verification. The plan's T021 dependency is T007; T011 is not a dependency in `plan.md`.
- Debugging dead-ends and what actually worked: Product SQL tests run through `platform.NewHandler` and SQL mocks. Final focused admin tests passed 48 cases; full race suite passed 160 with 10 DB-backed skips; `go build ./...` and `go vet ./...` passed. A first route table test generated DB error logs for endpoints without expectations; dedicated success-path mocks now cover each route.
- Techniques/patterns worth reusing: Use separate route registration and injected admin middleware/limiters; lock vendor quota rows during approval; return explicit 503 for multipart uploads until T028 supplies the media provider. Keep T031 as authority for global route-gap counts and keep cutover docs gated on parity.
- Learnings consumed: [backend/route-registrar-pattern, backend/admin-notification-summary, backend/mounted-support-route-contracts, backend/vendor-product-route-wiring]

## [T018] Port vendor leads and signup-link delivery
- Codebase/domain discoveries: `index.js` mounts four vendor-lead method/path declarations; Express accepts the collection GET with or without a trailing slash. The existing table includes optional lead attributes, so optional request values must remain SQL NULL rather than empty strings.
- Wrong assumptions and corrections: T018 depends on completed T008, but no T008 artifact index exists; the current `VerifyAdmin` and `auth.EmailSender` implementation provided the needed contract. T028 owns provider expansion, so the route service injects the existing sender and makes no schema or provider changes.
- Debugging dead-ends and what actually worked: Initial `gofmt` from repository root failed because paths are module-relative; rerunning from `backend-go/` succeeded. An intermediate shared compile failure in `internal/admin` was concurrent and later resolved; final full race tests, build, and vet all passed.
- Techniques/patterns worth reusing: Use a dedicated `LeadService` registrar, inject `VerifyAdmin` and `auth.EmailSender`, keep status mutation after email success, and test actual mounted HTTP paths with `httptest.NewServer` plus SQL mocks. Escape personalized email content with `html/template`.
- Learnings consumed: [backend/vendor-product-route-wiring, backend/route-registrar-pattern, backend/shared-content-compile-followups, backend/location-route-auth-contract, tester/postgres-content-route-integration-tests]

## [T031] Enumerate mounted Express routes and verify Go coverage
- Codebase/domain discoveries: `index.js` mounts 144 router declarations representing 143 unique method/path pairs; `GET /api/admin/vendors` is declared in both admin routers. Current Go registration covers 124 unique pairs, leaving 19 gaps: four catalog reads, eight admin vendor operations, three legacy `/api/vendors` operations, and four partner application routes.
- Wrong assumptions and corrections: Counting declarations alone gives 144 and can imply 144 distinct routes; preserve the duplicate source declaration in the manifest but compare unique pairs for Go registration. A Go handler in a package is not evidence that Express route is covered until its registrar is included by `cmd/api/main.go`.
- Debugging dead-ends and what actually worked: Early package checks overlapped ongoing shared edits and briefly saw compile errors; rerunning focused and full checks against the current tree passed. Parse mounted routers from `index.js`, normalize Express `:param` and Go `{param}` patterns, then inspect services actually composed by the main handler.
- Techniques/patterns worth reusing: Keep the generated manifest as source-to-Go traceable YAML with duplicate declarations, normalized paths, explicit status, and a distinct unique-pair total. Do not mark the parity task complete or add a false passing assertion while known routes are missing.
- Learnings consumed: [backend/route-registrar-pattern, backend/mounted-support-route-contracts, backend/vendor-product-route-wiring, backend/admin-notification-summary]

## [T022] Port administrator management operations
- Codebase/domain discoveries: The T022 CRUD subset is 23 source declarations representing 22 unique method/path pairs because `GET /api/admin/vendors` is mounted in both admin routers. `/api/admin/categories` is public; other T022 management routes require the T007 admin verifier. User deletion must lock the user, reject admin deletion, clean reset tokens, and delete in one transaction.
- Wrong assumptions and corrections: T031's broad vendor-path grouping includes product approval/helper routes whose controllers are assigned to T021, plus `/api/vendors` approval routes from the vendor workflow; these are not the admin CRUD endpoints implemented here. Keep this ownership distinction visible for coordinator reconciliation.
- Debugging dead-ends and what actually worked: Shared main/bootstrap files changed while other tasks completed; patch only the current route registrar composition. The first focused build exposed an attempted use of another package's unexported `applyMiddleware`; wrapping the injected middleware locally resolved it. Final focused and full race tests, build, and vet pass.
- Techniques/patterns worth reusing: Compose an `OperationsService` through `RouteRegistrar`, require admin middleware at construction, inject search/action policies, whitelist dynamic SQL fields, and test mounted HTTP behavior with SQL mocks. Keep multipart image upload responses explicit until T028 supplies the shared media adapter.
- Learnings consumed: [backend/admin-notification-summary, backend/route-registrar-pattern, backend/shared-content-compile-followups]

## [T031.1] Implement public product catalog routes
- Codebase/domain discoveries: The four mounted `/api/products` GET handlers require approved-product filtering; the search route filters optional `name`, `category`, `minPrice`, `maxPrice`, and exact `is_hot_deal=true`, while product details include seller email/shipping fields and category results include product counts.
- Wrong assumptions and corrections: Existing product-category CRUD in admin operations is not the public `/api/products/categories` contract; the public handler delegates to a category query that includes `COUNT(p.id)` and is not admin-gated. The manifest's prior 124/19 count was an audit snapshot, not a current count after sibling route work.
- Debugging dead-ends and what actually worked: `env -u NYLE_TEST_DATABASE_URL go test -race -count=1 ./internal/commerce` passed through the mounted HTTP server and SQL mocks; the optional PostgreSQL case skipped. The no-script API gate was satisfied with in-process HTTP route tests, not by reading application secrets or `.env`.
- Techniques/patterns worth reusing: Extend the existing commerce registrar so all routes remain composed; add a named `ServiceLimiters` option to avoid changing legacy constructor semantics; match Express's non-strict trailing-slash behavior; test response shape, filtering, 400/404/500 behavior, and search limiting.
- Learnings consumed: [backend/route-registrar-pattern, backend/mounted-route-manifest-normalization, backend/shared-content-compile-followups]

## [T031.3] Implement partner application routes
- Codebase/domain discoveries: The mounted partner application flow fits the existing `partner_applications` schema and is composed as a separate `RouteRegistrar`; no schema changes or extra termination endpoint are needed because termination notice and finalization are part of the status/list operations.
- Wrong assumptions and corrections: T031's initial 124/143 coverage snapshot became stale while parallel T031.1/T031.2 work proceeded; the current normalized manifest is 135/143 with eight admin-vendor gaps. Count unique method/path pairs rather than route declarations.
- Debugging dead-ends and what actually worked: An initial focused test compile needed conversion from `[]any` to sqlmock's `[]driver.Value`; one validation fixture also needed an existing contacted application to reach the termination-reason check. The focused package tests and full Go suite then passed.
- Techniques/patterns worth reusing: Derive `contacted_by` from the injected verified admin claims; preserve legacy SQL status and 14-day deadline semantics; inject email delivery and keep submission/status email failure best-effort; retain JSONB arrays as JSON in response rows.
- Learnings consumed: [backend/vendor-lead-email-injection, backend/route-registrar-pattern, backend/mounted-route-manifest-normalization]

## [T031.2] Close mounted vendor approval route gaps
- Codebase/domain discoveries: The active `/api/vendors` routes live in `routes/vendorRoutes.js`, are mounted from `index.js`, require `verifyAdmin`, and are distinct from the excluded `/api/vendors/me` route in an unmounted router. Approval/rejection update status, attempt Resend email, and return the normal success response even when email delivery fails.
- Wrong assumptions and corrections: Existing `internal/vendor.Service` is vendor-authenticated product functionality, not a suitable host for administrator approval. A dedicated `ApprovalService` keeps the admin auth/limiter/email boundary explicit. The global route snapshot moved from 135/143 to 143/143 as the concurrent T031.4 work completed; the manifest is the current route-count source of truth.
- Debugging dead-ends and what actually worked: An initial full vendor package test compile hit an in-progress partner-test type mismatch (`[]any` vs sqlmock's `[]driver.Value`); left the sibling-owned file untouched, reran after its repair, then the vendor package and full Go race suite passed. A first main bootstrap patch did not match because T031.3 had updated it concurrently; re-read and applied a narrow change around the current registrar composition.
- Techniques/patterns worth reusing: Use the mounted router—not similarly named unmounted modules—as the contract source; inject the existing admin verifier, search/admin-action limiters, and email sender; use `httptest` against the composed handler with SQL mocks for responses and error paths.
- Learnings consumed: [backend/mounted-route-manifest-normalization, backend/route-registrar-pattern]

## [T031.4] Implement eight mounted admin-vendor routes
- Codebase/domain discoveries: The eight gaps comprised four product approval routes and four vendor-helper routes from two mounted routers. Product approval logic already existed under `/api/admin/products`; the new aliases reuse it, while helper queries belong in the admin product service. node-postgres returns `int8`/unparsed numeric values as strings, so vendor product counts and average rating are cast to text to preserve JSON value types. The route manifest now records 143 unique registered pairs and zero uncovered paths.
- Wrong assumptions and corrections: Go's ServeMux rejects the independent patterns `/api/admin/vendors/details/{id}` and `/api/admin/vendors/{vendor_id}/products` because they intersect at `/api/admin/vendors/details/products`; dispatching those two source-compatible shapes through one two-segment handler avoids the conflict. Company-logo upload must remain an explicit 503 until the vendor-specific media contract is supported.
- Debugging dead-ends and what actually worked: A full admin test attempt briefly observed incomplete concurrent media edits in the shared worktree; the targeted route tests passed, then the final focused suite passed 8 events, admin race suite passed 58 events, and full module race suite passed 216 events with 11 database-backed skips. Full build and vet passed. Added an Express-style unmatched-path assertion for the vendor helper dispatcher.
- Techniques/patterns worth reusing: Exercise each route through the composed handler with SQL mocks; test authorization separately; for batch approvals lock pending products first, then vendor quota rows in sorted vendor-ID order, validate limits, update counts, and commit all mutations together.
- Learnings consumed: [backend/admin-management-registrar, backend/admin-product-route-adapter, backend/route-registrar-pattern, backend/vendor-product-route-wiring]

## [T028] Implement media uploads and provider-configured email
- Codebase/domain discoveries: Multipart uploads now share an injected Cloudinary Upload API adapter across vendor/admin products, company logos, categories, and hero slides. One configured Resend sender is constructed at bootstrap and injected into existing email workflows; product approval/rejection notices remain best-effort after successful DB state changes.
- Wrong assumptions and corrections: T028 closes upload gaps referenced by earlier T017/T021/T022/T031.4 notes; their stale 503/partial statements needed reconciliation. The mounted route manifest's 143/143 status establishes registration only, not Express parity or cutover readiness.
- Debugging dead-ends and what actually worked: An initial verification invocation from the repository root failed because the Go module is under `backend-go/`; rerunning from that module passed. Provider tests use local HTTP servers/injected doubles; mounted multipart handlers use SQL mocks. No live provider/database secrets are needed. `go test -race`, `go build ./...`, and `go vet ./...` passed; 11 PostgreSQL-backed tests skipped because `NYLE_TEST_DATABASE_URL` was unset.
- Techniques/patterns worth reusing: Keep provider clients outside handlers behind injected interfaces; validate file type/size and returned HTTPS URLs; exercise multipart mapping through the composed server; keep provider config in environment variables and never log secrets.
- Learnings consumed: [backend/admin-product-route-adapter, backend/partner-application-lifecycle, backend/vendor-lead-email-injection, backend/route-registrar-pattern]

## [T029] Implement Redis/BullMQ email jobs and queue administration
- Codebase/domain discoveries: The source mounts Bull Board under `/admin/queues` and declares `emailQueue` with legacy `to`, `subject`, and `html` payload fields. T028 already provides a shared Resend sender; the Go implementation wraps that provider with the official BullMQ Go SDK, retaining the shared queue name and `bull` prefix. The source Bull Board mount is not protected, so the Go admin dashboard requires T007's `VerifyAdmin` and this parity delta must be reviewed by T032.
- Wrong assumptions and corrections: Avoid hand-implementing BullMQ Redis keys/Lua transitions; the official Go SDK requires Go 1.26+, compatible with the available Go 1.27.4 runtime. Email delivery now acknowledges queue persistence separately from eventual provider delivery; absent Resend configuration continues to return the provider's explicit error instead of accepting an undeliverable message.
- Debugging dead-ends and what actually worked: The first focused test exposed missing transitive `go.sum` entries after adding the SDK; `go mod tidy` resolved them. A temporary Redis server plus the repository's Node BullMQ package verified a real Node-produced job is processed by the Go worker. The full Go race suite passed with 11 PostgreSQL-backed skips; build and vet passed.
- Techniques/patterns worth reusing: Use `redis.ParseURL` and a shared Redis client for URL credentials/TLS; keep email payloads out of admin responses, delete completed jobs, and retain failed jobs only briefly. Test dashboard routes through `platform.NewHandler`, including authorization, queue actions, and the Node→Go queue flow.
- Learnings consumed: [backend/cloudinary-resend-provider-boundary, backend/route-registrar-pattern, backend/mounted-route-manifest-normalization, tester/postgres-content-route-integration-tests]

## [T031.3] Recheck partner application routes after T031.4
- Codebase/domain discoveries: `index.js` still mounts `routes/partnerRoutes.js`, and `cmd/api/main.go` composes `PartnerService` into `platform.NewHandler`; all four manifest rows remain `registered`.
- Wrong assumptions and corrections: A Go test invoked from the repository root fails module discovery; run partner and full-module checks from `backend-go/`. This first invocation was corrected without source changes.
- Debugging dead-ends and what actually worked: Fresh focused `TestPartner` race tests passed 13 events; full race tests passed 216 events with 11 PostgreSQL-backed skips; all-package build and vet passed. The manifest's 0 uncovered pairs proves registration only, not the pending global assertion, Express parity, or cutover.
- Techniques/patterns worth reusing: Recheck all method/path entries against both the mounted Express import and composed Go registrar after adjacent route remediation; exercise the composed handler rather than invoking private handlers directly.
- Learnings consumed: [backend/partner-application-lifecycle, backend/mounted-route-manifest-normalization, backend/route-registrar-pattern, backend/shared-content-compile-followups]
## [T022] Revalidated administrator management operations
- Codebase/domain discoveries: T022's operations and HTTP/SQL-mock contract tests already exist; the composed registrar covers 23 source declarations (22 unique method/path pairs) plus the root trailing-slash vendor list alias. `GET /api/admin/categories` intentionally remains public. Added a positive-response test for the legacy vendor method aliases and public category list.
- Wrong assumptions and corrections: the repository root is not the Go module; run Go commands from `backend-go/`. Initial root-level `go test` correctly failed to find `go.mod`; rerun from the module passed.
- Debugging dead-ends and what actually worked: T022 focused tests exercise the composed handler through `httptest`; final counts were 59 passing admin test events and 217 passing full-module events, with 11 PostgreSQL-backed skips when `NYLE_TEST_DATABASE_URL` is unset. No endpoint script exists at the repository root.
- Techniques/patterns worth reusing: use `env -u NYLE_TEST_DATABASE_URL go test -json -race -count=1 ./...` to keep full Go verification independent of configured database credentials, then separately report skipped integration cases.
- Learnings consumed: [backend/admin-product-route-adapter, backend/admin-management-registrar, backend/admin-vendor-path-dispatch, backend/order-transaction-boundaries]

## [T031.1] Rechecked public catalog route coverage after T031.4
- Codebase/domain discoveries: all four mounted product GET method/path pairs are registered in the current manifest; the commerce registrar is included in `platform.NewHandler` by `cmd/api/main.go`. `T031-mounted-routes.yaml` currently records 143 registered unique pairs and zero uncovered, while T031's independent assertion remains separate.
- Wrong assumptions and corrections: prior T031.1 batch evidence said eight admin-vendor pairs were still missing; that snapshot predates T031.4 and was refreshed to distinguish closed route gaps from the still-pending global assertion/parity work.
- Debugging dead-ends and what actually worked: a first Go test command from the repo root failed module discovery; rerun from `backend-go/`. A first manifest audit regex was over-escaped; correcting it confirmed all four catalog rows and their `registered` status. Focused catalog tests and full Go tests/build/vet then passed.
- Techniques/patterns worth reusing: derive the assigned route set from the checkpoint, inspect the composed registrar path, then run focused HTTP tests through `platform.NewHandler`; do not infer whole-project parity from a slice-specific recheck.
- Learnings consumed: [backend/catalog-route-registration, backend/mounted-route-manifest-normalization]
