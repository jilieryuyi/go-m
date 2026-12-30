# P7-795 — Variance-aware generic conflict paths

## Change

`genericConstraintMismatchPathAt` now descends through function return types. It prefixes the nested path with `return`, so a conflict in a callback result such as `record{Value: ...}` is reported as `return.Value`.

Function parameter domains are deliberately excluded from this path. Callback parameters are contravariant and are validated by callback compatibility checks; they must not be mistaken for evidence that constrains a generic callback result.

## Regression coverage

- A nested record mismatch inside a function return reports `return.Value`.
- A mismatch confined to a function parameter domain produces no covariant result-evidence path.

## Verification

The source and regression tests are committed to `main`. Exact-HEAD formatting, package tests, race detector, vet, and CI remain unverified. GitHub Actions has recently failed without usable step logs, so no passing result is claimed.
