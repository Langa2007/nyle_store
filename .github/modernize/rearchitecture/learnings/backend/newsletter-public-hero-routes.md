# Newsletter and Public Hero Routes

Keep newsletter persistence, announcement delivery, and public hero reads behind a dedicated Go route registrar; seed default slides only when the existing table is empty.

## What Happened

For nyle_store T026, Express mounted three `/api/newsletter` routes and one public `/api/hero/active` route. Admin subscriber/send routes require the established admin middleware and newsletter actions use existing route limiters. The hero model seeds five defaults only when no slides exist. `/api/location` was already owned and mounted by T014, so a second registration would conflict with Go's `ServeMux`.

## Takeaway

Inject mail delivery, auth, and limiters into the route service; use additive schema setup and an empty-table guard for seed data. Before adding a route listed by a task, check adjacent task artifacts and the shared mux for an existing registrar, especially when task plans overlap.

## History
- 2026-12-04 (nyle_store/T026): initial
