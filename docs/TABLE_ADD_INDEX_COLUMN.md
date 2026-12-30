# Table.AddIndexColumn — runtime API

```
indexed, err := source.AddIndexColumn(ctx, "RowID", 0, 1)
```

The operation appends a numeric index column and preserves source row order.
It validates the output name before opening the source iterator, assigns indices
independently for each traversal, and reports signed 64-bit overflow rather than
wrapping. This is currently a Go runtime API; it is not yet registered as the
M standard-library intrinsic `Table.AddIndexColumn`.
