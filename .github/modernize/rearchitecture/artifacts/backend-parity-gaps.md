# Express ↔ Go Backend Parity Gap Inventory

**Audit date:** 2026-12-04  
**Scope:** Express backend mounted by `index.js`, the Go API composed by `backend-go/cmd/api/main.go`, and the two additional route modules explicitly requested for Go coverage.  
**Purpose:** Establish one actionable starting point for finishing migration and parity verification. This is a static/source-and-artifact review, not a cutover approval.

## Executive Summary

- The route audit records **144 mounted Express declarations / 143 unique method-path pairs**, with all 143 pairs registered in Go. The independent composed-handler assertion passes for those routes, eight supplemental T038 declarations, and the Google-auth/order compatibility routes (149 unique registrations total).
- The two route modules not imported by Express `index.js` (`routes/admin.js` and `routes/vendors.js`) contain eight declarations. Four distinct operations are now registered in Go; four declarations reuse active mounted operations. The inferred prefixes and overlap choices are recorded in `checkpoints/T038-unmounted-routes.yaml`.
- **Route registration is not equivalent to behavioral parity.** Cross-stack comparisons for status codes, JSON shape, headers/cookies, validation, authorization, error behavior, and side effects remain incomplete.
- Google sign-in is initiated by the Next.js frontend with NextAuth. A Go endpoint now verifies Google ID tokens and issues the API cookie; the full NextAuth/Go shared-user journey still needs a configured database integration test. Express remains unchanged pending the user's planned removal.
- Known source/target differences and the highest-priority unresolved client mismatch are listed below. Keep Express as the default until the contract and critical-workflow gates pass.

## Route Coverage and Implementation Map

| Area | Express source | Go implementation | Current evidence/status |
|---|---|---|---|
| User/admin/vendor authentication and password reset | `routes/auth.js`, `routes/users.js`, `routes/user.js`, `routes/adminAuthRoutes.js`, `routes/vendorAuth.js`, `routes/passwordResetRoutes.js`, `routes/UserResetPasswordRoutes.js` and their controllers/middleware | `backend-go/internal/auth/` | Route and auth-flow tests exist. No complete Express-vs-Go response/cookie comparison has been signed off. |
| Catalog, cart, saved items, and orders | `routes/products.js`, `routes/cart.js`, `routes/wishlist.js`, `routes/recentlyViewed.js`, `routes/orders.js`, `routes/customerOrders.js` | `backend-go/internal/commerce/` | Registered routes and focused tests exist. T016 now passes against isolated PostgreSQL: catalog read, concurrent stock lock, order persistence/list/detail read-back, and transaction rollback after a simulated item-insert failure. |
| Locations and cookie preferences | `routes/locationRoutes.js`, `routes/user.js` | `backend-go/internal/locations/`, `backend-go/internal/auth/` | Focused tests exist; cross-stack contract comparison remains part of T032. |
| Vendor products, approvals, leads, partners | `routes/vendorProducts.js`, `routes/vendorRoutes.js`, `routes/vendorLeadRoutes.js`, `routes/partnerRoutes.js` | `backend-go/internal/vendor/` | Route implementations and focused tests exist. End-to-end ownership, approval, email, and partner workflows remain T020. |
| Admin operations | `routes/adminRoutes.js`, `routes/adminVendors.js`, `routes/adminNotifications.js` | `backend-go/internal/admin/`, `backend-go/internal/publiccontent/` | Mounted routes are registered per T031 manifest. Full admin CRUD/auth contract suite and workflow gate remain T024/T033. |
| Public content/support | `routes/newsletterRoutes.js`, `routes/supportRoutes.js`, `routes/faqRoutes.js`, `routes/reportRoutes.js`, `routes/reviewsRoutes.js`, `routes/heroRoutes.js` | `backend-go/internal/publiccontent/` | Implemented route groups have focused HTTP/database tests. Global Express-versus-Go parity remains unverified. |
| Media/email/queue | Express upload middleware, Resend integrations, `services/emailQueue.js`, Bull Board mount in `index.js` | `backend-go/internal/integrations/` plus injected handlers | Provider adapters and Redis/BullMQ behavior are implemented. Integration/queue UI review remains T030; configuration is still required at runtime. |
| Previously unmounted admin/vendor routers | `routes/admin.js`, `routes/vendors.js` | `backend-go/internal/admin/operations.go`, `backend-go/internal/vendor/legacy_routes.go` | Four unique operations added; duplicates reuse mounted implementations. See `T038-backend.md`. |

### Identity and external provider status

