# P7-800 — Variance-aware generic bound collection

## Evidence direction

The generic function signature's declared parameters are treated as argument-inference positions: an actual argument contributes a lower bound to a generic variable. Within a nested callback type, parameter domains reverse polarity and contribute upper bounds. Callback results preserve the enclosing polarity.

For example, when `T` is inferred from a `list<T>` argument and also appears as the parameter type of a nested callback, the list argument contributes `number <: T`, while the callback parameter contributes `T <: CallbackParameterType`. The solver validates both constraints instead of allowing callback-local annotations to invent a type for `T`.

## Structural traversal

The collector propagates polarity through nullable and list item types, table row types, record fields, and nested function types. Variable-to-variable evidence is represented as a subtype relation. Nested function parameter domains reverse polarity; nested function results retain it.

## Transactional integration

The collector runs against the original signature pair and contributes constraints to the same detached solver used for candidate substitutions. The existing structural unifier still owns structural compatibility and shape checks. The solver runs before the candidate map is committed, preserving rollback on conflicts.

## Regression coverage

- A concrete lower bound from an ordinary argument conflicts with an incompatible upper bound from a callback parameter and must fail atomically.
- A compatible permissive upper bound allows the inferred lower-bound type to survive.

## Verification

Source, tests, and documentation are committed. Exact-HEAD formatting, semantic/full tests, race detector, vet, and CI are pending.


## P7-801 — Structural diagnostic paths

The constraint set now offers `AddLowerBoundAt` and `AddUpperBoundAt` in addition to the original APIs. Each records a structural origin such as `parameter.values.item` or `parameter.mapper.callback.item`. When lower and upper bounds conflict, the solver includes both origins in its error message. Existing callers that do not supply a path continue to work and are labelled `unspecified`.

The variance-aware collector constructs paths while traversing list/table items, record fields, callback parameter domains, and return positions. A collector-level regression verifies that a conflicting lower/upper pair reports both paths.

Verification remains pending exact-HEAD CI and local Go execution.


## P7-802 — Typed conflict values

Solver conflicts now return `*GenericConstraintError`, which exposes the variable name, both conflicting type values, their structural paths, and a constraint-category description. The error remains a standard Go `error` and can be inspected with `errors.As`. Tests verify both the structured fields and the human-readable message.


## P7-803 — Detailed unification API

`unifyTypeVariablesDetailed` now returns errors instead of collapsing every failure to `false`. The original `unifyTypeVariables` remains as a compatibility wrapper. Constraint solver errors are returned unchanged so callers can use `errors.As` to inspect `GenericConstraintError`. Structural and constraint-collection failures use `GenericUnificationError`, which includes a stage and supports `Unwrap`. Candidate substitutions are still committed only after all checks succeed.

Regression coverage verifies typed solver-error propagation, rollback of pre-existing bindings, structural failure classification, and deterministic conflict selection (lexicographically first generic variable).


### Structural mismatch paths

Structural unification errors now include the first known mismatch path. The path walker distinguishes root parameters and results, nested callback shape/results, list items, table rows, nullable items, record fields, and optionality. Nested callback parameter domains remain shape-only, consistent with the established rule that lambda-local parameter annotations do not infer generic variables.
# P7-800 — Variance-aware generic bound collection

## Evidence direction

The generic function signature's declared parameters are treated as argument-inference positions: an actual argument contributes a lower bound to a generic variable. Within a nested callback type, parameter domains reverse polarity and contribute upper bounds. Callback results preserve the enclosing polarity.

For example, when `T` is inferred from a `list<T>` argument and also appears as the parameter type of a nested callback, the list argument contributes `number <: T`, while the callback parameter contributes `T <: CallbackParameterType`. The solver validates both constraints instead of allowing callback-local annotations to invent a type for `T`.

## Structural traversal

The collector propagates polarity through nullable and list item types, table row types, record fields, and nested function types. Variable-to-variable evidence is represented as a subtype relation. Nested function parameter domains reverse polarity; nested function results retain it.

## Transactional integration

The collector runs against the original signature pair and contributes constraints to the same detached solver used for candidate substitutions. The existing structural unifier still owns structural compatibility and shape checks. The solver runs before the candidate map is committed, preserving rollback on conflicts.

## Regression coverage

- A concrete lower bound from an ordinary argument conflicts with an incompatible upper bound from a callback parameter and must fail atomically.
- A compatible permissive upper bound allows the inferred lower-bound type to survive.

## Verification

Source, tests, and documentation are committed. Exact-HEAD formatting, semantic/full tests, race detector, vet, and CI are pending.


## P7-801 — Structural diagnostic paths

The constraint set now offers `AddLowerBoundAt` and `AddUpperBoundAt` in addition to the original APIs. Each records a structural origin such as `parameter.values.item` or `parameter.mapper.callback.item`. When lower and upper bounds conflict, the solver includes both origins in its error message. Existing callers that do not supply a path continue to work and are labelled `unspecified`.

The variance-aware collector constructs paths while traversing list/table items, record fields, callback parameter domains, and return positions. A collector-level regression verifies that a conflicting lower/upper pair reports both paths.

Verification remains pending exact-HEAD CI and local Go execution.


## P7-802 — Typed conflict values

Solver conflicts now return `*GenericConstraintError`, which exposes the variable name, both conflicting type values, their structural paths, and a constraint-category description. The error remains a standard Go `error` and can be inspected with `errors.As`. Tests verify both the structured fields and the human-readable message.


## P7-803 — Detailed unification API

`unifyTypeVariablesDetailed` now returns errors instead of collapsing every failure to `false`. The original `unifyTypeVariables` remains as a compatibility wrapper. Constraint solver errors are returned unchanged so callers can use `errors.As` to inspect `GenericConstraintError`. Structural and constraint-collection failures use `GenericUnificationError`, which includes a stage and supports `Unwrap`. Candidate substitutions are still committed only after all checks succeed.

Regression coverage verifies typed solver-error propagation, rollback of pre-existing bindings, structural failure classification, and deterministic conflict selection (lexicographically first generic variable).


### Structural mismatch paths

Structural unification errors now include the first known mismatch path. The path walker distinguishes root parameters and results, nested callback shape/results, list items, table rows, nullable items, record fields, and optionality. Nested callback parameter domains remain shape-only, consistent with the established rule that lambda-local parameter annotations do not infer generic variables.


## P7-804 — Analyzer integration

Ordinary invocation inference now consumes `unifyTypeVariablesDetailed`, and callback inference consumes `unifyCallbackTypeVariablesDetailed`. Both retain the bool compatibility wrappers for existing internal callers. The analyzer adds the first structural mismatch path to argument diagnostics; typed constraint conflicts can expose the generic variable, conflict category, and both bound origins. Callback inference remains result-covariant and does not infer from callback parameter domains. Regression tests cover callback result/optionality paths, rollback, and a parsed invocation flowing through `InferTypes`.
