# P7-796 — Nested callback variance regression coverage

## Scope

This phase hardens the variance-aware generic conflict-path behavior introduced in P7-795.

## Regression cases

- Follow covariant returns through multiple nested callback levels and record fields; the expected path is `return.Next.return.Value`.
- Ignore nested callback parameter-domain differences when collecting covariant result-evidence paths.
- Report a function return-presence mismatch at `return`.

## Implementation note

The current recursive implementation already descends through function return positions and deliberately skips parameter domains. This phase adds deeper regression coverage to prevent future changes from accidentally treating contravariant callback inputs as result evidence.

## Verification

Tests are committed but have not been executed against the exact resulting HEAD. Run `gofmt`, `go test ./semantic`, `go test ./...`, `go test -race ./...`, and `go vet ./...` before treating this phase as verified.
