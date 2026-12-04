# T018 — Vendor Leads and Signup-Link Delivery

**Status:** Completed for T018. Express remains the default/fallback; global parity and cutover are not claimed.

## Summary

Implemented and mounted the vendor-lead workflow in `backend-go/internal/vendor`. Public lead submission preserves required email/phone validation, the `kenyan` default, full-row responses, and the existing `vendor_leads` table. Administrator list, status update, and signup-link endpoints use the completed admin verifier. Signup links preserve the overseas/Kenyan destinations, configurable `SELLER_FRONTEND_URL`, sender defaults, contacted-state gate, injected email delivery, and `link_sent` update after successful delivery.

## Mounted T018 Route Coverage

Source: `routes/vendorLeadRoutes.js`, mounted under `/api/vendor-leads` by `index.js`.

| Method | Path | Go route/evidence |
|---|---|---|
| POST | `/api/vendor-leads/submit` | Public submission; required-field validation and `201` row response covered by SQL-mock HTTP tests. |
| GET | `/api/vendor-leads` | `VerifyAdmin` protected; list response and admin denial covered. |
| PATCH | `/api/vendor-leads/:id` | `VerifyAdmin` protected; status update response and SQL arguments covered. |
| POST | `/api/vendor-leads/:id/send-link` | `VerifyAdmin` protected; missing/uncontacted lead behavior, provider failure, successful email and status update covered. |

Express's non-strict routing accepts the collection root with or without a trailing slash; Go registers both `GET /api/vendor-leads` and `GET /api/vendor-leads/`. No unmounted vendor profile routes were added.

## Upstream Artifacts Consumed

- `.github/modernize/rearchitecture/artifacts/plan.md#T018` — task scope, source modules, and T028 email-integration boundary.
- `.github/modernize/rearchitecture/artifacts/spec.md#Scope Baseline, REQ-001, REQ-002, REQ-003, REQ-005, REQ-008, REQ-011, REQ-012` — mounted route boundary, authorization and response compatibility, external effects, and Express fallback.
- `.github/modernize/rearchitecture/artifacts/data-model.md#vendor_leads, Important Persistence Semantics` — preserve existing lead table and data.
- `.github/modernize/rearchitecture/artifacts/T017-backend.md` — vendor package/bootstrap conventions and media-task ownership.
- `.github/modernize/rearchitecture/learnings/backend/vendor-product-route-wiring.md` and `route-registrar-pattern.md` — independent route registrar and shared application wiring.
- Completed T008 implementation at `backend-go/internal/auth/middleware.go#VerifyAdmin` and `backend-go/internal/auth/service.go#EmailSender` — injected administrator protection and existing provider abstraction.
- The expected T008 artifact index was not present under `artifacts/`; implementation proceeded from the completed auth package and the T008 completion recorded in `plan.md`.

## Evidence Mapping

- `plan.md#T018` + `spec.md#REQ-001, REQ-002, REQ-005` → `backend-go/internal/vendor/leads.go` and `leads_test.go`: all four mounted declaration pairs are registered, with both collection-root forms exercised.
- `spec.md#REQ-003` + completed T008 `VerifyAdmin` → `TestVendorLeadMountedAdminRoutesRequireAdministrator` and `TestVendorLeadAdminRouteRejectsNonAdministrator`: missing and non-admin credentials are denied before database access.
- `spec.md#REQ-005, REQ-008, REQ-011` → submit/list/update/signup tests: field validation, default lead type, persisted row shape, contacted-state gate, injected mail, failure behavior, and final status are covered.
- `spec.md#REQ-012` → no Express startup/cutover change was made; T031–T034 remain gated on full parity.

## Test Results

- Command: `cd backend-go && go test -race -count=1 -run 'TestVendorLead|TestSubmitVendorLead|TestAdminCanList|TestSendSignup' ./internal/vendor`
  - Passed: 15 test/subtest events
  - Failed: 0
  - Skipped: 0
- Command: `cd backend-go && env -u NYLE_TEST_DATABASE_URL go test -race -count=1 ./...`
  - Passed: 161 test/subtest events across 10 tested packages
  - Failed: 0
  - Skipped: 10 database-dependent test events
- Command: `cd backend-go && go build ./...` — passed.
- Command: `cd backend-go && go vet ./...` — passed.
- HTTP-server probes in `TestVendorLeadRoutesRespondThroughHTTPServer`:
  - `POST /api/vendor-leads/submit` → 201
  - `GET /api/vendor-leads/` → 200
  - `PATCH /api/vendor-leads/20` → 200
  - `POST /api/vendor-leads/20/send-link` → 200
- The HTTP tests use SQL mocks; database-backed test cases were skipped because `NYLE_TEST_DATABASE_URL` was unset. No `.env` or secret files were read, printed, copied, or altered.

## Remaining Plan Scope and Route Gaps

This assignment covers T018 only; the broader request to execute all T011–T034 is not complete within this role/task assignment. In the current checkpoint, these tasks remain pending: **T011, T012, T016, T017 (partial; media uploads remain), T019, T020, T024, T028, T029, T030, T030.1, T031, T032, T033, T033.1, T034**. The checkpoint records T021 and T022 complete. T013, T014, T015, T018, T023, T025, T026, and T027 are recorded complete.

T018 has no known method/path gap. The T031 audit currently records 19 unique unmatched pairs, but it predates the newly completed T021/T022 routes and is stale for those groups. Its still-pending task groups identify the four T011 catalog pairs (`GET /api/products/search`, `/api/products/categories`, `/api/products`, `/api/products/:id`) and four T019 partner pairs (`POST /api/partners/apply`, `GET /api/partners/applications`, `PUT /api/partners/applications/:id/contacted`, `PUT /api/partners/applications/:id/status`) as known gaps. Regenerate T031's manifest after active tasks settle to confirm the exact current global gap list and coverage counts. No claim of complete route parity, full customer/vendor/admin workflows, or cutover readiness is made. The direct startup/cutover documentation was not changed; T034 remains gated on parity.

## Outstanding Coordination Notes

- The read-only team board may show tasks dispatched/in progress while the implementation checkpoint still lists them pending; the coordinator should reconcile these sources after active workers finish.
- The broad T011–T034 request spans backend, tester, and architect tasks and requires separate assignments; this artifact records only T018's verified completion.
