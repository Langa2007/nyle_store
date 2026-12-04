# Implementation Plan: Go Backend Parity Migration

**Date**: 2026-12-04 | **Spec**: `spec.md`

## Summary

Build a Go backend alongside the current Express server, preserving all runtime-mounted routes, data semantics, authentication, integrations, and client-visible contracts. Migrate by independently testable functional batches; do not switch the default runtime or remove Express until parity and critical journeys are verified.

## Technical Context

**Language/Version**: Go; available toolchain is `go1.27.4`  
**Primary Dependencies**: PostgreSQL driver, password hashing/JWT, Redis/BullMQ-compatible queue handling, Cloudinary and configured email providers  
**Storage**: Existing PostgreSQL schema and data; Redis for rate limiting/jobs where currently configured  
**Testing**: Go `testing` + `httptest`, real PostgreSQL/Redis integration via Docker, route contract comparison against Express, browser verification for `/admin/queues`  
**Target Platform**: Existing server deployment/runtime, configured by environment variables and `PORT`  
**Constraints**: Preserve all 144 runtime-mounted route declarations and wire contracts; also implement route modules not mounted by `index.js` when explicitly requested; do not destructively alter schema; keep Node fallback; do not change frontend clients.

### Previously Unmounted Route Modules

The requested scope includes `routes/admin.js` and `routes/vendors.js`, although `index.js` does not mount either module. T038 registers their unique operations in Go: admin user detail, vendor application, vendor profile, and admin vendor listing. Their approval/rejection paths overlap the active `routes/vendorRoutes.js` methods, so Go retains the mounted route's existing response contract rather than registering conflicting handlers. The source `admin.js` imports `getUserById` from `adminController.js`, but that export is absent; the equivalent query exists in `models/usersModel.js` and is used as the basis for the Go detail handler.

## Constitution Check

No repository `constitution.md` was found. The plan applies these verified project constraints: preserve existing clients and PostgreSQL data; keep Express as fallback; avoid silently changing authorization or external integration behavior; expose startup/configuration failures explicitly.

## Applied Guidelines

No source-to-Go migration guideline was found in the available guideline search. Implementation should use established Go standard-library HTTP/testing patterns and repository-specific behavior extracted from the Express sources.

## Implementation Steps

### Step 1.1: [Cross-cutting] Establish Go service and verification foundation
- **Requirements**: REQ-001, REQ-009, REQ-010, REQ-012
- **Description**: Create an isolated `backend-go/` module with validated local/Neon configuration, PostgreSQL connection, health endpoints, request logging, CORS/cookie handling, global and route-specific rate-limit policies, explicit error responses, and a test harness. Keep the existing Node startup untouched.

### Step 1.2: [Cross-cutting] Add repeatable administrator bootstrap
- **Requirements**: REQ-009, REQ-013
- **Description**: Provide a Go CLI equivalent of the existing admin creation script that reads the existing environment/database configuration, uses bcrypt cost 10, and does not modify an existing account.

### Step 2.1: [Cross-cutting] Port identity and authorization flows
- **Requirements**: REQ-002, REQ-003, REQ-010
- **Description**: Port shared password/JWT behavior and user, admin, and vendor authentication/authorization, refresh, verification, OTP/magic link, password reset, cookie preferences, and session validation.

### Step 3.1: [US1] Port catalog and customer purchase flows
- **Requirements**: REQ-002, REQ-004, REQ-009, REQ-011
- **Description**: Port public catalog/search/categories, cart, wishlist, recently viewed, locations, and customer/order routes. Preserve ownership rules, transactions, locking, stock updates, and existing response shapes.

### Step 4.1: [US2] Port vendor and partner workflows
- **Requirements**: REQ-002, REQ-003, REQ-005, REQ-008, REQ-011
- **Description**: Port vendor onboarding, leads, product management, approval lifecycle, notifications, and partner applications with current media/email/authorization semantics.

### Step 5.1: [US3] Port administrator operations
- **Requirements**: REQ-002, REQ-003, REQ-006, REQ-008, REQ-011
- **Description**: Port admin authentication and product/vendor/user/order/category/hero/notification management, including upload and approval side effects.

### Step 6.1: [US4] Port public content and support workflows
- **Requirements**: REQ-002, REQ-006, REQ-007, REQ-008, REQ-011
- **Description**: Port FAQs, support, reports, reviews, newsletter, locations, hero content, and public partner flows.

