# Evaluation session observability

The snippets below are intended for placement inside a caller function. They assume `program`, `environment`, `revision`, `previous`, `editedProgram`, and `nextRevision` are already available. Import `fmt` and `github.com/jilieryuyi/go-m/runtime` where needed.

Evaluation sessions expose read-only inspection APIs. These methods return detached snapshots or point-in-time counters and do not force pending member computations.

## Observe before forcing members

```go
session, err := runtime.NewEvaluationSession(nil, program, environment, revision)
if err != nil {
    return err
}

// These calls do not evaluate the program or force a member.
topLevel := session.EvaluationStatus()
membersBefore := session.MemberStatuses()
statsBefore := session.Stats()

record, err := session.Evaluate()
if err != nil {
    return err
}

// For a section program, Evaluate initializes the top-level record. A field
// remains lazy until it is read.
value, found, err := record.FieldWithContext("Result", runtime.NewEvaluationContext())
if err != nil {
    return err
}
if !found {
    return fmt.Errorf("Result was not found")
}

membersAfter := session.MemberStatuses()
statsAfter := session.Stats()
_ = topLevel
_ = membersBefore
_ = statsBefore
_ = value
_ = membersAfter
_ = statsAfter
```

Interpretation:
- `EvaluationStatus` describes the top-level result thunk.
- `MemberStatuses` reports section members in dependency-first SCC order. Reused values appear completed with `Reused: true`; a member whose thunk has not yet been allocated remains pending.
- `Stats` reports aggregate counts without forcing any member.
- A top-level record can be successfully initialized while many of its fields remain pending.

## Inspect the execution schedule without forcing members

```go
plan := session.PlanSnapshot()
for _, component := range plan.Components {
    // Keep every SCC together as one scheduling unit.
    for _, member := range component.Members {
        fmt.Printf("%s: state=%v reused=%v dependencies=%v\\n",
            member.Identity, member.State, member.Reused, member.Dependencies)
    }
}
```

`PlanSnapshot` combines the dependency-first SCC order, each member's direct
inputs, and its current lazy lifecycle state in one detached value. It does not
evaluate members, allocate thunks, or wait for active evaluation. Components
must be scheduled in the returned order; members within one component are
mutually reachable and should be handled as a group.

## Validate an incremental execution plan

Both `EvaluateIncrementalStep` and `ExecuteIncrementalPlan` validate the
plan before forcing the session or dispatching workers. Validation checks:

- The plan revision matches the target session, including empty plans.
- Step indexes match their positions and every step contains members.
- A member appears in at most one step; unaffected members are unique and
  cannot also be scheduled.
- Every dependency is either in a scheduled step or explicitly listed as
  unaffected.
- Cross-step dependencies point backward in dependency-first order; edges
  inside one SCC are permitted.

This prevents malformed plans from silently deadlocking the tracker or
executing against the wrong session revision. The session-aware validator also
requires the exact dependency-graph snapshot version, checks each scheduled
step against one complete SCC, and compares declared dependency lists with
the graph. Use `ValidateIncrementalExecutionPlan` for standalone structural
checks and `ValidateIncrementalExecutionPlanForSession` before execution.

## Execute an incremental plan with bounded parallelism

```go
report, err := current.ExecuteIncrementalPlan(
    ctx, work, 4, // at most four independent SCCs at once
)
if err != nil {
    // report retains completed results and final failed/blocked states.
    return fmt.Errorf("incremental execution: %w", err)
}
_ = report
```

The executor gives each worker its own `EvaluationContext`; contexts track a
single active thunk chain and must not be shared between independent workers.
A failed SCC blocks its transitive dependents, but unrelated ready SCCs keep
running. The returned report contains partial member results, final step
states, and completed/failed/blocked counts. Cancellation prevents new work
from being claimed and is propagated to active thunk evaluation. A fresh
tracker is created on a retry; transient cancellation/resource failures leave
the underlying thunks retryable.

## Evaluate a planned SCC through existing member thunks

```go
results, err := current.EvaluateIncrementalStep(
    work, stepIndex, runtime.NewEvaluationContext(),
)
if err != nil {
    _ = tracker.Fail(stepIndex, err)
    return err
}
if err := tracker.Complete(stepIndex); err != nil {
    return err
}
```

The session initializes its section scopes once, then forces the selected
members through the same memoizing thunks used by ordinary M evaluation.
Successful reusable scalar results are published to the session cache;
composite values remain owned by their thunks. The method validates the plan's revision, graph snapshot version, SCC membership,
and dependency lists; it does not claim tracker state on the caller's behalf.
Cyclic SCCs remain indivisible, but recursive thunk cycles still report the
runtime's existing cycle error rather than receiving invented fixed-point
semantics.

## Coordinate incremental SCC work

```go
tracker := runtime.NewIncrementalExecutionTracker(work)
for _, index := range tracker.Ready() {
    if err := tracker.Start(index); err != nil {
        return err
    }
    // Evaluate this SCC with the runtime execution adapter.
    // Publish success/failure through Complete or Fail.
    if err := evaluateStep(index); err != nil {
        _ = tracker.Fail(index, err)
        return err
    }
    if err := tracker.Complete(index); err != nil {
        return err
    }
}
```

The tracker gates each step on completion of all changed prerequisite SCCs.
Independent ready steps may be claimed by separate workers. A failed step
blocks all transitive dependents; independent branches remain runnable.
The tracker coordinates state only and intentionally does not evaluate AST
members or write session caches.

