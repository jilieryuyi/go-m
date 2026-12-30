# P9-75 — First-wins semantics for duplicate sections

## Problem

The semantic model already retained the first section declaration in the section-name lookup index, but it also indexed shared members from later sections that reused the same section name. That allowed an invalid duplicate section to leak additional exported names into the global shared-member namespace and could create false ambiguity.

## Change

- Keep every section and member in source-ordered AST/model collections for diagnostics and tooling.
- Keep the first section declaration in the section-name lookup index.
- Exclude shared members declared by later sections with the same section name from the exported shared-symbol index.
- Preserve first-wins behavior for duplicate members within one section in both lexical scopes and explicit `Section!Member` bindings.
- Continue reporting duplicate section and duplicate member diagnostics independently.

## Regression coverage

- A duplicate section cannot add a second shared definition or create false ambiguity.
- Both duplicate section nodes remain available in ordered model collections.
- Explicit section access binds to the first duplicate member declaration.
- Duplicate section and duplicate member diagnostics are both retained.

## Validation

The implementation and regression tests were committed to `main`. GitHub Actions is the authoritative execution environment; check the workflow result for the exact commit before treating the change as validated.
