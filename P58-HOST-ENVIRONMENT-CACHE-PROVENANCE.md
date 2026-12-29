# P58 — Host Environment Provenance and Completed Member Export

Date: 2026-12-05

## Scope

P58 strengthens P57's opt-in scalar reuse path with host lexical-environment provenance and a non-forcing export API.

## Environment fingerprints

Each `Environment` now has:

- a process-local identity assigned when created;
- a mutation revision incremented by successful `Define`, `DefineThunk`, `DefineThunks`, `Declare`, `Initialize`, and `InitializeThunk` operations;
- a `Fingerprint()` value incorporating the identity and revision of every lexical parent scope.

Environment snapshots preserve the identity and revision of their source scopes. A cache produced from one environment lineage is therefore rejected when the caller changes a host binding or supplies a different environment object, even if the binding names happen to be the same.

`MemberValueCache.BindEnvironment` binds manually populated caches. `MatchesEnvironment` allows callers to inspect compatibility. An unbound cache is never consumed by a Session.

## Session export

`EvaluationSession.ExportCompletedMemberValues()` creates a detached cache containing:

- scalar values already seeded into the Session;
- scalar section-member thunk results that have completed successfully.

It does not force pending members. Failed, pending, evaluating, and non-scalar results are excluded. The exported cache is bound to the Session's captured environment fingerprint, not to whatever state the caller's mutable Environment may have later reached.

`Thunk.CompletedValue()` is a non-forcing inspection method used by this export path. It returns a defensive scalar copy only for successfully evaluated thunks.

## End-to-end incremental workflow

The preferred entry point now performs graph construction, diff classification, cache export, invalidation filtering, environment compatibility checking, and next-session construction:

```go
oldSession, _ := runtime.NewEvaluationSession(
    evaluator, oldProgram, hostEnvironment, oldRevision,
)
oldResult, _ := oldSession.Evaluate()

// Force only members the host actually needs.
_, _, _ = oldResult.FieldWithContext("A", runtime.NewEvaluationContext())

nextSession, diff, err := runtime.NewIncrementalEvaluationSession(
    oldSession, newProgram, hostEnvironment, nextRevision,
)
```

The returned diff is available to tooling. Only completed eligible values outside the semantic invalidation closure are seeded into the new Section scopes. Other members retain normal lazy evaluation. A changed host environment causes the exported cache to be rejected automatically.

## Important boundary

The fingerprint detects changes made through the Environment API and different Environment lineages. It cannot detect mutation inside a host Callable object, a referenced external data source, filesystem/database state, network responses, clock/random inputs, or other side effects. Such values must not be cached unless the host guarantees they are stable or supplies an additional invalidation policy.

Builtin implementations installed as environment values are covered only to the extent that their binding is replaced or the Environment revision changes. This is not a general purity or effect system.

The environment identity is process-local and is not a persistent cache key. Do not serialize this cache for reuse across processes.

## Tests

Tests cover environment mutation fingerprints, cache rejection after host binding changes, rejection of unbound caches, completed-only non-forcing export, graph-diff filtering, end-to-end reuse/recomputation, and nil-environment provenance.

## Next step

P59 should model host/effect dependencies explicitly (including versioned builtin registries and external data-source identities), then allow callers to supply a stable execution-context fingerprint. Until then, the conservative environment lineage check is necessary but not sufficient for arbitrary effectful host values.
