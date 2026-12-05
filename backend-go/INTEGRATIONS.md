# Go backend integrations

The Go API remains a partial migration; the existing Express server remains the
default and fallback until the parity and cutover gates pass.

## Google sign-in

Set `GOOGLE_CLIENT_ID` in the Go service environment. The frontend submits the
Google Identity Services ID token to `POST /api/auth/google`; Go verifies it
with Google's token-info endpoint, checks the audience, expiration, subject,
and verified-email claim, then creates or reuses the PostgreSQL `users` row and
sets the normal Secure, HttpOnly `token` cookie. The endpoint shares the auth
rate limiter and issues the same HS256 API token type used by password login.

The current users schema requires a password value, so a newly provisioned
Google-only account receives a random bcrypt hash that is never returned or
logged; existing account passwords are not changed. The NextAuth session is
still used by the frontend for UI state. Configure NextAuth Prisma and the Go
API to use the same PostgreSQL `users` table so both sessions resolve the same
user ID. The Go sign-in endpoint does not require Google credentials in tests;
provider responses are exercised with a local HTTP server.

## Media uploads

Set `CLOUDINARY_CLOUD_NAME`, `CLOUDINARY_API_KEY`, and
`CLOUDINARY_API_SECRET` in the Go service environment. Do not commit these
credentials. Upload requests accept JPEG (`.jpg`/`.jpeg`), PNG, and WebP files
up to 10 MiB each; assets are stored in the `nyle-products` folder and the
resulting HTTPS `secure_url` is used as the stored media URL. The adapter uses
Cloudinary's server-side Upload API with HTTP Basic Authentication; incomplete
configuration produces an explicit `503` instead of silently dropping a file.

Multipart field mappings follow the mounted Express handlers:

| Request group | File fields | Stored URL field |
|---|---|---|
| Vendor product create/update | `main_image`, repeated `gallery_images` | `image_url`, `gallery_images` |
| Admin product create | `main_image`, repeated `gallery_images` | `image_url`, `gallery_images` |
| Admin product update | `image` | `image_url` |
| Admin category and hero slide create/update | `image` | `image_url` |
| Admin vendor create/select | `company_logo` | `company_logo` |

Existing URL-valued image fields remain accepted, and uploaded gallery URLs are
appended to existing gallery values.

## Email delivery

Configure `RESEND_API_KEY` and `RESEND_FROM_EMAIL` for email delivery.
`REDIS_URL` is optional: when omitted, emails are sent synchronously through
Resend and no Redis client, queue, worker, or queue-admin routes are started.
When both `REDIS_URL` and `RESEND_API_KEY` are configured, the Go bootstrap
uses a BullMQ-compatible Redis queue named `emailQueue`. Auth, password-reset,
vendor-lead, partner, public-content, and admin product notifications enqueue
their email payloads; the worker delivers them through Resend. Queue
acceptance errors are returned to the calling workflow, while provider errors
are retried up to three attempts with exponential backoff.
Successfully delivered job payloads are removed; failed jobs are retained for
up to 15 minutes for operational retry/inspection. When `RESEND_API_KEY` is
absent, application email calls keep the provider's explicit configuration
error instead of enqueueing jobs the worker cannot deliver.

The official BullMQ Go SDK uses the same Redis queue keys and job layout as
BullMQ, so existing Node BullMQ producers/workers using the default `bull`
prefix can share `emailQueue`. The Go worker accepts the legacy `to`, `subject`,
and `html` job fields and applies the configured sender address when `from` is
absent. Protect Redis with network access controls and TLS where applicable:
pending email jobs necessarily contain message content and may contain
time-limited links or codes.

The operational dashboard is served at `/admin/queues` and supports queue
status inspection, pause/resume, retrying failed jobs, and removing non-active
jobs. It requires the same administrator token cookie or bearer token as the
other Go admin routes; the original Express Bull Board mount does not add
authentication, so this is a deliberate security-boundary difference to
reconcile in the Express-versus-Go contract gate. The dashboard does not expose
job bodies or recipient addresses.

## Verification

Integration tests use local HTTP servers and injected upload/email doubles; they
do not contact Cloudinary or Resend and require no provider credentials.

Cloudinary references:

- [Authentication signatures and server-side upload authentication](https://cloudinary.com/documentation/authentication_signatures)
- [Upload API reference](https://cloudinary.com/documentation/image_upload_api_reference)

## Render deployment

Create a Render Web Service using the Docker runtime with `backend-go` as the
root directory. Render supplies `PORT`; the container defaults to `10000` and
the API binds on all interfaces. Use `/api` as the health check path.

Configure secrets and service URLs in the Render dashboard, not in the image:
set `DATABASE_TARGET=neon` with `DATABASE_URL_NEON`, or use
`DATABASE_TARGET=default` with `DATABASE_URL`. Configure `JWT_SECRET` and
`JWT_REFRESH_SECRET`; add `REDIS_URL` only when Redis-backed email queuing is
available. Without Redis, emails are sent synchronously through Resend. Add
`GOOGLE_CLIENT_ID`,
`RESEND_API_KEY`, Cloudinary credentials, and other provider settings when
those features are enabled.

Set `FRONTEND_URL` and `ADMIN_URL` to the exact deployed storefront and Vue
admin origins. Set `NEXT_PUBLIC_API_URL` in the storefront build environment
and `VITE_API_URL` in the Vue admin build environment to this Go service's
origin; use the same origin without a trailing `/api`.

The Docker build context excludes `.env` files. Do not copy local environment
files into the image or commit their contents.
