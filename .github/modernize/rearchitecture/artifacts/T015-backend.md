# T015 — Customer order APIs

## Status

**T015 is complete.** The original full-module compile blocker is resolved in the integrated tree, as recorded by T014.1. This task's follow-up re-ran the focused commerce tests and module-wide race tests/build/vet successfully. No order implementation changes were needed in this follow-up. Express remains the default/fallback.

## Scope and mounted route coverage

The Go order registrar wires the eight order method/path pairs from `routes/orders.js` and `routes/customerOrders.js`:

| Method | Path | Authorization |
|---|---|---|
| POST | `/api/orders` | Source behavior retained |
| GET | `/api/orders` | Source behavior retained |
| GET | `/api/orders/details` | Admin |
| GET | `/api/orders/user/{id}` | Source behavior retained |
| PUT | `/api/orders/{id}/status` | Admin |
| POST | `/api/customer/orders` | User token required in Go; see contract note |
| GET | `/api/customer/orders` | Source behavior retained |
| GET | `/api/customer/orders/{id}` | Source behavior retained |

Order creation uses one PostgreSQL transaction: product rows are selected `FOR UPDATE`, stock is validated, the order and item rows are inserted, inventory is decremented, then the transaction commits. Every error before commit rolls the transaction back.

The customer list selects `total_amount AS total`: the source controller selects `total`, although the existing order model/schema stores `total_amount`. This keeps the intended list response key while avoiding a query against a missing column.

## Upstream Artifacts Consumed

- `.github/modernize/rearchitecture/artifacts/T013.1-backend.md` — confirmed the shared route-registrar bootstrap was integrated and package-wide compile failures had been rechecked.
- `.github/modernize/rearchitecture/artifacts/T014.1-backend.md` — resolved stale shared-content compiler findings and recorded the full Go test/build/vet gate.
- `.github/modernize/rearchitecture/artifacts/plan.md#T015` — task scope and source mapping.
- `.github/modernize/rearchitecture/artifacts/spec.md#REQ-002, REQ-003, REQ-004, REQ-009, REQ-011` — contract, identity, atomic commerce, schema preservation, and client compatibility constraints.
- `.github/modernize/rearchitecture/artifacts/data-model.md#Important Persistence Semantics` — transaction, stock-locking, and existing-schema requirements.
- `.github/modernize/rearchitecture/artifacts/checkpoints/tasks-to-impl.yaml#T006` — completed user-authentication dependency.

## Evidence Mapping

- `T013.1-backend.md#Result` + `T014.1-backend.md#Test Results` → the shared registrar wiring and current full-module verification below → `OrderService.RegisterRoutes` is integrated in the composed handler and current package/module gates pass.
- `plan.md#T015` + `spec.md#REQ-004` → `backend-go/internal/commerce/orders.go#createOrder` → `TestAdminOrderCreationLocksStockAndCommitsOrderAtomically` and `TestInsufficientStockRollsBackOrderTransaction`.
- `spec.md#REQ-002, REQ-011` → the eight mounted order routes registered by `OrderService.RegisterRoutes` → list/detail/status and create-response contract tests in `orders_test.go`.
- `spec.md#REQ-003` + completed `T006` auth middleware → `POST /api/customer/orders` → authenticated customer creation succeeds; missing token returns 401.
- `data-model.md#Important Persistence Semantics` → `SELECT ... FOR UPDATE`, transaction-bound order/item inserts, and stock decrement → focused commerce race tests pass.

## Contract Note

Express mounts the customer create route without an explicit auth middleware, but its controller reads `req.user.id`. The Go route applies the existing T006 `UserAuth` middleware so a valid customer can place an order; unauthenticated requests now receive 401 rather than reaching a likely controller error. This source/target difference was escalated for T032 parity resolution.

The storefront `nyle-frontend/src/services/orderService.js#getOrderById` calls `GET /api/orders/{id}`, but neither mounted Express order router declares that method/path. The mounted detail API is `GET /api/customer/orders/{id}`. No unmounted compatibility alias was added because the spec defines the 144 mounted source routes as the parity baseline; the coordinator was asked to decide whether this client/source mismatch needs a separate compatibility route.

## Test Results

- Focused command: `cd backend-go && go test -race ./internal/commerce -count=1`
  - Passed: 9 top-level commerce tests (6 order tests and 3 saved-item tests)
  - Failed: 0
  - Skipped: 0
- Focused build: `cd backend-go && go build ./internal/commerce` — passed.
- Focused vet: `cd backend-go && go vet ./internal/commerce` — passed.
- Follow-up focused command: `cd backend-go && go test -race -count=1 ./internal/commerce`
  - Passed: commerce package, including mounted order HTTP contracts and transaction/rollback tests
  - Failed: 0
  - Skipped: 0
- Follow-up full command: `cd backend-go && env -u NYLE_TEST_DATABASE_URL go test -race -count=1 ./...`
  - Passed: 90 test events
  - Failed: 0
  - Skipped: 10 PostgreSQL-backed test cases (external test database URL intentionally unset)
- Follow-up build: `cd backend-go && go build ./...` — passed for all packages.
- Follow-up vet: `cd backend-go && go vet ./...` — passed for all packages.

No `.env` or secret files were read, printed, copied, or altered.

## Remaining Work / Blockers

- T015 is complete in the implementation plan and checkpoint; this report now reflects that verified state.
- T016 catalog-to-order integration and persistence read-back remain pending and depend on T011–T015.
- T031’s 144-route manifest has not been run; this report verifies only the eight T015 order routes.
- Client call `GET /api/orders/{id}` is not mounted by Express or Go; see the contract note and coordinator escalation.
- Full requested T011–T034 execution remains incomplete. The checkpoint's pending list includes T011, T012, T016, T017 (partial), T018, T019, T020, T021, T022, T024, T028, T029, T030, T030.1, T031, T032, T033, T033.1, and T034. T013, T014, T015, T023, T025, T026, and T027 are completed in the plan/checkpoint. The board remains read-only and has stale in-progress entries.
