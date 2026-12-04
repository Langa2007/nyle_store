## [T027] Added PostgreSQL-backed public/admin content route tests
- `platform.NewHandler` composes route registrars, so integration coverage can exercise the real HTTP composition with `httptest.NewServer` while keeping tests outside production packages.
- Use an isolated PostgreSQL schema selected through the existing `NYLE_TEST_DATABASE_URL` test setting, and drop it after each test; this gives support/newsletter read-back evidence without touching application data.
- Mounted location routes are already implemented by T014 and referenced from T026; include their unauthorized route responses in coverage without registering them again.
- Browser queue UI remains outside T027 and unverified pending T029/T030; Express startup/default was not changed.
- Learnings consumed: [backend/mounted-support-route-contracts, backend/newsletter-public-hero-routes, backend/route-registrar-pattern]
