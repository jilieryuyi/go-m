# P54 — Immutable Evaluation Sessions

Date: 2026-12-05

## Purpose

P54 introduces an execution-version boundary for M documents. A session owns a cloned AST and a snapshot of the visible host lexical environment. Caller mutations made after construction cannot silently alter the session's source or binding table.

## API

- `NewEvaluationSession(evaluator, program, environment, revision)` creates the version.
- `Revision()` returns the caller-supplied revision identifier.
- `Evaluate()` evaluates with a fresh evaluation context.
- `EvaluateWithContext(context)` preserves caller cancellation, resource budgets, and active-thunk tracking for eager expression documents. Section documents are initialized lazily; their member thunks use the context supplied when members are later forced.

A nil evaluator selects `NewEvaluator()`. Nil and syntax-damaged programs are rejected before a session is published.

## Result lifecycle

The session owns one memoizing result thunk. Concurrent and repeated calls share result publication. The thunk delegates to the existing evaluator and therefore preserves the runtime's established transient-error retry behavior. The returned M value may itself contain lazy fields; those continue to use the member-level thunks created by normal program evaluation.

## Version isolation

Sessions are immutable after construction. Editing source or host bindings requires creating a new session with a new revision. The old session remains valid for callers that still hold it. This deliberately avoids mutating or resetting existing member thunks whose closures may capture the old lexical scope.

The session snapshots the host binding table, but intentionally retains the identity of already-installed host thunks and host values, consistent with the runtime's existing linked-document snapshot semantics.

## Tests

Coverage includes AST and environment mutation isolation, lazy member behavior, repeated initialization reuse, cancellation and resource-budget failures followed by retry, context forwarding, and invalid program rejection.

## Scope and subsequent implementation

P54 established version isolation and whole-program result reuse. The next step described at the time was subsequently implemented: later runtime milestones added semantic member identity/dependency comparison, transitive invalidation, immutable scalar cache inheritance, environment fingerprint checks, bounded ancestor history, cache-inheritance reports, and incremental/full-evaluation differential tests. The current implementation and its ongoing verification are tracked in `runtime/session.go`, the `runtime/session_*` tests, and `docs/DEVELOPMENT_STATUS.md`.
