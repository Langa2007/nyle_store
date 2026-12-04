# T012 — Cart Read/Write/Sync Behavior

## Status

**Complete for T012.** The Go commerce registrar now serves all five cart method/path pairs from the mounted Express router. Existing Express startup/default behavior remains unchanged.

## Route Coverage

| Method | Path | Behavior |
|---|---|---|
| GET | `/api/cart` | Resolves user/session cart and returns cart items with product fields. |
| POST | `/api/cart/items` | Creates or resolves a cart, inserts an item or increments its existing quantity. |
| PUT | `/api/cart/items/:id` | Updates an item quantity; rejects values below one. |
| DELETE | `/api/cart/items/:id` | Removes the requested cart item. |
| POST | `/api/cart/sync` | Replaces the selected cart's items with client-provided items. |

Mutation routes use the configured cart mutation limiter. The legacy client-supplied `user_id`/`session_id` model is retained: known users use their account cart, unknown users fall back to the supplied session, and requests without a session receive a generated anonymous session ID. No schema migration was added.

## Deliverables

- [batch-report-T012.yaml](./batch-report-T012.yaml) — task traceability, source references, changed files, and verification evidence.
- `backend-go/internal/commerce/cart.go` — handlers and cart persistence.
- `backend-go/internal/commerce/cart_test.go` — composed-handler/SQL contract tests.
- `backend-go/internal/commerce/cart_integration_test.go` — isolated PostgreSQL persistence journey.

## Upstream Artifacts Consumed

- `.github/modernize/rearchitecture/artifacts/plan.md#T012` — assigned behavior and source routes/controllers.
- `.github/modernize/rearchitecture/artifacts/spec.md#REQ-004` — cart contract and customer-journey compatibility.
- `.github/modernize/rearchitecture/artifacts/data-model.md#Persistence` — existing PostgreSQL schema/data preservation constraint.
- `.github/modernize/rearchitecture/artifacts/T031-backend.md#Remaining Route Gaps` — current global parity gaps and cutover status.

## Evidence Mapping

- `plan.md#T012` + `routes/cart.js` → `internal/commerce/saved_items.go#RegisterRoutes` → all five mounted cart method/path pairs are registered and exercised through `platform.NewHandler`.
- `spec.md#REQ-004` + `controllers/cartController.js` → `internal/commerce/cart.go` → cart read, add/increment, update, delete, sync, user/session fallback, and response fields are covered by HTTP/SQL contract tests.
- `data-model.md#Persistence` → `cart_integration_test.go#TestCartPostgresPersistenceReadBackAndSync` → isolated PostgreSQL verifies persisted add, read-back, replacement sync, update, and delete without modifying production schema.
- `T031-backend.md#Remaining Route Gaps` → the broader migration status below; T012 completion does not close the independent route-parity gate.

## Test Results

- Focused command: `cd backend-go && env -u NYLE_TEST_DATABASE_URL go test -json -race -count=1 -run '^TestCart' ./internal/commerce`
  - Passed: 11 test events.
  - Failed: 0.
  - Skipped: 1 optional PostgreSQL test (run separately below).
- PostgreSQL integration: `docker compose -p nyle-store-go-cart-test -f backend-go/compose.test.yml up -d --wait`, then `NYLE_TEST_DATABASE_URL='postgres://nyle_test@127.0.0.1:55432/nyle_test?sslmode=disable' go test -race -count=1 ./internal/commerce -run '^TestCartPostgresPersistenceReadBackAndSync$'`
  - Passed: 1 test.
  - Failed: 0.
  - Skipped: 0.
  - Test Compose services were stopped after completion.
- Full command: `cd backend-go && env -u NYLE_TEST_DATABASE_URL go test -json -race -count=1 ./...`
  - Passed: 162 test events across 10 test-bearing packages.
  - Failed: 0.
  - Skipped: 11 database-backed tests because `NYLE_TEST_DATABASE_URL` was unset; the cart PostgreSQL journey was run separately.
- Build: `cd backend-go && go build ./...` — passed.
- Vet: `cd backend-go && go vet ./...` — passed.
- Diff validation: `git diff --check` — passed.
- No API contract script was present. All five cart endpoints were sent HTTP requests through the composed Go handler; the persistence journey also used that handler with PostgreSQL. Production-configured service startup was not attempted.

## Broader T011–T034 Status

T012 is complete. Other tasks marked complete in the current plan are `T013, T014, T015, T018, T021, T022, T023, T025, T026, T027`. Remaining pending tasks are `T011, T016, T017, T019, T020, T024, T028, T029, T030, T030.1, T031, T032, T033, T033.1, T034`.

The independent T031 audit still reports 19 unregistered unique pairs (144 declarations, 143 unique):

- Catalog/T011: `GET /api/products/search`, `/api/products/categories`, `/api/products`, `/api/products/:id`.
- Vendor/T017: `GET /api/vendors/pending`, `PUT /api/vendors/:id/approve`, `/api/vendors/:id/reject`.
- Partner/T019: `POST /api/partners/apply`, `GET /api/partners/applications`, `PUT /api/partners/applications/:id/contacted`, `/api/partners/applications/:id/status`.
- Admin vendor operations: `GET /api/admin/vendors/products/pending`; `POST /api/admin/vendors/products/:id/approve`, `/reject`, `/bulk-approve`; `POST /api/admin/vendors/create-or-select`; `GET /api/admin/vendors/active-list`, `/details/:id`, `/:vendor_id/products`. T031 identifies this group as an eight-route discrepancy against T022's complete status; coordinator reconciliation is still needed.

T017 also remains partial pending media support. T031–T034 parity/runtime/cutover gates remain incomplete; Express stays the default/fallback.
