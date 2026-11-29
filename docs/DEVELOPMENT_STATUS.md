# Development Status

Last updated: 2026-11-30

## Overall

The project baseline and an initial M lexer are in place. The scanner covers most major lexical forms, but P1 remains in progress until grammar-derived fixtures and validation pass. No claim of full M language or Power Query compatibility is made.

| Area | Status | Evidence |
|---|---|---|
| Project/module baseline | Complete | `go.mod`, README and design documents |
| Token model | Initial implementation | `token/token.go` |
| Lexer | Advanced initial implementation; conformance incomplete | `lexer/` tests; CI fixes in progress |
| Parser / AST | Not started | — |
| Semantic analysis | Not started | — |
| M value/type system | Not started | — |
| Evaluator / Runtime | Not started | — |
| Lazy evaluation | Not started | — |
| Standard library | Not started | — |
| Table execution | Not started | — |
| Connectors | Not started | — |

## Completed foundation

### P0-01 — Repository baseline and architecture

- Created the Go module and project documentation.
- Established the pure-Go / standard-library-only constraint.
- Defined separation between language runtime and host/data connectors.

### P0-02 — Specification inventory

- Recorded the official M language specification references.
- Identified syntax, values, types, evaluation, laziness, errors, functions, tables and sections as core implementation areas.

## Active work

### P1-01 — Token model and initial lexer

- Status: In progress.
- Implemented source positions, token kinds, keyword classification, identifiers, quoted identifiers, numeric literals, text literals, operators and punctuators.
- Implemented text escape decoding for control escapes, escaped `#`, and four/eight-digit Unicode code points.
- Implemented verbatim literals and intrinsic keywords.
- Implemented line and delimited comments, including an explicit error for an unterminated delimited comment.
- Implemented invalid UTF-8 rejection, CRLF/Unicode newline position accounting, and M document EOF normalization.
- Removed the non-specification `nullable` keyword classification; a bare `#` is rejected, while all eleven intrinsic keywords are recognized.
- Added regression tests for numeric boundaries, the complete operator/punctuator inventory, reserved keywords, Unicode identifier categories, comments, Unicode whitespace, embedded NUL, text escapes, malformed escapes, verbatim/intrinsic literals, invalid UTF-8 and EOF normalization. Added a Go fuzz target with representative seed cases.
- CI run #12 exposed an accidentally overwritten embedded-NUL test fixture. The fixture was restored, and the corrected snapshot passed in CI run #15.

### P1-02 — Lexical conformance

- Status: In progress.
- Remaining work: grammar-derived exhaustive fixtures, fuzzing, and a final review of every lexical production against the specification.
- Generalized identifiers are a parser-context feature and will be handled with the parser rather than folded into ordinary identifier tokenization.

## Validation

- CI workflow: `.github/workflows/go.yml`.
- Latest completed validation: [Go workflow run #12](https://github.com/jilieryuyi/go-m/actions/runs/46319570220) — failed on the incorrect embedded-NUL fixture described above.
- A new workflow run is expected for the current commit.
- Workflow commands: `gofmt -w .`, `go test ./...`, and `go vet ./...`.
- CI results validate only the exact commit checked out by the run.

## Next

1. Confirm the current CI run and fix any remaining failures.
2. Add table-driven lexical fixtures covering every token and literal production.
3. Add lexer fuzz tests for malformed UTF-8, escape sequences and comment boundaries.
4. Accept P1 only after the documented criteria are met; then begin P2 AST and parser design.
