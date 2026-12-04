# Cart Route Compatibility

Cart routes preserve the legacy client-ID/session contract and receive mutation rate limiting through the existing commerce service.

## What Happened
For nyle_store/T012, cart owners remain caller-supplied: trim user IDs, preserve session IDs as supplied, fall back to session carts for unknown users, and generate an anonymous session only when none is provided. Cart mutations use an optional injected limiter on the existing commerce service so existing saved-item construction remains compatible.

## Takeaway
When porting legacy cart state, do not silently replace client/session ownership with authentication or normalize session identifiers differently from the source. Register all methods on the composed handler, limit only mutation routes using the configured policy, and verify both SQL contract behavior and persisted PostgreSQL read-back.

## History
- 2026-12-04 (nyle_store/T012): initial
