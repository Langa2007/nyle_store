# Admin Product Route Adapter

Keep admin product mutations behind the shared verifier and explicit media boundary until the integration provider is wired.

## What Happened
For nyle_store T021, product, inventory, hot-deal, approval, and rejection handlers were registered through the admin `RouteRegistrar` service and exercised through `platform.NewHandler`. Product approval locks the vendor quota row and updates product/vendor state in one transaction. Multipart images were not accepted as if successful; they return an explicit 503 while T028 owns the upload adapter. Approval/rejection email delivery also remains assigned to T028.

## Takeaway
Inject the admin verifier and search/action limiters into the domain service. Test mounted HTTP routes with SQL mocks, including authorization and transaction boundaries. Keep optional external integrations explicit: do not silently drop media or claim email delivery before the provider is connected.

## History
- 2026-12-04 (nyle_store/T021): initial
