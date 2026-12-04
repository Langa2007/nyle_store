# Project Structure

## Classification

Full-stack repository with a JavaScript/Express/PostgreSQL API and separate web, admin, and mobile clients. This migration changes only the backend runtime.

## Backend Layers

| Layer | Location | Responsibility |
|---|---|---|
| Entry point and composition | `index.js` | Express setup, middleware, route mounting, health routes, DB startup |
| HTTP routing | `routes/` | Route declarations and route-level middleware |
| Request handling | `controllers/` | Validation, orchestration, response/error behavior |
| Persistence | `models/`, `db/` | PostgreSQL queries, connection setup, schema initialization |
| Middleware | `middleware/` | Authentication, authorization, upload, rate limiting, vendor scope |
| Integrations | `services/`, `config/` | Email, queues, Redis, Cloudinary |

## Entry Points and Runtime Boundaries

- `index.js` starts the Express server after PostgreSQL connection and schema initialization.
- `index.js` mounts 27 route modules with 144 HTTP method/path declarations.
- `GET /` and `GET /api` are health/welcome endpoints.
- `/admin/queues` exposes the Bull Board email queue interface.
- `routes/admin.js` and `routes/vendors.js` exist but are not imported or mounted by `index.js`; their routes are not currently runtime-reachable.
- `backend-go/` is the isolated target backend directory. The Express backend remains the fallback during staged verification.

## Functional Areas

1. User and administrator authentication, profiles, password reset, and cookie preferences.
2. Vendor signup, verification, OTP/magic-link login, password reset, and notifications.
3. Product catalog, search/filter, categories, hero slides, and product media.
4. Cart, wishlist, recently viewed items, customer locations, and orders.
5. Vendor product lifecycle, approvals, vendor leads, and partner applications.
6. Admin operations for products, vendors, users, orders, categories, notifications, and content.
7. Public support, FAQ, reviews, reports, newsletter, and location APIs.
8. Cross-cutting PostgreSQL, Redis/BullMQ, email, Cloudinary, CORS, authentication, and rate limiting.

## Client Applications (Out of Migration Scope)

- `nyle-frontend/`: storefront.
- `admin-vue/` and `admin-dashboard/`: administrator clients.
- `buyer_mobile_app/`: buyer mobile client.

These clients are contract consumers and are not rewritten as part of the Go backend migration.
