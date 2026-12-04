# Public Catalog Route Registration

Mount public product reads through the existing commerce registrar and pass endpoint-specific rate limits through named options.

## What Happened
For nyle_store T031.1, the commerce service was already composed by the API entry point alongside cart and saved-item handlers. Keeping the catalog routes in that registrar avoided introducing another service/composition edit; `ServiceLimiters` names the existing cart limiter and product-search limiter without changing the legacy constructor. All four route contracts were exercised through an HTTP test server.

## Takeaway
When a feature belongs to an already-mounted Go domain, extend its `RouteRegistrar` rather than adding a second registrar just to host adjacent endpoints. Use named limiter fields when a service needs multiple endpoint policies.

## History
- 2026-12-04 (nyle_store/T031.1): initial
