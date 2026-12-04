# PostgreSQL Content Route Integration Tests

Compose route registrars with `platform.NewHandler` and use isolated PostgreSQL schemas for realistic content-route HTTP tests.

## What Happened

For nyle_store T027, tests in `backend-go/internal/content` exercised public/admin support, FAQ, review, newsletter, hero, and already-mounted location paths over `httptest.NewServer`. Each test created a schema on the existing test database, selected it with the DSN `search_path`, and dropped it during cleanup. Real SQL read-back verified persistence while a local email sender captured side effects. This required no changes to production code and kept test data separate.

## Takeaway

For Go HTTP integration tests that need PostgreSQL behavior, follow the existing `NYLE_TEST_DATABASE_URL` convention, create one isolated schema per test, and compose production registrars through the platform handler. Use mock providers for external effects, verify persisted writes with independent reads, and keep unrelated UI/queue tests in their assigned task.

## History
- 2026-12-04 (nyle_store/T027): initial
