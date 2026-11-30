# Development Status

Last updated: 2026-11-30

## Overall

The project baseline and an initial M lexer are in place. The scanner covers the major lexical forms. Identifier, whitespace, and direct-text graphic character classification now use generated Unicode 3.0.0 tables; P1 remains in progress pending broader grammar-derived fixtures, full lexical audit, fuzzing, and CI validation. No claim of full M language or Power Query compatibility is made.

| Area | Status | Evidence |
|---|---|---|
| Project/module baseline | Complete | `go.mod`, README and design documents |
| Token model | Initial implementation | `token/token.go` |
| Lexer | Advanced implementation; conformance in progress | `lexer/`; pinned Unicode 3.0.0 identifier tables; CI run #99 |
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
- Added `lexer/identifier_conformance_test.go` to make dotted-identifier segmentation, reserved-word segment boundaries, and accepted/excluded Unicode identifier category families explicit regression fixtures (commit `e3b2e475`). These fixtures passed CI run #75; the follow-up documentation commit passed run #76.
- Added `lexer/unicode_3_0.go`, generated from UnicodeData 3.0.0 in the Unicode Consortium's archived UCD mirror (`unicode-org/unicodetools`, commit `013a5971c6dd7b2129a4048a58a0db38d289f2dd`). It contains merged ranges for identifier-start categories Lu/Ll/Lt/Lm/Lo/Nl (258 ranges), continuation categories plus Nd/Pc/Mn/Mc/Cf (352 ranges), Graphic categories L/M/N/P/S/Zs (357 ranges), and space separators Zs (6 ranges). Identifier, whitespace, and direct-text graphic predicates now use these fixed tables rather than Go's evolving Unicode category tables. The additional tables are in `6e3aa6b`; scanner integration is in `6a3dba9`.
- Added `tools/genunicode` as a standard-library-only generator, with tests for category selection, range merging, and UnicodeData First/Last expansion. Added `docs/unicode-data.md` with source commit, path, regeneration command, category definitions, and compatibility policy.
- Added post-Unicode-3.0 rejection fixtures for Nag Mundari letters/marks in `lexer/identifier_conformance_test.go` (commits `502e2a0` and `38cf800`).
- Added `scripts/generate_unicode_3_0.py` and `docs/UNICODE_DATA.md` to record the source dataset, category mapping, merge algorithm, and regeneration command. Added `lexer/unicode_3_0_test.go` to check range counts, ordering, adjacency, boundaries, subset consistency, and representative assigned/unassigned characters. Added `lexer/unicode_conformance_test.go` to check Unicode 3.0 NBSP and accented text acceptance, while rejecting post-3.0 U+205F as whitespace and Nag Mundari as direct text (commits `1fd76c8` and `9aa8198`).

## Validation

- CI workflow: `.github/workflows/go.yml`.
- Latest confirmed full validation: [Go workflow run #99](https://github.com/jilieryuyi/go-m/actions/runs/46327555660) — success on commit `4b81ce25beda17c897aff6ac29f6105f0fec4a00`, including formatting, unit tests, the bounded 10-second lexer fuzz campaign, and static analysis. The range-integrity tests passed. The workflow does not yet execute the Python generator or compare regenerated output against the archived Unicode input; that verification remains open. Earlier category-boundary work exposed an incorrect test assumption: the lexer correctly returns a valid identifier prefix followed by an `ILLEGAL` token for a disallowed continuation, rather than marking the entire prefix illegal; the assertions were corrected in commits `d7c7865` and `6347b24`.
- Runs #21 and #22 passed the invalid-UTF-8 fix and regression tests; run #23 passed with the bounded fuzz job enabled; run #31 passed the dotted-identifier implementation and fixtures; runs #36 and #37 passed malformed-literal recovery. Run #38 failed because its tests still expected standalone dots to be illegal after the scanner was changed to retain dot separators; updated expectations passed in run #39. Runs #40–#45 passed the documentation and generalized-identifier updates. Run #46 passed formatting, unit tests, the bounded 10-second fuzz campaign, and static analysis, including the complete newline-sequence fixtures. Run #47 passed the token-kind cleanup. Run #48 passed the updated status documentation. Run #49 exposed an incorrect test expectation for escaped NUL/ESC characters (the implementation correctly returned the decoded control characters); the assertion was corrected, and run #50 passed formatting, unit tests, the bounded fuzz campaign, and static analysis. Run #51 passed malformed-literal recovery tests. Run #52 passed formatting, unit tests, the bounded 10-second fuzz campaign, and static analysis. Follow-up runs #53–#59 exposed test-authoring issues, not scanner regressions: #53 stopped at formatting; #56–#59 reached unit tests and identified two invalid fixtures. The `#(` escape test initially omitted the literal `(` (the valid spelling is `#(#)(`), and the eight-digit Unicode escape initially supplied only six digits (corrected to `#(0010FFFF)`). Run #60 passed formatting, all unit tests, the bounded 10-second lexer fuzz campaign, and static analysis on commit `1adaa441`.
- Workflow commands: `gofmt -w .`, `go test ./...`, `go test ./lexer -run=^$ -fuzz=FuzzLexerTerminatesAndAdvances -fuzztime=10s`, and `go vet ./...`.
- CI results validate only the exact commit checked out by the run.

## Next

1. Validate that `scripts/generate_unicode_3_0.py` reproduces the committed table from the archived Unicode 3.0.0 input; add a reproducible check to CI.
2. Audit and pin whitespace and graphic-character classification; the current `unicode.Zs` and `unicode.IsGraphic` calls remain toolchain-dependent.
3. Complete the production-to-fixture lexical audit; expand fuzz seeds and run a longer campaign before P1 acceptance.
4. Accept P1 only after the documented criteria are met; then begin P2 AST and parser design.
