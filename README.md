# go-m

A pure-Go implementation of the Power Query M language.

**Project goal:** build an independent M language frontend and runtime in Go, using only the Go standard library. The project does not embed Node.js, Python, ANTLR, a third-party parser, or Microsoft's execution engine.

## Status

The repository is in its initial implementation stage. The first milestone establishes project architecture, language-specification references, and a source-position-aware lexer. Parser, AST, semantic analysis, evaluation, lazy values, standard library, and data connectors are planned work and are not yet implemented.

See:
- [Development plan](docs/DEVELOPMENT_PLAN.md)
- [Development status](docs/DEVELOPMENT_STATUS.md)
- [Lexer fuzzing and acceptance](docs/LEXER_FUZZING.md)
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
