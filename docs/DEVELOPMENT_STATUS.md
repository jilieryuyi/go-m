# Development Status

Last updated: 2026-11-30

## Overall

The project baseline and an initial M lexer are in place. The lexer now covers the main lexical productions and several specification edge cases, but P1 is not yet accepted: the full lexical fixture set and independent verification are still incomplete. No claim of full M language or Power Query compatibility is made.

| Area | Status | Evidence |
|---|---|---|
| Project/module baseline | Complete | `go.mod`, README and design documents |
| Token model | Initial implementation | `token/token.go` |
| Lexer | Advanced initial implementation; conformance incomplete | `lexer/` unit tests; CI validation pending |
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
- Added text escape decoding for control escapes, escaped `#`, and four/eight-digit Unicode code points.
- Added verbatim literals and intrinsic keywords (`#binary`, `#date`, `#datetime`, `#datetimezone`, `#duration`, `#infinity`, `#nan`, `#sections`, `#shared`, `#table`, `#time`).
- Added line and delimited comments, including an explicit error for an unterminated delimited comment.
- Added invalid UTF-8 rejection, CRLF and Unicode newline position accounting, and M document EOF normalization (trailing Control-Z removal and final CR insertion).
- Added regression tests for numbers, comments, Unicode whitespace, NUL, text escapes, verbatim/intrinsic literals, invalid UTF-8 and EOF normalization.
- Validation history: earlier CI runs exposed incorrect test expectations/fixtures and one implementation compile error. Those were corrected in subsequent commits; run #12 is validating the corrected snapshot. Do not treat earlier failed runs as successful validation.

### P1-02 — Lexical conformance

- Status: In progress.
- Remaining work: grammar-derived exhaustive fixtures, fuzzing, and a final review of every lexical production against the specification.
- Generalized identifiers are a parser-context feature and will be handled with the parser rather than incorrectly folded into ordinary identifier tokenization.

## Validation

- CI workflow: `.github/workflows/go.yml`.
- Latest validation: [Go workflow run #12](https://github.com/jilieryuyi/go-m/actions/runs/46319570220) — in progress at the time of this update.
- Workflow commands: `gofmt -w .`, `go test ./...`, and `go vet ./...`.
- CI results validate only the exact commit checked out by the run.

## Next

1. Confirm the current CI run and fix any remaining failures.
2. Add table-driven lexical fixtures covering every token and literal production.
3. Add lexer fuzz tests and run them against malformed UTF-8, escape sequences and comment boundaries.
4. Accept P1 only after the documented criteria are met; then begin P2 AST and parser design.
