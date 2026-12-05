# P7-781 — Generic type variable inference

## Generic semantic types

The semantic model now has a dedicated type-variable kind. Hosts can construct generic builtin signatures using named variables such as `T` and `U`; the core does not impose a guessed generic inventory on the M standard library.

For example, a host can describe a transform operation as:

```text
Transform(
  values: list<T>,
  mapper: function(item: T) as U
) as list<U>
```

## Constraint inference

Invocation inference uses two passes:

1. Non-callback arguments are inferred first. Their structural types bind variables such as `T` from `list<T>`.
2. Callback arguments receive the now-substituted expected function type. Their parameter and return types can bind or verify additional variables such as `U`.

The resolved variables are substituted into the invocation result type. Structural unification currently covers nullable, list, table, record, and function shapes. Unresolved variables become `unknown`; they are not silently widened to `any`.

Conflicting repeated constraints are rejected. This first implementation intentionally uses structural equality/assignability rather than a full constraint lattice, overload resolution, or bounded polymorphism.

## Tests

Regression coverage includes generic `Transform` with `each` and ordinary lambda callbacks, inference of a generic output type from the callback return, incompatible callback parameter constraints, nested structural unification, and unresolved-variable substitution.

## Verification

Committed to `main`. GitHub Actions currently reports failure without exposing usable step logs. Local `gofmt` and `go test ./...` have not been run in this environment; no passing test claim is made.
