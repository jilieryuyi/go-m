# P10 — Generic evidence through the constraint worklist

## Change

The recursive generic evidence rules are now exercised through the actual
subtype-constraint solver, not only through direct merge helper tests.

Two lower-bound sources are attached to separate variables and propagated
through subtype relations into a shared destination variable. The test covers
the case where one source contributes `list<unknown>` and the other contributes
`list<number>`; the destination must resolve to `list<number>` and satisfy
its declared upper bound. The relation insertion order is reversed in a second
case to ensure the result does not depend on edge declaration order.

A second regression case propagates incompatible nested list evidence into a
shared variable and checks that the solver reports the destination variable,
both source locations, and the nested mismatch path (`item`).

## Validation status

Commit `b3957db6de5645ff93bd2fd627e3ffe259eb90b8` triggered the repository's
GitHub Actions workflow. The run failed before a runner was assigned:
the job reports an empty `steps` array, `runner_id: 0`, and an empty
`runner_name`. No Go test command was started. This is not a test failure,
but it also provides no evidence that the new tests pass.

The workflow includes formatting, `go test ./...`, fuzz campaigns, `go vet`,
and race detection. Those checks remain pending until GitHub assigns a runner
or the project is tested in another Go 1.22 environment.

## Next work

1. Validate this commit with the complete Go test suite once a runner is
   available.
2. Extend solver-level nested-evidence coverage to records, table rows, and
   callback returns.
3. Audit structural evidence merging for order-independent canonical results.
4. Continue integrating generic substitutions with expression-level
   diagnostics and evaluation.
