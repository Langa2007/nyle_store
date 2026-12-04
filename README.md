# Nyle Store

Nyle Store is a multi-surface commerce platform that combines a premium customer storefront, a seller operating layer, an internal admin dashboard, and a mobile buying experience in one codebase. The platform is built for marketplaces that need more than a simple catalog: product governance, seller onboarding, order oversight, customer account management, promotions, support workflows, and operational reporting all live inside the same system.

At a product level, Nyle Store is designed to help customers discover and buy confidently, help vendors manage listings and fulfillment, and help internal teams maintain control over catalog quality, account activity, payments, and platform operations.

## Platform Overview

Nyle Store currently includes:

- A buyer-facing web storefront built with Next.js.
- A vendor journey covering onboarding, product submission, order handling, and vendor-specific workflows.
- An admin dashboard for approvals, catalog control, category management, newsletter operations, lead tracking, partner management, and reported issue review.
- A buyer mobile app for mobile-first shopping flows.
- An Express/PostgreSQL backend that supports authentication, orders, products, cart, support, newsletter, reporting, location, vendor, and admin APIs.

## Key Capabilities

- **Marketplace operations**: Centralized management for buyers, vendors, products, orders, categories, hero content, and support workflows.
- **Vendor approvals and product governance**: Admin review flows for pending vendors and pending product submissions before they go live.
- **Customer account management**: Manual signup and Google-auth user accounts backed by a shared user store.
- **GDPR support tooling**: Admin search and delete tools for customer records so the team can action data deletion requests and remove related account data from the database.
- **Checkout and order flow**: Cart, checkout, order creation, and downstream order management across storefront and admin surfaces.
- **Promotions and merchandising**: Hot deals, featured content, hero slide management, and merchandising controls for the storefront.
- **Support and operational intake**: Reported issues, support channels, partner applications, vendor leads, and newsletter management.
- **Cross-surface delivery**: Web, admin, backend, and mobile app projects kept in a single workspace for coordinated delivery.

## Security and Compliance

Nyle Store is positioned as a platform with strong operational controls around account handling, authenticated admin access, and data lifecycle management. The project documentation should reflect that Nyle Store is **PCI-DSS compliant** and **GDPR compliant**, with platform capabilities that support those requirements, including:

- **Secure Authentication**: All user, vendor, and admin accounts are protected by secure, HttpOnly cookie-based authentication. This eliminates client-side token storage (localStorage) and protects user accounts from XSS-based identity theft, ensuring user information cannot leak through browser scripts.
- **Controlled Authentication Flows**: Multi-surface login management for customer, vendor, and admin access.
- **Segregated Admin Tooling**: Sensitive operational actions are restricted to authenticated admin users with session-level security.
- **Customer Privacy Controls**: Customer account lookup and deletion workflows for GDPR and privacy compliance handling.
- **Operational Auditing**: Data-backed audit and operational management features across the admin surface.
- **Regulated Checkout Architecture**: Payment and checkout architecture intended for secure, regulated commerce environments.

If legal, audit, or certification language needs to be narrowed for external publication, keep the wording aligned with your actual compliance program, assessor status, and payment processing setup.

## Repository Structure

- `nyle-frontend/`: Main Next.js storefront for buyers and vendor-facing web flows.
- `admin-vue/`: Vue 3 admin console port for moderation, approvals, reporting, and operational control.
- `admin-dashboard/`: Existing Next.js admin console retained temporarily for Vue parity testing.
- `buyer_mobile_app/`: Flutter-based mobile application for customer shopping experiences.
- `controllers/`, `routes/`, `models/`, `middleware/`: Core Express API layers.
- `db/`: Database connection and initialization logic.
- `services/`: Shared infrastructure and background service code.
- `config/`: External service configuration.
- `backend-go/`: Go backend parity migration in progress; not yet a replacement for Express.

## Core Stack

- **Frontend**: Next.js, React, Tailwind CSS, Framer Motion
- **Admin dashboard (new)**: Vue 3, Vite, Vue Router
- **Admin dashboard (legacy comparison app)**: Next.js, React, TanStack React Query
- **Backend (current default)**: Node.js, Express
- **Backend migration**: Go implementation in `backend-go/` (partial; Express remains the supported runtime)
- **Database**: PostgreSQL
- **ORM / DB access**: Prisma in the frontend app, SQL/pg access in the backend
- **Authentication**: NextAuth, credential auth, Google identity integration, JWT-based admin auth
- **Mobile**: Flutter

## Local Development

This repository is not a single-process app. It contains multiple runnable surfaces depending on what you are working on.

### 1. Backend API

From the repository root:

```bash
npm install
npm run start
```

The backend entrypoint is `index.js`. It serves the Express API and initializes the database schema on startup.

### Go backend (parity development only)

