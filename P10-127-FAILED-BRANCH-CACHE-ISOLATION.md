# P10-127 — Failed-branch cache isolation across revisions

Date: 2026-12-06

## Changes

- Added an execution regression with a failed root member, two blocked dependents, and one independent successful member.
- Verifies failed and blocked members are absent from the completed-value cache while the independent success is retained.
- Creates a repaired descendant session and asserts exactly one inherited/reused member: the independent branch.
- Verifies the unaffected member is not scheduled again and repaired values are correct after incremental execution.

## Scope and validation

Test-only change; no runtime API or behavior changed. The test has not been executed in this environment. Exact-HEAD CI status must be checked separately.