| Integration | Current Go coverage | Configuration/behavior and remaining check |
|---|---|---|
| Google sign-in | Go now registers `POST /api/auth/google`; the frontend submits its Google Identity Services ID token before establishing the NextAuth UI session. | Configure `GOOGLE_CLIENT_ID`; Go verifies audience, expiration, subject, and verified email, upserts a PostgreSQL user, and sets its normal auth cookie. Integration tests use a local Google token-info stub; verify the shared Prisma/Go user ID in the deployed DB. See `backend-go/INTEGRATIONS.md`. |
| Cloudinary uploads | Implemented through the injected Go Upload API adapter for admin/vendor product, company-logo, category, and hero uploads. | Uses `CLOUDINARY_CLOUD_NAME`, `CLOUDINARY_API_KEY`, and `CLOUDINARY_API_SECRET`; upload/provider tests use local doubles, not production credentials. Details: `backend-go/INTEGRATIONS.md`. |
| Neon PostgreSQL | Supported by Go configuration and database connection setup. | `DATABASE_TARGET=neon` selects `DATABASE_URL_NEON` and defaults SSL mode to `require`. With no explicit target, Go prefers a configured Neon URL, then local URL, then `DATABASE_URL`; local target defaults SSL to `disable`. Confirm the intended target in each deployment environment. |
| Resend email | Implemented as the Go email provider used by the shared email workflows. | Uses `RESEND_API_KEY` and `RESEND_FROM_EMAIL`. Provider delivery has test doubles; live delivery still requires valid service configuration. |
| Redis/BullMQ email queue | Optional BullMQ-compatible `emailQueue` and Go worker. | Uses `REDIS_URL` only when Redis-backed email queuing is enabled alongside `RESEND_API_KEY`. Without Redis, the Go API skips Redis startup and sends email synchronously through Resend. Queue delivery retries up to three attempts with exponential backoff. |

### Route-count detail

- Mounted baseline: 144 declarations, 143 unique pairs; the duplicate is `GET /api/admin/vendors`.
- Supplemental unmounted scope: 8 declarations, 8 unique pairs; four overlap existing mounted operations and four add unique paths.
- The queue UI/API generated under `/admin/queues` is audited separately from the 144 `/api` declarations.
- The T031 manifest and independent composed-handler assertion pass. See `T031-backend.md` and `checkpoints/T031-mounted-routes.yaml`; behavioral parity remains separate.

## Confirmed Gaps and Contract Decisions

| Priority | Finding | Evidence | Needed decision/work |
|---|---|---|---|
| P1 | The storefront calls `GET /api/orders/:id`; Go now registers a compatibility alias alongside `GET /api/customer/orders/:id`. | `nyle-frontend/src/services/orderService.js`, `backend-go/internal/commerce/orders.go` | Keep the client unchanged. The Go detail handler requires user authentication and returns 404 for another user's order; the alias and ownership checks have focused tests. |
| P1 | Google sign-in is still initiated by NextAuth, while Go independently verifies the same ID token and issues the API auth cookie. | `nyle-frontend/src/lib/auth.js`, `nyle-frontend/src/components/GoogleIdentitySync.js`, `backend-go/internal/auth/google.go` | Go now owns API-side verification and provisioning as requested. Verify NextAuth and Go use the same PostgreSQL `users` table and user ID in a real local integration flow; do not remove the frontend session adapter until its UI consumers are migrated. |
| P1 | `POST /api/customer/orders` is unauthenticated in the Express router, while Go requires `UserAuth`. The Express controller reads `req.user.id`, so the source route likely relies on upstream behavior or currently fails for anonymous callers. | `T015-backend.md`; `routes/customerOrders.js`; `backend-go/internal/commerce/orders.go` | Keep Go authentication; Express is not being modified while the user prepares to remove it. Preserve this as an intentional source correction in the contract notes. |
| P1 | `GET /api/admin/notifications/summary` has no route-level authorization in Express, but Go applies `VerifyAdmin` (required by the plan/spec). | `T023-backend.md`, `T023.1-backend.md` | Keep the Go admin guard. Do not weaken it to match the legacy source. |
| P1 | Bull Board is mounted without route-level auth in Express, while Go protects `/admin/queues` and its API with `VerifyAdmin`. | `T029-backend.md` | Keep the Go admin guard; queue UI and API authorization tests remain required before cutover. |
| P1 | The unmounted `routes/vendors.js` and mounted `routes/vendorRoutes.js` define the same `PUT /api/vendors/:id/approve` and `/reject` paths but return different contracts. The Go API retains the active mounted router behavior; it cannot expose both responses on one method/path. | `T038-backend.md`, `routes/vendors.js`, `routes/vendorRoutes.js` | Decide whether the unmounted controller behavior is obsolete or needs a new, distinct endpoint. Current mounted contract is preserved. |
| P2 | `routes/admin.js` imports `getUserById` from `adminController.js`, but that export is missing. `models/usersModel.js` contains the corresponding SELECT. | `routes/admin.js`, `controllers/adminController.js`, `models/usersModel.js`, `T038-backend.md` | Go implements the model-level profile projection and a 404 for a missing user. Treat the absent Express handler as a source defect, not as a verified response contract. |
| P2 | The unmounted vendor controller uses legacy `name`/`SELECT *` shapes, while the current schema has `legal_name`/`company_name`. Go maps `name` to current columns and omits password/authentication fields from profile/list responses. | `db/init.js`, `controllers/vendorController.js`, `T038-backend.md` | Keep the safer projection unless a client contract requires a non-sensitive field; document the name mapping. Do not copy secret-bearing `SELECT *` behavior. |
| P2 | T032 has not compared every route's success/error body, status, headers/cookies, validation, rate-limit response, authorization, and side effects between Express and Go. | `plan.md`, `checkpoints/tasks-to-impl.yaml` | Build and run the paired contract suite. Record intentional deltas separately from defects. |

