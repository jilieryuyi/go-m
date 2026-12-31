# Semantic Conformance Matrix

This document tracks static analysis separately from parsing and evaluation. Diagnostics are intentionally limited to rules that can be established from the current AST and section-document context.

| Area | Current behavior | Coverage | Status |
|---|---|---|---|
| Section declaration uniqueness | Duplicate section names are diagnosed | Duplicate declaration fixture | Initial |
| Section member uniqueness | Duplicate member names within one section are diagnosed | Duplicate declaration fixture | Initial |
| Explicit section access | Resolves Section!Member, including forward references | Known, unknown section/member, nested expression fixtures | Initial |
| Shared member ambiguity | Multiple shared definitions are diagnosed only when an unqualified reference is used without a local shadow | Ambiguous use, unused duplicate, local shadow fixtures | Initial |
| Lexical shadowing | let bindings and function parameters suppress shared-name ambiguity diagnostics | Let/function parameter fixtures | Initial |
| Ordinary identifier binding | No general binding records or unresolved-name diagnostics | — | Not implemented |
| Intrinsic/predefined identifiers | No complete registry or redefinition validation | — | Not implemented |
| Type checking | No static type inference or conformance checking | — | Not implemented |
| Dependency cycles | No section-member dependency graph or cycle diagnostics | — | Not implemented |

## Specification constraints

- M section and member identifiers are case-sensitive.
- A section name must be unique in the global environment.
- Member names must be unique within their containing section.
- Multiple shared members with the same name are permitted as declarations; accessing that ambiguous shared name raises an error.
- A section-local member takes precedence over an unqualified shared member of the same name.
- let bindings and function parameters establish lexical names that shadow shared members.
- Explicit Section!Member access is distinct from shared visibility and can refer to a non-shared member in another section.

## Current limitations

- The current shared-name check is a targeted ambiguity pass, not a complete M identifier resolver.
- It does not yet produce binding objects, resolve a unique shared member to its declaration, or validate names against the full intrinsic/predefined identifier set.
- The visitor handles expression references and lexical shadowing needed by this check; it is not yet a reusable, fully specified scope graph.
- Runtime behavior, lazy member evaluation, error caching, and dependency-cycle handling remain evaluator/runtime work.

## References

