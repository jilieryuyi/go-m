# Initial M standard library

The first standard-library slice is implemented in pure Go and installed as qualified module records. It is deliberately a foundation, not a claim of complete Power Query compatibility.

## Install

```go
environment := runtime.NewEnvironment(nil)
if err := runtime.InstallStandardLibrary(environment); err != nil {
    return err
}
```

M expressions can then call module members such as `Number.Abs(-12)`, `Text.Trim(" value ")`, or `List.Transform({1, 2, 3}, each _ * 2)`.

## Initial inventory

| Module | Functions |
|---|---|
| Number | Abs, Sign, Min, Max, FromText |
| Logical | Not, From, ToText |
| Text | Length, Upper, Lower, Trim, Contains, StartsWith, EndsWith, Combine |
| List | Count, IsEmpty, First, Last, Reverse, Transform, Select, Accumulate |
| Record | Field, HasFields, FieldNames |
| Table | FromRecords, RowCount, ColumnNames, ToRecords, SelectRows, AddColumn, Sort, SelectColumns, RemoveColumns, RenameColumns, Distinct |
| Order | Ascending, Descending |

## Semantics and boundaries

- Numeric values remain exact `big.Rat` values. `Number.FromText` parses exact integer, decimal and fraction forms accepted by Go's rational parser; culture-specific number formats are not implemented.
- `Text.Length` counts Unicode code points (not grapheme clusters). Locale-sensitive casing and culture-aware comparisons are not implemented.
- `Text.Combine` accepts a list of text values and an optional text separator.
- `List.Transform`, `List.Select` and `List.Accumulate` invoke runtime callables through the active evaluation context. This initial implementation materializes the source list and returns an eager result list; streaming/lazy table execution is a later milestone.
- `Record.Field`, `Record.HasFields` and `Record.FieldNames` preserve record declaration order where order is observable.
- Functions reject incompatible value kinds rather than applying implicit conversions.
- This inventory is intentionally small. It does not yet implement the full M standard library, culture/format options, error-record conventions for every function, or the full specification's optional-argument behavior.

## Versioning

The initial module inventory is exposed by `NewStandardLibrary` and `InstallStandardLibrary`. Additions must be accompanied by focused runtime tests and specification-derived compatibility cases. Functions remain ordinary runtime `NativeFunction` values; no external process is needed.

## Table runtime boundary

Tables are first-class runtime values with an ordered column schema and materialized record rows. `NewTable` validates unique column names, rejects unknown row fields, enforces required columns, and fills missing optional columns with null. `Table.SelectRows`, `Table.AddColumn`, `Table.Sort`, `Table.SelectColumns`, `Table.RemoveColumns`, `Table.RenameColumns` and `Table.Distinct` return new table snapshots; the input is not mutated.

`Table.Sort` accepts a list of column names or `{columnName, Order.Ascending|Order.Descending}` pairs, with an optional comparison function. The initial implementation supports multi-key stable ordering and number/text default comparisons.

The current table implementation is finite and eager. Column `TypeName` is descriptive metadata only; full M table type checking, lazy/streaming row sources, joins, grouping, column transformations, and the `#table` literal are not yet implemented. Empty `Table.FromRecords({})` currently yields a zero-column empty table.