## Verification Still Needed

These are migration acceptance gaps, not necessarily missing handler code:

1. **T032 — Contract suite:** compare Express and Go for each route: HTTP status, response keys/types/nullability, cookies/headers, validation, authorization, rate limiting, database errors, and external side effects. Include the confirmed deltas above.
2. **T020 — Vendor/partner journey:** ownership, vendor approval states, partner state transitions, email outcomes, and persisted read-back.
3. **T024 — Admin workflows:** protected CRUD/approval operations and cross-controller behavior against PostgreSQL.
4. **T030 — Integration verification:** configured email queue, media upload adapter, and `/admin/queues` UI/access behavior. Use provider doubles or isolated services; no production credentials.
5. **T030.1 — Dependency scan:** remains open; assess the Go module and frontend npm lockfile, then remediate any fixable findings.
6. **T033/T033.1 — Full critical journeys and startup:** Go race suite/build/vet and a local startup smoke probe now pass (`GET /api` → 200; unauthenticated admin route → 401). Customer, vendor, admin, support, and queue journeys, plus browser queue verification, remain outstanding.
7. **T034 — Cutover docs:** remain gated until the above parity and workflow findings are resolved. Express stays the supported default/fallback.
9. **T030.1 — Dependency security scan:** still listed as pending in the task checkpoint; this is a security/dependency gate, not a missing route or behavior.

## Suggested Work Order

1. T031 route registration is verified, and T016's isolated PostgreSQL order journey passes. The Google token-stub integration provisions/reuses a database user; a real NextAuth/Go shared-user deployment check remains.
2. Preserve Go's stricter customer/admin/queue authorization; do not make Express changes because the user plans to remove that backend.
3. Complete T020 vendor/partner and T024 admin workflows with database-backed ownership, state-transition, and persistence evidence.
4. Complete T030 integration checks for uploads, email queue, and `/admin/queues`; run T030.1 dependency scanning and remediate any fixable findings.
5. Complete T032 route-by-route contract comparisons, then T033 critical workflows. The initial local startup smoke passed, but broader journey and browser queue verification remain.
6. Keep T034 cutover documentation gated until the above parity and workflow findings are resolved.

## Evidence and Limitations

- Route declarations from all files under `routes/` were inventoried alongside the `index.js` mount list; implementation entry point: `backend-go/cmd/api/main.go`.
- Route and task evidence: `T031-backend.md`, `T031-mounted-routes.yaml`, `T038-backend.md`, `T038-unmounted-routes.yaml`, `plan.md`, and `checkpoints/tasks-to-impl.yaml`.
- Package evidence: `backend-go/internal/auth/`, `commerce/`, `locations/`, `vendor/`, `admin/`, `publiccontent/`, and `integrations/`.
- The report does not claim that every response or business rule is equivalent; unresolved behavior is labeled above.
- This is the current known-gap inventory, not proof that no additional behavioral differences exist. T032 is the required exhaustive route-by-route comparison.
- Earlier artifacts may contain stale status snapshots (for example, pre-T038 notes that `/api/vendors/me` was excluded). Use the latest plan/checkpoints and this inventory for current status.
- No `.env` contents or credentials were read or copied for this audit.
