# go-m

A pure-Go implementation of the Power Query M language.

**Project goal:** build an independent M language frontend and runtime in Go, using only the Go standard library. The project does not embed Node.js, Python, ANTLR, a third-party parser, or Microsoft's execution engine.

## Status

The repository is in active frontend development. A source-position-aware lexer, initial AST model, and initial recursive-descent/Pratt parser are implemented. The parser currently covers core expressions, generalized identifiers in field contexts, and initial composite type expressions. Section-document parsing and initial operator-precedence alignment are now implemented. Full grammar conformance remains in progress. Initial semantic analysis validates section/member uniqueness, resolves identifier bindings across lexical scopes and section members, and builds a section-member dependency graph with strongly connected component detection. Dependency cycles are descriptive graph information, not automatically errors, because evaluation is lazy. Evaluation, lazy values, standard library, and data connectors remain unimplemented; no runtime-completeness claim is made.

See:
- [Development plan](docs/DEVELOPMENT_PLAN.md)
- [Development status](docs/DEVELOPMENT_STATUS.md)
- [Lexer fuzzing and acceptance](docs/LEXER_FUZZING.md)
- [Parser conformance matrix](docs/PARSER_CONFORMANCE.md)
- [Semantic conformance matrix](docs/SEMANTIC_CONFORMANCE.md)
- [Architecture](docs/architecture.md)
- [Language specification notes](docs/language-spec.md)
- [Unicode 3.0 identifier data and regeneration](docs/UNICODE_DATA.md)

## Design principles

1. Pure Go; standard library only.
2. Treat the published M language specification as the semantic authority.
3. Keep the language runtime independent from data-source connectors.
4. Model M values, types, errors, evaluation, and laziness explicitly.
5. Validate behavior with focused tests and compatibility fixtures; never equate compilation with language completeness.

## Current development

The lexer exposes a small API:

```go
l := lexer.New(`let answer = 42 in answer`)
for {
    tok := l.NextToken()
    // inspect tok
    if tok.Kind == token.EOF {
        break
    }
}
```

This is an early development snapshot, not a claim of complete M syntax or runtime compatibility.

## License

Not yet selected.
