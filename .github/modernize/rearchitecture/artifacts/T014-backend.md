# T014 — Customer saved locations and cookie preferences

## Result

T014's three location routes are mounted in the Go API. This verification made no production-code changes; it strengthened the mounted HTTP contract test to verify legacy `adminAccessToken` cookie authentication for a non-admin user and a successful owner delete in addition to the existing create/list, unauthorized, and ownership checks. Location writes preserve default-location reset behavior, reads use the authenticated user ID and sort by default/recent update, and deletes enforce ownership. No schema changes were made.

The existing cookie-preferences route from completed T006 remains intact; its regression test verifies the request-body `user_id` persistence contract and missing-ID response. Focused location/auth tests and current full-module test/build/vet gates all pass. T014 is complete in the implementation plan and checkpoint. Express remains the default/fallback.

## Upstream Artifacts Consumed

- `.github/modernize/rearchitecture/artifacts/T013.1-backend.md` — confirmed the shared bootstrap compiles and the location registrar is mounted in the composed API.
- `.github/modernize/rearchitecture/artifacts/T014.1-backend.md` — recorded resolution of prior shared-package compilation reports and full Go verification.
- `.github/modernize/rearchitecture/artifacts/plan.md#T014` — task boundaries and source references.
- `.github/modernize/rearchitecture/artifacts/spec.md#REQ-004` — customer location and cookie-preference behavior within customer commerce.
- `.github/modernize/rearchitecture/artifacts/data-model.md#user_locations` — existing PostgreSQL entity, ownership, and schema-preservation constraints.
- `.github/modernize/rearchitecture/artifacts/checkpoints/tasks-to-impl.yaml#T006` — completed user-auth implementation and cookie-preferences persistence test.
- `.github/modernize/rearchitecture/learnings/backend/location-route-auth-contract.md` — preserved the legacy cookie/bearer contract without an admin-role check.
- `.github/modernize/rearchitecture/learnings/backend/route-registrar-pattern.md` — verified service composition via the shared registrar interface.

## Evidence Mapping

- `plan.md#T014` + `spec.md#REQ-004` → `backend-go/internal/locations/service.go` registers and implements all three mounted location endpoints; `service_test.go` exercises them through the platform handler with SQL-mocked persistence.
- `T014.1-backend.md#Test Results` + `T013.1-backend.md#Test Results` → current full-module test/build/vet rerun below → no shared compile errors remain; T014 route coverage remains mounted.
- `data-model.md#user_locations` → location queries use the existing table/columns only, retain user ownership filtering, and make no schema changes.
- `tasks-to-impl.yaml#T006` + `spec.md#REQ-002` → existing `POST /api/user/cookie-preferences` implementation remains mounted; `cookie_preferences_test.go` verifies the body-ID update and missing-ID error contract.
- `routes/locationRoutes.js` + `middleware/adminAuth.js` → `auth.Service.LocationAuth` accepts the legacy `adminAccessToken` cookie or bearer token without adding an admin-role requirement.
- `middleware/adminAuth.js` + `service_test.go` → legacy-cookie GET succeeds for a non-admin user; owner DELETE returns 200.

## Route Coverage

| Method | Go path | Coverage |
|---|---|---|
| POST | `/api/location` | Mounted; authenticated request, address validation, default location save, response contract |
| GET | `/api/location` | Mounted; authenticated owner scope and locations response |
| DELETE | `/api/location/{id}` | Mounted; authenticated owner success and not-found responses |
| POST | `/api/user/cookie-preferences` | Existing T006 route retained; body `user_id` update and missing-ID response regression-tested |

Positive-response route probes run through the composed Go HTTP handler using SQL mocks: location POST returns 201, GET returns 200 via both bearer and legacy cookie auth, and owner DELETE returns 200. Unauthenticated requests are rejected and a row not owned by the user returns 404. Cookie preferences returns the existing 200 response for a body user ID. These are T014-only route checks, not the repository-wide 144-route manifest; T031 remains pending.

## Test Results

- Focused final command: `cd backend-go && go test -race -count=1 ./internal/locations ./internal/auth`
- Passed: 3 top-level test functions
- Failed: 0
- Skipped: 5 existing auth integration cases requiring their external test database
- Focused vet: `cd backend-go && go vet ./internal/locations ./internal/auth`
- Passed: yes
- Focused build: `cd backend-go && go build ./internal/locations ./internal/auth`
- Passed: yes
- Full final command: `cd backend-go && env -u NYLE_TEST_DATABASE_URL go test -race -count=1 ./...`
  - Passed: 65 top-level test functions across 10 tested packages
  - Failed: 0
  - Skipped: 10 external-database integration cases
  - `cmd/api` and `cmd/create-admin`: no test files
- Full build: `cd backend-go && go build ./...` — passed.
- Full vet: `cd backend-go && go vet ./...` — passed.
- Endpoint verification: composed handler contract tests exercise every T014 location method/path and the retained cookie-preferences endpoint; no standalone database-backed server probe was run.
- No `.env` or secret was read, printed, copied, or altered.

## T014 Implementation Files and Current Verification Change

- Existing T014 implementation: `backend-go/internal/locations/service.go`, `backend-go/internal/auth/middleware.go`, and `backend-go/cmd/api/main.go`.
- Existing contract tests: `backend-go/internal/locations/service_test.go` and `backend-go/internal/auth/cookie_preferences_test.go`.
- Changed in this verification: `backend-go/internal/locations/service_test.go` now includes the legacy-cookie GET and successful owner-delete probes.

## Blocker / Follow-up

No T014 implementation or Go compilation blocker remains. Whole-project mounted-route coverage is still unknown until T031 generates and checks the 144-method/path manifest; this task did not enumerate whole-project route gaps. The remaining migration tasks and any cutover decision are outside this T014 verification. Express remains the default/fallback.
