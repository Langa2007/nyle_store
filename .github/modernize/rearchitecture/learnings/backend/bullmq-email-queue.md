# BullMQ Email Queue

Use the official BullMQ Go SDK for Redis queue interoperability and keep email payload access behind the provider worker and an administrator-authorized operational UI.

## What Happened

For nyle_store T029, the Go backend added `github.com/taskforcesh/bullmq-go` with `redisbackend`, using the source queue name `emailQueue` and default `bull` prefix. A shared email sender interface now enqueues payloads; a worker uses the T028 Resend provider with retries. The focused real-Redis test also enqueues a legacy-shaped job through the installed Node BullMQ package and verifies that the Go worker consumes it. The SDK requires Go 1.26+, so the module directive was raised; the available Go 1.27.4 toolchain passed tests/build/vet.

## Takeaway

Prefer the official BullMQ Go SDK over reimplementing Redis list/hash/Lua semantics when Go and Node must share queues. Preserve legacy job fields, use the same queue prefix/name, and verify interoperability by sending a Node-produced job through a Go worker. Avoid rendering job payloads or recipients in the dashboard; keep retention short for failed email bodies, and protect queue controls with the existing admin verifier. The current Express Bull Board mount is unprotected, so record the stricter Go auth behavior as a contract delta for parity review.

## History
- 2026-12-04 (nyle_store/T029): initial
