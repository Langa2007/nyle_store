# T023 — Admin notification summary route

## Result

Implemented and mounted `GET /api/admin/notifications/summary` in the Go HTTP service. It returns the existing response keys (`success`, `total`, and six named `details` counts), including pending partner applications in either `pending` or `termination_notice` state. The query failure response retains the existing HTTP 500 error message. The endpoint is wired through the shared admin verifier.

The source Express route does not apply route-level authorization, while the feature contract requires admin authorization. Go follows the latter; this intentional contract difference was raised to the coordinator for explicit parity handling before T032.

## Upstream Artifacts Consumed

- `.github/modernize/rearchitecture/artifacts/plan.md#T023` — task scope and source references.
- `.github/modernize/rearchitecture/artifacts/spec.md#REQ-002` — observable API contract preservation.
- `.github/modernize/rearchitecture/artifacts/spec.md#REQ-003` — authentication and authorization behavior.
- `.github/modernize/rearchitecture/artifacts/spec.md#REQ-006` — administrator operations.
- `.github/modernize/rearchitecture/artifacts/checkpoints/tasks-to-impl.yaml#T007` — established admin authentication/verifier.
- `.github/modernize/rearchitecture/artifacts/checkpoints/tasks-to-impl.yaml#T008` — existing vendor notification-summary implementation and completed dependency evidence.
- `.github/modernize/rearchitecture/artifacts/T013.1-backend.md` — current shared bootstrap verification and distinction between compilation and route parity.
- `.github/modernize/rearchitecture/artifacts/T014.1-backend.md` — current integrated Go test/build/vet evidence and shared package status.
- `.github/modernize/rearchitecture/artifacts/plan.md#T011-T034` and `checkpoints/tasks-to-impl.yaml#T011-T034` — current task completion markers and dependency gates.

## Evidence Mapping

- `plan.md#T023` + `spec.md#REQ-006` → `backend-go/internal/admin/notifications.go` registers the mounted summary route and aggregates all six notification categories.
- `tasks-to-impl.yaml#T007` + `spec.md#REQ-003` → `cmd/api/main.go` injects `authService.VerifyAdmin`; `notifications_test.go` verifies anonymous and non-admin rejection.
- `routes/adminNotifications.js#GET /summary` → `/api/admin/notifications/summary` preserves success payload fields and database-error status/message; tests verify returned counts and failure response.
- `T013.1-backend.md#Test Results` and `T014.1-backend.md#Test Results` → current run full test/build/vet results below → earlier shared-package compile errors no longer reproduce; successful compilation does not close T031 route parity.

## Test Results

- Command: `cd backend-go && go test -race -count=1 ./internal/admin`
- Passed: 3
- Failed: 0
- Skipped: 0
- Failure details: none.
- Vet: `cd backend-go && go vet ./internal/admin` — passed.

The endpoint test uses the platform router and SQL mocks. Full mounted-route parity, Express-versus-Go auth contract resolution, and complete migration verification remain outstanding tasks.

## Integration Build Check

- Command: `cd backend-go && go build ./cmd/api`
- Result: failed (exit code 1) before application build completion.
- Blocker: the current in-progress `internal/content/support.go` references undefined `Service`, `Middleware`, and `Limiters`; `cmd/api` imports that package. This is outside T023 and was escalated to the coordinator. Rerun after T025 content integration.

## Full Go Verification Snapshot

- `cd backend-go && env -u NYLE_TEST_DATABASE_URL go test ./...` — exit 1. `internal/admin` and seven other package test suites passed; `cmd/api`, `internal/content`, and `internal/publiccontent` failed to compile. `internal/content/content_test.go` was missing at test discovery; `internal/publiccontent/support.go` references undefined `truthy` at lines 81, 84, and 276.
- `cd backend-go && go build ./...` — exit 1 due to undefined `truthy` in `internal/publiccontent/support.go`.
- `cd backend-go && go vet ./...` — exit 1 due to the same undefined `truthy` references.
- These are in-progress non-T023 packages and were escalated; no out-of-scope fixes were made.
- Exact repository-wide route gaps remain unenumerated until T031 generates the mounted route manifest.

