# Mounted Route Manifest Normalization

Count mounted route declarations separately from unique method/path pairs, and only count Go handlers whose registrars are composed by the API entry point.

## What Happened

For nyle_store T031, `index.js` contained 144 mounted route declarations but 143 unique method/path pairs because two Express routers both declare `GET /api/admin/vendors`. The Go manifest must retain both declarations for traceability while treating one Go registration as coverage of the shared pair. An implementation pattern found in an unmounted or unwired package is not runtime route coverage.

## Takeaway

Derive source routes from actual `index.js` mounts, normalize `:param` and `{param}` segments and root trailing slashes, and inspect `cmd/api/main.go` to verify the registrar is composed. Report both declaration count and unique-pair count; keep duplicate source entries explicit.

## History
- 2026-12-04 (nyle_store/T031): initial
