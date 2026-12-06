# P57 — Safe Scalar Reuse Across Evaluation Sessions

Date: 2026-12-05

## Purpose

P57 connects semantic graph invalidation to runtime section initialization. An unchanged member can now be initialized from a prior value without constructing and evaluating its expression thunk.

## Runtime API

```go
cache := runtime.NewMemberValueCache()
_ = cache.Store(semantic.MemberIdentity{Section: "Main", Member: "A"}, value)

retained := cache.RetainUnchanged(diff, oldGraph, newGraph)
session, err := runtime.NewEvaluationSessionWithMemberCache(
    evaluator, newProgram, environment, nextRevision, retained,
)
```

The regular `NewEvaluationSession` remains unchanged and starts without a reuse cache.

## Reuse boundary

The cache deliberately accepts only scalar values:

- null;
- logical;
- number (copied as an exact rational);
- text.

It rejects lists, records, tables, functions, types, embedded documents, errors, and invalid values. Those representations may retain lazy thunks, closures, nested mutable state, or environment-dependent computations.

Cached scalars are copied on insertion, lookup, snapshot, and session initialization. A new section scope receives an initialized binding instead of a thunk for each accepted cached identity.

## Invalidation

`RetainUnchanged`:

1. Collects added, removed, modified, and dependency-changed identities.
2. Computes the old/new dependency invalidation closure using P56.
3. Retains only values whose identity resolves to exactly one declaration in both graphs.
4. Drops all changed, affected, removed, newly added, and ambiguous identities.

The returned cache is independent from the original cache.

## Critical host-environment contract

The semantic dependency graph describes section-member references; it does not fingerprint host bindings, builtin registry versions, external data sources, or other effects. Therefore callers must only pass a retained cache to a new session when the host environment and builtin/effect context relevant to those cached members are unchanged. If those inputs may have changed, discard the cache. A future revision should attach an explicit host-environment/effect fingerprint to cache provenance before making this automatic.

This is an opt-in reuse mechanism, not a claim that every unchanged expression is pure.

## Tests

Tests cover scalar acceptance, rejection of executable/composite values, actual session seeding, graph-diff filtering, and transitive invalidation when a dependency changes.

## Next step

P58 should make cache provenance enforceable: version host bindings and builtin registries, track effect dependencies, and reject cache transfer when the execution context differs. It should also add session APIs for exporting only completed eligible member values without forcing unrelated lazy members.