## Build a runtime incremental execution schedule

```go
work := next.IncrementalExecutionPlanFrom(previous)
for _, step := range work.Steps {
    // Each step is one SCC; do not split a cyclic component.
    for _, member := range step.Members {
        fmt.Printf("recompute: %s (reused=%v)\\n",
            member.Identity, member.Reused)
    }
}
for _, identity := range work.Unaffected {
    fmt.Printf("retain if cache-compatible: %s\\n", identity)
}
```

The returned steps are ordered dependency-first and use declarations from the
current session. An affected SCC is included in full, even if only one member
was an original edit seed. Removed identities are diagnostics, not runnable
tasks. This API describes work; it does not itself evaluate expressions or
dispatch concurrent tasks. Cache compatibility remains governed by the
incremental session's environment and value-retention checks.

## Compare two execution plans

```go
previousPlan := previous.PlanSnapshot()
next, _, err := runtime.NewIncrementalEvaluationSession(
    previous, editedProgram, environment, nextRevision,
)
if err != nil {
    return err
}
planDiff := runtime.CompareEvaluationPlanSnapshots(previousPlan, next.PlanSnapshot())
for _, identity := range planDiff.Added {
    fmt.Printf("added: %s\\n", identity)
}
for _, change := range planDiff.Changed {
    fmt.Printf("dependencies changed: %s\\n", change.Identity)
}
for _, identity := range planDiff.Removed {
    fmt.Printf("removed: %s\\n", identity)
}
```

The comparison is structural: it reports declaration additions/removals and
changes to direct dependencies. Lifecycle-only changes such as Pending to
Completed are intentionally excluded. Added and changed members are grouped
by the current plan's SCCs; removed members are reported separately.

## Inspect incremental cache inheritance

```go
next, diff, report, err := runtime.NewIncrementalEvaluationSessionWithReport(
    previous, editedProgram, environment, nextRevision,
)
if err != nil {
    return err
}

inheritance := next.CacheInheritanceStats()
sessionStats := next.Stats()
if err := report.Validate(); err != nil {
    return fmt.Errorf("inconsistent cache inheritance report: %w", err)
}

// report contains candidate-level detail; inheritance contains aggregate
// direct-parent/ancestor contributions and rejection categories.
_ = diff
_ = report
_ = inheritance
_ = sessionStats
```

The report distinguishes structural eligibility from final acceptance. Call `report.Validate()` before relying on candidate/aggregate counters when reports are persisted, transported, or assembled by another subsystem; incremental session construction already validates its own report before publication:
- A candidate's `Retained` count is structurally eligible before environment validation.
- A candidate's `EnvironmentRejected` count is eligible but not merged because its captured host-environment fingerprint differs.
- A candidate's `Merged` count is the number of values that actually entered the destination cache after newer candidates took priority.
- Aggregate `MergedValues` equals direct-parent plus ancestor contributions.
- Candidate-level eligible/rejection counts may count the same logical identity more than once when it appears in multiple ancestor snapshots.

## Snapshot-returning APIs

The following APIs do not evaluate members:
- `MemberStatuses`
- `Stats`
- `CacheInheritanceStats`
- `CacheHistory`
- `MemberDependencies`
- `MemberDependents`
- `DependencyComponents`
- `AffectedDependencyComponents`

Returned slices are detached and may be modified by the caller. AST references are not deep-cloned; session-owned AST and dependency graph state remains immutable.

## Operational guidance

- Use `MemberStatuses` when a UI needs per-member progress without accidentally triggering work.
- Use `CacheInheritanceStats` and the candidate report when diagnosing reuse decisions.
- Use `Stats` for lightweight aggregate telemetry.
- Do not infer that a member was evaluated merely because the top-level session thunk completed.
- Do not treat estimated cache payload bytes as Go heap measurements.

## Validate a direct cache projection report

When a component calls the lower-level cache projection API directly, it can validate the returned report before using the retained cache or persisting diagnostics:

```go
retained, report := cache.RetainUnchangedWithReport(diff, previousGraph, currentGraph)
if err := report.Validate(); err != nil {
    return fmt.Errorf("invalid cache projection report: %w", err)
}
_ = retained
```

The direct projection report has no ancestor candidate list. Its retained, invalidated, missing-current, ambiguous, and missing-previous categories must account for every source cache entry. Session-level reports use candidate details and aggregate actual merges across the direct parent and retained ancestors.


## Differential testing for generated dependency graphs

The runtime test suite includes seeded DAG generation for incremental/full
evaluation comparisons. The generated programs contain dependency chains,
multi-input joins, and independent literal-only branches. Each seed is
evaluated as an original program and as an edited program; the incremental
execution plan is then compared member-by-member with a fresh full evaluation.
The same generated edit is exercised with serial, parallel, and oversubscribed
worker counts. Seeds are fixed so a failure is reproducible from its subtest
name. These tests establish deterministic DAG coverage, not a proof of
correctness for arbitrary programs, side effects, or cyclic fixed-point
semantics.


The graph fuzz campaign also executes each non-initial revision's generated
SCC plan before comparing values. Worker count is derived from the fuzz input
and bounded to one through four. This exercises plan validation, cache reuse,
dependency scheduling, and executor/report accounting under fuzz-generated
edit sequences, rather than testing only lazy full-session evaluation.
