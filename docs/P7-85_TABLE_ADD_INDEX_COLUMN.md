# Table.AddIndexColumn

## M signature

```powerquery
Table.AddIndexColumn(
    table as table,
    newColumnName as text,
    optional initialValue as nullable number,
    optional increment as nullable number
) as table
```

The pure-Go standard library exposes `Table.AddIndexColumn` in the `Table` module. The omitted or null `initialValue` defaults to `0`; the omitted or null `increment` defaults to `1`.

## Runtime behavior

- Appends the new numeric column to the table schema.
- Preserves source row order and does not open or consume the source while planning.
- Uses a repeatable lazy iterator; every traversal starts from the configured initial value.
- Supports positive, zero, and negative increments.
- Rejects empty names, duplicate output columns, non-integer arguments, and values outside the signed 64-bit range.
- Detects signed 64-bit overflow when producing a subsequent row rather than wrapping.

Example:

```powerquery
let
    Source = #table({"Name"}, {{"Ada"}, {"Grace"}, {"Linus"}}),
    Indexed = Table.AddIndexColumn(Source, "RowId", 100, 10)
in
    Indexed
```

The implementation deliberately constrains index values to signed 64-bit integers for now. Full M `number` precision/range support is a separate compatibility task.