### Step 7.1: [US5] Port operational integrations and queue UI
- **Requirements**: REQ-002, REQ-008, REQ-010
- **Description**: Preserve Redis-backed queues, email provider behavior, Cloudinary uploads, and `/admin/queues` operational access; external providers use controlled test doubles in tests.

### Step 8.1: [Cross-cutting] Complete route parity and cutover verification
- **Requirements**: REQ-001, REQ-002, REQ-009, REQ-011, REQ-012
- **Description**: Compare all 144 method/path routes and critical workflows, validate client compatibility, document gaps, and switch documented startup only after all acceptance criteria pass. Retain Node fallback.

## Task Breakdown

### Phase 1: Setup

- [x] T001 [Plan:1.1] Create the isolated Go module and service entry point in `backend-go/go.mod` and `backend-go/cmd/api/main.go`; document that Go is partial and Express remains default in `README.md`.
- [x] T002 [Plan:1.1] Add validated environment configuration and startup diagnostics in `backend-go/internal/config/`.
- [x] T003 [Plan:1.1] Add PostgreSQL pool, health routes, HTTP middleware, and test server helpers in `backend-go/internal/platform/`.
- [x] T004 [Plan:1.1] Add PostgreSQL/Redis test services in `backend-go/compose.test.yml`.
- [x] T005 [Plan:1.1] Add startup and health tests for the Go service in `backend-go/internal/platform/`.
- [x] T035 [Plan:1.2] Add an idempotent Go admin bootstrap command in `backend-go/cmd/create-admin/` and `backend-go/internal/adminseed/` [Source: createAdmin.js].
- [x] T036 [Plan:1.1] Add explicit local/Neon database selection, JDBC URL normalization, local credentials, TLS defaults, and `public` search path in `backend-go/internal/config/` [Source: db/connect.js, sync-db.js].
- [x] T037 [Plan:1.1] Add global unsafe-API rate limiting and reusable route-specific policies in `backend-go/internal/platform/` [Source: middleware/rateLimit.js].

### Phase 2: Foundational Identity and Persistence

- [x] T006 [Plan:2.1] Port user registration/login and user authentication middleware [Source: routes/auth.js, routes/users.js, routes/user.js, controllers/authController.js, controllers/usersController.js, controllers/userController.js, middleware/auth.js].
- [x] T007 [Plan:2.1] Port admin login, refresh, logout, token verification, and admin authorization [Source: routes/adminAuthRoutes.js, controllers/adminAuthController.js, middleware/adminAuth.js].
- [x] T008 [Plan:2.1] Port vendor signup, verification, OTP/magic-link login, session, and notification summary [Source: routes/vendorAuth.js, controllers/vendorAuthController.js, middleware/vendorAuth.js].
- [x] T009 [Plan:2.1] Port customer/vendor password reset and rate-limited auth flows [Source: routes/passwordResetRoutes.js, routes/UserResetPasswordRoutes.js, controllers/passwordResetController.js].
- [x] T010 [Plan:2.1] Add auth, role denial, cookie, token refresh, OTP expiry, and password reset contract tests in `backend-go/internal/auth/`.

### Phase 3: Customer Catalog and Commerce

