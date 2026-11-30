# Development Plan

## Project objective

Implement the Power Query M language independently in Go, from lexical analysis through a usable language runtime. The implementation uses only the Go standard library and does not embed another language runtime, parser generator, or Microsoft's execution engine.

## Work principles

- Follow the published M language specification; document any deliberate implementation boundary.
- Separate syntax, semantic analysis, evaluation, standard library, and host/data connectors.
- Design explicit M values and types rather than mapping everything directly to Go primitives.
- Treat lazy evaluation, error propagation, and table streaming as core runtime semantics.
- Every task has an identifier, scope, acceptance criteria, tests, status, and follow-up notes.
- Do not label a subsystem complete based only on compilation or a small smoke test.

## Milestones

| ID | Scope | Acceptance criteria | Status |
|---|---|---|---|
| P0-01 | Repository baseline and architecture | Module, architecture and development records committed | Complete |
| P0-02 | Specification inventory | Core syntax/runtime domains and reference links documented | Complete |
| P1-01 | Token model and lexer | Source positions, keywords, literals, operators, comments and malformed-token tests | In progress |
| P1-02 | Lexer conformance | Full lexical production coverage and grammar-derived fixtures | In progress |
| P2-01 | AST model | Explicit nodes for every supported grammar production | Planned |
| P2-02 | Parser | Precedence-aware parser, recovery, diagnostics, grammar fixtures | Planned |
| P3-01 | Semantic foundation | Scope, identifier resolution, section environments | Planned |
| P4-01 | Value and type model | M primitive/compound values and type values | Planned |
| P4-02 | Evaluation engine | Expression evaluation, lexical environments, functions and errors | Planned |
| P4-03 | Lazy evaluation | Thunks, memoization, recursion detection, lazy lists/records | Planned |
| P5-01 | Standard library foundation | Number, logical, text, list and record functions | Planned |
| P5-02 | Table runtime | Typed columns, row iteration, transformations and streaming | Planned |
| P6-01 | Compatibility suite | Specification-derived and differential regression fixtures | Planned |
| P7-01 | Host integration | Connector interfaces separated from language runtime | Planned |
| P8-01 | Performance and release hardening | Benchmarks, fuzzing, docs, API stability and release checklist | Planned |

## Current task: P1-01 / P1-02

Complete and validate the M lexical grammar before starting parser implementation. The scanner is implemented as an initial vertical slice; the remaining task is conformance, not a claim of full language support.

### Scope

- Token kinds for core keywords, identifiers, numeric/text literals, punctuation and operators.
- Unicode-aware identifier scanning, including dotted regular identifiers and reserved-word segment boundaries; preserve separator dots for parser-context generalized identifiers.
- Quoted identifiers, text escapes, doubled-quote escaping and verbatim literals.
- Intrinsic keywords, line comments, delimited comments and specification-defined whitespace.
- Byte offsets plus 1-based line/column positions.
- Deterministic illegal tokens for malformed input.

### Acceptance criteria

- Unit tests cover representative keywords/operators and literal escaping.
- Position tests cover Unicode and newlines; byte offsets are explicitly distinguished from rune-based line/column positions across multibyte identifiers, CRLF and NEL.
- Malformed literal/exponent tests, unterminated comments and invalid UTF-8 return an illegal token.
- The complete operator/punctuator inventory, reserved keywords and intrinsic keywords have dedicated tests; dot separators are covered separately because they participate in identifier grammar rather than the operator inventory.
- Unicode identifier start/continuation category boundaries (including explicitly rejected categories), malformed text escapes, composed escape sequences (including escaped non-graphic scalar values), line-comment termination across every specified newline class, comment behavior and EOF normalization have regression tests.
- Identifier start/continuation classification must use generated, provenance-documented Unicode 3.0.0 category tables rather than Go's toolchain-dependent Unicode tables. Tests must cover both accepted 3.0 categories and characters assigned after 3.0.
- Pin whitespace (Zs) and direct-text Graphic (L/M/N/P/S/Zs) predicates to the same Unicode 3.0.0 source data. Include accepted and post-3.0 rejection fixtures.
- A fuzz target asserts progress and termination over arbitrary source bytes; CI runs a bounded 10-second fuzz campaign, and longer campaigns are required before P1 acceptance.
- Source document normalization handles a trailing Control-Z and the final carriage return.
- `gofmt`, `go test ./...`, the bounded CI fuzz campaign, and `go vet ./...` pass.
- Known grammar gaps remain explicitly documented.

## Next tasks

1. **P1-02A — Unicode category pinning:** Unicode 3.0.0 tables and the standard-library-only generator are committed in `lexer/unicode_3_0.go` and `tools/genunicode`; source provenance and regeneration instructions are in `docs/unicode-data.md`. Validate the generated output and add broader boundary fixtures.
2. **P1-02B — Final Unicode audit:** identifier, whitespace, and direct-text Graphic classification now use fixed Unicode 3.0.0 tables; validate category boundaries and ensure no remaining lexical predicate unintentionally depends on the host Unicode version.
3. **P1-02C — Final lexical audit:** map every lexical production to positive and negative fixtures; expand fuzz seeds and run a longer campaign before acceptance.
4. Accept P1 only when all criteria above and CI validation pass; then add parser AST node definitions, parser diagnostics and verified M expression fixtures.
