# T027 — Public and Admin Support/Content Route Tests

## Status

T027 is complete. Added PostgreSQL-backed HTTP integration tests under `backend-go/internal/content/` for the public and admin support/content routes, including route registration, authorization boundaries, validation, persisted read-back, and mutation flows.

The tests compose the content and location registrars through `platform.NewHandler`, exercise requests via `httptest.NewServer`, and create/drop an isolated PostgreSQL schema per test. Email delivery is captured by an in-process test sender. No production source was changed.

## Mounted Route Coverage

The route-registration test exercises all 21 relevant method/path pairs:

- **Support, reports, FAQs, and reviews (14; T025):** `GET/POST /api/faqs`, `DELETE /api/faqs/{id}`, `POST /api/support/contact`, `GET /api/support/messages`, `PATCH /api/support/messages/{id}/status`, `POST/GET /api/reports`, `PUT /api/reports/{id}/resolve`, `POST /api/reviews`, `GET /api/reviews/stats`, `GET /api/reviews/rating-status`, `GET /api/reviews/admin/list`, `PATCH /api/reviews/admin/{id}/status`.
- **Newsletter and public hero (4; T026):** `POST /api/newsletter/subscribe`, `GET /api/newsletter/subscribers`, `POST /api/newsletter/send`, `GET /api/hero/active`.
- **Saved locations (3, already owned by T014 and referenced by T026):** `POST/GET /api/location`, `DELETE /api/location/{id}`. Tests compose the existing registrar; no duplicate implementation or registration was added.

Public paths are exercised through the composed handler with valid, invalid, or read requests as appropriate. Protected endpoints are checked for 401 without credentials; successful admin flows use a signed test admin token.

## Multi-Step Integration Flows

- Public report submission → verify database row → unauthenticated admin-list denial → authorized filtered support read → admin resolve → verify persisted resolution and two email notifications.
- Admin FAQ creation → public FAQ read-back → public review submission → admin moderation listing/approval → verify persisted status → verify public rating status and approved-review statistics.
- Newsletter subscribe → duplicate subscribe response → unauthenticated subscriber-list denial → authorized subscriber read → admin announcement send → verify announcement/activity persistence and captured delivery → public active-hero read and seeded slide count.
- Report validation and duplicate-open prevention are separately verified against PostgreSQL.

## Upstream Artifacts Consumed

- `.github/modernize/rearchitecture/artifacts/T025-backend.md` — mounted support/content paths, admin protection, report-router aliases, and support/review behaviors used to define assertions.
- `.github/modernize/rearchitecture/artifacts/T026-backend.md` — newsletter, hero, and already-mounted location route boundaries; used to avoid duplicate location registration.
- `.github/modernize/rearchitecture/artifacts/plan.md#Testing Strategy` — Go HTTP integration stack, real PostgreSQL, deterministic test data/cleanup, and layered validation expectations.

## Evidence Mapping

- `T025-backend.md#Mounted Route Coverage` → `internal/content/support_routes_test.go#TestPlatformMountsPublicAndAdminSupportContentRoutes` → 14 mounted support/content method/path patterns and public/admin response boundaries asserted.
- `T025-backend.md#Mounted Route Coverage` + report alias contract → `support_routes_test.go#TestPublicReportAndAdminResolutionPersistThroughMountedRoutes` → report submission/list/resolution, persistence read-back, and email side effects exercised.
- `T025-backend.md#Mounted Route Coverage` + review moderation contract → `faq_review_routes_test.go#TestAdminFAQAndReviewModerationFlowsPersist` → FAQ and review public/admin flows, authorization, read-back, and moderation persistence verified.
- `T026-backend.md#Route Coverage` → `newsletter_hero_routes_test.go#TestNewsletterSubscriptionAnnouncementAndPublicHeroFlows` → subscribe/list/send persistence and public active-hero behavior verified.
- `T026-backend.md#Route Coverage` + its T014 location note → `support_routes_test.go#TestPlatformMountsPublicAndAdminSupportContentRoutes` → the three existing location method/path pairs are reached through platform composition and reject missing credentials.

## Test Results

- Baseline: `cd backend-go && go test ./...` — passed before adding the T027 tests.
- Focused integration command: `cd backend-go && NYLE_TEST_DATABASE_URL='postgres://nyle_test@127.0.0.1:55432/nyle_test?sslmode=disable' go test -race -count=1 -v ./internal/content`
  - Passed: 26 test cases/subtests
  - Failed: 0
  - Skipped: 0
- Full final test command: `cd backend-go && NYLE_TEST_DATABASE_URL='postgres://nyle_test@127.0.0.1:55432/nyle_test?sslmode=disable' go test -json -race -count=1 ./...`
  - Passed: 117 test cases/subtests
  - Failed: 0
  - Skipped: 0
- Build: `cd backend-go && go build ./...` — passed.
- Vet: `cd backend-go && go vet ./...` — passed.
- Patch validation: `git diff --check -- backend-go/internal/content` — passed.
- PostgreSQL test service: Docker was available; the existing `postgres:16-alpine` image was used with `backend-go/compose.test.yml`, then stopped and removed after verification. No Redis was required for T027.
- Browser E2E was not run: `/admin/queues` and its browser coverage belong to T029/T030, not the T027 support/content route scope. Node.js was available (`v22.23.3`); this task does not claim queue-page verification.
- No `.env` file or secrets were read, printed, copied, or altered.

## Runtime Validation Verdict

```text
environment:
  docker: AVAILABLE — docker info succeeded; existing PostgreSQL test image used
  node: AVAILABLE — v22.23.3
  playwright: UNVERIFIED — queue-page browser validation is outside T027; no install attempted
  infra-tier: PRIMARY(Docker-based) — isolated PostgreSQL test service
  browser-tier: UNVERIFIED — queue UI work remains in T029/T030
startup: PASS — httptest.NewServer with platform.NewHandler; readiness is in-process server construction
integration: PASS — exit_code: 0, passed: 117, failed: 0, skipped: 0; full Go suite, including isolated-schema support/content flows; queue UI and unrelated migration domains not covered by T027
e2e: UNVERIFIED — API route flows tested over HTTP; browser rendering/queue UI not tested
overall: NEEDS_SIGNOFF — T027 tests and Go verification pass; complete route parity and queue/browser validation remain separate plan gates
```

## Issues and Remaining Route Gaps

- No registration, authorization, persistence, or response failure was found within the 21 tested T025/T026-related method/path pairs.
- The repository-wide 144-route manifest and exact cross-domain route gap list remain T031 work; this task does not claim global route parity.
- Queue UI/browser integration remains unverified pending T029/T030. Express remains the default/fallback.