- [x] T011 [US1] [Plan:3.1] Port product listing, filtering, search, product detail, and categories [Source: routes/products.js, controllers/productController.js, models/productsModel.js, models/categoryModel.js]. Go registers all four mounted public catalog routes in `backend-go/internal/commerce`, preserves approved-product visibility, filters, category counts, vendor details, root trailing-slash aliases, and the injected search limiter. Mounted HTTP/SQL contract tests pass; global route parity remains T031.
- [x] T012 [US1] [Plan:3.1] Port cart read/write/sync behavior [Source: routes/cart.js, controllers/cartController.js]. Registers all five mounted cart method/path pairs with client-ID/session ownership, add/increment, update/delete, replacement sync, joined product reads, and the configured mutation limiter. Mounted HTTP/SQL contract tests and an isolated PostgreSQL persistence journey pass; final Go race suite/build/vet pass. Global parity remains pending T031's formal route assertion and T032-T033.1 behavioral/runtime gates.
- [x] T013 [US1] [Plan:3.1] Port wishlist and recently viewed user/session flows [Source: routes/wishlist.js, controllers/wishlistController.js, routes/recentlyViewed.js, controllers/recentlyViewedController.js]. Go registers all eight mounted routes with user/session ownership, guest-to-user sync, approved-product reads, and 24-item recently-viewed retention; HTTP contract tests cover each route plus JS numeric-boolean coercion and negative history limits.
- [x] T014 [US1] [Plan:3.1] Port customer saved locations and cookie preferences [Source: routes/locationRoutes.js, controllers/locationController.js, routes/user.js, controllers/userController.js, models/locationModel.js]. Mounted routes and cookie-preferences compatibility tests pass; the full Go test/build/vet gate now passes (T014.1).
- [x] T015 [US1] [Plan:3.1] Port customer order create/list/detail/status APIs and preserve transaction boundaries [Source: routes/orders.js, routes/customerOrders.js, controllers/orderController.js, controllers/ordersController.js, models/ordersModel.js]. Transaction and mounted-route tests pass; the full Go test/build/vet gate now passes (T014.1). T016's broader catalog-to-order integration remains separate.
- [x] T016 [US1] [Plan:3.1] Add customer catalog-to-order integration tests, including stock locking, persistence read-back, and failure rollback in `backend-go/internal/commerce/`. The isolated PostgreSQL integration test verifies concurrent stock locking, persisted order/list/detail read-back, and rollback of the order row and stock when inserting an order item fails.

### Phase 4: Vendor and Partner Workflows

- [x] T017 [US2] [Plan:4.1] Port vendor profile and vendor product CRUD, statistics, drafts, submission, and limits [Source: routes/vendorRoutes.js, routes/vendorProducts.js, controllers/vendorController.js, controllers/vendorProductsController.js, middleware/vendorScope.js, middleware/productLimitMiddleware.js]. Go covers the mounted vendor product routes, including `product_variants`, multipart Cloudinary media uploads, and the three active `/api/vendors` pending/approve/reject routes (T031.2). The formerly unmounted `/api/vendors/me` and the other unique legacy vendor routes are covered by T038; broader vendor/partner journeys remain T020.
- [x] T018 [US2] [Plan:4.1] Port vendor leads and signup-link delivery [Source: routes/vendorLeadRoutes.js, controllers/vendorLeadController.js]. Implemented and mounted all four route pairs with admin authorization, existing-schema persistence, configurable signup links, and injected email delivery; focused HTTP/SQL contract tests and full Go test/build/vet pass. Global 144-route parity remains T031.
- [x] T019 [US2] [Plan:4.1] Port partner application create/list/status/contact/termination flows [Source: routes/partnerRoutes.js, controllers/partnerController.js, models/partnerModel.js]. All four mounted partner method/path pairs are registered in the composed Go API; application persistence and confirmation email, admin-only list/contact/status updates, contacted-before-decision checks, 14-day termination notices/finalization, and status notifications are covered by focused HTTP/SQL-mock tests. Broader vendor/partner integration workflows remain T020.
- [ ] T020 [US2] [Plan:4.1] Add vendor and partner integration tests for ownership, approval states, email effects, and response contracts in `backend-go/internal/vendor/`.

### Phase 5: Administrator Operations

- [x] T021 [US3] [Plan:5.1] Port admin product, inventory, hot-deal, approval, and rejection operations [Source: routes/adminRoutes.js, controllers/adminProductController.js, controllers/adminProductApprovalController.js]. Implemented and mounted all 11 T021 method/path pairs in `backend-go/internal/admin/products.go`; admin auth, transactional approval, vendor limits, CRUD, multipart product/vendor media, and provider-configured approval/rejection email delivery are covered by HTTP/SQL-mock and integration tests.
- [x] T022 [US3] [Plan:5.1] Port admin vendor, user, order, category, and hero-slide operations [Source: routes/adminVendors.js, controllers/adminVendorController.js, controllers/adminController.js, controllers/adminCategoryController.js, controllers/adminOrderController.js, controllers/adminHeroController.js]. Registers all 23 T022 source declarations (22 unique method/path pairs plus the mounted GET trailing-slash form), including public category listing and admin authorization for protected operations. Category and hero multipart images now use the shared Cloudinary adapter; details and verification are in `artifacts/T022-backend.md` and `artifacts/T028-backend.md`.
- [x] T023 [US3] [Plan:5.1] Port admin notifications and summary routes [Source: routes/adminNotifications.js, controllers/vendorNotificationController.js]. Follow-up verification T023.1 re-ran mounted route authorization/count/error tests and current full Go checks; see `artifacts/T023.1-backend.md`.
- [ ] T024 [US3] [Plan:5.1] Add admin authorization and CRUD contract tests for the management workflows in `backend-go/internal/admin/`.

