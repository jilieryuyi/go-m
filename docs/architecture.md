# Architecture

## Layering

```text
M Source
  -> Lexer / Tokens
  -> Parser / AST
  -> Semantic analysis (scope, binding, type checks)
  -> Evaluator
       -> Environment / closures
       -> Value and Type system
       -> Lazy evaluation (thunks)
       -> Error propagation
  -> M standard library
  -> Host integration / data connectors
```

## Dependency direction

The language core must not depend on connector implementations. Connectors may depend on public runtime interfaces, but the evaluator and standard library must remain usable without network, filesystem, database, or Office integrations.

## Runtime design constraints

- Values must represent M null, logical, number, text, time-related values, binary, list, record, table, function, type, and error semantics explicitly.
- Environments must implement lexical name binding and closure capture.
- Lazy expressions need a stateful thunk abstraction with memoization and recursive-evaluation detection.
- Record fields and list/table elements must preserve the evaluation behavior required by the M specification.
- Errors must be values/diagnostics with defined propagation and catch behavior, not arbitrary string conventions.
- Table execution should expose typed columns and streaming row iteration; eager in-memory materialization may be an optimization or adapter, not the only execution model.
- Query folding belongs in an optional host/connector optimization layer, not in the language evaluator.

## Frontend

The frontend is split into token, lexer, AST, parser, diagnostics, and semantic packages. Source positions are preserved from the lexer onward to support actionable parser and runtime diagnostics.

## Compatibility

Compatibility claims must be tied to a documented test corpus and named feature coverage. Passing Go compilation is not evidence of M semantic compatibility.
