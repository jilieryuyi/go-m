# P23 — Deterministic generic substitution diagnostics

## Finding

`solveGenericSubstitutionConstraints` previously traversed the caller's substitution map directly. Go map iteration order is unspecified, so when more than one binding was invalid (for example, multiple unnamed type-variable aliases), the first reported error could vary between executions.

## Change

- Collect substitution variable names and sort them before resolving aliases and creating constraints.
- Keep the existing staged-substitution behavior: the caller's map is only published after all constraints solve successfully.
- Advance the generic-instantiation cache namespace from `generic-instantiation-v1` to `generic-instantiation-v2`, making the canonical semantic identity format explicit.

## Regression coverage

- A substitution containing multiple invalid aliases consistently reports variable `A` before `Z` across repeated executions.
- Existing cache identity tests continue to exercise canonical Record and function signature keys.

## Validation

Implementation, regression coverage, and documentation are committed. GitHub Actions has not executed the test steps because jobs are failing before runner allocation; this work is not marked test-passing.