### Phase 6: Public Support and Integrations

- [x] T025 [US4] [Plan:6.1] Port FAQ, support, reports, and reviews [Source: routes/faqRoutes.js, controllers/faqController.js, routes/supportRoutes.js, controllers/supportController.js, routes/reportRoutes.js, controllers/reportController.js, routes/reviewsRoutes.js, controllers/reviewsController.js]. Implemented and registered all 14 mounted support/content method-path pairs in `backend-go/internal/publiccontent`; preserves the mounted reports-router aliases to support issue handlers.
- [x] T026 [US4] [Plan:6.1] Port newsletter, public hero, and public location/content routes [Source: routes/newsletterRoutes.js, controllers/newsletterController.js, routes/heroRoutes.js, models/heroSlideModel.js, routes/locationRoutes.js, controllers/locationController.js].
- [x] T027 [US4] [Plan:6.1] Add route tests for public and admin support/content flows in `backend-go/internal/content/`. PostgreSQL-backed HTTP tests cover 21 mounted T025/T026-related method/path pairs, authorization boundaries, and support/content persistence flows.
- [x] T028 [Plan:7.1] Implement Cloudinary-compatible media uploads and provider-configured email delivery [Source: middleware/upload.js, config/cloudinary.js, services/emailService.js, controllers/passwordResetController.js, controllers/vendorLeadController.js]. Added an injected Cloudinary Upload API adapter for vendor/admin product, company-logo, category, and hero uploads; wired a shared configured Resend sender for password reset, vendor lead, partner/public content, and admin product status notices. Focused and full Go tests/build/vet pass; see `artifacts/T028-backend.md` and `backend-go/INTEGRATIONS.md`.
- [x] T029 [Plan:7.1] Implement Redis/BullMQ-compatible email jobs and queue administration at `/admin/queues` [Source: services/emailQueue.js, index.js]. The official BullMQ Go SDK now shares the `emailQueue` Redis layout with the Node producer, applies retries/backoff through the configured Resend sender, and mounts an admin-authorized dashboard with queue pause/resume and job retry/removal. Redis-backed integration tests verify a Node-produced job, delivery retries, mounted routes, and admin controls; T030's broader upload/queue integration suite and T032 parity review remain pending. See `artifacts/T029-backend.md`.
- [ ] T030 [Plan:7.1] Add integration tests for email jobs, upload adapter behavior, and queue UI access in `backend-go/internal/integrations/`.

### Phase 7: Parity and Cutover

- [x] T031 [Plan:8.1] Generate a route manifest from the mounted source and assert every one of the 144 method/path pairs is registered in `backend-go/`. The independent composed-handler test asserts 144 declarations / 143 unique mounted pairs, all eight supplemental T038 declarations, and the Google-auth/order compatibility routes; all 149 unique registrations match. Express-versus-Go contract and workflow gates remain T032–T034.
- [x] T031.3 [Plan:8.1] Recheck the four mounted partner application method/path registrations after T031.4 remediation; all four remain registered in the composed Go handler and focused partner contract tests pass. Global T031 assertion and T032–T034 parity/cutover gates remain pending.
- [x] T031.4 [Plan:8.1] Implement the eight mounted admin-vendor method/path gaps identified by T031 in `backend-go/internal/admin/products.go`; add composed-handler authorization and SQL-mocked endpoint tests. Company-logo uploads use the shared Cloudinary-compatible adapter added in T028.
- [ ] T032 [Plan:8.1] Add Express-versus-Go contract tests for status, headers/cookies, response bodies, validation, and authorization in `backend-go/tests/contract/`.
- [ ] T033 [Plan:8.1] Run customer, vendor, admin, support, and queue workflows against the Go service and record parity evidence.
- [ ] T034 [Plan:8.1] Update documented startup/cutover instructions only after parity passes; preserve the Express fallback in the repository.
- [x] T038 [Plan:8.1] Include previously unmounted `routes/admin.js` and `routes/vendors.js` operations in Go [Source: routes/admin.js, routes/vendors.js, controllers/adminController.js, controllers/vendorController.js]. Added admin user detail plus vendor apply/profile/admin-list handlers to the composed Go service, with focused auth/SQL tests and a live PostgreSQL probe; overlapping vendor approval/rejection paths preserve the active mounted router contract. Express remains the default; see `artifacts/T038-backend.md`.

