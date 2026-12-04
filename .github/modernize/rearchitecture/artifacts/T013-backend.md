# T013 — Wishlist and Recently Viewed Backend

## Result

Implemented T013: all four wishlist and all four recently-viewed Express routes are mounted in the Go HTTP server. Ownership remains user-first with anonymous session fallback; guest-to-user synchronization, approved-product reads, and the 24-item recently-viewed retention rule are preserved. No Express source/default or environment/secrets were changed.

| Method | Go path | Coverage |
|---|---|---|
| GET | `/api/wishlist` | User/session read, approved products, count |
| POST | `/api/wishlist/toggle` | Add/remove by actor and product |
| POST | `/api/wishlist/sync` | Merge anonymous items into user and clear session |
| DELETE | `/api/wishlist/items/{productId}` | Remove actor-owned item |
| GET | `/api/recently-viewed` | User/session read, optional limit, total count |
| POST | `/api/recently-viewed` | Track/update item and trim to 24 |
| POST | `/api/recently-viewed/sync` | Merge, trim, and return user history |
| DELETE | `/api/recently-viewed` | Clear actor history |

The route tests exercise the mounted HTTP server and SQL integration boundaries, including actor/product validation, user ownership, guest sync, and preserving anonymous wishlist rows when a merge insert fails.

The source audit also caught two observable edge cases and added regression tests: JavaScript `Number(true)` accepts product ID `1`, and a negative recently-viewed `limit` reaches PostgreSQL and returns the existing 500 error contract rather than silently defaulting to eight.

The source-anchored port preserved the controller decision points: 20 in the wishlist controller and 17 in the recently-viewed controller (the router modules contain no conditional branches).

## Deliverables

- [batch-report-T013.yaml](./batch-report-T013.yaml) — structured task, traceability, and verification report.
- `backend-go/internal/commerce/saved_items.go` — Go endpoint implementation.
- `backend-go/internal/commerce/saved_items_test.go` — mounted HTTP/SQL contract tests.

## Upstream Artifacts Consumed

- `.github/modernize/rearchitecture/artifacts/plan.md#T013` — task scope and source mappings.
- `.github/modernize/rearchitecture/artifacts/T013.1-backend.md` — verified the previous shared-bootstrap compile issue was resolved.
- `.github/modernize/rearchitecture/artifacts/T014.1-backend.md` — supplied the current integrated-package and full-validation context.
- `.github/modernize/rearchitecture/artifacts/spec.md#REQ-004` and `#REQ-002` — saved-item behavior and API contract compatibility.
- `.github/modernize/rearchitecture/artifacts/data-model.md#Important Persistence Semantics` — owner constraints and existing schema preservation.
- `.github/modernize/rearchitecture/artifacts/checkpoints/tasks-to-impl.yaml#T006` — confirmed the prerequisite identity implementation is retained; saved-item routes continue to accept the legacy user/session actor fields.

## Evidence Mapping

- `plan.md#T013` → `backend-go/internal/commerce/saved_items.go` → all eight routes are registered; `saved_items_test.go` drives each over `httptest.Server`.
- `spec.md#REQ-004` → user/session read, toggle, clear, track, sync, count, and retention behavior → focused HTTP/SQL contract tests pass.
- `data-model.md#Important Persistence Semantics` → no schema migration; user IDs are compared textually for reads and resolved through `users.id` for writes to support deployed ID types and preserve FK/check constraints.
- `plan.md#REQ-002` → route output/status and validation behavior → test assertions cover responses and invalid input.
- `T013.1-backend.md#Test Results` and `T014.1-backend.md#Test Results` → current shared bootstrap and all Go packages → focused and full checks now pass.

## Test Results

- Command: `cd backend-go && go test -race -count=1 -run 'TestWishlistRoutesAreMountedAndPreserveUserSessionContracts|TestRecentlyViewedRoutesAreMountedAndPreserveUserSessionContracts|TestSavedItemRoutesValidateActorAndProductIDs' ./internal/commerce`
  - Passed: 15 test/subtest events
  - Failed: 0
  - Skipped: 0
- Command: `cd backend-go && go test -race -count=1 ./internal/commerce ./internal/platform`
  - Passed: 2 packages
  - Failed: 0
  - Skipped: 0
- Command: `cd backend-go && go vet ./internal/commerce ./internal/platform`
  - Passed.
- Command: `cd backend-go && go build ./internal/commerce ./internal/platform`
  - Passed.
- Full command: `cd backend-go && env -u NYLE_TEST_DATABASE_URL go test -race -count=1 ./...`
  - Passed: 10 packages; 2 command packages have no test files
  - Failed: 0
  - Skipped: 10 PostgreSQL-backed tests (test database URL unset)
- Full command: `cd backend-go && go build ./...`
  - Passed: all packages
  - Failed: 0
- Full command: `cd backend-go && go vet ./...`
  - Passed: all packages
  - Failed: 0

The endpoint contract test script discovery found no `api-test.sh`, `api-check.sh`, `smoke.sh`, `health-check.sh`, or `test-api.sh`. The mounted HTTP tests exercise all eight T013 routes through `platform.NewHandler`. Full Go verification passes in this worktree.

## Current Plan Status and Gaps

T013 is complete with no route gaps (8/8 method/path pairs covered by mounted-server tests). The full 144-route manifest has not been generated, so current whole-project route gaps remain unknown. The checkpoint's pending tasks in scope T011–T034 are: `T011, T012, T016, T017, T018, T019, T020, T021, T022, T024, T028, T029, T030, T030.1, T031, T032, T033, T033.1, T034`. The checkpoint/plan show T014, T015, T023, T025–T027 complete. The board still marks T014/T015 and T023 in progress; it is read-only and was not edited.

Express remains the default/fallback. T034 cutover documentation remains pending because T031–T033.1 parity and startup gates have not passed. The full Go build/test/vet gates pass, but ten database-backed tests were skipped without `NYLE_TEST_DATABASE_URL`, and route parity is still unverified outside T013.

## Issues

- Whole-project route gaps are unknown until T031 produces the 144-route manifest; the database-backed integration subset was skipped.
- No `.env` or secrets were read, printed, copied, or altered.

## Test Results

- Focused T013 contract: 15 passed, 0 failed, 0 skipped.
- Focused commerce/platform: 2 packages passed, 0 failed, 0 skipped.
- Full Go tests: 10 packages passed, 0 failed, 10 database-backed tests skipped; 2 command packages contain no tests.
- Full build: passed.
- Full vet: passed.
