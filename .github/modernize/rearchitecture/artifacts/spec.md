# Feature Specification: Go Backend Parity Migration

**Created**: 2026-03-19  
**Status**: Ready for phased planning  
**Input**: Replace the Express backend with a Go backend while retaining the existing backend as fallback during staged migration.

## Scope Baseline

- **Discovery method**: inspected `index.js` route mounts and counted `router.get/post/put/patch/delete` declarations in the imported modules.
- **Total runtime scope**: 27 mounted route modules, 144 method/path declarations, root and API health routes, and the `/admin/queues` queue interface.
- **Items excluded**: `routes/admin.js` and `routes/vendors.js` are present but not mounted by the current runtime. They are not to be newly exposed without evidence they are intended public APIs.
- **Client scope**: storefront, Vue admin, legacy admin dashboard, and mobile clients remain unchanged and serve as contract consumers.
- **Migration strategy**: staged full backend replacement; keep Express available as fallback until Go route parity is verified.

## User Scenarios & Testing

### User Story 1 - Customers use accounts and checkout (Priority: P1)

As a customer, I can authenticate, browse products, manage my cart and saved items, and place or view orders without the backend migration changing the experience.

**Why this priority**: Customer identity and purchase flows are core store operations.

**Independent Test**: Exercise registration/login, product lookup, cart mutation, order creation, and order read-back against the Go service and verify persisted results and response contracts.

**Acceptance Scenarios**:

1. **Given** a valid customer account, **When** the customer logs in and requests a protected profile, **Then** the same authentication and profile contract is returned.
2. **Given** an available product, **When** a customer adds it to a cart and places an order, **Then** the order and order items persist and inventory changes atomically.
3. **Given** an invalid or missing credential, **When** a protected route is called, **Then** the existing authentication error status and response shape are preserved.

### User Story 2 - Vendors manage accounts and products (Priority: P1)

As a vendor, I can register, verify and authenticate, manage product drafts, submit products for approval, and view vendor notifications.

**Why this priority**: Vendor participation maintains the marketplace inventory.

**Independent Test**: Complete vendor signup/login verification, product create/update/submit, then verify the product and approval state through existing vendor routes.

**Acceptance Scenarios**:

1. **Given** a new vendor application, **When** verification is completed, **Then** vendor state and authentication outcomes match the current API.
2. **Given** an authenticated vendor, **When** a product is created and submitted, **Then** ownership, upload, approval, and notification behavior is preserved.

### User Story 3 - Administrators manage the marketplace (Priority: P1)

As an administrator, I can authenticate and manage products, vendors, users, orders, categories, promotions, and notifications.

**Why this priority**: Administrative workflows govern marketplace safety and daily operations.

**Independent Test**: Authenticate as an administrator, perform representative product/vendor/order changes, and verify authorization, persistence, statuses, and response shapes.

**Acceptance Scenarios**:

1. **Given** an administrator session, **When** an approval or status update is submitted, **Then** the authorized change and its existing side effects are applied.
2. **Given** a non-admin identity, **When** an admin route is called, **Then** the request is rejected with the existing authorization contract.

### User Story 4 - Visitors use public store and support features (Priority: P2)

As a visitor, I can search the catalog, read public content, subscribe to updates, submit support/review/report information, and manage anonymous browsing state.

**Why this priority**: Public discovery and support flows contribute to conversion and service quality.

**Independent Test**: Exercise public catalog/content and representative newsletter, support, review, report, wishlist, and recently-viewed flows.

**Acceptance Scenarios**:

1. **Given** a public request, **When** a visitor queries products or public content, **Then** filtering, response fields, and status codes match the current backend.
2. **Given** valid visitor input, **When** a support or subscription request is submitted, **Then** the record is persisted and the same user-visible outcome is returned.

### User Story 5 - Operators monitor and maintain the service (Priority: P2)

As an operator, I can start the backend with the existing configuration, inspect service health and the email queue interface, and receive explicit startup failures when required dependencies are unavailable.

**Why this priority**: The service must be safely deployable and diagnosable during cutover.

**Independent Test**: Start against test PostgreSQL and Redis, probe health, inspect the queue interface, and verify startup fails clearly when required configuration or dependencies are missing.

**Acceptance Scenarios**:

1. **Given** valid database and queue configuration, **When** the service starts, **Then** it becomes ready and serves health and queue routes.
2. **Given** an unavailable required database, **When** the service starts, **Then** it exits or reports failure rather than serving success-shaped responses.

## Requirements

### Functional Requirements

- **REQ-001**: The target backend MUST preserve every method/path declaration reachable through the current `index.js` runtime, including root/API health and the admin queue interface.
- **REQ-002**: The target backend MUST preserve request fields, response JSON/HTML shapes, status codes, validation outcomes, and error behavior for all in-scope routes.
- **REQ-003**: The target backend MUST preserve user, administrator, and vendor authentication, authorization, token refresh, OTP/magic-link/verification, password reset, cookie, and session behavior.
- **REQ-004**: The target backend MUST preserve catalog search/filter, product/category/hero content, cart, wishlist, recently viewed, customer locations, and order behavior, including atomic order/inventory changes.
- **REQ-005**: The target backend MUST preserve vendor application, lead, product, approval, partner application, and vendor notification workflows.
- **REQ-006**: The target backend MUST preserve administrator product, vendor, user, order, category, promotion, support, report, review, newsletter, and notification operations.
- **REQ-007**: The target backend MUST preserve public FAQ, support, review, report, newsletter, location, partner, hero, and product APIs.
- **REQ-008**: The target backend MUST retain behavior of PostgreSQL persistence, Redis/BullMQ email jobs, Cloudinary uploads, and configured email providers.
- **REQ-009**: The migration MUST use the existing PostgreSQL schema and data without destructive or incompatible schema changes.
- **REQ-010**: The target backend MUST preserve configured CORS, cookies, rate limits, proxy handling, port configuration, and startup/health behavior.
- **REQ-011**: Existing web, admin, and mobile clients MUST continue to work without client-side API contract changes.
- **REQ-012**: The Express implementation MUST remain available as a fallback until Go runtime, contract, integration, and critical-flow verification passes.
- **REQ-013**: The Go backend MUST provide an idempotent command equivalent to `createAdmin.js`, hashing the configured admin password and inserting only when the email is not already present.

### Key Entities

Users, vendors, vendor leads, products, categories, orders, order items, saved locations, partner applications, reported issues, wishlist items, recently viewed items, hero slides, cart records, FAQs, reviews, support messages, newsletter subscribers, and notifications.

## Success Criteria

### Measurable Outcomes

- **SC-001**: All 144 currently mounted route method/path declarations have a mapped Go implementation and a passing route-level verification.
- **SC-002**: Every in-scope route preserves its existing method, path, status, and observable response shape in the parity suite.
- **SC-003**: Customer, vendor, administrator, public-support, and operator journeys pass end-to-end verification with persisted read-back where applicable.
- **SC-004**: No existing customer, vendor, order, product, or other persisted record is lost or requires destructive migration.
- **SC-005**: Existing frontend and mobile clients complete their current API workflows without source changes.
- **SC-006**: Express is not removed or displaced as the documented fallback until all prior criteria pass.

## Assumptions

- Runtime-mounted routes define the API compatibility baseline; unmounted route modules are not newly exposed.
- The target language is Go as requested; a standard HTTP server and PostgreSQL are acceptable implementation choices.
- Existing schema and response behavior take precedence over redesign.
- The Vue and legacy admin frontend migration/deletion is a separate task.
