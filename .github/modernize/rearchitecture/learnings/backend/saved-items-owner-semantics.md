# Saved Items Owner Semantics

Wishlist and recently-viewed records are owned by either a user or an anonymous session, with user ownership taking precedence when both IDs are supplied.

## What Happened
The Express controllers select `user_id` first, otherwise `session_id`, and merge anonymous rows into the account before deleting session rows. The deployed users primary-key type varies, so Go reads compare `user_id::text` and inserts resolve the actual `users.id` value; a null resolution still trips the existing owner constraint if rows are present. Origin: nyle_store/T013.

The same source audit found two less common but observable contracts: JavaScript `Number(true)` accepts product ID `1`, and a negative recently-viewed `limit` is sent to PostgreSQL and returns its query-error response rather than defaulting to eight. T013 added mounted HTTP regression tests for both.

## Takeaway
Preserve the mutually exclusive owner invariant and avoid assuming `users.id` is a string/UUID/integer in Go SQL parameters. Resolve a user key through the existing users table when inserting FK-owned rows; never delete anonymous state before the merge succeeds. When parity matters, also test JavaScript's primitive coercions and preserve query failures for invalid negative limits instead of silently normalizing them.

## History
- 2026-12-04 (nyle_store/T013): initial
- 2026-12-04 (nyle_store/T013): documented JS boolean coercion and negative history-limit behavior