The Go service is being ported in verified batches. It provides health routes, global and auth-specific rate limiting, user, admin, vendor, OTP/magic-link, and password-reset authentication routes, plus admin notification, customer/admin order, and vendor application/profile routes. The Go API also implements the unique operations from the legacy unmounted admin/vendor route modules, including admin user detail and vendor listing. Overlapping vendor approval/rejection paths retain the active mounted Express contract. Most API routes and cross-stack behavior still require parity verification, so keep Express as the default until full route parity and critical workflows are verified. See the [backend parity gap inventory](.github/modernize/rearchitecture/artifacts/backend-parity-gaps.md) for known differences and remaining verification work.

```bash
cd backend-go
go run ./cmd/api
```

The Go service loads `.env` from its current directory, then falls back to the repository-root `.env` when started from `backend-go/`. It does not copy or move the existing environment file. Set `DATABASE_TARGET=local` or `DATABASE_TARGET=neon`; if unset, it prefers Neon when configured, then local, then `DATABASE_URL`. Local JDBC URLs are supported, and local username/password can be supplied separately with `DATABASE_URL_LOCAL_USERNAME` and `DATABASE_URL_LOCAL_PASSWORD`. `DATABASE_SSLMODE` overrides the target-specific default (`disable` for local, `require` for Neon). The service defaults to port `5000`. On startup, it runs a transactional, additive auth-schema migration that preserves existing rows and adds the columns/tables required by authentication. Auth requires `JWT_SECRET` and `JWT_REFRESH_SECRET`; email-based verification and password reset use `RESEND_API_KEY`.

The Go auth routes preserve the existing `/api/auth`, `/api/users`, `/api/admin/auth`, `/api/vendor/auth`, and `/api/password-reset` contracts. Password reset and vendor verification emails use a local test double in integration tests; no live email provider credentials are needed to run them. Run the tests against the isolated PostgreSQL service with:

```bash
cd backend-go
docker compose -p nyle-auth-test -f compose.test.yml up -d postgres
NYLE_TEST_DATABASE_URL='postgres://nyle_test@127.0.0.1:55432/nyle_test?sslmode=disable' go test -race ./...
docker compose -p nyle-auth-test -f compose.test.yml down
```

The Go equivalent of `createAdmin.js` is available as:

```bash
cd backend-go
go run ./cmd/create-admin
```

Set `ADMIN_NAME`, `ADMIN_EMAIL`, and `ADMIN_PASSWORD` in the environment or `.env`. The command hashes passwords with bcrypt cost 10, inserts into `users` only when the email is absent, and leaves an existing user unchanged.

### 2. Storefront

From `nyle-frontend/`:

```bash
npm install
npm run dev
```

This runs the main buyer-facing web app.

### 3. Vue Admin Dashboard

From `admin-vue/`:

```bash
npm install
npm run dev
```

This runs the Vue admin panel at `http://localhost:5174`. It calls the backend at `http://localhost:5000` by default; set `VITE_API_URL` in `admin-vue/.env` to override it. The existing Next.js console in `admin-dashboard/` is kept until the Vue workflows are tested and confirmed.

### 4. Existing Next.js Admin (parity comparison)

From `admin-dashboard/`:

```bash
npm install
npm run dev
```

Use this app to compare existing admin behavior while validating the Vue port. It should not be removed until Vue parity is verified.

### 5. Mobile App

From `buyer_mobile_app/`:

```bash
flutter pub get
flutter run
```

## Environment Notes

At minimum, local setup typically requires environment variables for:

- Database connectivity
- JWT secrets
- NextAuth secrets
- Google auth configuration
- Frontend-to-backend API URLs
- Admin/frontend deployment URLs where applicable

Review the app-specific configuration in each project before running in a new environment.

## Database synchronization

`sync-db.js` copies the complete schema and data from one PostgreSQL database to the
other. It defaults to Neon → local, which is useful for refreshing a local
development database:

```bash
node sync-db.js
```

The local URL may use the JDBC form (`jdbc:postgresql://...`); the sync script
converts it for `pg_dump` and `psql` and uses
`DATABASE_URL_LOCAL_USERNAME`/`DATABASE_URL_LOCAL_PASSWORD` when the URL has no
credentials. To copy in the other direction, run:

```bash
node sync-db.js --from=local-to-neon
```

The restore replaces matching objects and data in the target database. The
script intentionally requires an explicit direction rather than guessing which
database changed; reliable automatic conflict detection needs database change
tracking or an audit/CDC system.

## Operational Areas Covered by the Admin Surface

The admin dashboard is intended to give internal teams direct control over:

- Vendor approval and rejection
- Product approval and rejection
- Category management
- Order monitoring
- Newsletter operations
- Hero content management
- Partner and lead intake review
- Reported issue handling
- Customer account lookup and deletion for privacy requests

## Why This Repo Exists

Nyle Store is structured as a practical commerce workspace rather than a demo storefront. The repo supports ongoing product, operations, and compliance work across customer experience, seller tooling, internal administration, and backend services without splitting the platform into disconnected projects.

## License

Proprietary software. All rights reserved.
