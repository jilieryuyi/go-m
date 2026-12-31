# P7-785 — Nested callback result inference

## Change

Generic evidence from a callback result now traverses covariant composite positions recursively:

- nullable and list item types
- table row types
- record fields
- nested callback return types

Nested callback parameter domains are deliberately excluded from inference. Their compatibility remains the responsibility of the variance-aware callback validator. This prevents a lambda-local parameter annotation from contaminating a generic variable inferred from a returned value.

Inference remains atomic: a failed nested structural match does not publish partial type-variable bindings.

## Regression coverage

- Infer variables through record fields and list elements returned by nested callbacks.
- Preserve existing bindings when nested callback parameter annotations differ.
- Roll back all newly inferred variables when a later record field conflicts.

## Verification

The tests are committed; CI status is tracked independently and must pass before this change is considered verified.