- [Microsoft M language sections specification](https://learn.microsoft.com/powerquery-m/m-spec-sections)
- [Microsoft M language consolidated grammar](https://learn.microsoft.com/powerquery-m/m-spec-consolidated-grammar)


## Identifier binding implementation (initial)

- Scope model: global, section, let, function, and each scopes are represented explicitly.
- Binding result: references map to symbol records by AST node identity, preserving declaration provenance.
- Lookup precedence: lexical child scope, current section members, unique shared members, then caller-registered builtin names.
- Duplicate shared names remain unresolved globally and produce an ambiguity diagnostic only when referenced without a lexical or section-local shadow.
- let bindings are all installed before initializer traversal, allowing mutual and self references.
- Function parameters shadow section/shared names. The implicit each scope defines `_`.
- Explicit Section!Member references bind directly to the named declaration and can access non-shared members.
- Builtins are injected by the caller. The package does not claim a complete M intrinsic registry.
- Remaining: complete name inventory and unresolved-name policy; symbol binding for every context-sensitive type/attribute production; dependency graph and cycle analysis; validation against the full normative scope rules.


## Section-member dependency graph (initial)

- Dependency nodes correspond to section-member declarations.
- Directed edges are created from resolved unqualified references and explicit Section!Member references.
- References nested in let initializers, function bodies, branches, records, lists, try/catch and expression-backed types are traversed.
- Strongly connected components identify mutually dependent groups; single-node components are cyclic only when they contain a self-edge.
- A cycle is not emitted as a semantic error. The graph records possible demand relationships; runtime evaluation must determine whether a particular execution actually forces a cycle.
- Remaining: dependency edge source-span provenance, deterministic public iteration, more conformance fixtures, and integration with runtime lazy evaluation.


## Diagnostic and dependency provenance extensions (initial)

- Semantic diagnostics expose stable codes MSEM001–MSEM005 and severity metadata without changing existing message text or source spans.
- Dependency nodes expose both deduplicated target members (`Dependencies`) and occurrence-level reference edges (`Edges`).
- Each edge retains the source AST node, target member declaration and whether the reference was explicit Section!Member access.
- Repeated references to the same target are represented as separate occurrence edges but one deduplicated graph dependency.
- These additions improve explainability; they do not change M lazy evaluation semantics or turn dependency cycles into static errors.


## Unified semantic declaration model (initial)

- `BuildSemanticModel` builds forward-reference-safe indexes for Section names, per-Section Member names and Shared Member declarations.
- `Analyze` reports static findings through the model; `Resolve` exposes and reuses that same model for scope and symbol construction.
- Indexes retain the first declaration for a duplicate name; duplicate declarations remain in the AST and are reported separately.
- The model is an initial shared declaration index, not yet a complete semantic IR or type-checking representation.


## Node-level binding provenance and model-based dependency construction

- `Resolution.NodeBindings` maps AST node identity to a binding record containing the selected symbol, binding role and lexical scope.
- Covered nodes include identifier references, explicit section access, let declaration nodes, function parameter declaration nodes and each scopes. The legacy identifier map remains available.
- `BuildDependencyGraphFromModel` uses `SemanticModel.Program` as the declaration source and resolution bindings as reference provenance; the older program-based entry point delegates to it.
- This remains an initial resolver: unresolved names, complete intrinsic-name inventory, duplicate declaration policy at every reference site, and static type checking are not yet complete.

## Structured semantic diagnostics

- Related locations are optional and ordered: duplicate declarations refer to the first declaration; unknown-member references refer to the target section declaration; ambiguous shared references refer to every indexed shared declaration.
- `SectionName` and `MemberName` provide machine-readable context without requiring clients to parse message text.
- `Resolution.AllDiagnostics()` is the combined reporting API. It preserves first-seen order and deduplicates by diagnostic code and primary source range. The separate model and resolver diagnostic collections remain accessible.


## Deterministic declarations and builtin registry

- `SemanticModel` exposes sections, members and shared declarations in source order. Ordered member traversal retains duplicate declarations; lookup indexes retain the first declaration for recovery. Ordered accessors return defensive slice copies.
- `BuiltinRegistry` is an immutable, caller-supplied, versioned inventory. It validates names and duplicate entries and preserves registration order.
- `ResolveWithRegistry` attaches descriptor and registry-version metadata to builtin symbols. The legacy string-based `Resolve` entry point remains available.
- Builtins are not allowed to mask a name that has any shared declaration; ambiguous shared names continue to produce ambiguity diagnostics.
- No built-in registry is presented as the complete official M standard library. A normative inventory remains future work.


## Normalized types (initial P3-11)

- Semantic types currently represent unknown, any, null, primitive, nullable, list, record, function and table forms.
- `TypeFromAST` converts primitive and structural AST types. Expression-backed type forms remain unknown; no expression inference is claimed.
- `IsAssignable(source, target)` is directional. It handles primitive identity, any/unknown, nullability, structural lists/tables/records and function variance.
- Record compatibility considers required and optional fields and whether the target is open. Function compatibility uses contravariant parameters and covariant return types.
- These rules are an initial implementation surface and must be checked against normative M type compatibility requirements and expanded with official conformance fixtures before being treated as complete language semantics.


## Expression type inference (initial P3-12)

- `InferTypes(program, resolution)` returns expression types keyed by AST node identity and independent type diagnostics.
- Known literals, list/record constructors, let-bound identifiers, if branches, annotated functions and direct calls, common operators, type assertions/tests and selected collection access forms are inferred conservatively.
- Proven mismatches are reported as MSEM006 with source spans. `TypeInference.AllDiagnostics` can combine model/resolver and inference findings without replacing the existing APIs.
- Unknown identifiers, recursive inference cycles, unregistered builtin signatures and unsupported expression forms remain unknown. The pass does not execute M code and must not be described as complete static type checking.


## Named-argument-aware invocation inference (P3-13)

- Function invocation inference now maps named arguments by parameter identifier, independent of call-site order.
- Positional arguments fill the next parameter not already supplied by a named argument.
- This is a type-inference correction only. Duplicate/unknown named-argument diagnostics and complete invocation arity validation remain separate parser/semantic conformance work.


## P3-14 — Function invocation parameter presence

- Required-parameter validation is based on the resolved parameter slots populated by positional and named arguments, not raw argument count.
- A named optional argument does not satisfy an omitted required parameter.
- Optional parameters may be omitted without an arity diagnostic.
- Excess positional arguments are reported independently of missing required parameters.
- Current scope remains conservative: unknown and duplicate named arguments are not yet fully diagnosed by this inference pass.


## P3-15 — Invocation argument binding diagnostics

- Function invocation inference reports MSEM007 for unknown named arguments and duplicate parameter assignment.
- Duplicate assignment detection includes a positional argument followed by a named argument targeting the same parameter.
- Invalid named arguments are excluded from parameter type checks and do not satisfy required parameter slots.
- This remains a conservative static check over known function signatures; calls to unknown or builtin signatures cannot be validated without a registered function type.


## P3-16 — Function signature validation

- Duplicate formal parameter identifiers are diagnosed with MSEM008 at the repeated declaration.
- Signature construction continues conservatively to allow downstream analysis and error recovery.
- Other signature rules, including full normative parameter/type constraints, remain under conformance development.

## P3-17 — Public structural type merge contract

- `semantic.MergeTypes(left, right)` is the public conservative common-supertype operation used by schema inference and table-column reconciliation. It remains separate from directional `IsAssignable` checks.
- Added a cross-family regression matrix covering primitive, nullable, null, any/unknown, record, list, table and function types. For every ordered pair, the merged type must accept both inputs under `IsAssignable`.
- Added an explicit open/closed record case to ensure the merged schema remains open when either input permits additional fields, while fields absent from one input remain optional.
- Test commit: `03cb05159b15cadd36d645aa70159b1c136c3073`.
- Validation: exact-HEAD GitHub Actions run is queued. Earlier recent runs failed before runner allocation (`runner_id=0`, no steps); these are not treated as Go test failures or passes. Do not mark this contract validated until the current run completes with an assigned runner and visible test steps.


## P39 — Recursive type fingerprint back-reference identity

- Structural fingerprints now assign deterministic traversal IDs to pointer-backed type nodes and encode the exact target ID for recursive back-edges.
- Independently allocated equivalent recursive graphs remain canonical; record field order remains normalized.
- Different cycle-closing targets no longer collapse to the same generic cycle marker.
- Shared but inactive subgraphs are still expanded structurally, so allocation sharing alone does not affect semantic identity.
- This does not expand the generic constraint store's accepted domain: cyclic lower/upper bounds remain rejected until recursive propagation and solving have a complete coinductive contract.
- Regression: `TestTypeFingerprintDistinguishesRecursiveBackReferenceTargets`.
- Implementation and test are committed; exact-HEAD validation remains pending.


## P40 — Subtype-cycle propagation invariants

- Added cycle-specific regression coverage for lower-bound propagation (Sub -> Super) and upper-bound propagation (Super -> Sub) across a three-variable strongly connected relation graph.
- Added a mixed lower/upper conflict case verifying original source provenance, finite shortest propagation routes, and deterministic conflict selection.
- Added relation-insertion-order equivalence coverage for cyclic solves and diagnostics.
- Concrete cyclic bound graphs remain rejected; this milestone does not claim coinductive generic-bound solving.
- Tests and design documentation are committed; exact-HEAD execution remains pending.


## P41 — SCC decomposition reference verification

- Added deterministic randomized SCC tests checked against an independent transitive-closure reachability oracle.
- Verified condensation-DAG edges, duplicate-edge elimination, topological ordering, and insertion-order stability.
- The solver continues to use its existing provenance-aware arc worklist; SCC-based scheduling is not yet enabled.
- Exact-HEAD Go test execution remains pending due to GitHub Actions runner-allocation failures.


## P42 — SCC-topological propagation scheduling

Propagation direction follows subtype polarity: lower evidence moves from subtype to supertype, while upper evidence moves from supertype to subtype. The solver orders SCC regions accordingly, but does not assume that an SCC can be solved in one pass; the existing worklist still computes its internal fixed point.


## P43 — SCC graph construction

SCC decomposition deduplicates forward and reverse adjacency through per-vertex membership sets, then sorts adjacency lists before traversal. The optimization changes graph-construction complexity characteristics without changing component membership or public ordering.


## P44 — Relation graph cache contract

The SCC condensation graph is derived exclusively from subtype relations and is cached against a relation version. Adding bound evidence does not alter graph topology. New relations invalidate the snapshot. Public graph results are detached copies; callers cannot mutate the internal cache through returned slices. The constraint set remains externally synchronized mutable state, not a concurrent-mutation-safe object.


## P45 — Constraint propagation scheduling

Propagation arcs are processed by a deterministic priority worklist ranked by bound direction and SCC condensation order. Lower-bound propagation follows the DAG forward; upper-bound propagation follows it backward. Cyclic components still use repeated local edge propagation until no bound or provenance improvement remains. Scheduling order must not alter inferred substitutions, conflict selection guarantees, or diagnostic provenance.


## P46 — SCC differential coverage

The semantic solver has reference tests for generated cyclic graphs and now includes a multi-component diamond-shaped condensation graph. The reference checks lower/upper reachability, deterministic conflict selection, propagation routes, and provenance. This is test coverage, not a claim that the solver already executes SCCs as independent local fixed-point regions.


## P47 — SCC-local propagation semantics

Constraint propagation is now scheduled by SCC condensation order. Lower evidence moves forward through the DAG and upper evidence moves backward. Each component consumes finalized incoming cross-component evidence, then iterates its internal relations to a local fixed point before downstream components are processed. This is an implementation strategy only: inferred types, conflict selection, source provenance, and route diagnostics must remain equivalent to the independent full-scan reference behavior.


P47 implementation detail: incoming cross-component arcs and internal SCC arcs are indexed by component, so the component traversal does not rescan the full relation set for each SCC.


P48 adds generated condensation-DAG differential coverage with fixed SCC boundaries and randomized forward-only inter-component edges. The reference solver independently computes lower and upper reachability and shortest lexical paths; both normal and reversed relation insertion orders are checked.
