# Semantic Conformance Matrix

This document tracks static analysis separately from parsing and evaluation. Diagnostics are intentionally limited to rules that can be established from the current AST and section-document context.

| Area | Current behavior | Coverage | Status |
|---|---|---|---|
| Section declaration uniqueness | Duplicate section names are diagnosed | Duplicate declaration fixture | Initial |
| Section member uniqueness | Duplicate member names within one section are diagnosed | Duplicate declaration fixture | Initial |
| Explicit section access | Resolves Section!Member, including forward references | Known, unknown section/member, nested expression fixtures | Initial |
| Shared member ambiguity | Multiple shared definitions are diagnosed only when an unqualified reference is used without a local shadow | Ambiguous use, unused duplicate, local shadow fixtures | Initial |
| Lexical shadowing | let bindings and function parameters suppress shared-name ambiguity diagnostics | Let/function parameter fixtures | Initial |
| Ordinary identifier binding | No general binding records or unresolved-name diagnostics | — | Not implemented |
| Intrinsic/predefined identifiers | No complete registry or redefinition validation | — | Not implemented |
| Type checking | No static type inference or conformance checking | — | Not implemented |
| Dependency cycles | No section-member dependency graph or cycle diagnostics | — | Not implemented |

## Specification constraints

- M section and member identifiers are case-sensitive.
- A section name must be unique in the global environment.
- Member names must be unique within their containing section.
- Multiple shared members with the same name are permitted as declarations; accessing that ambiguous shared name raises an error.
- A section-local member takes precedence over an unqualified shared member of the same name.
- let bindings and function parameters establish lexical names that shadow shared members.
- Explicit Section!Member access is distinct from shared visibility and can refer to a non-shared member in another section.

## Current limitations

- The current shared-name check is a targeted ambiguity pass, not a complete M identifier resolver.
- It does not yet produce binding objects, resolve a unique shared member to its declaration, or validate names against the full intrinsic/predefined identifier set.
- The visitor handles expression references and lexical shadowing needed by this check; it is not yet a reusable, fully specified scope graph.
- Runtime behavior, lazy member evaluation, error caching, and dependency-cycle handling remain evaluator/runtime work.

## References

- [Microsoft M language sections specification](https://learn.microsoft.com/powerquery-m/m-spec-sections)
- [Microsoft M language consolidated grammar](https://learn.microsoft.com/powerquery-m/m-spec-consolidated-grammar)
