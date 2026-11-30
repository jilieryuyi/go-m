# Section runtime foundation

The parser produces an `ast.Program` containing one or more `ast.Section` declarations. The runtime's `Evaluator.EvaluateProgram` initializes these declarations into independent lexical scopes.

## Evaluate a section document

```go
program, diagnostics := parser.Parse(`
section Sales;
    shared Total = Taxed + 10;
    Taxed = Base * 2;
    Base = 15;
`)
if len(diagnostics) != 0 {
    return diagnostics
}

exports, err := runtime.NewEvaluator().EvaluateProgram(
    program,
    runtime.NewEnvironment(nil),
)
if err != nil {
    return err
}

total, found, err := exports.FieldWithContext(
    "Total",
    runtime.NewEvaluationContext(),
)
if err != nil || !found {
    return err
}
_ = total
```

## Current semantics

- Every member is declared before any member expression is installed, so forward references resolve.
- Member expressions are represented by memoizing thunks and are evaluated only when referenced.
- Members declared with `shared` are exported. Non-shared members remain visible to other members in the same section but are not present in the export record.
- `SectionName!Member` resolves a shared member through the program scope. Multiple sections are returned as a record keyed by section name; a single section returns its export record directly.
- Cyclic dependencies are detected by the existing evaluation context when a member is forced.
- The runtime does not force every member during initialization; an unused member with an unresolved reference does not fail the whole section.

## Deliberate boundaries

This is an initial execution model, not complete M section semantics. Section attributes are parsed but not yet applied as runtime metadata. External section loading, connector imports, shared global environment conventions, exact privacy/error semantics, and specification-derived compatibility fixtures remain open. A full section conformance suite is required before treating this subsystem as complete.
