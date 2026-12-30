# Invocation Argument Binding Conformance

Last updated: 2026-12-06

## Rule

An M invocation may use positional arguments followed by named arguments. Once a named argument appears, a later positional argument is invalid. Named arguments may appear in any order, provided that each declared parameter is supplied at most once.

The rule is enforced independently at both stages that need it:

- Semantic analysis: `semantic.bindInvocationArguments` maps source arguments to function-type parameters and emits `DiagnosticInvalidInvocation` diagnostics.
- Runtime dispatch: `runtime.bindArgumentPositions` is the shared position binder for eager values and lazy thunks, and is used by native and interpreted closure calls.

Keeping both checks is intentional. Semantic diagnostics provide early feedback, while runtime validation protects direct evaluation and host-constructed invocation paths that may not have passed through semantic analysis.

## Omission and presence

An omitted optional parameter is distinct from an explicitly supplied `null`:

- Eager calls materialize an omitted optional parameter as M `null`.
- Lazy calls preserve omission until the callable frame creates the omitted-optional null thunk.
- Presence metadata records whether the caller supplied the argument; it must not be inferred from the resulting value.

The common runtime binder also rejects duplicate/empty parameter names, unknown named arguments, duplicate parameter assignment, excess positional arguments, missing required parameters, and malformed argument nodes.

## Regression coverage

- `semantic/invocation_argument_binding_regression_test.go`: binding diagnostics, named-argument placement, and positional-after-named rejection.
- `runtime/call_binding_test.go`: shared eager/lazy placement, optional omission and presence, duplicate signatures, and end-to-end rejection for both interpreted closures and native functions.
- `runtime/call_validation_test.go`: lazy validation, memoization, source-error preservation, and optional-argument thunk behavior.

## Validation status

The latest pre-change Actions run (#11823, commit `d5d72e0`) concluded with failures across all five jobs. The connector returned no step summaries or job logs, so that result does not identify a source-level failure. The follow-up commits add regression coverage and correct the semantic fixture's argument ordering. Validation for the new HEAD must be confirmed by a subsequent Actions run; no passing result is claimed here.
