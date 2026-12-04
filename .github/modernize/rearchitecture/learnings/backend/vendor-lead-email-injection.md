# Vendor Lead Email Injection

Keep lead signup-link delivery behind the shared email sender interface and inject administrator auth into a dedicated route registrar.

## What Happened

For nyle_store/T018, vendor-lead endpoints were registered through the existing `RouteRegistrar` pattern as a separate `LeadService`. The service accepts the completed T008 `VerifyAdmin` middleware and shared `auth.EmailSender`, while URL and sender defaults remain configurable. The signup email uses `html/template` so lead names and links are escaped, and the lead status changes to `link_sent` only after a successful provider send.

## Takeaway

Keep provider APIs outside the domain handler: inject the existing sender and auth middleware, test side effects with a capturing sender, and preserve the source route's success/failure order. Use the existing lead table without schema changes. T028 can extend provider configuration without changing the route contract.

## History

- 2026-12-04 (nyle_store/T018): initial