## Requirement Mapping

| REQ ID | Description | Plan Items | Implementation Evidence |
|---|---|---|---|
| REQ-001 | Preserve runtime route surface | 1.1, 8.1 | `backend-go/internal/http/`, route manifest and contract tests |
| REQ-002 | Preserve observable API contracts | 2.1, 3.1, 4.1, 5.1, 6.1, 8.1 | Go handlers and `backend-go/tests/contract/` |
| REQ-003 | Preserve authentication and authorization | 2.1, 4.1, 5.1 | `backend-go/internal/auth/` and auth tests |
| REQ-004 | Preserve catalog and customer commerce | 3.1 | `backend-go/internal/commerce/` |
| REQ-005 | Preserve vendor and partner workflows | 4.1 | `backend-go/internal/vendor/` |
| REQ-006 | Preserve admin operations | 5.1, 6.1 | `backend-go/internal/admin/`, `backend-go/internal/content/` |
| REQ-007 | Preserve public content/support APIs | 6.1 | `backend-go/internal/content/` |
| REQ-008 | Preserve external integrations | 4.1, 7.1 | `backend-go/internal/integrations/` |
| REQ-009 | Preserve PostgreSQL schema and data | 1.1, 3.1, 8.1 | PostgreSQL integration tests and schema review |
| REQ-010 | Preserve middleware and runtime behavior | 1.1, 2.1, 7.1 | platform middleware and startup tests |
| REQ-011 | Keep clients compatible | 3.1, 4.1, 5.1, 6.1, 8.1 | end-to-end contract suite |
| REQ-012 | Retain Express fallback until verified | 1.1, 8.1 | separate startup paths and cutover evidence |
| REQ-013 | Provide idempotent Go admin bootstrap | 1.2 | `backend-go/cmd/create-admin/`, `backend-go/internal/adminseed/` |

## Project Structure

```text
backend-go/
  cmd/api/
  internal/
    admin/
    auth/
    commerce/
    content/
    integrations/
    platform/
    vendor/
  tests/contract/
  testdata/
  go.mod
```

## Testing Strategy

- **appType**: Mixed API and operational HTML (`/admin/queues`).
- **Critical user journeys**:
  1. Customer auth → product search → cart → order → order read-back.
  2. Vendor signup/verification/login → product draft → submission → admin approval.
  3. Admin login → product/vendor/order management → unauthorized-user rejection.
  4. Visitor submits support/review/newsletter data → admin reads or updates it.
  5. Operator starts service → probes health → inspects queue interface.
- **primaryValidationStack**: Go `testing`/`httptest`; real PostgreSQL and Redis via Docker; local HTTP test doubles for email and media providers; Playwright for the queue HTML page.
- **fallbackMatrix**:
  - `infra-tier`: PostgreSQL/Redis containers → embedded or in-memory substitutes only after the specific Docker dependency fails; record schema/queue fidelity gaps.
  - `browser-tier`: Playwright → Go HTTP integration tests only if Node/browser installation fails; record that queue UI rendering was not verified.
- **Environment requirements**: Go, Docker daemon, PostgreSQL, Redis, Node.js and Chromium for the queue UI browser test; external email/media credentials are not required for tests.
- **knownGaps**: No existing backend contract or integration suite; root `npm test` is a failing placeholder. Baseline parity fixtures must be authored from the mounted Express routes.
- **Test data strategy**: Seed isolated UUID-keyed rows in a disposable PostgreSQL database; rollback or delete by test run ID. Use a disposable Redis namespace and local provider doubles.
- **Acceptance criteria**: All 144 mounted route pairs are registered; contract tests preserve method/path/status/shape/auth; multi-step customer/vendor/admin journeys pass with persisted read-back; queue UI is verified in-browser.
- **Validation review expectations**: Confirm exact test exit codes/counts, no unverified route groups, no schema/data loss, independent infra/browser capability results, and documented Express fallback.
- **Test infrastructure**: Shared test server, PostgreSQL/Redis lifecycle, deterministic seed/cleanup helpers, cookie/JWT helpers, provider doubles, and route-manifest completeness test are established in Phase 1. Each implementation task runs focused Go tests; failing tasks are not marked complete.

## Complexity Tracking

No constitution violations identified.
