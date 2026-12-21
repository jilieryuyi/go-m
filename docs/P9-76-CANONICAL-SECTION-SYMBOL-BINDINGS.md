# P9-76 — Canonical section symbol bindings

## Problem

Explicit `Section!Member` resolution previously allocated a fresh `Symbol` for each access. The new object referred to the same declaration as the section-scope symbol but did not have the same identity. Downstream consumers comparing symbols by pointer could therefore observe two identities for one declaration. Resolving expressions while constructing scopes also made forward references depend on a fallback declaration scan.

## Implementation

- Construct all section scopes and their first-wins member indexes before resolving any member expression.
- Resolve expressions in a second pass, after the complete section-scope graph is available.
- Bind `Section!Member` through the target section scope's canonical symbol table.
- Reuse the exact symbol pointer for the member identifier binding and section-access node binding.
- Preserve first-wins behavior for duplicate section/member declarations and retain source-ordered AST/model declarations.

## Regression tests

- A forward reference to a later section resolves after all scopes are built.
- The section-access binding, member identifier binding, and target scope entry share the exact same `*Symbol`.
- Existing duplicate declaration resolution coverage remains in place.

## Validation

Implementation and regression tests are committed to `main`. GitHub Actions must execute the workflow on an available runner before the change can be reported as passing; a runner-allocation failure is not a test result.
