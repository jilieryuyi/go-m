# P9-74 — Duplicate identifier diagnostics across parser scopes

## Scope

Extend parser-level duplicate-name validation beyond record and function type declarations. The parser now reports duplicate identifiers in:

- let binding lists;
- function-expression parameter lists;
- record-expression field lists;
- named invocation arguments.

The parser preserves the original AST entries after reporting a duplicate. This keeps source structure available to tooling and diagnostics while ensuring malformed declarations are not silently accepted.

## Name identity

Duplicate detection uses the decoded identifier name. Regular and quoted spellings that decode to the same name therefore collide. Names remain case-sensitive; this increment does not introduce case folding.

## Tests

- One regression case per declaration/argument context.
- Repeated parsing produces identical diagnostic ordering and spans.
- Existing type-level duplicate field/parameter checks remain unchanged.

## Validation

The changes were committed to main. Exact-HEAD Go tests, race, vet, and CI have not been run in this environment; no passing validation claim is made.
