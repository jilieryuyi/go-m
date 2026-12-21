# Join statistics key-vector validation

The Join optimizer encodes ordered composite key vectors with the reserved unit-separator byte (U+001F). Predicate normalization rejects that byte inside an individual component so scalar and composite identities cannot collide.

Statistics collection and statistics classification are separate public entry points. They must enforce the same invariant independently: otherwise a caller could collect or classify ambiguous metadata without passing through predicate normalization.

The collector now rejects a column component containing the reserved separator before scanning the table. The coverage classifier reports such a vector as unavailable rather than consulting a potentially colliding statistics-map entry.

Regression coverage verifies both boundaries, including a real table column whose name contains the separator. This keeps the encoding invariant consistent from collection through planning.
