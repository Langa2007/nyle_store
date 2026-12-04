# T025 — FAQ, support, reports, and reviews

## Status

T025 is complete. All 14 route patterns mounted by Express for FAQs, support, reports, and reviews are registered in the Go public-content service, with SQL-backed handlers, admin authorization, route-specific rate limiters, and request/response contract tests. The reports router intentionally reuses the support issue handlers because that is what `index.js` mounts; the unused `reportController.js` helpers were not exposed as new routes.

Express remains the default/fallback. No cutover or startup-default documentation was changed because the parity gates T031–T033.1 remain pending.

## Mounted Route Coverage

| Method | Go path | Access / behavior |
|---|---|---|
| GET | `/api/faqs` | Public, search-limited; FAQ rows ordered by index and creation time. |
| POST | `/api/faqs` | Admin-verified and admin-action-limited; creates FAQ. |
| DELETE | `/api/faqs/{id}` | Admin-verified and admin-action-limited; deletes FAQ. |
| POST | `/api/support/contact` | Contact-limited; submits categorized issue and sends receipt email. |
| GET | `/api/support/messages` | Admin-verified; optional status/category filters. |
| PATCH | `/api/support/messages/{id}/status` | Admin-verified; resolves issue and notifies reporter. |
| POST | `/api/reports` | Report-limited; mounted alias of support issue submission, including per-email limit and duplicate-open check. |
| GET | `/api/reports` | Admin-verified; mounted alias of filtered support issue listing. |
| PUT | `/api/reports/{id}/resolve` | Admin-verified and admin-action-limited; mounted alias of issue resolution. |
| POST | `/api/reviews` | Contact-limited; validates review and preserves the first rating per email. |
| GET | `/api/reviews/stats` | Public; average and total approved first-email ratings. |
| GET | `/api/reviews/rating-status` | Public; reports whether the email has a recorded rating. |
| GET | `/api/reviews/admin/list` | Admin-verified; review rows with original/display rating metadata. |
| PATCH | `/api/reviews/admin/{id}/status` | Admin-verified; validates pending/approved/rejected moderation state. |

`backend-go/internal/publiccontent/support_test.go` checks all 14 registered method/path patterns and exercises FAQ CRUD, authorization, issue submission/duplicate handling/resolution/list filtering, public review statistics/rating status, review submission/first-rating retention, notification recipients, and moderation outcomes.

## Upstream Artifacts Consumed

- `.github/modernize/rearchitecture/artifacts/plan.md#T025` — scope and source route/controller references.
- `.github/modernize/rearchitecture/artifacts/spec.md#REQ-002`, `#REQ-006`, `#REQ-007`, `#REQ-008`, and `#REQ-011` — contract, public/admin support, persistence, integration, and client-compatibility constraints.
- `.github/modernize/rearchitecture/artifacts/data-model.md#Persistence` and `#Entities and Relationships` — preserve existing `faqs`, `reported_issues`, `store_reviews`, and `users` persistence without destructive changes.
- `routes/faqRoutes.js`, `routes/supportRoutes.js`, `routes/reportRoutes.js`, `routes/reviewsRoutes.js` and their mounted controllers — method/path, middleware order, validation, response and email behavior.
- `backend-go/internal/auth/middleware.go#VerifyAdmin` — reuse completed admin authorization behavior for protected T025 routes.

## Evidence Mapping

- `plan.md#T025` + mounted route definitions → `backend-go/internal/publiccontent/support.go#registerSupportRoutes` → 14 route-pattern assertions and handler contract tests.
- `spec.md#REQ-002/#REQ-007` + FAQ/support/review controllers → `support.go#listFAQs/createFAQ/createSupportMessage/listSupportMessages/submitReview/reviewStats/reviewerRatingStatus/listReviews/updateReviewStatus` → HTTP status/body and SQL expectation tests.
- `routes/reportRoutes.js` → `support.go#registerSupportRoutes` → verified that Go `POST/GET/PUT /api/reports` preserve the mounted aliases to support issue handlers (rather than exposing unused `reportController.js` methods).
- `spec.md#REQ-003/#REQ-006` + completed T007 admin middleware → admin-wrapped mutation/list routes → unauthorized requests receive 401; authorized moderation/resolution cases pass.
- `spec.md#REQ-008` + `services/emailService.js` → injected Resend-compatible sender, support receipts/resolution, review notifications, DB admin recipients plus configured `ADMIN_EMAIL` fallback; fake sender tests verify recipient effects.
- `data-model.md#Persistence` → no T025 schema migration or destructive DDL added.

## Test Results

- Focused command: `cd backend-go && go test -race -count=1 ./internal/publiccontent ./internal/config`
  - Passed: 29
  - Failed: 0
  - Skipped: 0
- Full command: `cd backend-go && NYLE_TEST_DATABASE_URL='postgres://nyle_test@127.0.0.1:55432/nyle_test?sslmode=disable' go test -race -count=1 ./...`
  - Passed: 68
  - Failed: 0
  - Skipped: 0
  - Test database: isolated `backend-go/compose.test.yml` PostgreSQL; test containers were stopped after verification.
- Build: `cd backend-go && go build ./...` — passed.
- Vet: `cd backend-go && go vet ./...` — passed.

The T025 HTTP handlers were exercised using `httptest` and SQL mocks; the full Go suite additionally exercised the existing PostgreSQL-backed auth integration tests. No production-configured server was started and no `.env` file or secret was read, printed, copied, or altered.

## Overall Plan Status and Remaining Gaps

At checkpoint update, 17/39 plan tasks are complete. Within the T011–T034 range (including fractional subtasks), completed tasks are `T013`, `T023`, `T025`, and `T026`; pending tasks are:

`T011, T012, T014, T015, T016, T017, T018, T019, T020, T021, T022, T024, T027, T028, T029, T030, T030.1, T031, T032, T033, T033.1, T034`.

The remaining route gaps are task-scoped: product/catalog/category (`T011`), cart (`T012`), saved-location/order task completion and parity evidence (`T014`–`T016`), vendor/partner (`T017`–`T020`), admin CRUD (`T021`–`T024`), public route-test consolidation (`T027`), media/email provider and queue behavior (`T028`–`T030.1`), and the all-144-route manifest/Express parity/workflow verification (`T031`–`T033.1`). T014/T015 code may already exist in progress, but remain pending in the checkpoint; they are not claimed complete here.

T031 has not produced the 144-pair manifest, so the exact repository-wide missing method/path set is not yet enumerated. The T025 route group itself has no known unregistered method/path gap. Keep Express as the default/fallback; T034 cutover documentation remains gated on parity.
