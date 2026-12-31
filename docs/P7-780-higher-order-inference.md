# P7-780 — Host-typed higher-order call inference

## Explicit builtin signatures

`BuiltinDescriptor` now accepts an optional semantic function signature. The signature is supplied by the host's versioned builtin registry; the core parser and semantic package do not invent an assumed standard-library inventory. Non-function signatures are rejected. Registry construction, descriptor enumeration, and lookup defensively clone the complete type tree so a caller cannot mutate a registered signature through a retained pointer.

## Contextual `each` inference

When an invocation argument is an `each` expression and its corresponding parameter has a function type, inference supplies the expected callback parameter type to the implicit `_` binding before inferring the callback body. The inferred callback function therefore carries both the contextual input type and the body result type.

This enables a host to describe a concrete higher-order signature such as a transform from `list<number>` plus `function(number) as number` to `list<number>`. The core does not yet provide built-in generic type variables or a complete Microsoft standard-library signature set; hosts can supply concrete signatures appropriate to their runtime/version.

## Tests

Coverage includes contextual typing of `each _ + 1` in a host-registered transform function, the resulting list type, rejection of non-function signatures, and defensive signature copying.

## Verification

Committed to `main`. GitHub Actions currently fails without usable step details or downloadable logs. Local `gofmt` and `go test ./...` have not been run in this environment; no passing test claim is made.

Contextual typing also applies to ordinary unannotated function expressions such as `(value) => value + 1`. Explicit parameter annotations take precedence; only parameters without a known AST type receive the expected callback parameter type. This context is active while inferring the callback body, so references to the parameter use the contextual type.
