# P10-129 — In-flight cancellation and same-session retry

Date: 2026-12-06

## Changes

- Added a deterministic integration test for two simultaneously running independent roots and their dependent steps.
- The test waits until both host thunks are actively evaluating, cancels the parent context, and verifies canceled roots, blocked descendants, and zero result/cache publication.
- It then releases the host thunks and retries the same execution plan on the same session, verifying successful completion and values.

## Scope and validation

Test-only change; no runtime API or behavior changed. Local Go execution is unavailable; exact-HEAD Actions results must be inspected before claiming validation.