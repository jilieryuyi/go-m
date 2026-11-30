# Development Status

Last updated: 2026-11-30

## Overall

The project baseline and an initial M lexer are in place. The scanner covers most major lexical forms, but P1 remains in progress until grammar-derived fixtures, Unicode-version compatibility, and validation pass. No claim of full M language or Power Query compatibility is made.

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
- Implemented source positions, token kinds, keyword classification, regular and dotted identifiers, quoted identifiers, numeric literals, text literals, operators and punctuators.
- Implemented text escape decoding for control escapes, escaped `#`, and four/eight-digit Unicode code points.
- Implemented verbatim literals and intrinsic keywords.
- Implemented line and delimited comments, including an explicit error for an unterminated delimited comment.
- Implemented invalid UTF-8 rejection across tokens, whitespace and comments, CRLF/Unicode newline position accounting, and M document EOF normalization. Malformed text/verbatim/quoted-identifier literals now consume their remaining quoted body during error recovery, preventing literal contents from leaking into subsequent tokens.
- Removed the non-specification `nullable` keyword classification and obsolete token kinds for `nullable`, standalone `#`, `:`, and the duplicate intrinsic marker; a bare `#` is rejected. Valid dotted regular identifiers are emitted as one identifier, while standalone dot tokens are retained as separators for parser-context generalized identifiers.
- Added regression tests for numeric boundaries, the complete operator/punctuator inventory, reserved keywords, dotted identifiers and generalized-identifier token components, Unicode identifier categories, byte-offset versus rune-column accounting across multibyte identifiers and CRLF/NEL, every specification newline sequence (including line-comment termination), comments, Unicode whitespace, embedded NUL, text escape composition (`#(#)`, adjacent escapes, comma-separated escapes, control code points and valid noncharacters), malformed escape lists, verbatim/intrinsic literals, malformed-literal recovery, invalid UTF-8 in all lexical contexts and EOF normalization. Expanded the Go fuzz seed corpus and added a bounded CI campaign.
- CI run #12 exposed an accidentally overwritten embedded-NUL test fixture. The fixture was restored, and the corrected snapshot passed in CI run #15.

### P1-02 — Lexical conformance

- Status: In progress.
- Remaining work: grammar-derived exhaustive fixtures, broader lexical edge-case review (including Unicode-version boundaries), and a final review of every lexical production against the specification. A bounded 10-second fuzz campaign now runs in CI; longer campaigns remain part of release validation.
- Generalized identifiers are a parser-context feature and will be handled with the parser rather than folded into ordinary identifier tokenization.
- Added `lexer/identifier_conformance_test.go` to make dotted-identifier segmentation, reserved-word segment boundaries, and the accepted/excluded Unicode identifier category families explicit regression fixtures (commit `e3b2e475`). The fixtures are committed; CI validation is pending. These tests do not close the Unicode 3.0 version-pinning gap.

## Validation

- CI workflow: `.github/workflows/go.yml`.
- Latest confirmed full validation: [Go workflow run #70](https://github.com/jilieryuyi/go-m/actions/runs/46324973352) — success for formatting, unit tests, bounded 10-second lexer fuzzing, and static analysis on commit `6ebc20108f8284550d747189072438b88a9f88b7`. The Unicode-category boundary fixtures were added in run #64. That run exposed an incorrect test assumption: the lexer correctly returns the valid identifier prefix and then an `ILLEGAL` token for a disallowed continuation, rather than marking the entire prefix illegal. The assertions were corrected in commits `d7c7865` and `6347b24`; runs #68–#69 validate the corrected test.
- Runs #21 and #22 passed the invalid-UTF-8 fix and regression tests; run #23 passed with the bounded fuzz job enabled; run #31 passed the dotted-identifier implementation and fixtures; runs #36 and #37 passed malformed-literal recovery. Run #38 failed because its tests still expected standalone dots to be illegal after the scanner was changed to retain dot separators; updated expectations passed in run #39. Runs #40–#45 passed the documentation and generalized-identifier updates. Run #46 passed formatting, unit tests, the bounded 10-second fuzz campaign, and static analysis, including the complete newline-sequence fixtures. Run #47 passed the token-kind cleanup. Run #48 passed the updated status documentation. Run #49 exposed an incorrect test expectation for escaped NUL/ESC characters (the implementation correctly returned the decoded control characters); the assertion was corrected, and run #50 passed formatting, unit tests, the bounded fuzz campaign, and static analysis. Run #51 passed malformed-literal recovery tests. Run #52 passed formatting, unit tests, the bounded 10-second fuzz campaign, and static analysis. Follow-up runs #53–#59 exposed test-authoring issues, not scanner regressions: #53 stopped at formatting; #56–#59 reached unit tests and identified two invalid fixtures. The `#(` escape test initially omitted the literal `(` (the valid spelling is `#(#)(`), and the eight-digit Unicode escape initially supplied only six digits (corrected to `#(0010FFFF)`). Run #60 passed formatting, all unit tests, the bounded 10-second lexer fuzz campaign, and static analysis on commit `1adaa441`.
- Workflow commands: `gofmt -w .`, `go test ./...`, `go test ./lexer -run=^$ -fuzz=FuzzLexerTerminatesAndAdvances -fuzztime=10s`, and `go vet ./...`.
- CI results validate only the exact commit checked out by the run.

## Next

1. Confirm CI for commit `e3b2e475` and the identifier conformance fixtures.
2. Pin or otherwise make explicit the Unicode 3.0 category data so lexer behavior does not vary with the Go toolchain; verify representative assigned and unassigned code points.
3. Expand fuzz seeds around escape sequences, comment delimiters, Unicode and malformed UTF-8; run a longer campaign before P1 acceptance.
4. Accept P1 only after the documented criteria are met; then begin P2 AST and parser design.
