# P9-77 — Declaration and reverse-reference indexes

## Problem

The resolver exposed identifier-to-symbol bindings, but consumers had no direct declaration-to-reference index. Tools such as find-references, rename, and symbol-level incremental invalidation would otherwise need to walk the AST and reconstruct binding relationships. Declaration bindings were also stored separately from reference bindings, making it harder to ask for the canonical symbol associated with a declaration node.

## Implementation

- Added `Resolution.DeclarationSymbols`, mapping declaration AST nodes to canonical `*Symbol` values.
- Added `Resolution.References`, mapping declaration AST nodes to the AST nodes that reference them.
- Centralized declaration and reference registration in `bindDeclaration`, `bindReference`, and `registerDeclaration`.
- Added `SymbolFor` to retrieve a canonical symbol from either a declaration or a bound node.
- Added `ReferencesTo`, returning a defensive copy of the reverse-reference slice.
- Reused shared-member symbols in section scopes, so unqualified shared references and explicit `Section!Member` references share one symbol identity across scopes.
- Preserved the legacy `Bindings` map as a compatibility index for identifier nodes.

## Regression coverage

- Shared declarations are indexed and all bare/explicit reference nodes point to the same symbol.
- Reverse references include both the explicit member identifier and the enclosing section-access expression.
- `ReferencesTo` does not expose the internal slice for mutation.
- Section, let, and parameter declarations are discoverable through `SymbolFor`.

## Validation

Changes are committed to `main`. GitHub Actions runner provisioning has repeatedly failed before job execution (`runner_id=0`, no steps); no passing test, race, or static-analysis result is claimed until a workflow executes on a runner.