## Files Updated

- `backend-go/internal/admin/notifications.go`
- `backend-go/internal/admin/notifications_test.go`
- `backend-go/cmd/api/main.go`
- `README.md`
- `.github/modernize/rearchitecture/artifacts/plan.md`
- `.github/modernize/rearchitecture/artifacts/checkpoints/tasks-to-impl.yaml`

## Run 807cebe4-d31b-4ac1-bb35-e843e6271290 — Scope and Current Verification

The assigned T023 route remains implemented and completed; no application source files or Express defaults were changed in this follow-up. Executing all T011–T034 would span dependent customer, vendor, admin CRUD, integration, and parity work across many interdependent files, so execution stopped at the high-complexity scope gate. T034 startup/cutover documentation was not changed because its T033/T033.1 parity prerequisites remain incomplete. The read-only board labels some work as in progress while the plan/checkpoint mark T013/T014/T015/T023 complete; this discrepancy needs coordinator reconciliation.

### Task status in the current plan/checkpoint

- Completed within T011–T034: T013, T014, T015, T023, T025, T026, T027 (7 tasks).
- Pending within T011–T034: T011, T012, T016, T017, T018, T019, T020, T021, T022, T024, T028, T029, T030, T030.1, T031, T032, T033, T033.1, T034 (19 tasks).
- T017 remains partial: the eight mounted vendor-product routes, ownership/limit behavior, and `product_variants` create/update writes are present; multipart file upload remains delegated to T028. The prior wording that variant writes were missing is superseded by the later T017 implementation/checkpoint.
- Completed auth tasks T006–T010 are unchanged.

### Route gaps and parity status

- The exact current method/path gap list is not verified: T031 has not generated/asserted the 144-route manifest, and T032/T033 have not run Express-versus-Go parity workflows.
- Remaining known route/workflow areas are catalog/product/category (T011), cart (T012), vendor leads and partner applications (T018–T020), admin product/vendor/user/order/category/hero CRUD (T021–T024), media/email delivery and Redis queue UI (T028–T030.1), and full route/contract/workflow parity (T031–T033.1).
- T017's earlier static snapshot recorded 77 unmatched pairs out of 144 at that earlier point. Later T013–T015 and T025–T027 work changed route coverage; that list is stale and must not be presented as the current exact gap set.
- T023 itself has the mounted `GET /api/admin/notifications/summary` route and focused authorization/response tests.

### Test Results

- Focused command: `cd backend-go && go test -race -count=1 ./internal/admin`
  - Passed: 3 test cases; Failed: 0; Skipped: 0.
- Final full-suite command: `cd backend-go && env -u NYLE_TEST_DATABASE_URL go test -json -race -count=1 ./...`
  - Passed: 91 test cases; Failed: 0; Skipped: 10 (PostgreSQL-backed integration cases skipped because `NYLE_TEST_DATABASE_URL` was unset).
- Build: `cd backend-go && go build ./...` — passed.
- Vet: `cd backend-go && go vet ./...` — passed.
- An initial verification from the repository root failed Go module discovery; the module is under `backend-go/`, and rerunning from that directory succeeded. One intermediate full JSON-count attempt reported failures but did not retain their details; two subsequent full race-suite runs passed with zero failures. Treat this as an unreproduced intermittent result, not a fully diagnosed failure.
- No live API server/DB endpoint probe, Express contract run, or browser queue test was performed; those require pending tasks and their test environment.
- No `.env` or secrets were read, printed, copied, or altered.

## Current Run Upstream Artifacts Consumed

- `.github/modernize/rearchitecture/artifacts/T013.1-backend.md` — shared bootstrap compile verification.
- `.github/modernize/rearchitecture/artifacts/T014.1-backend.md` — integrated package and full Go verification evidence.
- `.github/modernize/rearchitecture/artifacts/plan.md` — current task breakdown and completion markers.
- `.github/modernize/rearchitecture/artifacts/checkpoints/tasks-to-impl.yaml` — task completion/dependency evidence and T023 verification update.
- `.github/modernize/rearchitecture/artifacts/T017-backend.md` — partial vendor behavior and historical (stale) mounted-route gap snapshot.

