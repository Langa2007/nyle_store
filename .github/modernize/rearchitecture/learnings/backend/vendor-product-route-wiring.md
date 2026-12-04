# Vendor Product Route Wiring

Inject the completed auth service's vendor middleware into a dedicated `internal/vendor` route registrar, and preserve collection paths with and without a trailing slash.

## What Happened

For `nyle_store/T017`, vendor product handlers were isolated in `internal/vendor` and registered through the shared `RouteRegistrar` interface. Vendor identity is read only after the injected JWT middleware validates the claims; SQL operations constrain product reads and mutations by that vendor ID. Product variant creation/replacement must share the product create/update transaction so failed writes cannot leave partial state. The runtime has no mounted vendor profile route—the `GET /me` implementation is in an excluded router—so no new public route was added.

## Takeaway

Keep vendor workflow code in its own package, inject auth and route limiters, scope every product query to the verified vendor ID, and register both `/collection` and `/collection/{$}` patterns when preserving Express root-route behavior. Keep variant writes in the same SQL transaction as their product. Defer file uploads to the media adapter task instead of silently discarding multipart files.

## History

- 2026-12-04 (nyle_store/T017): initial
- 2026-12-04 (nyle_store/T017): confirmed transactional variant create/update behavior and test pattern
