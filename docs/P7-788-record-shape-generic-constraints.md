# P7-788 — Record shape constraints in generic inference

## Problem

Generic unification previously matched required field names and field types but ignored record openness, undeclared fields, and the required/optional distinction. This allowed a closed record contract to accept wider or open shapes, and allowed an optional actual field to satisfy a required generic field.

## Rules

The generic unifier now follows the record-shape rules already used by semantic assignability:

- A closed pattern rejects an open actual record.
- A closed pattern rejects additional actual fields.
- An open pattern accepts additional actual fields.
- A required pattern field cannot be supplied by an optional actual field.
- A missing optional pattern field is accepted.
- A missing required pattern field is rejected.

The same shape validation is used for ordinary generic unification and covariant callback-result inference. Table row types inherit the rules because their row records are unified recursively.

## Regression coverage

- Closed record versus extra fields and open actual records.
- Open record accepting additional fields.
- Required and optional field compatibility.
- Table row openness.
- Nested callback result record openness.

## Verification

The implementation, tests, and documentation are committed to `main`. GitHub Actions has continued to fail before providing executable job steps or logs; no passing test result is claimed.
