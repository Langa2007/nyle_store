# T038 — Previously Unmounted Admin and Vendor Routes

## Result

Added Go handlers for the unique actions in `routes/admin.js` and `routes/vendors.js`, even though neither router is mounted by `index.js`:

| Method | Path | Authorization | Go behavior |
|---|---|---|---|
| GET | `/api/admin/users/:id` | Admin | Returns a user profile or 404 |
| POST | `/api/vendors/apply` | Public + vendor-application limiter | Creates a pending vendor application |
| GET | `/api/vendors/me` | Vendor | Returns the authenticated vendor profile |
| GET | `/api/vendors` | Admin + search limiter | Lists vendor profiles |

`admin.js` references `getUserById` from `adminController.js`, but that function is not exported there. The corresponding profile query exists in `models/usersModel.js`; Go uses that field set and reports a missing user as 404.

The current PostgreSQL schema has `legal_name` and `company_name` rather than the legacy route's `name` column. Vendor applications map the submitted `name` to both available name fields. Profile and list responses intentionally select only non-secret fields rather than reproducing the source's `SELECT *`, which would expose password hashes and authentication tokens.

The legacy and mounted vendor routers both define `PUT /api/vendors/:id/approve` and `PUT /api/vendors/:id/reject`. Go keeps the already implemented mounted-route handlers and their response contract; it does not register conflicting duplicate handlers. Existing approval tests cover those shared paths.

## Verification

- Focused admin/vendor tests: `cd backend-go && go test -race -count=1 ./internal/admin ./internal/vendor` — passed.
- Full Go tests with the isolated PostgreSQL service: `NYLE_TEST_DATABASE_URL='postgres://nyle_test@127.0.0.1:55432/nyle_test?sslmode=disable' go test -race ./... -count=1` — all packages passed.
- `cd backend-go && go build ./...` — passed.
- `cd backend-go && go vet ./...` — passed.
- Live API startup probe: `GET /api` returned 200; anonymous user detail, vendor list, and vendor profile requests returned 401; `POST /api/vendors/apply` returned 201 and a pending vendor record.
- No contract script (`api-test.sh`, `api-check.sh`, `smoke.sh`, `health-check.sh`, or `test-api.sh`) was found.

Express remains the default runtime. This task adds route coverage; it does not establish full Express/Go behavioral parity or authorize cutover.
