# P9 — Recursive generic evidence merging

## Change

Generic lower-bound evidence is not merged with the same algebra as an ordinary
common-supertype query. In generic inference, an unknown annotation contributes
no evidence, and the bottom type `never` contributes no inhabitant. Both are
therefore neutral when combined with concrete evidence, including when nested
inside list items, table rows, record fields, or callback results.

The generic evidence merger now applies those rules recursively rather than
calling `MergeTypes` once at the root. This avoids widening useful nested
evidence such as `list<number>` to `list<any>` merely because another
argument supplied `list<unknown>`. It also normalizes a nullable node with a
missing payload as unknown evidence before merging.

Nullable and null evidence still widens concrete evidence to its nullable
form. Concrete structural conflicts remain errors; explicit `any` remains
permissive.

## Regression coverage

- Unknown and never evidence nested in lists, records, tables, and callback
  results.
- Nullable evidence combined with non-nullable and null evidence.
- Nil nullable payloads at the root and inside a list.
- Rejection of nested concrete list conflicts.

## Validation

The changes are committed to `main`. GitHub Actions currently reports the
workflow job as failed before any step starts: the job has an empty step list
and no runner name. This is an infrastructure-level signal, not evidence that
the Go tests passed or failed. Re-run the complete workflow once a runner can
be allocated; until then, this change must be treated as not yet CI-verified.

## Next work

1. Run `gofmt`, `go test ./...`, and `go vet ./...` on the exact commit.
2. Add solver-level tests proving nested neutral evidence survives subtype
   relation propagation and still satisfies upper bounds.
3. Continue integrating inferred generic substitutions with full expression
   analysis and runtime-facing diagnostics.
