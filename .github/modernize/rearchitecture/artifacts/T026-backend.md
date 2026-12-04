# T026 — Newsletter, public hero, and location/content routes

## Status

Newsletter subscription/administration and the public active-hero endpoint are implemented and wired into `backend-go/cmd/api`. The three saved-location endpoints are already mounted by T014's `internal/locations` service and are covered by its composed-handler tests, so T026 does not register duplicate patterns. T026 is complete; the shared package and repository-wide verification now pass.

Express remains the default/fallback. No cutover documentation was changed.

## Route Coverage

| Method | Mounted Go path | Behavior/evidence |
|---|---|---|
| POST | `/api/newsletter/subscribe` | Validates required email and domain format; stores idempotently; preserves 200 response and `alreadySubscribed`. |
| GET | `/api/newsletter/subscribers` | Admin-verified; returns rows newest-first. |
| POST | `/api/newsletter/send` | Admin-verified and rate-limited; stores announcement/activity log, sends to subscribers through the injected Resend-compatible sender, and reports sent/failed results. |
| GET | `/api/hero/active` | Public; returns only active slides ordered by `order_index`, then `created_at`; startup creates compatible tables and seeds defaults only when empty. |
| POST | `/api/location` | Already implemented and mounted by T014; authenticated user save/default behavior. |
| GET | `/api/location` | Already implemented and mounted by T014; authenticated, owner-scoped location listing. |
| DELETE | `/api/location/{id}` | Already implemented and mounted by T014; authenticated owner-scoped deletion. |

T026's four public-content/newsletter paths are registered by `internal/publiccontent.Service.RegisterRoutes`; T014's three location paths are registered by `internal/locations.Service.RegisterRoutes`. Both registrars are passed to `platform.NewHandler`.

## Upstream Artifacts Consumed

- `.github/modernize/rearchitecture/artifacts/plan.md#T026` — task boundary and route source references.
- `.github/modernize/rearchitecture/artifacts/spec.md#REQ-002`, `#REQ-007`, and `#REQ-011` — contract, public-content, and client-compatibility constraints.
- `.github/modernize/rearchitecture/artifacts/data-model.md#hero_slides` — persistence compatibility and non-destructive schema constraint.
- `.github/modernize/rearchitecture/artifacts/tech-stack.md#Backend Dependencies` — Resend-compatible delivery context.
- `.github/modernize/rearchitecture/artifacts/T014-backend.md#Route Coverage` — evidence that `/api/location` is already implemented, tested, and should not be registered twice.
- `routes/newsletterRoutes.js`, `controllers/newsletterController.js` — mounted methods, auth/limiter order, validation, DB effects, status and response shapes.
- `routes/heroRoutes.js`, `controllers/adminHeroController.js`, `models/heroSlideModel.js` — public active-slide behavior and existing hero table/default data.
- `routes/locationRoutes.js`, `controllers/locationController.js` — confirmation that location routes are authenticated and owner-scoped.

## Evidence Mapping

- `plan.md#T026` + `newsletterRoutes.js` → `backend-go/internal/publiccontent/publiccontent.go#RegisterRoutes` → mounted route-pattern tests and subscribe/list/send contract tests.
- `spec.md#REQ-002` + `newsletterController.js#subscribeNewsletter` → `publiccontent.go#subscribe` → required/invalid email and duplicate subscription response tests.
- `newsletterController.js#getSubscribers,sendAnnouncement` → `publiccontent.go#subscribers,sendAnnouncement` → admin-route protection, persisted announcement/activity rows, no-subscriber, provider-failure, and successful-delivery tests.
- `heroSlideModel.js#getAllHeroSlides` + `adminHeroController.js#getActiveSlides` → `publiccontent.go#activeHeroSlides,EnsureSchema` → public platform-handler response and idempotent default seeding tests.
- `T014-backend.md#Route Coverage` + `locationRoutes.js` → `backend-go/internal/locations/service.go` → T014's composed platform-handler tests for all three mounted location methods.
- `spec.md#REQ-009` → additive `CREATE TABLE IF NOT EXISTS` statements only; existing tables and rows are not dropped or rewritten.

## Test Results

- Command: `cd backend-go/internal/publiccontent && go test -race -count=1 publiccontent.go support.go publiccontent_test.go`
  - Passed: 9
  - Failed: 0
  - Skipped: 0
- Command: `cd backend-go/internal/locations && go test -race -count=1`
  - Passed: 2
  - Failed: 0
  - Skipped: 0
- Command: `cd backend-go && go test ./...`
  - Passed: 85
  - Failed: 0
  - Skipped: 5
  - Notes: `cmd/api` and `cmd/create-admin` have no test files; all nine test-bearing package suites passed.
- Command: `cd backend-go && go build ./cmd/api`
  - Passed: yes
- Command: `cd backend-go && go build ./...`
  - Passed: yes
- Command: `cd backend-go && go vet ./...`
  - Passed: yes
- Command: `cd backend-go/internal/publiccontent && go vet publiccontent.go support.go`
  - Passed: yes
- Command: `cd backend-go && go vet ./internal/locations`
  - Passed: yes

The T026 tests exercise route registration and runtime handlers through `httptest`, the composed platform handler, and SQL mocks. No standalone database-backed server/curl probe was attempted because that requires live database configuration. No `.env` file or secrets were read, printed, copied, or altered.

## Overall Plan Status and Gaps

The current checkpoint reports 16/39 tasks completed. Within T011–T034, T013, T023, and T026 are completed. Pending task IDs are:

`T011, T012, T014, T015, T016, T017, T018, T019, T020, T021, T022, T024, T025, T027, T028, T029, T030, T030.1, T031, T032, T033, T033.1, T034`.

Known route gaps are therefore task-scoped: catalog/cart/saved-item/order families (T011–T015), vendor/partner families (T017–T019), admin management including hero-slide administration (T021–T022), FAQ/support/report/review work still being validated in T025, media/email and queue integration (T028–T030.1), and the complete route manifest/parity suite (T031–T033.1). T026's seven path pairs listed above are implemented across T026 and T014. The exact repository-wide path gap set is not yet enumerated: T031's mounted 144-pair manifest remains pending.

## Remaining Plan Gate

The overall migration is not complete. T031's 144-route manifest, T032 Express-versus-Go contract suite, T033 critical workflows, T033.1 final startup verification, and T034 cutover documentation remain pending. The exact repository-wide missing route paths are not yet enumerated because T031 is not complete. Keep Express as the default/fallback.
