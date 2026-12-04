## User Input

> Execute the existing Go backend controller/route migration plan for the repository at /home/langa/Projects/nyle_store. Implement all remaining applicable tasks T011–T034 from the existing migration artifacts, preserving completed auth tasks T006–T010 and keeping Express as default/fallback. Include mounted route coverage, API contract/integration tests, direct docs and task/checkpoint updates, and focused plus final Go test/build/vet verification. Do not read, print, copy, or alter .env or secrets. Stop coherently if the full plan is not feasible and report exact completed/pending tasks, route gaps, blockers, and test evidence.

**Project started**: 2026-12-04T13:19:02Z

## Tasks

### Phase: Setup ✅
- ✅ T001 [backend] Create isolated Go module and service entry point
- ✅ T002 [backend] Add validated environment configuration and startup diagnostics
- ✅ T003 [backend] Add PostgreSQL pool, health routes, HTTP middleware, and test helpers
- ✅ T004 [devops] Add PostgreSQL/Redis test services
- ✅ T005 [tester] Add startup and health tests for the Go service
- ✅ T035 [backend] Add idempotent Go admin bootstrap command
- ✅ T036 [backend] Add explicit local/Neon database selection and URL normalization
- ✅ T037 [backend] Add global unsafe-API rate limiting and reusable route policies

### Phase: Foundational Identity and Persistence ✅
- ✅ T006 [backend] Port user registration/login and user authentication middleware
- ✅ T007 [backend] Port admin login, refresh, logout, token verification, and authorization
- ✅ T008 [backend] Port vendor signup, verification, OTP/magic-link login, session, and notification summary
- ✅ T009 [backend] Port customer/vendor password reset and rate-limited auth flows
- ✅ T010 [tester] Add auth, role denial, cookie, refresh, OTP expiry, and password reset contract tests

### Phase: Customer Catalog and Commerce
- ⏳ T011 [backend] Port product listing, filtering, search, product detail, and categories [deps: T031.1]
- ❌ T012 [backend] Port cart read/write/sync behavior [deps: T006, T031.1, T031.2, T031.3, T031.4] [findings: global route parity HIGH; recheck after all route remediation]
- ✅ T013 [backend] Port wishlist and recently viewed user/session flows (13:48:52Z→13:53:58Z, 5m06s) [deps: T006, T013.1, T014.1]
- ✅ T014 [backend] Port customer saved locations and cookie preferences (13:48:52Z→13:53:56Z, 5m04s) [deps: T006, T013.1, T014.1]
- ✅ T015 [backend] Port customer order create/list/detail/status APIs and preserve transaction boundaries (13:48:52Z→13:52:52Z, 4m00s) [deps: T006, T013.1, T014.1]
- ⏳ T016 [tester] Add customer catalog-to-order integration tests, including stock locking, persistence read-back, and rollback [deps: T011, T012, T013, T014, T015]
- ✅ T013.1 [backend] Resolve shared API bootstrap compile findings from T013 and verify Go checks (13:41:33Z→13:43:51Z, 2m18s)

### Phase: Vendor and Partner Workflows
- 🔄 T017 [backend] Port vendor profile and vendor product CRUD, statistics, drafts, submission, and limits (retry dispatched 14:50:51Z) [deps: T008, T013.1, T014.1, T028, T031.2]
- ✅ T018 [backend] Port vendor leads and signup-link delivery (13:55:30Z→14:05:32Z, 10m02s) [deps: T008]
- 🔄 T019 [backend] Port partner application create/list/status/contact/termination flows (retry dispatched 14:50:51Z) [deps: T031.3]
- ⏳ T020 [tester] Add vendor and partner integration tests for ownership, approval states, email effects, and response contracts [deps: T017, T018, T019]

### Phase: Administrator Operations
- ✅ T021 [backend] Port admin product, inventory, hot-deal, approval, and rejection operations (13:55:30Z→14:03:16Z, 7m46s) [deps: T007]
- ✅ T022 [backend] Port admin vendor, user, order, category, and hero-slide operations (14:32:43Z→14:38:14Z, 5m31s) [deps: T007, T031.4]
- 🔄 T023 [backend] Port admin notifications and summary routes (final retry dispatched 14:13:17Z) [deps: T007, T008, T013.1, T014.1, T023.1]
- ⏳ T024 [tester] Add admin authorization and CRUD contract tests [deps: T021, T022, T023]

### Phase: Public Support and Integrations
- ✅ T025 [backend] Port FAQ, support, reports, and reviews (13:20:38Z→13:40:12Z, 19m34s)
- ✅ T026 [backend] Port newsletter, public hero, and public location/content routes (13:20:38Z→13:34:43Z, 14m05s)
- ✅ T027 [tester] Add route tests for public and admin support/content flows (13:42:14Z→13:47:44Z, 5m30s) [deps: T025, T026]
- ✅ T028 [backend] Implement Cloudinary-compatible media uploads and provider-configured email delivery (14:13:17Z→14:31:54Z, 18m37s) [deps: T009, T018]
- ✅ T029 [backend] Implement Redis/BullMQ-compatible email jobs and queue administration at /admin/queues (14:32:43Z→14:49:40Z, 16m57s) [deps: T028]
- 🔄 T030 [tester] Add integration tests for email jobs, upload adapter behavior, and queue UI access (dispatched 14:50:51Z) [deps: T028, T029]
- ⏳ T030.1 [backend] Scan and remediate dependency vulnerabilities using the cve-remediation workflow [deps: T028, T029, T030]
- ✅ T014.1 [backend] Resolve shared content/publiccontent compile findings from T014, T015, T017, and T023; verify full Go checks (13:41:33Z→13:46:00Z, 4m27s)
- 🔄 T031.1 [backend] Recheck four mounted product catalog route gaps after T031.4 remediation (final clean retry dispatched 14:50:51Z)
- ✅ T031.2 [backend] Close three mounted vendor approval-route gaps identified by T031 (14:13:17Z→14:24:28Z, 11m11s)
- ✅ T031.3 [backend] Recheck four mounted partner application routes after T031.4 remediation (14:32:43Z→14:36:37Z, 3m54s)
- ✅ T031.4 [backend] Implement eight mounted admin-vendor routes identified by T031 (14:13:17Z→14:27:53Z, 14m36s)

### Phase: Parity and Cutover
- ❌ T031 [backend] Generate mounted route manifest and assert all 144 method/path pairs are registered in backend-go [deps: T011, T012, T013, T014, T015, T016, T017, T018, T019, T020, T021, T022, T023, T024, T025, T026, T027, T028, T029, T030, T030.1, T031.1, T031.2, T031.3, T031.4] [findings: 19 HIGH route gaps; remediate and re-run]
- ⏳ T032 [tester] Add Express-versus-Go API contract tests for status, headers/cookies, body, validation, and authorization [deps: T031]
- ⏳ T033 [tester] Run customer, vendor, admin, support, and queue workflows against Go and record parity evidence, including focused Go tests [deps: T032]
- ⏳ T033.1 [architect] Run final Go test/build/vet and startup verification; record exact commands and results [deps: T033]
- ⏳ T034 [backend] Update direct startup/cutover documentation only after parity passes; preserve Express default/fallback [deps: T033.1]
- ✅ T023.1 [backend] Verify and complete admin notification summary route tests and evidence after remediation (13:55:30Z→13:58:49Z, 3m19s)
