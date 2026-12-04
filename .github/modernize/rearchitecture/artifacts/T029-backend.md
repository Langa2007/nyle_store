# T029 — Redis/BullMQ Email Jobs and Queue Administration

## Result

Implemented a Redis-backed BullMQ-compatible `emailQueue` in the Go backend and mounted an administrator-protected queue dashboard at `/admin/queues`. Email workflows now enqueue jobs through the shared configured sender boundary; a Go worker sends them through the T028 Resend adapter with three attempts and exponential backoff. A live Redis integration test verified both Go-produced jobs and a job added by the repository's Node BullMQ package.

Express remains the default and fallback. No default startup or cutover instructions were changed.

## Deliverables

- [T029-queue-routes.yaml](./checkpoints/T029-queue-routes.yaml) — mounted queue UI/API paths, authorization, purpose, and route-level verification.
- [batch-report-T029.yaml](./checkpoints/batch-report-T029.yaml) — implementation traceability, upstream evidence, test counts, build, and vet results.
- `backend-go/INTEGRATIONS.md` — Redis, email, queue retention, and administrator access documentation.

## Queue and Route Behavior

- The official BullMQ Go SDK uses the shared `bull` Redis prefix and `emailQueue` name, preserving interoperability with the existing Node BullMQ queue.
- The worker accepts legacy `to`, `subject`, and `html` payload fields and supplies the configured sender address when `from` is missing.
- Retry policy is three total attempts with exponential backoff starting at 1000 ms. Completed jobs are removed immediately; failed jobs are retained for up to 15 minutes. Queue API responses omit email payloads and recipients.
- `/admin/queues` and its trailing-slash alias serve the dashboard. Its JSON API provides queue counts, worker count, recent metadata, pause/resume, retry, and non-active job removal.
- Queue UI/API paths use `VerifyAdmin`. The existing Express Bull Board mount has no authentication middleware; this deliberate security-boundary difference is listed for T032 contract reconciliation.
- When `RESEND_API_KEY` is absent, application email calls keep the sender's explicit missing-configuration error instead of accepting undeliverable queue jobs.

The T031 mounted API manifest remains 144 declarations / 143 unique method-path pairs with zero uncovered API pairs. Bull Board's generated operational UI routes are tracked separately in the T029 route checkpoint; the all-route assertion and parity gates remain pending.

## Test Results

- Focused command: `cd backend-go && go test -v -race -count=1 ./internal/integrations`
  - Passed: 11 test events.
  - Failed: 0.
  - Skipped: 0.
  - Coverage includes a temporary isolated Redis server, Node BullMQ → Go worker interoperability, provider retry, queue UI access, queue overview, pause/resume, retry, and removal.
- Full command: `cd backend-go && env -u NYLE_TEST_DATABASE_URL go test -json -race -count=1 ./...`
  - Passed: 220 test events.
  - Failed: 0.
  - Skipped: 11 PostgreSQL-backed test events because `NYLE_TEST_DATABASE_URL` was unset.
- Build: `cd backend-go && go build ./...` — passed.
- Vet: `cd backend-go && go vet ./...` — passed.
- Diff validation: `git diff --check` — passed.
- API contract script discovery: none of `api-test.sh`, `api-check.sh`, `smoke.sh`, `health-check.sh`, or `test-api.sh` exists. All seven T029 dashboard/API route entries are exercised through the composed `platform.NewHandler`.
- No `.env` file or secrets were read, printed, copied, or altered.

## Remaining Tasks and Route Gaps

Per the current plan/checkpoint, completed main tasks in the T011–T034 range are **T011, T012, T013, T014, T015, T017, T018, T019, T021, T022, T023, T025, T026, T027, T028, and T029**. Main tasks still pending in the checkpoint are **T016, T020, T024, T030, T030.1, T031, T032, T033, T033.1, and T034**.

The read-only board is materially stale against the plan/checkpoints: it lists T011 pending, T012 incomplete, T017/T019/T022/T023 in progress or pending, and T031 as failed with 19 route gaps, while the plan/checkpoints mark T011/T012/T017/T019/T022/T023 complete and the current T031 manifest reports 143/143 unique pairs registered with zero uncovered. The board also lists T031.1/T031.3 in progress while the plan marks T031.3 complete. Board summary is 27/46 done versus checkpoint summary 30/40. The coordinator must reconcile these status sources; the board was not edited.

The principal API route audit currently reports no uncovered unique pairs; T031's independent assertion and T032–T033.1 parity/runtime verification are still pending. T034 remains gated on those parity checks. T006–T010 auth work was not modified. The assigned T029 work is complete, but this execution does not complete the entire T011–T034 migration; remaining tests/parity tasks include tester/architect-owned work and are not bypassed.

## Upstream Artifacts Consumed

- `.github/modernize/rearchitecture/artifacts/T028-backend.md` — shared configured email-sender boundary and provider behavior used by the queue worker.
- `.github/modernize/rearchitecture/artifacts/plan.md#T029` — T029 source behavior and `/admin/queues` scope.
- `.github/modernize/rearchitecture/artifacts/T031-backend.md#Status` — route count/parity boundary; queue UI is not counted among the 144 API declarations.
- `.github/modernize/rearchitecture/artifacts/checkpoints/T031-mounted-routes.yaml#counts` — baseline of 144 declarations, 143 unique pairs, and zero uncovered pairs.

## Evidence Mapping

- `T028-backend.md#Email Delivery` → `backend-go/internal/integrations/email_queue.go` and `cmd/api/main.go` → shared sender integration; Redis test verifies retry and provider delivery.
- `plan.md#T029` and `index.js` queue mount → `checkpoints/T029-queue-routes.yaml` → seven UI/API paths are composed and tested with the expected HTTP statuses.
- `T031-mounted-routes.yaml#counts` → T029 route checkpoint → no change to the API declaration totals; the operational queue routes are enumerated separately.
