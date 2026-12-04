# T022 — Administrator Vendor, User, Order, Category, and Hero Operations

## Result

T022's assigned operations are implemented in `backend-go/internal/admin/operations.go` and mounted through the shared route registrar in `cmd/api/main.go`. Admin-protected routes use the completed T007 verifier; search and mutation limiters are injected from the existing platform policies. The Express category-list route remains public, matching its source middleware.

The Go registrar covers all 23 T022-owned Express declarations (22 unique method/path pairs; the duplicate `GET /api/admin/vendors` declaration shares one Go handler). The collection GET also accepts the mounted root path with and without a trailing slash. The admin CRUD HTTP tests exercise these handlers with SQL mocks.

T028 now supplies the shared Cloudinary-compatible media integration for multipart category and hero-slide uploads, alongside existing `image_url` behavior. Express remains the default/fallback; cutover documentation was not changed because T032–T033.1 have not passed.

## Mounted T022 Route Coverage

| Method | Path | Authorization | Go behavior |
|---|---|---|---|
| GET | `/api/admin/vendors` and `/api/admin/vendors/` | Admin | List vendors; handles the duplicate source declaration |
| GET | `/api/admin/vendors/pending` | Admin | List pending vendors |
| PATCH | `/api/admin/vendors/{id}/approve` | Admin | Approve vendor |
| PATCH | `/api/admin/vendors/{id}/reject` | Admin | Reject vendor |
| DELETE | `/api/admin/vendors/{id}` | Admin | Delete vendor |
| PUT | `/api/admin/vendors/{id}/approve` | Admin | Legacy admin-router approval alias |
| PUT | `/api/admin/vendors/{id}/reject` | Admin | Legacy admin-router rejection alias |
| GET | `/api/admin/users/summary` | Admin | Return non-admin user count |
| GET | `/api/admin/users/search` | Admin | Minimum-four-character targeted search |
| GET | `/api/admin/users` | Admin | List non-admin users |
| DELETE | `/api/admin/users/{id}` | Admin | Lock and delete non-admin user and reset tokens transactionally |
| PUT | `/api/admin/users/{id}/promote` | Admin | Promote user to admin role |
| POST | `/api/admin/categories` | Admin | Create category |
| GET | `/api/admin/categories` | Public | List categories with product counts |
| PUT | `/api/admin/categories/{id}` | Admin | Update category |
| DELETE | `/api/admin/categories/{id}` | Admin | Delete category |
| GET | `/api/admin/orders` | Admin | List order/customer details with JSON item arrays |
| PUT | `/api/admin/orders/{id}/status` | Admin | Update status and return the updated order |
| POST | `/api/admin/hero-slides` | Admin | Create hero slide from an image URL |
| GET | `/api/admin/hero-slides` | Admin | List slides in display order |
| PUT | `/api/admin/hero-slides/{id}` | Admin | Update whitelisted slide fields |
| DELETE | `/api/admin/hero-slides/{id}` | Admin | Delete slide |

`routes/adminVendors.js` also contains four product-approval endpoints, and `routes/adminRoutes.js` contains four product/vendor helper endpoints. Those adjacent operations use `adminProductApprovalController.js` / `adminProductController.js`, are separate from T022's vendor CRUD subset, and are now registered/tested under follow-up T031.4.

The follow-up contract test `TestVendorApprovalAliasesAndPublicCategoryListReturnSuccess` verifies successful HTTP/SQL-backed responses for the legacy PUT approval alias, PATCH rejection alias, and intentionally public category-list route.

## Upstream Artifacts Consumed

- `.github/modernize/rearchitecture/artifacts/plan.md#T022` — assigned operation scope and source mappings.
- `.github/modernize/rearchitecture/artifacts/spec.md#REQ-002, REQ-003, REQ-006, REQ-009, REQ-011` — contract fidelity, admin authorization, operations, existing-schema preservation, and client compatibility.
- `.github/modernize/rearchitecture/artifacts/checkpoints/tasks-to-impl.yaml#T007` — completed admin verifier dependency.
- `.github/modernize/rearchitecture/artifacts/T015-backend.md#Scope and mounted route coverage` — existing customer order routes are separate from admin order operations.
- `.github/modernize/rearchitecture/artifacts/T028-backend.md#Media Uploads` — shared media adapter and admin category/hero upload field handling.
- `.github/modernize/rearchitecture/artifacts/T031-backend.md#Remaining Route Gaps` and `.github/modernize/rearchitecture/artifacts/checkpoints/T031-mounted-routes.yaml` — current global route registration snapshot: 143/143 unique pairs registered; independent assertion and parity gates remain pending.

