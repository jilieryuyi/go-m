# Section runtime foundation

The parser produces an `ast.Program` containing one or more `ast.Section` declarations. `Evaluator.EvaluateProgram` creates a shared program scope and lazy section scopes.

## Current M section semantics

- Every member is declared before any member expression is installed, so same-section forward references work.
- Member expressions are memoized thunks and are evaluated only when referenced.
- `SectionName!Member` can access any member in another section, including a member not marked `shared`.
- `shared` controls unqualified lookup from other sections. A local member shadows a shared member with the same name.
- If multiple sections declare the same shared name, unqualified access fails with `ErrAmbiguousSharedMember` only when the name is forced. Qualified access remains section-specific.
- `#sections` is a lazy global record keyed by section name; each section record contains all members, including non-shared members.
- `#shared` is a lazy global record containing shared section members. Duplicate shared names remain ambiguous when forced.
- A single-section `EvaluateProgram` call retains the host convenience behavior of returning that section's shared export record. A multi-section call returns the section record view with all members.
- Empty sections produce an empty member record.
- Member errors are forced lazily and participate in the shared thunk cycle/error model.

## Metadata and host boundaries

Section and member literal attributes are parsed and deep-cloned in the AST, but are not yet exposed as runtime metadata. The current `#shared` view includes section-shared members; merging arbitrary identifiers from the host environment into the M global shared record remains a separate integration task. External section loading and document linking are not implemented.

## Specification basis

The visibility and introspection rules follow the Microsoft M sections specification: https://learn.microsoft.com/en-us/powerquery-m/m-spec-sections

This is still an incomplete section implementation; compatibility fixtures and host integration require further work.