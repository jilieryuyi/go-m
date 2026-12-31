# Architecture

## Layering

```text
M Source
  -> Lexer / Tokens
  -> Parser / AST
  -> Semantic analysis (scope, binding, type checks)
  -> Evaluator
       -> Environment / closures
       -> Value and Type system
       -> Lazy evaluation (thunks)
       -> Error propagation
  -> M standard library
  -> Host integration / data connectors
```

## Dependency direction

The language core must not depend on connector implementations. Connectors may depend on public runtime interfaces, but the evaluator and standard library must remain usable without network, filesystem, database, or Office integrations.

## Runtime design constraints

- Values must represent M null, logical, number, text, time-related values, binary, list, record, table, function, type, and error semantics explicitly.
- Environments must implement lexical name binding and closure capture.
- Lazy expressions need a stateful thunk abstraction with memoization and recursive-evaluation detection.
- Record fields and list/table elements must preserve the evaluation behavior required by the M specification.
- Errors must be values/diagnostics with defined propagation and catch behavior, not arbitrary string conventions.
- Table execution should expose typed columns and streaming row iteration; eager in-memory materialization may be an optimization or adapter, not the only execution model.
- Query folding belongs in an optional host/connector optimization layer, not in the language evaluator.

## Frontend

The frontend is split into token, lexer, AST, parser, diagnostics, and semantic packages. Source positions are preserved from the lexer onward to support actionable parser and runtime diagnostics.

## Compatibility

Compatibility claims must be tied to a documented test corpus and named feature coverage. Passing Go compilation is not evidence of M semantic compatibility.


## Table execution observability

A caller that needs measurements for one concrete traversal can use `Table.IterateWithStats()`. It returns the same schema-validating iterator contract as `Table.Iterate()` plus a live `TableExecutionStats` handle. Read `Snapshot()` to obtain a race-safe copy of public-boundary Next calls, rows delivered, errors, close state, close error text, and elapsed time.

These counters describe only the iterator returned to the caller. They do not represent source rows scanned or rows rejected inside filters, windows, joins, or other nested operators. Per-operator metrics must be recorded at those operator boundaries; they must never be inferred from the final row count. Statistics are per traversal and are not shared between repeated executions of the same lazy table.


### Operator-level execution measurements

The per-traversal statistics snapshot includes an `Operators` map for supported runtime iterator nodes. Filter counters distinguish rows entering/leaving, rejected rows, and actual predicate evaluations; Project counts rows entering and leaving the projection; Window counts consumed, skipped, and emitted rows. These values are collected at operator boundaries on the concrete iterator chain, not inferred from the final output count. The map returned by each snapshot is detached from internal state. Operators without instrumentation and opaque host iterators are not assigned fabricated counters. Instrumented operators also report inclusive wall-clock nanoseconds spent in their `Next` calls. Inclusive timings include time spent pulling from child iterators, so timings for nested operators overlap and must not be summed across operator kinds.


### Join and streaming Group measurements

For the streaming hash Join iterator, execution snapshots report build-side rows materialized, probe-side rows pulled, candidate pairs actually compared, successful matches, and unmatched left rows. Unmatched right rows are counted only for join kinds that already maintain right-side match state (right/full outer and right anti); diagnostic collection does not force inner joins to allocate an additional bitmap.

For GroupLocalStreaming, snapshots report input rows consumed, rows assigned to contiguous groups, groups emitted, output rows, and aggregation-function invocations. This is distinct from GroupLazy: the latter defers a blocking whole-input grouping operation until first consumption and must not be described as bounded-memory streaming.


### ExplainAnalyze and plan identity

Every `TablePlanNode` in a plan snapshot receives a deterministic path ID (`n0`, `n0.0`, `n0.1`, ...). The ID is structural and stable for an unchanged plan topology; it is not a global runtime identity. `Table.ExplainAnalyze` combines this plan tree with observed traversal counters and operator-kind totals. Because current counters aggregate by operator kind rather than by individual node, the report explicitly labels the totals as aggregated and never attributes one aggregate to each same-kind node. Per-node attribution is a later instrumentation step.


### Machine-readable diagnostics

`Table.ExplainAnalyzeJSON` serializes a `TableExplainAnalyzeReport` containing a detached static plan and a point-in-time execution-statistics snapshot. It uses only `encoding/json` from the Go standard library. The report preserves the current distinction between structural plan identity and operator-kind aggregate counters; it does not imply per-node execution attribution. `schemaVersion` is currently `1`. Operator `elapsedNanoseconds` values are inclusive wall time and can overlap across nested operators.


### Blocking Group diagnostics

`GroupLazy` now reports the number of materialized output groups/rows and inclusive elapsed time at its iterator boundary. The elapsed value includes the blocking source scan and aggregation work performed during the first `Next`. It does not claim to report exact retained heap bytes or internal source-row counts: those require instrumentation inside the materializing `Table.Group` implementation. `GroupLocalStreaming` continues to report its own source-row and group-row counters.

