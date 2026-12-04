# T028 — Cloudinary-Compatible Media and Configured Email

## Result

Implemented the media upload and email provider boundary in the Go backend without changing Express as the default/fallback. Media uploads now use a server-side Cloudinary Upload API adapter; email is sent through the shared, injected Resend sender. Provider credentials remain configuration-only and are not logged or committed.

The adapter is used by vendor/admin product operations, admin vendor company-logo creation, categories, and hero slides. Existing URL-valued image fields remain supported. Admin product approval/rejection notifications are best-effort asynchronous side effects after the state change, so provider errors do not reverse a successful product mutation. Existing auth, vendor-lead, and public-content flows share the configured sender.

## Deliverables

- [batch-report-T028.yaml](./checkpoints/batch-report-T028.yaml) — structured task traceability and verification summary.

## Media Uploads

- Configuration: `CLOUDINARY_CLOUD_NAME`, `CLOUDINARY_API_KEY`, and `CLOUDINARY_API_SECRET`.
- Accepted file formats: JPG/JPEG, PNG, and WebP; maximum size is 10 MiB per file.
- Upload uses Cloudinary's HTTPS Upload API and server-side Basic Authentication; client responses persist only validated HTTPS `secure_url` values.
- Incomplete provider configuration returns an explicit unavailable response rather than silently discarding an uploaded file.
- Multipart field mappings and provider setup are documented in `backend-go/INTEGRATIONS.md`.

## Email Delivery

- Configuration: existing `RESEND_API_KEY` and `RESEND_FROM_EMAIL`.
- One Resend sender is constructed at bootstrap and injected into auth/password-reset, vendor-lead, partner/public-content, and admin product status services.
- Email templates escape user/product/reason strings where interpolated into HTML.
- Product approval/rejection delivery is non-blocking after the database state change; other workflows retain their existing sender error semantics.

## Mounted Route Coverage

No new route was introduced. Existing multipart handlers now upload files instead of returning the prior unavailable response for product, company-logo, category, and hero-slide image fields. Mounted-handler tests exercise the affected admin/vendor operations with local provider doubles and database fakes. The current global route manifest records 144 declarations, 143 unique method/path pairs, 143 registered, and 0 uncovered; T031's independent assertion and T032–T033.1 parity/runtime gates remain pending.

## Upstream Artifacts Consumed

- `.github/modernize/rearchitecture/artifacts/T018-backend.md` — established the shared `auth.EmailSender` injection boundary and provider-compatible email configuration used by vendor-lead workflows.
- `.github/modernize/rearchitecture/artifacts/plan.md#T017, #T021, #T022, #T028` — task scope for vendor/product/admin uploads and provider-configured email.
- `.github/modernize/rearchitecture/artifacts/T031-backend.md#Status` and `checkpoints/T031-mounted-routes.yaml#counts` — current route-registration snapshot used to reconcile task status without treating route coverage as behavioral parity.

## Evidence Mapping

- `T018-backend.md#Result` + shared email-sender injection contract → `backend-go/internal/auth/email.go`, `cmd/api/main.go`, and provider injection in auth/vendor/admin/public-content services → existing email workflows use the configured shared sender; local HTTP tests verify request/auth/error behavior.
- `plan.md#T028` + mounted upload field behavior → `backend-go/internal/integrations/media.go`, `internal/vendor/products.go`, `internal/admin/products.go`, and `internal/admin/operations.go` → supported multipart fields upload through the Cloudinary adapter and store secure URLs.
- `plan.md#T021, #T022` → admin approval/rejection and multipart route tests → email notices are dispatched after successful product state changes; category/hero and company-logo upload paths use the shared media service.
- Provider safety boundary → `backend-go/INTEGRATIONS.md` → configuration names, file constraints, field mappings, and fallback warning are documented without credentials.
- `T031-mounted-routes.yaml#counts` → `checkpoints/tasks-to-impl.yaml#T028` → route count remains 143/143 registered while formal parity remains a separate pending gate.

## Test Results

- Focused provider/upload tests: `cd backend-go && go test -json -race -count=1 ./internal/integrations ./internal/auth ./internal/admin ./internal/vendor ./internal/config`
  - Passed: 143 test events.
  - Failed: 0.
  - Skipped: 5 environment-dependent test events.
- Full Go race suite: `cd backend-go && env -u NYLE_TEST_DATABASE_URL go test -json -race -count=1 ./...`
  - Passed: 216 test events.
  - Failed: 0.
  - Skipped: 11 PostgreSQL-backed test events because `NYLE_TEST_DATABASE_URL` was unset.
- Build: `cd backend-go && go build ./...` — passed.
- Vet: `cd backend-go && go vet ./...` — passed.
- Diff validation: `git diff --check` — passed.
- Invocation note: initial verification commands were run from the repository root, which has no `go.mod`; rerunning from `backend-go/` produced the passing results above.
- API contract-script discovery: searched `api-test.sh`, `api-check.sh`, `smoke.sh`, `health-check.sh`, and `test-api.sh`; none found. Affected mounted handlers were exercised using `httptest` and injected test doubles; no live Cloudinary, Resend, or PostgreSQL service was contacted.
- No `.env` or secrets were read, printed, copied, or altered.

## Remaining Plan Work and Risks

- T016, T020, T024, T029, T030, T030.1, T031, T032, T033, T033.1, and T034 remain pending in the current task checkpoint.
- Route registration currently has zero uncovered pairs, but formal route assertion, Express-versus-Go contract tests, complete customer/vendor/admin workflows, final startup verification, and verified cutover documentation are outstanding.
- Express remains the default/fallback. No cutover or startup defaults were changed.
