# Route Registrar Pattern

Use the platform `RouteRegistrar` interface to mount independently constructed HTTP domain services without coupling the platform package to each implementation.

## What Happened
T013 added wishlist and recently-viewed handlers while other migration tasks were adding handlers in parallel. `platform.NewHandler` now accepts services implementing `RegisterRoutes(*http.ServeMux)`, so the application bootstrap composes domains without importing them into platform. Origin: nyle_store/T013.

## Takeaway
Implement each HTTP domain as a service with `RegisterRoutes`; wire instances at the application bootstrap. Avoid domain-specific parameters in `platform.NewHandler`. Coordinate shared bootstrap changes to prevent duplicate route options and constructor arguments.

## History
- 2026-12-04 (nyle_store/T013): initial
