# PostgreSQL Aggregate JSON Compatibility

When porting node-postgres responses, preserve the string serialization of `int8` and unparsed numeric aggregates unless the API explicitly converts them.

## What Happened
For nyle_store T031.4, vendor details and products-by-vendor expose `COUNT` and `AVG` values directly from node-postgres rows. The node-postgres type documentation states that `int8` is returned as a string and unparsed PostgreSQL types default to strings; Go's numeric scanning would otherwise serialize those aggregate values as JSON numbers.

## Takeaway
Cast `COUNT`/numeric aggregates to `text` when the source controller passes through node-postgres results without conversion, and assert JSON value types in HTTP tests. See [node-postgres type documentation](https://node-postgres.com/features/types).

## History
- 2026-12-04 (nyle_store/T031.4): initial
