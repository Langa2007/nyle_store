# Existing Data Model

## Persistence

The backend uses PostgreSQL. `db/init.js` and model modules create or update tables at startup/runtime; preserve the deployed schema and existing data. The migration must not introduce destructive schema changes or assume that the initialization code is the sole source of schema truth.

## Entities and Relationships

| Entity/table | Evidence and role |
|---|---|
| `users` | User identity, credentials, verification and cookie preferences; referenced by locations, orders, wishlist, and recently viewed records |
| `vendors` | Vendor identity, approval status, verification and login OTP state |
| `vendor_leads` | Prospective vendor contact and qualification submissions |
| `products` | Catalog and vendor-managed product records, including inventory, pricing, media, and approval state |
| `categories` | Product category name and optional image; associated with products by category |
| `orders` | Customer order, status, amount, shipping details, and vendor association |
| `order_items` | Product/quantity/price rows belonging to an order; product stock is updated during order creation |
| `user_locations` | Saved customer shipping locations; references users and supports a default location |
| `partner_applications` | Partner organization/application details, service/market JSON data, status, and contact/termination metadata |
| `reported_issues` | Customer issue/complaint details, priority, status, and resolution |
| `wishlist_items` | Product saved by either a user or an anonymous session; exactly one owner form is allowed |
| `recently_viewed_items` | Product view history by user or anonymous session |
| `hero_slides` | Administrator-managed promotional slides and media |
| Other controller-managed records | Cart, FAQ, review, support, newsletter, and notification persistence is queried by backend handlers and must be inventoried against the live schema before implementation |

## Important Persistence Semantics

- Order creation uses a transaction and locks products while reading stock; order rows/items and stock decrement must remain atomic.
- Locations, wishlist, and recently viewed records use user/session ownership semantics.
- Foreign-key deletion behavior and uniqueness/check constraints in the existing schema are part of the data contract.
- `users.id` type is detected dynamically by `db/userIdSchema.js`; model code must respect the deployed type.
- Product and category models include schema initialization logic beyond `db/init.js`; preserve their existing columns and defaults.
