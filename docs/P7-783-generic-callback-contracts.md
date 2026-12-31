# P7-783 — Generic invocation isolation and callback contracts

## Per-invocation generic state

Each invocation creates its own substitution map. A regression now checks two calls to the same generic Transform signature in one let expression: one call infers `list<number>`, while the other infers `list<text>`. No type variable binding is shared across calls.

## Callback contracts

A Select-style generic signature constrains its callback return to `logical`, while preserving the original element variable in the returned list. The callback checker treats lambda parameter identifiers as local names and validates the callback positionally. Parameter types, optionality, and return compatibility are still enforced.

This is deliberately distinct from general M function-value assignment, where parameter names can matter for named invocation. The relaxed rule applies only when a function value is supplied as a host-invoked callback argument.

## Verification

Regression tests have been added. GitHub Actions still reports failure without exposing usable job steps or logs, and local `gofmt` / `go test ./...` have not been run in this environment.
