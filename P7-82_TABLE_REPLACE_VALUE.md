# P7-82 — Table.ReplaceValue and Replacer

## Scope

This increment adds the five-argument M intrinsic:

```powerquery
Table.ReplaceValue(table, oldValue, newValue, replacer, columnsToSearch)
```

The operation returns a lazy table. It keeps the input column order and declared column metadata, visits only the requested columns, and preserves row order. Each traversal opens a fresh source iterator. Errors raised by a custom replacer are annotated with the affected column.

## Built-in replacers

- `Replacer.ReplaceValue`: returns `newValue` when the current cell equals `oldValue`; otherwise returns the current cell.
- `Replacer.ReplaceText`: replaces literal occurrences of the old text in the current text cell.

The runtime also accepts a custom three-argument function `(currentValue, oldValue, newValue) => result`.

## Validation

Column names must be non-empty, unique, and present in the input schema. The replacer must be a function. Empty column selections and unsupported argument shapes are rejected before the source iterator is opened.

## Execution plan

The output plan reports `ReplaceValue`, the selected columns, and the source table.

## Validation status

The test suite includes scalar and text replacement, custom replacer callbacks, column isolation, invalid requests, repeatable traversal, and plan metadata. CI status must be checked against the exact commit; documentation of test coverage is not a claim that CI passed.
