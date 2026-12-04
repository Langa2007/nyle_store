# T017 — Vendor Product Workflow

**Status:** Complete. The eight mounted vendor product method/path pairs and their Cloudinary-compatible multipart image-upload behavior are implemented and covered by focused HTTP/provider tests. T031.2 supplies the active vendor approval routes. Express remains the default/fallback.

## What Was Implemented

- Implemented vendor-authenticated product create/list/update/delete, status-filtered drafts/pending lists, product statistics/quota response, draft submission, and plan-limit enforcement in `backend-go/internal/vendor`.
- Preserved verified-claim ownership constraints for product reads and mutations, approved-vendor submission checks, trusted-vendor auto-approval, approved-count updates, and transaction boundaries.
- Added create/update replacement of `product_variants` within the same product transaction, including attributes, price/stock fallback, SKU generation, and image URL fields.
- Registered the service through the shared `RouteRegistrar` bootstrap and applied existing vendor mutation/search limiters.
- The eight mounted Express declarations are covered by authenticated handler tests; tests also exercise both root collection forms (with and without trailing slash).
- T017 did not add `/api/vendors/me`: at that time, its controller was only routed by `routes/vendors.js`, which is not imported/mounted by `index.js`. T038 later implemented this and the other unique routes from the explicitly requested unmounted modules; see `T038-backend.md`.

## Scope Notes

- The three active `/api/vendors` pending/approve/reject routes were a separate mounted-route gap identified by T031; they are now registered and tested by T031.2.
- No live PostgreSQL or Express-versus-Go contract run was performed for this batch; vendor unit/HTTP handler tests use SQL mocks.
- T028 adds the Cloudinary Upload API adapter for vendor product main/gallery image fields; see `T028-backend.md` and `backend-go/INTEGRATIONS.md` for accepted media constraints and provider configuration.
- T031’s global mounted-route manifest records all 143 unique pairs registered. Its independent route assertion and later parity gates remain pending.

## Mounted T017 Route Coverage

Source: `routes/vendorProducts.js`, mounted at `/api/vendor/products` by `index.js`.

| Method | Path | Go handler and evidence |
|---|---|---|
| POST | `/api/vendor/products/` | `createProduct`; auth, limit, draft/trusted create, variant write tests |
| GET | `/api/vendor/products/` | `listProducts`; vendor-scoped list and pagination tests |
| PUT | `/api/vendor/products/:id` | `updateProduct`; ownership, reapproval, and variant replacement tests |
| DELETE | `/api/vendor/products/:id` | `deleteProduct`; vendor-owned delete test |
| GET | `/api/vendor/products/stats` | `productStats`; stats and quota test |
| POST | `/api/vendor/products/:id/submit` | `submitForApproval`; owned draft submission test |
| GET | `/api/vendor/products/drafts` | `listDrafts`; vendor-scoped draft filter test |
| GET | `/api/vendor/products/pending` | `listPending`; vendor-scoped pending filter test |

Go `ServeMux` additionally accepts the collection path without a trailing slash for POST and GET, matching both root path forms.

## Upstream Artifacts Consumed

- `.github/modernize/rearchitecture/artifacts/plan.md#T017` — task scope, source files, and media integration boundary.
- `.github/modernize/rearchitecture/artifacts/spec.md#Scope Baseline, REQ-002, REQ-003, REQ-005, REQ-009, REQ-012` — mounted-route scope, contract/auth, existing PostgreSQL behavior, and fallback constraints.
- `.github/modernize/rearchitecture/artifacts/data-model.md#Important Persistence Semantics` — preserve existing product/vendor schema and ownership semantics.
- `.github/modernize/rearchitecture/artifacts/T013.1-backend.md` — current shared bootstrap and all-package Go verification evidence.
- `.github/modernize/rearchitecture/artifacts/T014.1-backend.md` — current shared package integration and full Go verification evidence.
- `.github/modernize/rearchitecture/artifacts/checkpoints/tasks-to-impl.yaml#T017` — task status and pending-work bookkeeping.
- `learnings/backend/vendor-product-route-wiring.md` and `learnings/backend/route-registrar-pattern.md` — dedicated registrar, verified vendor identity, and collection path conventions.

## Evidence Mapping

- `spec.md#REQ-002, REQ-003, REQ-005, REQ-009` → `backend-go/internal/vendor/products.go` → vendor ownership, CRUD, limits, and variant persistence covered by the focused race-tested suite.
- `spec.md#Scope Baseline` → `index.js` and `routes/vendorRoutes.js` → `/api/vendors/me` is not runtime-mounted by Express. It was added later under explicit all-route-module scope by T038.
- `T028-backend.md#Media Uploads` → `backend-go/internal/vendor/products.go` → multipart main/gallery media fields are uploaded through the injected Cloudinary-compatible provider; URL-only image fields remain accepted.
- `plan.md#T031` → global route parity → remains pending; this artifact makes no full-route coverage claim.

## Test Results

- Command: `cd backend-go && go test -race -count=1 ./internal/vendor`
  - Passed: 64 test events
  - Failed: 0
  - Skipped: 0
- Command: `cd backend-go && go build ./internal/vendor`
  - Passed: package build
  - Failed: 0
- Command: `cd backend-go && go vet ./internal/vendor`
  - Passed: package vet
  - Failed: 0
- Command: `cd backend-go && env -u NYLE_TEST_DATABASE_URL go test -json -race -count=1 ./...`
  - Passed: 216 test events
  - Failed: 0
  - Skipped: 10 test events (database-dependent integration coverage disabled)
- Command: `cd backend-go && go build ./...`
  - Passed: all packages, including both command packages
  - Failed: 0
- Command: `cd backend-go && go vet ./...`
  - Passed: all packages
  - Failed: 0
- T028 focused provider/upload suite: `cd backend-go && go test -json -race -count=1 ./internal/integrations ./internal/auth ./internal/admin ./internal/vendor ./internal/config`
  - Passed: 143 test events
  - Failed: 0
  - Skipped: 5 environment-dependent tests

No `.env` or secret files were read, printed, copied, or altered.
