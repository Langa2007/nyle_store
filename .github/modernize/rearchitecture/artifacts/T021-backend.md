# T021 — Administrator product operations

## Result

Implemented and mounted the 11 T021 routes under `/api/admin/products`: create/list/update/delete, stock update, hot-deal toggle, pending-product listing, product approve/reject, and deal approve/reject. Every route uses the completed admin verifier; writes/searches use the existing route limiters. Approval locks the product and vendor quota row, enforces product limits, updates product/vendor state atomically, and preserves the existing response/error contracts.

T028 now supplies the Cloudinary-compatible multipart image adapter and shared configured Resend sender. Admin product/vendor image uploads are wired through the injected media provider, and approval/rejection email delivery is attempted asynchronously after the product state change. Express remains the default/fallback, and startup/cutover documentation was not changed before the parity gates.

## Mounted T021 Route Coverage

| Method | Path | Verification |
|---|---|---|
| POST | `/api/admin/products` | Mounted HTTP/SQL-mock success + validation |
| GET | `/api/admin/products` | Mounted HTTP/SQL-mock success |
| PUT | `/api/admin/products/{id}` | Mounted HTTP/SQL-mock success |
| PUT | `/api/admin/products/{id}/stock` | Mounted HTTP/SQL-mock success |
| PUT | `/api/admin/products/{id}/toggle-hot-deal` | Mounted HTTP/SQL-mock success |
| DELETE | `/api/admin/products/{id}` | Mounted HTTP/SQL-mock success + transaction |
| GET | `/api/admin/products/pending` | Mounted HTTP/SQL-mock success + database error |
| PUT | `/api/admin/products/{id}/approve` | Mounted HTTP/SQL-mock success + vendor-limit transaction |
| PUT | `/api/admin/products/{id}/reject` | Mounted HTTP/SQL-mock success + reason validation |
| PUT | `/api/admin/products/{id}/approve-deal` | Mounted HTTP/SQL-mock success |
| PUT | `/api/admin/products/{id}/reject-deal` | Mounted HTTP/SQL-mock success + reason validation |

All 11 paths are also checked for anonymous and non-admin denial. No root contract script (`api-test.sh`, `api-check.sh`, `smoke.sh`, `health-check.sh`, or `test-api.sh`) was present. The mounted-handler tests provide runtime HTTP probes with SQL mocks; no external database-backed live server was started.

## Upstream Artifacts Consumed

- `.github/modernize/rearchitecture/artifacts/plan.md#T021` — operation scope and Express source anchors.
- `.github/modernize/rearchitecture/artifacts/spec.md#REQ-002, REQ-003, REQ-006, REQ-009, REQ-011` — API, authorization, admin behavior, schema, and client compatibility constraints.
- `.github/modernize/rearchitecture/artifacts/checkpoints/tasks-to-impl.yaml#T007` — completed admin verifier dependency.
- `.github/modernize/rearchitecture/artifacts/T023-backend.md` — established admin route registration, authorization, and response testing conventions.
- `.github/modernize/rearchitecture/artifacts/checkpoints/tasks-to-impl.yaml#T017` — upload integration remains delegated to T028.
- `routes/adminRoutes.js`, `controllers/adminProductController.js`, and `controllers/adminProductApprovalController.js` — mounted methods, payloads, response messages, and SQL behavior.

## Evidence Mapping

- `plan.md#T021` + `spec.md#REQ-006` → `backend-go/internal/admin/products.go` → all 11 mounted admin product method/path pairs are registered and return tested success responses.
- `tasks-to-impl.yaml#T007` + `spec.md#REQ-003` → `products_test.go` → anonymous callers receive 401 and non-admin callers receive 403 across all T021 routes.
- `adminProductApprovalController.js#approveProduct` → `products.go#approveProduct` → SQL-mock HTTP test verifies locked quota read, limit-aware transaction, product approval, vendor count increment, commit, and response.
- `adminProductApprovalController.js#rejectProduct/rejectDeal` → `products.go#rejectProduct/rejectDeal` → reason minimums, update results, and response contracts are tested.
- `T028-backend.md#Media Uploads, #Email Delivery` + `tasks-to-impl.yaml#T028` → Cloudinary-compatible image upload and shared Resend provider injection; provider failures do not reverse successful admin product state changes.

## Test Results

- Focused command: `cd backend-go && go test -race -count=1 ./internal/admin`
  - Passed: 48
  - Failed: 0
  - Skipped: 0
- Full command: `cd backend-go && env -u NYLE_TEST_DATABASE_URL go test -race -count=1 ./...`
  - Passed: 160
  - Failed: 0
  - Skipped: 10 (PostgreSQL-backed cases requiring `NYLE_TEST_DATABASE_URL`)
- Build: `cd backend-go && go build ./...` — passed.
- Vet: `cd backend-go && go vet ./...` — passed.
- Focused integration build: `cd backend-go && go build ./cmd/api` — passed.
- Failure details: none. Tests/build/vet did not invoke `config.Load()` or read `.env`.

## Broader Request Status and Remaining Gaps

T021 is complete. The current plan/checkpoint still has these T011–T034 tasks pending: `T016, T020, T024, T029, T030, T031, T032, T033, T034`. The run board additionally tracks T030.1 (dependency remediation) and T033.1 (final startup/build/vet verification); those identifiers are not represented in the current `plan.md` task list. The board remains read-only and was not edited.

T017 and T028 are now complete. T029–T030 (and T030.1 on the board) cover queue work, integration testing, and dependency remediation. The current T031 manifest records 143/143 unique method/path pairs registered and zero uncovered, while the independent all-route assertion and behavioral parity remain pending. Exact T021 coverage is 11/11 routes above; T032/T033 and T033.1 remain necessary before T034. Preserve Express as default until those gates pass.

The broader T011–T034 request was not completed in this T021 backend assignment because it spans multiple unfinished dependent backend, tester, integration, and final-validation tasks. Completed task and route facts above are scoped to verifiable artifacts; no stale route-count estimate is presented as current evidence.

## Changed Files

- `backend-go/internal/admin/products.go`
- `backend-go/internal/admin/products_test.go`
- `backend-go/cmd/api/main.go`
- `.github/modernize/rearchitecture/artifacts/plan.md`
- `.github/modernize/rearchitecture/artifacts/checkpoints/tasks-to-impl.yaml`
