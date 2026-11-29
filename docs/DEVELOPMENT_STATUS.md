# Development Status

Last updated: 2026-11-30

## Overall

The repository has entered implementation. The initial lexer is operational and the first GitHub Actions validation run passed. No claim of full M language or Power Query compatibility is made.

| Area | Status | Evidence |
|---|---|---|
| Project/module baseline | Complete | `go.mod`, README and design documents |
| Token model | Initial implementation | `token/token.go` |
| Lexer | Initial implementation; conformance incomplete | `lexer/` unit tests; CI run #2 passed |
| Parser / AST | Not started | — |
| Semantic analysis | Not started | — |
| M value/type system | Not started | — |
| Evaluator / Runtime | Not started | — |
| Lazy evaluation | Not started | — |
| Standard library | Not started | — |
| Table execution | Not started | — |
| Connectors | Not started | — |

## Task log

### P0-01 — Repository baseline and architecture

- Status: Complete.
- Added the Go module and project-level documentation.
- Established pure-Go / standard-library-only constraints.
- Defined separation between language runtime and data connectors.

### P0-02 — Specification inventory

- Status: Complete as an initial inventory; detailed production-by-production mapping remains future work.
- Recorded the official language specification and type-system references.
- Identified laziness, error semantics, functions, records, lists, tables and sections as core areas.

### P1-01 — Token model and initial lexer

- Status: In progress.
- Added token kinds, source positions, scanner, and focused tests.
- Covered representative keywords, identifiers, numbers, text, quoted identifiers, operators, punctuation, whitespace and line comments.
- Added malformed exponent and unterminated-literal checks.
- Corrected equality tokenization to use the M `=` operator rather than introducing a non-M `==` operator.
- Validation: GitHub Actions run #2 completed successfully; `gofmt -w .`, `go test ./...`, and `go vet ./...` all passed in the runner.
- Important limitation: this is an initial scanner, not yet a proven complete implementation of the lexical grammar. Escape rules, numeric grammar, keyword classification, and all specification edge cases still require systematic conformance review.

## Validation

- CI workflow: `.github/workflows/go.yml`.
- Latest run #5 failed on a line-number assertion; the cause was newline accounting for U+2028. The failure was isolated to newline position accounting and has been corrected in the current scanner revision. CI run #8 is validating the fix. Earlier run #4 passed before the new regression tests.
- Repository writes and CI status are tracked separately; a successful CI run validates only the committed snapshot and commands in that workflow.

### P1-01/P1-02 — Lexical conformance review (2026-11-30)

- Compared the scanner with Microsoft's published lexical-structure chapter.
- Corrected EOF detection so an embedded NUL is not mistaken for end-of-input.
- Added stricter decimal forms, hexadecimal integer scanning, leading-dot decimals, Unicode whitespace/newline handling, Unicode identifier continuation classes, and delimited-comment skipping.
- Added token kinds for the M operators !, ? and ??.
- Implemented text escape decoding, verbatim literals, intrinsic keywords, unterminated-comment diagnostics, malformed UTF-8 rejection, and CRLF/Unicode newline accounting. Remaining work includes exhaustive grammar fixtures and generalized-identifier handling in the parser.
- Reference: https://learn.microsoft.com/en-us/powerquery-m/m-spec-lexical-structure

## Next

1. Finish P1-01 lexical grammar audit and edge cases.
2. Begin P2 AST and parser design only after token boundaries are stable.
3. Add parser tests from small, independently verified M expressions.
