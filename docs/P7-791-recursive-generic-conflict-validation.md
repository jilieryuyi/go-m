# P7-791 follow-up — Recursive conflict rejection

A verification pass found that the first implementation only rejected a merge when the merged top-level type became `any`. `MergeTypes` can preserve a top-level Record or List while widening one incompatible nested field to `any`, which is too permissive for generic constraint inference.

The unifier now performs a recursive compatibility check before merging evidence:

- Primitive conflicts are rejected at any nested depth.
- List item and Table row constraints are checked recursively.
- Shared Record fields are checked recursively; non-conflicting optional/extra fields can still be merged.
- Function parameter domains and return types are checked using their respective compatibility rules.
- Explicit `any`, `unknown`, and nullability widening retain their intended permissive/common-type behavior.

Regression tests cover nested Record and List-of-Record conflicts, including atomic preservation of the original generic binding. The end-to-end invocation test from P7-791 exercises the diagnostic path `Meta.Count`.

Changes are committed to `main`. CI has not provided executable job steps or logs, so no passing CI result is claimed.
