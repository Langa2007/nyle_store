# T031 — Mounted Express Route Manifest and Go Coverage Audit

## Status

**Pending formal assertion / parity gates.** The 144 mounted route declarations were enumerated from `index.js` and compared with route registrars composed by `backend-go/cmd/api/main.go`. There are **143 unique method/path pairs** because Express declares `GET /api/admin/vendors` in both `adminVendors.js` and `adminRoutes.js`. After T031.1–T031.4, the route manifest records **143/143 unique pairs registered and zero uncovered pairs**. T031 still requires its independent all-route assertion, and T032–T033.1 behavioral parity/runtime gates remain outstanding.

The duplicate GET route is represented twice in the manifest but once in Go; a single Go registration covers the identical method/path. Express remains the default/fallback. No cutover instructions or startup defaults were changed.

## Remaining Route Gaps

| Work area | Missing pairs |
|---|---|
| None | No uncovered unique method/path pairs remain in the current manifest. |

`/api/vendors/me` is intentionally excluded: it is in an Express router not imported by `index.js`, and is not one of the 144 mounted declarations.

## Manifest Deliverable

- [T031-mounted-routes.yaml](./checkpoints/T031-mounted-routes.yaml) — all 144 method/path declarations, source router, Go registration status, normalization, duplicate-pair note, and coverage counts.

## Upstream Artifacts Consumed

- `.github/modernize/rearchitecture/artifacts/plan.md#T031` — acceptance criterion and route-parity constraints.
- `.github/modernize/rearchitecture/artifacts/checkpoints/tasks-to-impl.yaml#pending_tasks, #validation` — task dependencies and current completion state.
- `.github/modernize/rearchitecture/artifacts/T013-backend.md#Route Coverage` — saved-item method/path evidence.
- `.github/modernize/rearchitecture/artifacts/T014-backend.md#Route Coverage` — location and cookie-preferences route evidence.
- `.github/modernize/rearchitecture/artifacts/T015-backend.md#Scope and mounted route coverage` — order route evidence and known client/source discrepancy.
- `.github/modernize/rearchitecture/artifacts/T017-backend.md#Mounted T017 Route Coverage, #Remaining T017 Gaps` — vendor product routes and outstanding media behavior.
- `.github/modernize/rearchitecture/artifacts/T031.2-backend.md#Mounted Route Coverage` — approval-route implementation and focused HTTP contract-test evidence.
- `.github/modernize/rearchitecture/artifacts/T031.4-backend.md#Mounted Route Coverage, #Test Results` — eight admin-vendor method/path implementations and SQL-mocked endpoint verification.
- `.github/modernize/rearchitecture/artifacts/T023-backend.md#Result` and `T023.1-backend.md#Test Results` — admin notification route registration evidence.
- `.github/modernize/rearchitecture/artifacts/T025-backend.md#Mounted Route Coverage` — support, report, FAQ, and review paths.
- `.github/modernize/rearchitecture/artifacts/T026-backend.md#Route Coverage` — newsletter, hero, and locations paths.
- `.github/modernize/rearchitecture/artifacts/T027-tester.md#Mounted Route Coverage` — public/admin support-content integration coverage.
- `.github/modernize/rearchitecture/artifacts/T014.1-backend.md#Test Results` — prior integrated Go verification context, superseded by current test results below.

## Evidence Mapping

- `plan.md#T031` + `index.js` runtime mounts + `routes/*.js` router declarations → `checkpoints/T031-mounted-routes.yaml` → 144 declarations, 143 unique pairs, duplicate source pair explicitly identified, and 143 Go registrations with zero uncovered unique pairs.
- `T013-backend.md#Route Coverage`, `T014-backend.md#Route Coverage`, `T015-backend.md#Scope and mounted route coverage`, `T017-backend.md#Mounted T017 Route Coverage`, `T023.1-backend.md#Test Results`, `T025-backend.md#Mounted Route Coverage`, `T026-backend.md#Route Coverage`, and `T027-tester.md#Mounted Route Coverage` → manifest statuses for those route groups.
- `T031.2-backend.md#Mounted Route Coverage, #Test Results` → three `/api/vendors` approval routes now registered and exercised through the composed Go HTTP handler.
- `T031.4-backend.md#Mounted Route Coverage, #Test Results` → the eight remaining admin-vendor rows are registered and their protected SQL-backed HTTP behaviors pass.
- `plan.md#Testing Strategy` → current focused/full Go verification below; full package tests/build/vet pass, but those checks do not substitute for the unpassed route assertion or Express parity suite.

## Test Results

- API contract-script discovery: searched `api-test.sh`, `api-check.sh`, `smoke.sh`, `health-check.sh`, and `test-api.sh`; none found.
- T031.4 focused mounted-route command: `cd backend-go && go test -json -race -count=1 ./internal/admin -run 'TestProductRoutesCoverMountedAdminProductOperations|TestAdminProductRoutesRequireAdministrator|TestAdminVendorProductApprovalAliasesPreserveContracts|TestAdminVendorHelperRoutesPreserveContracts|TestAdminVendorBulkApproveValidatesLimitsAndCommitsAtomically'`
  - Passed: 8 test events.
  - Failed: 0.
  - Skipped: 0.
- T031.2 isolated mounted-route command: `cd backend-go && go test -race -count=1 internal/vendor/approval.go internal/vendor/approval_test.go internal/vendor/service.go internal/vendor/products.go internal/vendor/leads.go`
  - Passed: 12 test events.
  - Failed: 0.
  - Skipped: 0.
- Focused vendor command: `cd backend-go && go test -json -race -count=1 ./internal/vendor`
  - Passed: 63 test events.
  - Failed: 0.
  - Skipped: 0.
- Full command: `cd backend-go && env -u NYLE_TEST_DATABASE_URL go test -json -race -count=1 ./...`
  - Passed: 213 test events across 11 test-bearing packages.
  - Failed: 0.
  - Skipped: 11 database-backed tests because `NYLE_TEST_DATABASE_URL` was unset.
  - `cmd/api` and `cmd/create-admin` have no test files.
- Build: `cd backend-go && go build ./...` — passed.
- Vet: `cd backend-go && go vet ./...` — passed.
- Route assertion: the refreshed manifest records 143 registered / 0 uncovered unique pairs; T031's independent all-route assertion has not yet been executed or recorded.
- Startup/Express comparison/browser queue verification: not run; these remain T032–T033.1 work and require dependencies and runtime environment not provided for this audit.
- No `.env` or secrets were read, printed, copied, or altered.

## Task State and Blockers

The T031.2 follow-up closes all three mounted `/api/vendors` approval gaps. T031.4 closes the eight admin-vendor route gaps with authorized HTTP/SQL-mock contract tests. The manifest now has no uncovered unique pairs, but catalog-to-order, vendor/partner, admin workflow, integration, Express parity, and startup verification tasks remain independently tracked in `plan.md` and `checkpoints/tasks-to-impl.yaml`.

T032–T034 remain gated: T032 needs all route pairs before contract comparison; T033 needs customer/vendor/admin/support/queue workflow coverage; T033.1 requires final verification after those workflows; T034 may update cutover documentation only after parity passes. Completed authentication tasks T006–T010 are unchanged.

## Limitation

The eight T031.4 routes are registered and tested; the current manifest records no route gaps. Do **not** mark T031, T032, T033, T033.1, or T034 complete until the formal all-route assertion and required parity/startup gates pass.
