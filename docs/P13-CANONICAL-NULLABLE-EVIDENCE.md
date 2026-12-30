# P13 — Canonical nullable generic evidence

## Change

Generic evidence normalization now delegates nullable reconstruction to
`NullableType` after recursively normalizing its payload. This is important
because callers can construct semantic `Type` values directly and bypass the
normalizing constructor.

The canonical forms are:

| Raw evidence | Canonical evidence |
| --- | --- |
| nullable<unknown> | unknown |
| nullable<any> | any |
| nullable<never> | null |
| nullable<null> | null |
| nullable<nullable<number>> | number? |

This keeps generic evidence consistent with the semantic type lattice and
prevents redundant nullable wrappers from affecting inference or cache keys.

## Regression coverage

Tests cover both direct evidence and nested list evidence. They assert that
canonicalization happens before evidence merging and that the resulting
inference remains stable.

## Validation

The change and tests are committed. A successful Go test run has not yet been
observed; recent Actions jobs have failed before allocating a runner and before
executing workflow steps.
