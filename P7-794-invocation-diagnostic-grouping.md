# P7-794 — Invocation diagnostic grouping and callback evidence variance

## Changes

- A failed generic unification is now recorded against its argument. The final substituted-contract pass skips that argument, preventing a second, less-specific assignability diagnostic from repeating the same conflict.
- Callback evidence provenance is collected only from covariant callback result positions. Callback parameter domains are contravariant and do not establish generic result evidence.
- Nested callback results continue to contribute evidence through their own result positions, while nested callback parameter positions are excluded.
- Callback conflict provenance uses the same result-only variable set.

## Regression coverage

- The three-argument nested-record conflict asserts exactly one primary generic conflict diagnostic.
- A type-unification helper test verifies that callback parameter variables are excluded, direct result variables are included, and nested callback parameter variables are excluded while nested results are included.

## Verification

Changes are committed to `main`. GitHub Actions has been failing before runner steps/logs are exposed; this work is not reported as locally tested or CI-passing.