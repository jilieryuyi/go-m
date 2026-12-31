# P53 — Targeted Section Member Evaluation

Date: 2026-12-05

## Design

Section members are already represented by memoizing runtime thunks. Introducing a second value cache would duplicate the existing synchronization, cycle detection, cancellation retry, and error-publication semantics.

P53 exposes the existing member-level execution boundary instead:

- `SectionEnvironment.MemberNames()` lists only locally declared section members in deterministic lexical order.
- `SectionEnvironment.HasMember(name)` checks section ownership without forcing evaluation.
- `SectionEnvironment.GetMemberWithContext(name, context)` forces exactly one member and preserves a caller-supplied evaluation chain.
- `SectionEnvironment.GetMember(name)` is the convenience form with a fresh context.

The methods delegate to the section's lexical scope. Consequently, host bindings in parent scopes are not reported as section members, while member expressions can still resolve those host bindings normally.

## Cache semantics

No new cache is introduced. Repeated reads reuse the existing member thunk. This retains:
- single-publication behavior under concurrent reads;
- memoization of successful values and source failures;
- retry behavior for context cancellation and resource-budget failures;
- cyclic-thunk detection when nested evaluation forwards the same context.

## Tests

Runtime tests verify deterministic member enumeration, ownership checks, no eager forcing during section initialization, repeated-read memoization, host-binding exclusion, and nil/unknown section handling.

## Incremental execution boundary

This API provides a stable member-level access point for a future session coordinator. It does not yet mutate an existing section graph or invalidate previously evaluated thunks. Correct edit-time reuse requires rebuilding or versioning the affected section scope; resetting an existing thunk in place would be unsafe because closures may capture that scope.

## Validation

Committed to `main`. GitHub Actions has continued to fail without usable step logs. No claim is made that the Go test suite or race detector passed.
