# P7-84 — Typed Table.AddColumn

## Scope

- Extend the M intrinsic signature to `Table.AddColumn(table, newColumnName, columnGenerator, optional columnType)`.
- Accept a type value or null for the optional fourth argument; reject other values before opening the source iterator.
- Preserve the existing lazy generator contract and append the new column after existing columns.
- Retain the declared output type in the resulting table schema so row validation can enforce it during consumption.
- Publish AddColumn execution-plan metadata and preserve source linkage.
- Keep the three-argument call fully backward compatible.

## Validation

- M-source tests cover typed and untyped calls, schema metadata, lazy source opening, generated values, invalid type arguments and duplicate-column validation.
- Exact-HEAD GitHub Actions remains the acceptance gate; no local Go execution is claimed.
