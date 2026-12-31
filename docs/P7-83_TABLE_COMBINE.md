# P7-83 — Table.Combine

## Scope

Implements the M intrinsic:

```powerquery
Table.Combine(tables, optional columns)
```

The operation concatenates input tables in the order supplied and preserves each table's row order. It returns a lazy table and opens each source iterator only when its rows are requested.

## Schema behavior

When `columns` is omitted, the output schema is the stable first-seen union of input schemas. When a list of column names is supplied, it defines the output columns and their order. A source row that does not contain an output column receives a synthesized null value.

A column is marked optional if any input table lacks it. A compatible type annotation is retained; conflicting type annotations are conservatively widened to `any`.

## Validation

The first argument must be a list of tables. An explicit column list must contain unique, non-empty text names. Invalid table entries and malformed column lists are rejected before any source iterator is opened.

## Execution plan

The plan reports `Combine`, the number of input tables, output column names, and each source plan.

## Coverage and status

Tests cover schema union, row/table ordering, explicit projection order, empty input, lazy repeatability, plan metadata, and invalid inputs. CI must pass on the exact head commit before this increment is considered verified.
