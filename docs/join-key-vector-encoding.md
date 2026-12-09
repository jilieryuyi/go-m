# Join key-vector encoding constraints

Join planning metadata uses the unit-separator byte (U+001F) to encode a composite key vector in the statistics maps. For example, the vector `[customer, region]` is represented by `customer\x1fregion`.

A component containing that delimiter would make the representation ambiguous: a one-column key could collide with a multi-column vector. The predicate-key normalizer therefore rejects empty components, mismatched composite arity, and any component containing the reserved delimiter.

This is a validation boundary, not a restriction on ordinary Unicode column names. Callers that need arbitrary byte strings as identifiers should normalize them before constructing JoinOrderPredicate metadata.

The regression test covers single-column and composite forms on both sides, valid inputs, mismatched arity, and empty components.
