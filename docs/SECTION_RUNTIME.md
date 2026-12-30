# Section runtime foundation

The parser produces an `ast.Program` containing one or more `ast.Section` declarations. `Evaluator.EvaluateProgram` creates a shared program scope and lazy section scopes.

## Current M section semantics

- Every member is declared before any member expression is installed, so same-section forward references work.
- Member expressions are memoized thunks and are evaluated only when referenced.
- `SectionName!Member` can access any member in another section, including a member not marked `shared`.
- `shared` controls unqualified lookup from other sections. A local member shadows a shared member with the same name.
- If multiple sections declare the same shared name, unqualified access fails with `ErrAmbiguousSharedMember` only when the name is forced. Qualified access remains section-specific.
- A host binding and a section-shared member with the same global name currently fail lazily with `ErrAmbiguousGlobalBinding`.
- `#sections` is a lazy global record keyed by section name; each section record contains all members, including non-shared members.
- `#shared` is a lazy global record containing section-shared members and visible caller-provided host bindings.
- `#sections` and `#shared` do not force member or host thunks while the records are constructed.
- A single-section `EvaluateProgram` call retains the host convenience behavior of returning that section's shared export record. A multi-section call returns the section record view with all members.
- Empty sections produce an empty member record.
- Member errors are forced lazily and participate in the shared thunk cycle/error model.

- Failures from a member expression are wrapped in `SectionMemberEvaluationError`, preserving the section/member identity and the original cause through `Unwrap`. Nested cross-section evaluation retains the complete member-failure chain. The member thunk remains the single memoization boundary; transient cancellation and budget failures remain retryable.

## Metadata and linking boundaries

Section and member literal attributes are evaluated as M metadata records. Section metadata is attached to both the all-members section record and its shared-export view; member metadata is evaluated and attached when that member thunk is first forced. External section loading and opaque document-linking records are not implemented.

## Specification basis

The visibility and introspection rules follow the Microsoft M sections specification: https://learn.microsoft.com/en-us/powerquery-m/m-spec-sections

This is still an incomplete section implementation; compatibility fixtures and host integration require further work.

## Linked document API

The host runtime also exposes `Evaluator.EvaluateLinkedDocument` and `LinkDocuments`. A linked document contains only shared section exports; it captures a snapshot of visible host binding tables, preserves lazy export thunks, and can be embedded into another document through the host Environment. Duplicate export names fail with `ErrAmbiguousSharedMember`. See [P8-20](P8-20.md) for API boundaries and regression coverage.
