# P7-782 — Generic constraint safety and atomicity

## Atomic substitutions

Generic unification now works against a temporary substitution map. A structural mismatch discards all tentative bindings from that attempt and leaves the caller's prior substitutions unchanged. This prevents a failed record/function match from contaminating later argument inference.

Repeated occurrences of a type variable must agree on a compatible concrete type. An `any` observation widens the inferred variable to `any`; incompatible concrete primitive constraints fail rather than silently widening to `any`.

## Assignment boundaries

An unresolved type variable is not a wildcard. It is assignable only to the same variable. `unknown` retains its existing permissive behavior for incomplete analysis, and `any` remains permissive for ordinary values, but `any` does not satisfy an uninstantiated type-variable target. Generic signatures should be instantiated before normal assignment checks.

## Callback-local names

Generic callback unification compares positional parameter types and optionality, not the local identifier chosen by the lambda author. A host signature may call the callback parameter `item`, while source code can naturally write `(value) => ...`.

## Regression coverage

Tests cover atomic rollback after a late structural mismatch, type-variable assignment boundaries, and callback-local parameter names. Existing nested generic and transform tests remain in place.

## Verification

Changes are committed directly to `main`. GitHub Actions has continued to report failures without usable job steps or logs. Local `gofmt` and `go test ./...` have not been run in this environment; no passing test claim is made.
