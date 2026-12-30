# Table window operations

The runtime exposes three row-window functions in the M `Table` standard-library module.

## Table.FirstN

```powerquery
Table.FirstN(table as table, countOrCondition as any) as table
```

- A non-negative integer returns at most the first N rows.
- A function returns the longest leading prefix for which the predicate is true. The first false result terminates the output and closes the upstream iterator immediately.

## Table.Skip

```powerquery
Table.Skip(table as table, countOrCondition as any) as table
```

- A non-negative integer skips that many rows.
- A function skips the longest leading prefix for which the predicate is true, then returns that row and every subsequent row.

Both functions are lazy and preserve source order. Adjacent numeric windows are fused by the existing window planner.

## Table.LastN

```powerquery
Table.LastN(table as table, count as number) as table
```

Returns at most the final N rows. It is a blocking lazy operator: no source rows are read while constructing the result, but the first read consumes the source. A circular buffer retains no more than N rows, rather than materializing the entire input. Output order is the original source order.

## Current constraints

- Counts must be non-negative integer values representable by the platform's `int`.
- Predicate forms are supported for `Table.FirstN` and `Table.Skip`; `Table.LastN` currently accepts an integer count only.
- These operators preserve the input table schema.


## Retry and resource semantics

`Table.FirstN` and `Table.Skip` retain the current row while a predicate is being evaluated. If evaluation returns a transient error (for example, cancellation), the same row and predicate position are retained for the next read; the source is not advanced and the iterator is not closed. `Table.LastN` likewise retains its bounded ring and source iterator when a transient read error occurs, then resumes scanning on the next read.

Non-transient errors and normal completion close the upstream iterator. Explicit `Close` is idempotent, and close errors are propagated rather than silently discarded.


## Removing rows

`Table.RemoveFirstN(table, countOrCondition)` removes a fixed number of leading rows or, when passed a function, removes the longest leading prefix for which the predicate returns true. It uses the same lazy skip/predicate-boundary implementation as `Table.Skip`.

`Table.RemoveLastN(table, count)` removes the final N rows. It is streaming with a bounded look-behind ring: after retaining N rows, each newly read row releases the oldest retained row. At end of input the remaining N rows are discarded. Memory use is O(N), source order is preserved, and transient source-read errors leave the buffer intact for retry.
