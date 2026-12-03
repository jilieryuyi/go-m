# Table Runtime Continuation — 2026-12-03

## Baseline

Continue from the current `main` branch. The project remains pure Go with no external
runtime or parser dependencies. Every semantic or lifecycle correction requires
regression coverage; compatibility claims remain limited to tested behavior.

## P7-144 — Table schema propagation audit

The expansion operators now share eager/lazy semantics through lazy operators plus
materialization adapters. The schema audit must compare semantic M types, legacy
TypeName metadata, Optional, nullability, and field ordering for both populated and
zero-row inputs. Continue with TransformColumns/Rows, Combine, Group, Join, Pivot,
Unpivot, Transpose, and row insertion/replacement. Do not widen APIs without a
demonstrated missing contract.

## P7-145 — Differential table fixtures

Add a reusable fixture format for M source, expected values/errors, declared schema,
row order, resource limits, and provenance. Distinguish specification-derived,
independently reference-verified, and implementation-regression-only fixtures.

## P7-143 lifecycle follow-up — close error composition (implemented)

- `expandTableColumnIterator.Close` previously returned both nested and outer close
  failures in a formatted string where only the outer error was wrapped with `%w`.
  This meant callers could not use `errors.Is` to inspect the nested close failure.
- The close path now wraps each error and combines them with `errors.Join`, preserving
  both causes for programmatic inspection.
- The close method also tolerates a nil outer iterator defensively.
- Added a regression test that forces both nested and outer close failures, verifies
  that `errors.Is` finds both, and verifies that repeated Close calls do not close
  either iterator more than once.
- Existing nested read-plus-close failure coverage remains in place.
- Implementation commit: `50e39e97f54a580d947a8bf0b8eec48c3947596f`.
- Regression test commit: `f1db9d2cb6a2ceb06c9fe2e82f222db9bc431224`.

## Validation

The source and regression test changes are committed to `main`. Exact-HEAD Go tests,
race tests, vet, and GitHub Actions must be checked before marking this batch as
validated. A queued, absent, or stale workflow run is not a pass.

## Next execution

Continue P7-144 by building a table-driven schema contract suite. Start with
`Table.TransformColumns` and `Table.TransformRows`, then trace schema metadata
through relational operators. Prefer shared assertion helpers that compare field
order, semantic type, TypeName, Optional, and nullability. Keep each correction
small enough to tie directly to a regression fixture.