## Evidence Mapping

- `plan.md#T022` + `spec.md#REQ-006` → `backend-go/internal/admin/operations.go#RegisterRoutes` → T022's vendor/user/category/order/hero routes are registered with matching public/admin access boundaries.
- `tasks-to-impl.yaml#T007` + `spec.md#REQ-003` → `operations_test.go#TestManagementRoutesAreMountedAndAdminProtected` → anonymous callers receive 401 and a non-admin receives 403 on protected operations.
- `T015-backend.md#Scope and mounted route coverage` + `spec.md#REQ-009` → `operations.go#listOrders` and `#updateOrderStatus` → admin order listing and status mutation are separate from customer order transaction logic.
- `T028-backend.md#Media Uploads` → `operations.go` → category and hero-slide multipart images use the shared Cloudinary-compatible provider; existing URL-only workflows remain supported.
- `T031-mounted-routes.yaml#routes` → T022-owned category, hero, order, user, and vendor CRUD pairs are marked registered; the manifest's 19 remaining gaps are outside this T022 CRUD subset and require owner reconciliation for adjacent vendor/product routes.

## Test Results

- Focused tests: `cd backend-go && go test -json -race -count=1 ./internal/admin`
  - Passed: 59 test events
  - Failed: 0
  - Skipped: 0
- Focused build: `cd backend-go && go build ./internal/admin ./cmd/api` — passed.
- Focused vet: `cd backend-go && go vet ./internal/admin ./cmd/api` — passed.
- Full tests: `cd backend-go && env -u NYLE_TEST_DATABASE_URL go test -json -race -count=1 ./...`
  - Passed: 217 test events across 11 test-bearing packages
  - Failed: 0
  - Skipped: 11 PostgreSQL-dependent tests because the test database URL was unset
- Full build: `cd backend-go && go build ./...` — passed.
- Full vet: `cd backend-go && go vet ./...` — passed.
- Runtime HTTP verification: the mounted handlers are exercised over `httptest` requests with SQL mocks; no external API server/database credentials were used.
- Endpoint contract script discovery: no `api-test.sh`, `api-check.sh`, `smoke.sh`, `health-check.sh`, or `test-api.sh` exists at the repository root.
- This verification reran the admin package and full Go race suite/build/vet on 2026-12-04; it did not run an external-service startup or Express-vs-Go parity comparison.
- No `.env` or secrets were read, printed, copied, or altered.

## Remaining Plan Work and Route Gaps

The refreshed T031 checkpoint records 144 source declarations, 143 unique method/path pairs, **143 registered pairs, and zero uncovered pairs**. T031.4 closes the eight adjacent admin-vendor method/path gaps; T011 catalog, T031.2 vendor-approval, and T031.3 partner route entries are also reflected in the manifest. The independent all-route assertion and behavioral parity remain pending; see `T031-backend.md` and `checkpoints/T031-mounted-routes.yaml`.

Current plan/checkpoint state for T011–T034:

- T022's assigned CRUD operations are complete; T031.4 independently closes the eight adjacent admin-vendor routes. Consult the current `plan.md` and `checkpoints/tasks-to-impl.yaml` for overall task state.
- T017/T028 media implementation is complete. T032–T034 cannot be considered passed from this batch's tests.

## Upstream/Parity Notes

- T022's assigned CRUD operations are complete; current route registration is 143/143 unique method/path pairs.
- The current T031 manifest is a route-registration snapshot, not an Express-versus-Go contract comparison.
- README startup/cutover instructions were intentionally left unchanged. T034 remains gated on parity passing and must preserve Express as fallback.
