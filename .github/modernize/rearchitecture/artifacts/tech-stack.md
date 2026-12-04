# Existing Backend Technology

## Runtime and Frameworks

- Language/runtime: JavaScript ES modules on Node.js.
- HTTP framework: Express `^5.2.1`.
- Package manager metadata: root `package.json`; no Go module exists yet.
- Database: PostgreSQL via `pg` `^8.23.0`.
- Redis and jobs: `ioredis` `^6.0.0`, `bullmq` `^6.3.6`, and Bull Board `^9.10.1`.

## Backend Dependencies

| Concern | Existing dependency |
|---|---|
| HTTP middleware | `cors` `^2.8.6`, `body-parser` (imported), `cookie-parser` `^1.4.7`, `express-rate-limit` `^8.7.0` |
| Validation | `express-validator` `^7.3.2`, `validator` `^13.15.35` |
| Authentication | `jsonwebtoken` `^9.0.3`, `bcrypt` `^6.0.0`, `bcryptjs` `^3.0.3` |
| Uploads and media | `multer` `^2.4.0`, `multer-storage-cloudinary` `^4.0.0`, `cloudinary` `^1.41.3`, `streamifier` `^0.1.1` |
| Email | `resend` `^6.28.1`, `nodemailer` `^10.0.10` |
| Configuration | `dotenv` `^17.4.2` |

The root manifest also contains frontend-related dependencies; they are not part of the backend migration.

## Runtime Configuration

Observed backend environment variables include `PORT`, `DATABASE_URL_NEON`, `DATABASE_URL_LOCAL`, `DATABASE_URL`, `REDIS_URL`, `JWT_SECRET`, `JWT_REFRESH_SECRET`, `JWT_EXPIRES`, `FRONTEND_URL`, `ADMIN_URL`, `MOBILE_URL`, `ADMIN_EMAIL`, `ADMIN_NAME`, `ADMIN_PASSWORD`, `RESEND_API_KEY`, `RESEND_FROM_EMAIL`, `GMAIL_USER`, `GMAIL_PASS`, `CLOUDINARY_CLOUD_NAME`, `CLOUDINARY_API_KEY`, `CLOUDINARY_API_SECRET`, `PUBLIC_API_RATE_LIMIT_MAX`, and vendor verification/OTP duration settings.

The database connection uses SSL with certificate verification disabled in the existing implementation. The Go migration must preserve deployed connectivity while making this security-sensitive setting explicitly configurable rather than silently weakening TLS.

## Startup and Verification Baseline

- Existing server defaults to port `5000`.
- Startup connects to PostgreSQL, initializes schema, then begins listening.
- Existing root `npm test` is a placeholder that exits non-zero with `Error: no test specified`.
- No backend API contract test script or existing backend integration/E2E suite was found.
- Environment check during planning: Docker available, Node.js `v22.23.3` available, Go `1.27.4` available.