## Current Run Evidence Mapping

- Current `go test -race` focused/full results and `go build ./...`/`go vet ./...` → test evidence above → T023 and the integrated Go module pass these verification gates; 10 external-DB tests are skipped.
- `plan.md#T011-T034` + `tasks-to-impl.yaml#T011-T034` → completion/pending list above → no unchecked work is marked complete by this follow-up.
- `T017-backend.md#Known T017 Gaps` plus the current checkpoint → multipart media upload remains outstanding; product-variant writes are implemented.
- `T017-backend.md#Remaining Missing Method/Path Pairs` → historical evidence only → exact current route gaps remain unverified until T031.

## Latest Verification Addendum — 2026-12-04

T023 remains implemented and completed; this assignment made no application-source changes. The request to execute all T011–T034 is not complete: it spans interdependent backend, tester, and architect tasks, and its route/integration/parity prerequisites are still open. T034 documentation was deliberately left unchanged because its parity gates have not passed. Express remains the documented default/fallback.

### Current plan state for T011–T034

- Completed in `plan.md`: T012, T013, T014, T015, T018, T021, T022, T023, T025, T026, T027.
- Pending in `plan.md`/`tasks-to-impl.yaml`: T011, T016, T017, T019, T020, T024, T028, T029, T030, T030.1, T031, T032, T033, T033.1, T034.
- T017 remains partial pending media integration. T022 is checked complete in the plan, but the latest recorded T031 manifest still lists eight mounted admin-vendor method/path gaps; route evidence takes precedence over the checkbox for parity.
- Completed auth tasks T006–T010 are unchanged.

### Latest Go verification

- Focused command: `cd backend-go && go test -race -count=1 -json ./internal/admin`
  - Passed: 48 test/subtest events; Failed: 0; Skipped: 0.
- Full command: `cd backend-go && env -u NYLE_TEST_DATABASE_URL go test -race -count=1 -json ./...`
  - Passed: 162 test events; Failed: 0; Skipped: 11 PostgreSQL-backed tests because `NYLE_TEST_DATABASE_URL` was unset.
- Build: `cd backend-go && go build ./...` — passed.
- Vet: `cd backend-go && go vet ./...` — passed.
- API contract scripts (`api-test.sh`, `api-check.sh`, `smoke.sh`, `health-check.sh`, `test-api.sh`) were not present at the repository root.

### Route gaps and blockers

The latest recorded mounted-route audit (`checkpoints/T031-mounted-routes.yaml`) counts 144 declarations, 143 unique method/path pairs (duplicate `GET /api/admin/vendors`), 124 registered, and 19 uncovered. It lists:

- T011 catalog: `GET /api/products/search`, `/api/products/categories`, `/api/products`, `/api/products/:id`.
- T017 vendor approvals: `GET /api/vendors/pending`, `PUT /api/vendors/:id/approve`, `PUT /api/vendors/:id/reject`.
- T019 partner applications: `POST /api/partners/apply`, `GET /api/partners/applications`, `PUT /api/partners/applications/:id/contacted`, `PUT /api/partners/applications/:id/status`.
- T022 admin vendor/product operations: `GET /api/admin/vendors/products/pending`, `POST /api/admin/vendors/products/:id/approve`, `POST /api/admin/vendors/products/:id/reject`, `POST /api/admin/vendors/products/bulk-approve`, `POST /api/admin/vendors/create-or-select`, `GET /api/admin/vendors/active-list`, `GET /api/admin/vendors/details/:id`, `GET /api/admin/vendors/:vendor_id/products`.

This manifest is the latest recorded route audit, not a newly passed T031 assertion; T031–T034 remain pending. Pending integrations, workflow/contract tests, and cross-role gates prevent claiming full-plan completion. No `.env` or secrets were read, printed, copied, or altered.
