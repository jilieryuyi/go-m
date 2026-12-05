# Development Status

Last updated: 2026-12-06

## Overall

The repository now contains an implemented lexer, a substantial initial AST/parser, semantic scope and dependency analysis, and an early executable runtime with lazy values, functions, Error/Try handling, lazy section/member evaluation, first-class eager tables, an initial standard-library set, a bounded host-value codec, and a transport-neutral host dispatcher. The frontend and runtime are still in conformance development: grammar audits, semantic edge cases, standard-library coverage, section execution, and table execution remain incomplete. Host integration is a protocol foundation, not a production transport or a claim of complete cross-process compatibility. No full M language or Power Query compatibility claim is made.

| Area | Status | Evidence |
|---|---|---|
| Project/module baseline | Complete | go.mod, README and design documents |
| Token model | Initial implementation | token/token.go |
| Lexer | Advanced implementation; conformance in progress | lexer/; Unicode 3.0.0 tables and conformance fixtures |
| Parser / AST | Initial AST and expression parser implemented; grammar audit in progress | ast/, parser/ |
| Semantic analysis | Initial model, scope resolution, binding provenance and dependency graph implemented; conformance in progress | semantic/; P3-01–P3-08 |
| M value/type system | Initial runtime values and semantic types; conformance in progress | runtime/, semantic/ |
| Evaluator / Runtime | Initial evaluator: scalar expressions, lazy lists/records, field access/projection, each, Error/Try, lazy sections and section access, first-class eager tables, typed native functions, and host executor adapters | runtime/ |
| Lazy evaluation | Thunks, lazy let/list/record values and context-aware cycle detection implemented; conformance in progress | runtime/ |
| Standard library | Initial pure-Go modules: Number, Logical, Text, List, Record and Table; conformance in progress | runtime/stdlib.go |
| Section execution | Initial lazy section/member evaluation with shared exports and cross-section access | runtime/section.go |
| Table execution | Initial schema/row model, lazy iterator pipelines, hash-assisted scalar joins/grouping, eager relational operators, incremental execution DAG/lifecycle, validated checkpoints, and atomic file-backed checkpoint storage with revision history and rollback; time-based retention, automatic pruning, and full streaming/type conformance not implemented | runtime/table.go; runtime/table_incremental_execution_*.go |
| Connectors | Not started | — |

## Completed foundation

### P0-01 — Repository baseline and architecture

- Created the Go module and project documentation.
- Established the pure-Go / standard-library-only constraint.
- Defined separation between language runtime and host/data connectors.

### P0-02 — Specification inventory

- Recorded the official M language specification references.
- Identified syntax, values, types, evaluation, laziness, errors, functions, tables and sections as core implementation areas.

## P5-32 — Unicode-aware Text standard-library expansion

- Implemented Text.Start, End, Range, Insert, Remove, Replace, PadStart, PadEnd, ToList and Reverse. Text.Remove and Text.Replace follow their M-style character-set and substring-replacement signatures.
- Offsets/counts are non-negative integer code-point positions, not UTF-8 byte offsets; insertion and removal/replacement boundaries are validated.
- Added parser-to-runtime tests for supplementary-plane characters, multibyte text, padding, optional removal count, and invalid ranges.
- Acceptance remains pending exact-HEAD CI and broader Power Query compatibility fixtures; these operations work on code points, not grapheme clusters.

## P5-34 — Exact Number rounding and modulo

- Added Number.Round with optional digits and roundingMode, default ToEven, and the five RoundingMode constants.
- Added Number.RoundDown, Number.RoundUp, Number.Floor and Number.Ceiling.
- Added Number.Mod using exact rational arithmetic and truncation-toward-zero quotient semantics.
- Added tests for positive/negative midpoint cases, negative decimal digits, null rounding, exact decimal remainders, invalid modes and division by zero.
- Current compatibility boundary: Number.Mod precision selector and floating-point precision behavior remain unimplemented; rounding precision is bounded to +/-10,000 digits.

## P5-33 — Record transformations

- Added Record.AddField, RemoveFields, SelectFields, RenameFields and Combine.
- Preserved deterministic field ordering; SelectFields follows the requested name order.
- Added parser-to-runtime tests for empty records, multi-record combination, rename collisions, duplicate fields and missing fields.
- Duplicate-name behavior is deliberately explicit (errors) pending a specification-derived compatibility fixture for Record.Combine conflict semantics.

## Active work

### P9-55 — List scalar builtin declarations

- Added generic semantic signatures for List.Count, List.IsEmpty, and List.NonNullCount; added source-level result-type tests.
- Registry advanced to v12. This does not claim runtime execution support.
- Exact-HEAD gofmt/tests/race/vet/fuzz/CI are not yet verified.


### P9-54 — List shape-preserving builtin inference

- Registered and specialized generic inference for List.Reverse, List.Buffer, and List.Distinct; added source-level regression cases.
- This extends static semantic coverage only; runtime behavior and full M conformance remain separate.
- Exact-HEAD validation is pending; no push workflow run was returned for the final commit.


### P1-01 — Token model and initial lexer

- Status: Implemented; acceptance remains coupled to P1-02 conformance.
- Implemented source positions, token kinds, keyword classification, regular and dotted identifiers, quoted identifiers, numeric literals, text literals, operators and punctuators.
- Implemented text escape decoding for control escapes, escaped #, and four/eight-digit Unicode code points, including comma-composed sequences.
- Implemented verbatim literals and intrinsic keywords.
- Implemented line and non-nesting delimited comments, including an explicit error for an unterminated delimited comment.
- Implemented invalid UTF-8 rejection across tokens, whitespace and comments, CRLF/Unicode newline position accounting, and M document EOF normalization.
- Malformed text/verbatim/quoted-identifier literals consume their remaining quoted body during error recovery, preventing literal contents from leaking into subsequent tokens.
- Removed the non-specification nullable keyword classification and obsolete token kinds for nullable, standalone #, :, and the duplicate intrinsic marker. A bare # is rejected.
- Valid dotted regular identifiers are emitted as one identifier; standalone dot tokens are retained as separators for parser-context generalized identifiers.

### P1-02 — Lexical conformance

- Status: In progress.
- Added grammar-derived regression coverage for numeric token boundaries (including incomplete fraction/exponent/hex prefixes), operators/punctuators, reserved and intrinsic keywords, dotted identifiers, generalized-identifier token components, Unicode identifier categories, byte-offset versus rune-column accounting, newline classes, comments, whitespace, embedded NUL, text escape composition, malformed escapes, verbatim literals, malformed-literal recovery, invalid UTF-8, and EOF normalization, including the specification's distinction between NEL as a lexical newline and the final-character set that suppresses automatic CR insertion.
- Added lexer/spec_conformance_test.go for keyword/intrinsic boundaries, first-closing-delimiter behavior for non-nesting comments, representative Unicode 3.0 Graphic categories, non-graphic rejection cases, line-comment termination across CR/LF/CRLF/NEL/LS/PS, malformed/unterminated escape-sequence cases, exact case-sensitive control-escape spellings and whitespace rejection, all number-literal production alternatives, and empty/asterisk-heavy delimited-comment forms.
- Added docs/LEXER_CONFORMANCE.md to map the published lexical grammar areas to implementation points, named regression fixtures, and remaining P1 exit criteria.
- Expanded the lexer fuzz seed corpus with grammar-shaped documents, every newline class, complete keyword/operator/literal inventories, malformed bytes and incomplete numeric forms. The fuzz invariant now also checks token byte spans against the normalized-source upper bound and requires all source line/column positions to remain positive.
- Added lexer/identifier_conformance_test.go for dotted-identifier segmentation, reserved-word segment boundaries, accepted/excluded Unicode identifier category families, and generalized-identifier digit/dot productions. Separator fixtures prove that exact source gaps remain recoverable from token byte offsets, distinguishing U+0020 blanks from tabs, NBSP, block comments, line comments, CRLF, and Unicode line separators for parser-context composition.
- Added lexer/unicode_3_0.go, generated from UnicodeData 3.0.0 in the Unicode Consortium's archived UCD mirror (unicode-org/unicodetools, commit 013a5971c6dd7b2129a4048a58a0db38d289f2dd). It contains merged ranges for identifier-start categories Lu/Ll/Lt/Lm/Lo/Nl (258 ranges), continuation categories plus Nd/Pc/Mn/Mc/Cf (352 ranges), Graphic categories L/M/N/P/S/Zs (357 ranges), and space separators Zs (6 ranges).
- Identifier, whitespace, and direct-text Graphic predicates all use these fixed tables rather than Go's evolving Unicode category tables.
- Added `TestUnicode30RangeTablesAreCanonical` to validate all four committed range tables structurally: valid scalar intervals, sorted/non-overlapping/non-adjacent merged ranges, surrogate exclusion, and complete inclusion of every identifier-start scalar in the continuation table.
- Added tools/genunicode as the sole standard-library-only Unicode table generator, with tests for category selection, range merging, UnicodeData First/Last expansion, mismatched range names/categories, empty or unterminated ranges, out-of-range code points, and surrogate records (UnicodeData category Cs) being accepted but excluded from M lexical sets. Removed the superseded Python generator so CI and contributors have one generation path. Canonical provenance and regeneration instructions are in docs/UNICODE_DATA.md.
- Added post-Unicode-3.0 rejection fixtures for Nag Mundari letters/marks, U+205F whitespace, and U+1E4D0 direct text.
- Added an explicit final-newline normalization matrix: CR, LF, CRLF, LS and PS suppress the appended CR; NEL remains a lexical newline but does not suppress the document-final CR insertion.

## P7-377 — Incremental Group state-slice capacity budgets

- Added explicit capacity growth and byte-budget reservation for the outer group-state slice in Table.GroupIncremental.
- The group descriptor, logical groupState slot, and geometric-growth slack are charged atomically before allocating or appending.
- Added exact accounting coverage for three local groups and a one-byte-short budget regression proving the third group is rejected without mutating retained group state.
- Updated the existing two-group statistics expectation to include both logical group-state slots.
- The estimate remains logical and does not include Go map bucket allocation/growth or transitive payloads.
- Exact-HEAD CI is not yet confirmed; no test pass is claimed.

## Validation

- CI workflow: .github/workflows/go.yml.
- Historical confirmed full validation: [Go workflow run #99](https://github.com/jilieryuyi/go-m/actions/runs/46327555660) succeeded on commit 4b81ce25beda17c897aff6ac29f6105f0fec4a00, including formatting, unit tests, the bounded 10-second lexer fuzz campaign, and static analysis. This result applies only to that commit, not automatically to subsequent main-branch changes.
- Earlier runs documented in repository history caught and corrected fixture-authoring errors and scanner regressions. Those historical results are not evidence that the current HEAD has passed CI.
- Latest confirmed full validation: [Go workflow run #142](https://github.com/jilieryuyi/go-m/actions/runs/46328419431) succeeded on commit `1fbc839af6fe2c2fc5c18be36512633e05c3b3b3`. Formatting, all Go tests, byte-for-byte Unicode table regeneration, the bounded 10-second lexer fuzz campaign, and `go vet ./...` all passed.
- Latest confirmed full validation: [Go workflow run #188](https://github.com/jilieryuyi/go-m/actions/runs/46329150258) succeeded on commit `51204ee9d4377bae146815afa963651fdd28473a`. It includes the final-newline normalization matrix, comment-newline and malformed-escape fixtures, UnicodeData First/Last and surrogate-record validation, expanded fuzz seeds, token-span/position invariants, and exact malformed-escape diagnostic assertions. Formatting, all Go tests, byte-for-byte Unicode table regeneration, the new 60-second lexer fuzz campaign, and `go vet ./...` all passed. Subsequent source-test additions assert monotonic line/column positions during fuzzing and add explicit numeric-production and delimited-comment edge fixtures; the expanded 60-second CI run is pending.
- The first strengthened Unicode generator runs (#149–#151) exposed and helped correct the UnicodeData surrogate-record issue: the official data includes surrogate code-point records (category Cs), which must be accepted as source records but excluded from the M lexical category tables. Run #153 confirmed the correction; run #156 reconfirmed byte-for-byte table reproduction.
- A later diagnostic-assertion fixture initially retained an empty expected message for the malformed `#(` escape; runs #173–#177 correctly failed on that stale expectation. The fixture was corrected to assert the scanner's explicit `invalid M character escape` diagnostic, and run #178 passed in full.
- Workflow commands: gofmt -w ., go test ./..., go test ./lexer -run=^$ -fuzz=FuzzLexerTerminatesAndAdvances -fuzztime=60s, and go vet ./....
- Added a CI step that downloads UnicodeData.txt from the pinned Unicode Consortium commit, runs tools/genunicode, and compares the regenerated output byte-for-byte with lexer/unicode_3_0.go. This check passed in runs #153 and #156. The CI path uses the Go generator exclusively; the superseded Python generator has been removed.

## Semantic analysis — current state (P3-08)

- `SemanticModel` indexes sections, section members and shared members before reference analysis; first declaration wins in indexes while duplicate declarations remain in the AST and are diagnosed.
- `Resolve` builds global, section, let, function and each scopes. `Resolution.Bindings` remains the compatibility identifier map; `Resolution.NodeBindings` adds node-level records for identifier occurrences, `SectionAccessExpr`, let declarations, function parameter declarations and each scopes.
- `BuildDependencyGraphFromModel` now accepts the shared semantic model directly. `BuildDependencyGraph(program, resolution)` remains available and delegates through the model.
- Builtin names are still explicitly supplied by callers; no complete or versioned M intrinsic registry is claimed. Unresolved-name checking and type checking remain incomplete.
- P3-08 tests were added for binding provenance and model-based dependency construction. Current-HEAD CI is pending; no test pass is claimed until the matching workflow completes.

## Next

1. **Completed:** the hardened Unicode generator accepts the complete pinned UnicodeData input, including Cs records, and reproduces the committed tables byte-for-byte in CI.
2. Complete the review of docs/LEXER_CONFORMANCE.md against every production and alternative in the official lexical grammar; add any missing positive and negative fixtures.
3. Expand fuzz seeds and run a longer fuzz campaign before P1 acceptance.
4. Accept P1 only after the acceptance criteria and current-HEAD CI validation pass; then begin P2 AST and recursive-descent parser design.


- Latest confirmed full validation: [Go workflow run #46330257827](https://github.com/jilieryuyi/go-m/actions/runs/46330257827) succeeded on commit `086855062c2f32d1411af1789a57f8d0f694a759`. Formatting, all Go tests, pinned Unicode table regeneration, the 60-second lexer fuzz campaign, and `go vet ./...` passed. The run includes the generalized-identifier source-gap fixtures; it does not validate changes made after that commit.

- Latest confirmed full validation: [Go workflow run #46333182185](https://github.com/jilieryuyi/go-m/actions/runs/46333182185) succeeded on commit `38867531d06967bde479abfd18ee20c68e54f2c3`. Formatting, all unit tests, pinned Unicode regeneration, the 60-second lexer fuzz campaign, and static analysis passed. The exact control-escape terminal tests are included in this run.


## Latest continuation (2026-11-30)

- The main-branch snapshot at commit `1ed9bd79bff2415d66bbad3dc9abb17d37c83560` passed GitHub Actions run [#215](https://github.com/jilieryuyi/go-m/actions/runs/46333447823), including formatting, all Go tests, pinned Unicode table regeneration, the 60-second lexer fuzz campaign, and `go vet ./...`.
- Added `docs/LEXER_FUZZING.md` with reproducible local commands, scanner invariants, corpus-retention guidance, and the distinction between bounded fuzzing and grammar conformance.
- Extended the CI lexer fuzz campaign from 60 seconds to five minutes. This strengthened acceptance gate is pending on the documentation/CI commits; P1 remains in progress until that exact main-branch snapshot passes.
- The lexical conformance matrix now records adjacent operator and dot longest-match fixtures. The remaining P1 work is a final production-by-production review, the five-minute fuzz run, and review of any newly discovered corpus cases.


## P2-01 — AST foundation (2026-11-30)

- Status: Initial implementation committed; AST grammar audit remains open.
- Added `ast/ast.go` with common Node, Expr and TypeExpr interfaces and a shared source Span preserving token offsets and coordinates.
- Added initial expression structures: identifier/literal, parenthesized, let, if, unary/binary, as/is, metadata, each, function, invocation, field/item access, list, record, error and try.
- Added initial type structures: primitive, nullable, list, record, function and table types.
- Added Program, Section and SectionMember declarations.
- Added tests for interface conformance and source-span preservation.
- This is an initial AST foundation only. No parser or evaluator is claimed complete. The consolidated grammar audit must identify missing productions and context-sensitive identifier forms before AST acceptance.

## Latest continuation

- AST foundation commit: `cf2b2bb`.
- AST interface/source-span tests commit: `bb5201b`.
- The five-minute Lexer Fuzz workflow from the previous continuation was still running when last checked; its outcome must be confirmed separately. Do not treat it as passed based on an in-progress run.


## P2-02 — Initial expression parser (2026-11-30)

- Status: Initial parser implementation committed; full grammar coverage and recovery remain open.
- Added `parser` package with Pratt expression parsing, token lookahead, typed AST construction, and source-ranged diagnostics.
- Implemented arithmetic/logical/comparison precedence tiers, prefix expressions, let/if, each, try/error, lists, records, invocation, field/item selection, optional field selection, function expressions, parameter/return type annotations, named arguments, and `as`/`is` type assertions.
- Added tests for operator precedence, let/if trees, collection literals, postfix expressions, function signatures, named arguments, optional field selection, malformed syntax and source spans.
- Corrected unary arithmetic binding and metadata precedence in a follow-up parser fix.
- Parser remains an initial subset. Section documents, full generalized identifiers, full M type grammar, optional record type fields, robust synchronization/recovery and complete grammar-derived fixtures are still outstanding.

## Latest continuation

- Parser implementation: `f7274e3`.
- Parser core tests: `ed03019`.
- Function signatures and optional field selectors: `4786aa9`.
- Parser test expansion: `7da40ad`.
- Unary/metadata precedence correction: `1705cfb`.


## P2-03 — Composite type expressions (2026-11-30)

- Status: Initial type-expression grammar committed; grammar completeness and generalized identifiers remain open.
- AST additions: TypeValueExpr, TypeFromExpression, record-type openness, function-type parameter declarations and typed table rows.
- Parser additions: type-prefixed primitive/custom types, nullable types, list types, record types, function types, table types, parenthesized expression-backed types, and use of primitive/nullable types in as/is annotations.
- Record type fields support optional declarations, omitted field type specifications and open-record marker. Table row types are constrained to closed record types.
- Added fixtures for primitive/nullable/list/record/function/table type values, custom as annotations, nullable function return annotations, optional record fields and parenthesized type expressions.
- Added docs/PARSER_CONFORMANCE.md as the parser syntax coverage ledger.
- Official grammar reference used for this slice: Microsoft Learn, M language types: https://learn.microsoft.com/powerquery-m/m-spec-types .
- No claim is made that the full expression/type grammar is complete. Generalized identifiers, section documents and robust error recovery remain outstanding.

## Latest continuation commits

- Composite type AST: 0d1ac9b.
- Type parser: f6b0379.
- Expression-backed type AST: b80a059.
- Type parser tests: 89d789a.
- AST interface tests: cc8f083.
- Nested return-type and field-type corrections: 44dfe6f.
- Additional contextual type fixtures: 8383f0f.


## P2-04 — Contextual generalized identifiers (2026-11-30)

- Status: Initial generalized identifier support committed; full grammar edge-case audit remains open.
- Record literal fields, record type fields and field selectors now assemble generalized identifiers from token spans and source gaps.
- Only U+0020 blanks may separate generalized identifier segments. Tabs, line breaks and comments are rejected as separators.
- Keyword tokens and digit-prefixed field names are supported; quoted identifiers remain a distinct form.
- Corrected optional field and item selectors to consume the postfix `?` after `]` or `}`; removed the unsupported dotted field-access interpretation.
- Added regression tests for multiword/keyword/digit-prefixed names, nonblank gap rejection and optional selector syntax.
- Updated docs/PARSER_CONFORMANCE.md with the current coverage.


## P2-05 — Remaining core expression productions (2026-11-30)

- Status: Initial core productions implemented; expression grammar audit remains open.
- Added list range expressions (`start..end`), try/otherwise fallback expressions, section member access (`section!member`) and the ellipsis not-implemented expression.
- Added parser tests and AST interface assertions for the new nodes.
- Updated docs/PARSER_CONFORMANCE.md with the additional productions.


## P2-06 — Field selection and projection forms (2026-11-30)

- Status: Initial explicit/implicit field selection and projection syntax implemented; complete grammar audit remains open.
- Added ProjectionExpr with explicit/implicit target, ordered field names, optional marker and source range.
- Added implicit-target field selection (`[Field]`, `[Field]?`) while retaining an explicit AST flag instead of manufacturing an identifier.
- Added explicit/implicit projection forms (`x[[A],[B]]`, `[[A],[B]]`) and optional projection (`...?`).
- Added prefix disambiguation so `[A = value]` remains a record literal while `[A]` is an implicit field selector.
- Added regression tests for explicit/implicit forms, optional markers and record literal disambiguation.
- Updated docs/PARSER_CONFORMANCE.md.


## P2-07 — Section document parser (2026-11-30)

- Status: Initial section-document parsing implemented; full attribute grammar and recovery audit remain open.
- `ParseProgram` dispatches to section-document parsing when the document starts with a section declaration or section literal attributes.
- Supports multiple section declarations, optional section/member literal attributes, optional `shared` member declarations, identifier names, expression bodies and semicolon terminators.
- AST retains attributes on `Section` and `SectionMember`.
- Literal attribute values are validated as literals or recursively nested list/record literals.
- Added tests for single/multiple sections, section access, attributes, invalid attribute values and recovery at a following section.

## P2-08 — M operator precedence and associativity audit (2026-11-30)

- Status: Initial precedence alignment implemented and tested; complete expression grammar audit remains open.
- Corrected Pratt tiers for unary, metadata, multiplicative, additive (`+`, `-`, `&`), relational, equality, `as`, `is`, `and`, `or` and coalesce (`??`).
- Moved `meta` into the precedence loop; it now binds above multiplicative expressions.
- `not`, unary plus and unary minus bind above metadata and binary operators.
- `@identifier` is represented as an inclusive identifier reference.
- Added regression tests for cross-tier binding and representative associativity.
- CI run 46336641266 passed formatting, unit tests, Unicode verification, five-minute lexer fuzzing and static analysis before section parsing was added.
- CI run 46337321844 passed formatting, unit tests, Unicode verification, five-minute lexer fuzzing and static analysis for section parsing and literal-attribute changes.
- Remaining: restrict `as`/`is` to primitive-or-nullable-primitive operands and expand grammar-derived fixtures.

## P2-08 follow-up — Type operator and associativity conformance (2026-11-30)

- Status: Implemented initial restricted operand parsing and grammar-directed arithmetic associativity; full operator fixture coverage remains open.
- `as` and `is` now accept only primitive or nullable primitive type operands as specified by M.
- Unknown type names and custom record/list/table/function types are rejected in type-operator positions.
- The initial left-associative arithmetic decision was superseded by the consolidated-grammar audit recorded below; additive and multiplicative operators now follow that page's right-recursive productions.
- Added positive/negative type-operator tests and arithmetic associativity tests.


### Operator associativity correction (2026-11-30)

- Compared the explicit productions in Microsoft's Consolidated Grammar with the M Operators reference. The two pages are not fully consistent: the consolidated grammar specifies right-recursive additive and multiplicative productions and left-recursive logical-and; the operator page's displayed productions specify left-recursive arithmetic and right-recursive logical-and.
- Parser behavior now follows the explicit productions in Consolidated Grammar: right-associative AST construction for `+`, `-`, `&`, `*`, `/`, equality, relational, logical-or and coalesce; left-associative construction for logical-and, `as` and `is`.
- Added regression coverage for the AST shape of each of these operator chains.
- This is a documented spec-source discrepancy, not a claim that the two Microsoft pages agree. Coalesce is also absent from the consolidated grammar's expression productions despite appearing in the operator precedence summary; current right-associative handling remains provisional.
- Commits: `90d3b04` (associativity tests), `52843c6` (parser correction), `2cfb2f2` (conformance ledger), `3820f70` (development plan).
- CI validation for this batch is pending.


### Try/catch parser milestone (2026-11-30)

- Token and lexer now recognize the reserved keyword `catch`.
- `ast.TryExpr` retains a catch handler as `*FunctionExpr`, keeping its optional parameter list and function body intact.
- Parser handles parameterized catch functions and zero-parameter catch functions, alongside the existing `otherwise` handler.
- Added lexer keyword and parser AST-shape regression tests.
- This is syntax support only. Runtime error capture, lazy error semantics, `HasErrors`/value/error records, and handler invocation are not implemented by this change.
- Commits: `c163188` (token), `a64393e` (lexer), `a1c10be` (AST), `5ee901b` and `893c6a1` (parser), `7800f6a` (lexer tests), `655d589` (parser tests), `ae324dd` (conformance matrix), `86680da` (plan).
- CI validation pending.


### Semantic analysis foundation (2026-11-30)

- Added package `semantic` with public entry point `Analyze(*ast.Program) []Diagnostic`.
- Implemented duplicate section-name detection and duplicate member-name detection scoped to each section.
- Identifier names are compared case-sensitively. Diagnostics carry the later declaration's source span.
- Added tests for valid unique declarations, duplicate sections, duplicate members, case sensitivity and nil input.
- This is a first static-analysis pass, not a complete M name-resolution implementation. Unresolved section/member references, lexical scopes, let/function bindings, type checks and dependency-cycle analysis remain future work.
- Commits: `8988319` (semantic analyzer), `ffc66c1` (semantic tests).
- CI validation pending.


### Section reference resolution (2026-11-30)

- Extended `semantic.Analyze` to build a section symbol index and resolve explicit `Section!Member` expressions.
- Forward references are supported because all section declarations are indexed before member expressions are checked.
- Unknown section and unknown member diagnostics point to the relevant identifier span.
- Added recursive traversal for nested expressions (including function bodies, let/if, records, lists, invocation arguments, metadata, error and try/catch expressions) and type expressions containing expressions.
- Ordinary identifier resolution remains intentionally out of scope until lexical scopes and binding rules are implemented.
- Commits: `732aa6a` (resolver), `82c124c` (nil guard), `10715d4` (resolver tests).
- CI validation pending.


## P3-03 — Shared-member ambiguity analysis (2026-11-30)

- Status: Initial ambiguity detection implemented; complete identifier binding remains open.
- Builds a global count of shared member definitions.
- Reports an ambiguous shared-member reference only when an unqualified identifier is used, multiple sections export that name, and the current section has no local member of the same name.
- Local section members take precedence; let bindings and function parameters are treated as lexical shadowing names during this check.
- Duplicate shared definitions are not rejected merely because they exist; the specification permits them and raises an error when the ambiguous shared name is accessed.
- Explicit Section!Member access remains a separate resolution path and can address non-shared members.
- Added regression tests for ambiguous access, unused duplicates, local shadowing, and let/function parameter shadowing.
- Validation: CI status not yet confirmed for this commit batch.


## P3-04 — Lexical scopes and identifier bindings (2026-11-30)

- Added `semantic/resolve.go` with public scope and symbol models and `Resolve(*ast.Program, ...string) *Resolution`.
- Resolution exposes global and per-section scopes, exact-node identifier bindings, and semantic diagnostics.
- Implemented section-local lookup, unique shared-member lookup, use-site ambiguity diagnostics, recursive/mutually visible let bindings, function parameter shadowing, implicit each scope, caller-supplied builtin names, and explicit section/member declaration bindings.
- Added tests for local and shared bindings, ambiguity, let visibility, function parameters, builtin registration, and explicit access to non-shared members.
- This is an initial name-binding layer, not yet a complete conformance implementation. It intentionally does not diagnose every unresolved name because the intrinsic/predefined identifier inventory is not yet versioned and complete.
- Validation: the first CI attempt caught an unused loop variable at compile time; this was corrected in commit `dc21364`. The corrected current-HEAD workflow is pending. The local container cannot reach GitHub to clone the repository, so local `go test ./...` and `go vet ./...` were not run.


## P3-05 — Section-member dependency graph (2026-11-30)

- Added `semantic/dependency.go`.
- Added `DependencyGraph` and `DependencyNode`; graph edges are derived from the exact identifier binding records produced by P3-04.
- Supports local and shared member references, explicit Section!Member access, nested let initializers, functions, conditionals, collections, records, try/catch and expression-backed types.
- Added Tarjan strongly connected components and `CyclicComponents()`, including self-reference detection.
- The graph is descriptive: cycles are not automatically semantic errors because M member evaluation is lazy and a dependency edge means “may require”, not “always evaluates”.
- Added tests for direct/transitive shape, mutual cycles, self-cycles, explicit cross-section access, let initializer references and nil input.
- Validation: pending GitHub Actions for the latest main commit. No local Go test result is claimed.


## P3-06 — Semantic diagnostics and dependency provenance (2026-11-30)

- Added diagnostic codes MSEM001–MSEM005 for duplicate section, duplicate member, unknown section, unknown member and ambiguous shared-member reference.
- Added SeverityError / SeverityWarning / SeverityInfo. Current implemented semantic findings are classified as errors.
- Preserved existing diagnostic messages and spans for compatibility.
- Added occurrence-level DependencyEdge records containing source AST node, target SectionMember and explicit-access marker. Repeated references remain distinct in Edges while Dependencies stays deduplicated.
- Added tests for stable diagnostic metadata, repeated reference provenance and explicit Section!Member edge provenance.
- Validation: GitHub Actions for current HEAD is pending; no local Go test result is claimed.


## P3-07 — Unified semantic declaration model (2026-11-30)

- Added `semantic/model.go` with `SemanticModel` and `BuildSemanticModel`.
- Model indexes section declarations, each section's first declaration for each member name, and shared-member declarations.
- `Analyze` now obtains diagnostics through the semantic model; `Resolve` exposes the same model through `Resolution.Model` and uses its indexes to construct lexical scopes and section symbols.
- Added tests for forward declaration indexing, shared-member declaration identity, model sharing between Analyze/Resolve and nil input.
- Fixed a recursive return in diagnostic classification discovered while reviewing the P3-06 changes.
- Validation: current-HEAD GitHub Actions result pending; no local Go test result is claimed.

## P3-09 — Structured diagnostics

- `Diagnostic` now carries optional `SectionName`, `MemberName` and `Related` source locations in addition to its stable code, severity, message and primary span.
- Duplicate section/member findings point back to the first declaration. Unknown-member findings point to the containing section declaration. Ambiguous shared-member findings point to all competing shared declarations.
- `Resolution.AllDiagnostics()` merges model and resolver findings in stable first-seen order and deduplicates the same code/span pair. Existing `Analyze` and `Resolution.Diagnostics` APIs remain available.
- New regression tests cover related locations, structured context and duplicate suppression. Current-HEAD CI is pending; no pass is claimed until completion.


## P3-10 — Deterministic semantic model and builtin registry

- Added source-ordered section, member and shared-symbol collections to `SemanticModel`, with defensive-copy accessors. Lookup maps remain available and preserve first-declaration-wins behavior; ordered member traversal retains duplicate declarations for tooling.
- Resolver construction now consumes ordered model accessors instead of ranging over section/member/shared lookup maps.
- Added immutable `BuiltinRegistry` construction with version, descriptor lookup, registration-order access, and validation for empty versions/names and duplicate names.
- Added `ResolveWithRegistry` and builtin descriptor/version metadata on resolved symbols. Legacy `Resolve(program, ...string)` remains supported.
- A registered builtin cannot hide a shared declaration or suppress an ambiguous-shared diagnostic. The project still does not claim a complete official M intrinsic inventory.
- Added tests for deterministic traversal, defensive copies, first-declaration lookup, registry validation/copying, metadata binding, conflict behavior and legacy compatibility.
- P3-09 CI run `46346110723` completed successfully. P3-10 current-HEAD CI validation is pending.


## P3-11 — Normalized type model (initial)

- Added `semantic.Type` and `TypeKind` for unknown, any, null, primitive, nullable, list, record, function and table categories.
- Added `TypeFromAST` conversion for the currently represented AST type nodes. Expression-backed types deliberately normalize to unknown until expression type evaluation is implemented.
- Added directional `IsAssignable` rules for primitive identity, any/unknown handling, nullability, list/table structure, record field presence/optionality/open records, and function parameter contravariance plus return covariance.
- Added stable `Type.String()` formatting and tests for AST normalization, structural types, nullability, record compatibility and function variance.
- This is a type representation and compatibility foundation, not yet expression type inference or a complete M static type checker. Normative compatibility details require further conformance review.
- P3-10 full CI run `46348069320` passed on commit `d7f73e8bf277a9ec46886b52da0cd8f6bb6ef024`. P3-11 current-HEAD CI is pending.


## P3-12 — Expression type inference (initial)

- Added `semantic.InferTypes` and `TypeInference`, which expose inferred types by AST expression identity and a separate inference diagnostic list.
- Implemented conservative inference for numeric/text/logical/null literals, lists, records, let-bound references, if expressions, typed function parameters/returns, direct function invocation, selected unary/binary operators, `as`/`is`, record field/projection access, list item access, and try/otherwise expressions.
- Added MSEM006 type-mismatch diagnostics with source spans, plus a combined `TypeInference.AllDiagnostics` reporting helper.
- Unknown or unsupported names/forms remain unknown; builtin signatures are not guessed. This is an initial inference layer, not a complete M type checker or evaluator.
- Validation: GitHub Actions for the current HEAD is pending.


## P3-13 — Named-argument-aware invocation inference (2026-11-30)

- Corrected function-call type inference to associate named arguments with parameters by their declared names rather than their source-order positions.
- Positional arguments are assigned to the next parameter not already supplied by a named argument.
- Unknown and duplicate argument names are left to parser/semantic argument validation; this inference pass does not invent a binding or emit misleading parameter-type errors for them.
- Added regression coverage for reordered named arguments and mixed named/positional arguments.
- Validation is pending for the resulting main-branch commit; no local test result is claimed.


## P3-14 — Required-parameter-aware invocation validation (2026-11-30)

- Corrected invocation validation to check whether each required parameter was actually supplied, rather than comparing only the total argument count with the number of required parameters.
- This closes a false-negative case where a call supplied only an optional parameter by name while omitting a required parameter.
- Optional parameters may still be omitted. Excess positional arguments are diagnosed separately.
- Added regression tests for omitted required parameters masked by named optional arguments and valid optional-parameter omission.
- Validation: GitHub Actions pending; no local Go test result is claimed.


## P3-15 — Named invocation argument validation (2026-11-30)

- Added MSEM007 (`DiagnosticInvalidInvocation`) for invocation argument binding errors.
- Function calls now diagnose unknown named arguments and parameters supplied more than once, including collisions between positional and named arguments.
- Invalid arguments are not rebound to arbitrary parameters, preventing misleading downstream parameter-type diagnostics.
- Added regression tests for unknown names, repeated named arguments, and positional/named collisions.
- Validation: GitHub Actions pending; no local Go test result is claimed.


## P3-16 — Function parameter declaration validation (2026-11-30)

- Added MSEM008 (`DiagnosticInvalidFunctionSignature`) for duplicate formal parameter names.
- Function type inference now validates parameter-name uniqueness while constructing the callable signature.
- Added a regression test covering duplicate parameter declarations.
- Validation: GitHub Actions pending; no local Go test result is claimed.


## P4-01 — Runtime value model (2026-11-30)

- Added the dependency-free `runtime` package and tagged `Value` representation for null, logical, exact rational number, text, list, record, function, type and error values.
- Number storage uses `math/big.Rat`; constructors and accessors copy rational values to prevent accidental mutation through shared pointers.
- Lists and records preserve insertion order and return defensive slice copies. Record construction rejects duplicate field names.
- Type values retain a deep copy of the semantic type descriptor. Error values preserve both a message and structured reason value.
- Added unit tests for constructors, accessors, defensive-copy behavior, duplicate record fields and nested type copying.
- This commit establishes value representation only. Environments, closures, thunks, evaluator semantics, numeric operators and standard library functions remain future runtime work.
- Validation: latest GitHub Actions run is pending; no local Go test result is claimed.


## P4-02 — Lexical runtime environments (2026-11-30)

- Added `runtime.Environment` with parent-linked lexical scopes, local definitions, parent lookup, and child-scope shadowing.
- Names are case-sensitive. Defining an existing local name is rejected, while defining a name already present in a parent scope is valid shadowing.
- Added declaration/initialization slots for mutually recursive binding setup. A declared-but-uninitialized local binding shadows its parent and produces a distinct error; each slot can be initialized exactly once.
- Added deterministic local-name inspection and explicit errors for unknown, duplicate, uninitialized, and repeated initialization cases.
- Scope tables and binding slots synchronize concurrent access. Runtime values remain immutable-by-convention; mutable state inside native callables is outside the environment's synchronization contract.
- This is an eager binding store and recursive-declaration foundation, not lazy evaluation: thunk memoization, cycle detection during evaluation, and M let-expression execution remain future milestones.
- Added tests for parent lookup, shadowing, case sensitivity, duplicate definitions, recursive declaration setup, uninitialized shadowing, deterministic inspection, and nil receivers.
- Validation: GitHub Actions for this change is pending; no local Go test result is claimed.


## P4-03 — Lexical closures (2026-11-30)

- Added `runtime.Closure`, pairing an M function AST node with the lexical environment captured when the function value is created.
- Function invocation creates a fresh child environment, binds positional arguments to declared parameters, and evaluates the body through the narrow `ExpressionEvaluator` interface.
- Omitted optional parameters are bound to M null. Missing required arguments and excess arguments are rejected with a distinct arity error.
- Duplicate parameter names and malformed function nodes are rejected when constructing a closure.
- Captured environments are retained by reference, so closures observe later initialization of declared recursive binding slots.
- Added `ExpressionEvaluatorFunc` for lightweight evaluator adapters and tests for lexical capture, parameter shadowing, optional parameters, arity, duplicate declarations, missing evaluator, and recursive-slot visibility.
- Named argument association, parameter type checks, return type enforcement, and AST evaluation remain responsibilities of later invocation/evaluator milestones; `Callable.Call` currently exposes positional values only.
- Validation: GitHub Actions for this change is pending; no local Go test result is claimed.


## P4-03 validation correction (2026-11-30)

- The first full CI run for the closure milestone exposed a compile error in the test: the test attempted to call `Call` on the `Value` wrapper returned by `FunctionValue`, although `Call` is implemented by `Closure`.
- Corrected the assertion to invoke `closure.Call(nil)` directly. This was a test-call-site error; no runtime API change was required.
- The corrected main-branch CI result is tracked separately and must pass before the closure milestone is considered validated.

## P4-04 — Memoizing lazy thunks (2026-11-30)

- Added `runtime.Thunk` as a delayed computation cell. Construction does not execute the evaluator; the first `Force` performs evaluation and subsequent forces reuse the cached result.
- Both successful values and evaluation errors are memoized, ensuring a failing source expression is not repeatedly evaluated.
- Concurrent callers synchronize on the thunk state and share one in-flight evaluation. The evaluator is invoked at most once.
- Added `EvaluationContext` to track the active thunk chain. Nested evaluations must forward the same context; forcing a thunk already active in that chain returns `ErrCyclicThunk`. Independent callers use independent contexts and wait for the shared evaluation.
- Evaluator panics are recovered and converted to cached errors so a panic cannot leave the thunk permanently in the evaluating state. A nil evaluator returns `ErrInvalidThunk`.
- Added tests for lazy execution, value/error memoization, recursive cycle detection, concurrent single execution, panic recovery and nil evaluator handling.
- This milestone provides the lazy cell primitive. Environment binding integration and full M let/member evaluation remain subsequent work; existing `Environment.Get` is still eager at this point.
- Validation: GitHub Actions for the latest main commit must be checked; no local Go test result is claimed.


## P4-04 CI correction and P4-05 — Lazy environment bindings (2026-11-30)

- The first P4-04 CI run stopped at the formatting stage because a quoted-text expectation in `runtime/thunk_test.go` was emitted with invalid Go escaping. Corrected the literal; the failure occurred before unit tests ran.
- Extended environment bindings to hold either an eager `Value` or a `*Thunk`, without changing the existing eager `Define`, `Declare`, `Initialize`, or `Get` call patterns.
- Added `DefineThunk` for direct lazy definitions and `InitializeThunk` for filling previously declared recursive slots. Both store the thunk without evaluating it.
- Added `GetWithContext`; it resolves lexical scopes as before and forces a lazy binding only after releasing environment/binding locks. `Get` remains the simple entry point and creates a fresh evaluation context.
- Nested lazy evaluators should pass their received `EvaluationContext` to subsequent `GetWithContext` calls. This allows a chain such as a -> b -> a to be identified as cyclic rather than deadlocking.
- Added tests for first-read evaluation, memoization, lazy initialization, parent shadowing, mutually recursive lazy bindings, and memoized failures.
- Remaining limitation: the expression evaluator/let evaluator is not yet wired to pass evaluation contexts automatically. This API is now available for that integration.
- Validation: latest main-branch GitHub Actions run is pending; previous run failed at `gofmt` due to the corrected test literal. Unit tests were skipped in that failed run.


## P4-06 — Initial AST expression evaluator (2026-11-30)

- Added `runtime.Evaluator` with the existing `ExpressionEvaluator` contract used by closures, plus `EvaluateWithContext` for callers that must preserve a lazy dependency chain.
- Implemented null, logical, numeric and text/verbatim literal values, lexical identifier lookup, parenthesized expressions, function-expression closure creation, and function invocation.
- Implemented lazy `let` evaluation: all names are declared before any initializer thunk is installed, so forward references and mutually recursive bindings use one lexical scope. Initializers are evaluated only on demand.
- Invocation supports positional arguments and maps named arguments to closure formal parameters, rejecting unknown names, duplicate supply and missing required parameters. Native callables currently retain the positional-only contract.
- Added regression tests for literal values, unused lazy bindings, forward references, recursive-cycle detection, closure invocation, named-argument mapping and explicit unsupported-expression errors.
- Deliberate scope boundary: arithmetic/logical operators, conditionals, lists, records, field/item access, section members, type operations, error/try semantics and standard-library functions are not implemented by this initial evaluator. Unsupported AST nodes return `ErrUnsupportedExpression`; no placeholder result is fabricated.
- Validation: GitHub Actions for the latest main commit must complete before this milestone is marked validated. The preceding P4-05 run had completed formatting, unit tests and Unicode table verification successfully; its lexer fuzz campaign was still running at the last check.


## P4-07 — Scalar expression evaluation and conditional control flow (2026-11-30)

- Extended the evaluator with `if … then … else …`, unary logical/numeric operators, exact-rational arithmetic, numeric/text relational comparisons, text concatenation, equality/inequality, logical operators, and null coalescing.
- Implemented short-circuit evaluation for `and`, `or`, and `??`; skipped branches and unused operands are not evaluated.
- Added recursive equality for scalar, list, and ordered record values. Relational comparison is currently limited to numbers and text; unsupported operand kinds return a typed runtime error.
- Added explicit errors for type mismatches and division by zero. Unsupported AST forms continue to return `ErrUnsupportedExpression`.
- Fixed a lazy-evaluation context propagation gap: evaluator-driven closure invocation now forwards the active `EvaluationContext` into the function body. The existing positional `Invoke` API remains available and creates an independent context.
- Added regression cases for operator precedence, exact division, unary operators, comparisons, concatenation, structural equality, conditional branch laziness, logical/coalesce short-circuiting, runtime type errors, division by zero, and recursive thunk dependencies through function calls.
- Scope boundary: list/record construction and access, each, type operations, metadata, error/try semantics, native standard-library calls, section-member execution, and complete M comparison/equality rules remain unimplemented.
- Validation: GitHub Actions must pass on the final commit before this task is marked validated. No local Go test result is claimed because edits were applied through the GitHub API.


## P4-08 — Lazy list values and item access (2026-11-30)

- Added a list representation that preserves deferred element computations alongside the existing eager ListValue constructor. Evaluating a list literal creates element thunks without evaluating their expressions.
- Added context-aware list materialization, length inspection and zero-based item retrieval. Selecting one element does not force its siblings; materialization forces elements in order and propagates the first evaluation error.
- Implemented numeric list ranges as compact range descriptors rather than allocating one thunk per element. Range bounds must currently be integral, representable signed 64-bit values, and non-descending; the range is inclusive.
- Implemented list item selection and the optional out-of-range form. Index expressions must be integral signed 64-bit numbers; negative and out-of-range indexes return a dedicated sentinel unless the selector is optional.
- Updated structural list equality to force values through the active evaluation context rather than accidentally treating two lazy lists as empty eager lists.
- Added tests for list literals, laziness of unselected elements, indexing, optional indexing, ranges, materialization, length, and invalid bounds/indexes.
- Current limits: no list concatenation, slicing, list standard-library functions, implicit each transformations, or specification-complete numeric representation/large range indexing. The list API exposes eager List() only for eager values; use ListWithContext for lazy values.
- Validation: the latest main-branch CI run must complete on the final commit. The preceding scalar-runtime run had formatting, unit tests and Unicode table verification successful; the 60-second lexer fuzz campaign was still running, and static analysis had not started at the last observation.


## P4-09 — Lazy record values, field access and projection (2026-11-30)

- Record literals now create ordered field descriptors backed by memoizing thunks; constructing a record does not evaluate field expressions.
- Ordinary and optional field selection force only the requested field. Missing optional fields and optional selection on null produce null; required missing fields return an explicit error.
- Added ordered, context-aware field materialization and integrated it into structural record equality.
- Added record projection that retains the selected source field thunks, preserving laziness and memoization. Optional projection represents absent requested fields as null.
- Duplicate record fields and duplicate projected names are rejected deterministically.
- Implicit field access and projection now resolve the current each parameter _; nested each closures shadow the outer row binding.
- Regression tests cover field selection, optional selection, duplicate fields, full materialization, lazy projection and optional missing projected fields.
- CI validation for the current main snapshot is pending; no pass is claimed.


## P4-10 — Each closures and implicit selectors (2026-11-30)

- Lowered each expressions to ordinary lexical closures with a single implicit parameter named _; the body remains the original AST, so normal closure invocation and lazy dependency-context propagation apply.
- Implemented implicit field selection ([Field], [Field]?) by resolving _ from the active lexical environment.
- Implemented implicit record projection ([[Field]], [[Field], [Other]]?) using the same row binding and the existing lazy projection path.
- Nested each closures receive child environments, so their _ parameter shadows the outer row without mutating or leaking bindings.
- Implicit selection and projection preserve lazy record-field evaluation; unselected fields are not forced.
- Added tests for _ arithmetic, field selection, optional field selection, projection, optional missing projected fields, nested each shadowing, and missing implicit bindings.
- Validation: run #469 passed on the preceding P4-09/list-fix commit 7f532b56; validation for the new P4-10 commits is pending.


### P4-11 — Error and Try runtime (initial slice)

- Status: Initial implementation; semantic conformance and edge-case coverage remain in progress.
- Explicit `error` expressions now raise a typed `*MError` carrying the original structured M error record. A non-record reason is wrapped in a record with a `Reason` field.
- Bare `try expression` returns `[HasError = false, Value = value]` on success and `[HasError = true, Error = errorRecord]` on failure.
- `try expression otherwise fallback` evaluates the fallback only after failure and returns the fallback value directly.
- `try expression catch (e) => ...` invokes the catch closure with the structured error record.
- Explicit M error records are preserved; host/runtime failures are adapted to a Reason/Message record at the try boundary. Errors otherwise continue to propagate through evaluator and thunk paths.
- Regression tests cover successful try, explicit error metadata preservation, division-by-zero capture, otherwise, catch, lazy-binding error capture, and uncaught explicit-error propagation.
- Native callable integration: a native function returning the existing first-class `KindError` value is now promoted into the evaluator error channel. Its Reason and optional Message are exposed through the structured M error record, so `try` can catch native failures consistently with interpreted `error` expressions.
- Regression tests cover native error capture and propagation outside `try`.
- Remaining work: validate exact error-record normalization and field defaults against the language specification; review optional try grammar, lazy error behavior, nested catch behavior, and host-error classification.
- Validation state: regression tests have been added, but no CI status checks are yet reported for the P4-11 commits. The preceding P4-10 workflow run was cancelled during subsequent pushes after formatting, unit tests, and Unicode-table verification had passed; its fuzz and static-analysis stages did not complete.



### P4-12 — Native Runtime API (initial implementation)

- Status: Initial API implemented; compatibility and host-integration conformance remain in progress.
- Added `NativeFunction`, retaining the legacy `Callable` adapter while providing `Invoke(arguments, context) (Value, error)` semantics.
- Added context-free and context-aware native implementation callbacks. Context-aware callbacks receive the active `EvaluationContext`.
- Added named parameter metadata, optional-parameter handling, duplicate/unknown argument checks, arity checks, and optional per-parameter validators.
- Added a concurrency-safe `NativeRegistry` with registration, lookup, deterministic environment installation, duplicate-name rejection, and defensive descriptor copies on lookup.
- Evaluator invocation now binds positional/named arguments for registered native functions and propagates Go errors without encoding them into sentinel values. Native functions returning first-class `KindError` values are also promoted to the M error channel.
- Tests cover host error propagation and `try` capture, named/reordered arguments, optional arguments, arity/type validation, duplicate registration, and context forwarding.
- Registry lookups return isolated descriptor copies so callers cannot mutate registered signatures through a retrieved pointer. Regression coverage verifies this behavior.
- Validation state: P4-12 tests are committed, but the GitHub status/workflow APIs have not reported a CI run for the current HEAD. Do not treat the new API as CI-verified yet.
- Remaining: define a richer declarative M type signature model, decide default-value semantics for optional parameters, add cancellation/deadline policy, and formalize the host adapter contract for Python/Node without coupling those runtimes into the M evaluator.


### P4-13 — Runtime Host API (initial implementation)

- Status: Initial host boundary implemented; production adapter and concurrency conformance remain in progress.
- Added `EvaluationContext` host-context propagation through `NewEvaluationContextWithContext` and `HostContext`, retaining the existing lazy-thunk dependency tracking.
- Added `HostCall` and `HostExecutor` contracts. Calls carry the function name, evaluated M arguments, granted capabilities, and the originating evaluation context.
- Added `HostRegistry` to register named executors, enforce declared capabilities when creating NativeFunction adapters, and prevent new calls after shutdown.
- Host execution receives the Go cancellation/deadline context. Already-cancelled calls are rejected before reaching the executor; executor errors preserve their cause, and executor panics are converted to errors at the adapter boundary.
- Registry shutdown waits for active calls before closing executors implementing `io.Closer`. Concurrent and repeated close calls wait for the same shutdown result; close errors are preserved and returned to every caller.
- Added tests for adapter invocation, capability denial, cancellation, error identity, panic containment, draining in-flight calls, and concurrent/idempotent shutdown.
- Python, Node.js, RPC, and process management are not implemented in the core package; they remain optional implementations of `HostExecutor`.
- Validation state: no CI run has yet been reported for this commit series; local test execution has not been performed through the GitHub editing interface.


## P4-14 — Versioned Host Value Codec (initial)

- Added `runtime/codec.go` with a versioned `HostValue` envelope and a tagged wire representation for null, logical, exact rational number, text, list, record, semantic type, and structured error values.
- Number values cross the boundary as exact rational strings; the codec does not route numbers through JSON floating-point values.
- Encoding explicitly materializes lazy lists and records using the supplied evaluation context, preserving evaluation order and propagating lazy evaluation errors. Decoding creates eager runtime collections.
- Function values are rejected with a typed unsupported-value error. Closures, thunks, and executable Go objects are never serialized as data.
- Added recursive depth/node limits, host-context cancellation checks, duplicate-record-field validation, envelope-version validation, unknown-kind rejection, and strict JSON envelope decoding.
- Added round-trip tests for exact numbers, nested lists/records/errors, semantic types, explicit lazy materialization, unsupported functions, malformed envelopes, and codec limits.
- Status: implementation and focused tests committed to main. Local Go execution and current-HEAD CI have not been run in this editing session; do not treat this as a verified passing build.
- Remaining: run gofmt, go test ./..., go vet ./... and race-focused tests on the exact HEAD; tighten malformed nested-type validation; define stable host function handles and streaming/large-value transport separately; add protocol compatibility fixtures before declaring the bridge stable.


## P4-15 — Host Protocol and Function Handles (initial)

- Added `runtime/host_protocol.go` with protocol-v1 request/response envelopes, invoke/release methods, request validation, and a language-neutral error DTO.
- Added an opaque function-handle registry. Handles use cryptographically random identifiers, refer only to local runtime function Values, and can be explicitly revoked or invalidated by closing the registry.
- Added error classification for cancellation, deadline expiry, unknown handles, closed registries, M errors, and generic host failures. Cancellation remains distinct and is not marked retryable; deadline expiry is marked retryable.
- Protocol arguments use the existing versioned HostValue envelope, retaining exact-number text rather than JSON floating point.
- Added tests for request validation, JSON round-trip, handle registration/resolution/revocation, registry closure, and error mapping.
- Scope boundary: this is the protocol data model and local handle table, not a transport, remote dispatcher, Python/Node process manager, authentication system, or streaming implementation.
- Status: implementation and focused tests committed to main. Local Go execution and current-HEAD CI have not been run in this editing session.
- Remaining: define dispatcher semantics and request correlation/timeouts; add authorization and per-handle capability binding; define handle lifetime/lease policy; implement a transport adapter and cross-process integration tests; design streaming separately from eager HostValue materialization.


## P4-16 — Transport-neutral Host Dispatcher

- Add a dispatcher that validates protocol envelopes, resolves opaque function handles, decodes bounded HostValue arguments, invokes runtime callables and encodes results.
- Preserve request IDs in responses and propagate Go context cancellation/deadlines into context-aware NativeFunction implementations and lazy result materialization.
- Bind granted capabilities to each function handle and reject requested capabilities outside that grant; reject empty and duplicate capability declarations.
- Support explicit handle release and stable protocol error codes for invalid requests, denied capabilities, unknown handles, cancellation and runtime failures.
- Keep transport, peer authentication, process management, retries, streaming and lease expiry outside this dispatcher milestone.
- Tests cover exact-rational invocation, capability denial, pre-cancelled requests, release and malformed values.
- Validation caveat: repository file API commits do not execute Go tests. Run gofmt, go test ./..., go vet ./... and go test -race ./... against the resulting main commit before treating this milestone as CI-verified.


## Latest continuation — P4-17 Protocol hardening (2026-11-30)

- Added explicit request metadata limits: at most 1024 arguments and 256 capability declarations per protocol request. These limits are checked by envelope validation before argument decoding or function invocation.
- Strengthened response validation: successful responses must contain a valid versioned HostValue; error responses must include both a stable code and a non-empty message.
- Added regression tests for argument/capability limit rejection and malformed response outcomes.
- Changes are committed to main. The GitHub file-editing interface does not execute Go commands; formatting, unit tests, race tests and vet must be run against the resulting HEAD before this hardening is considered verified.
- Remaining: protocol compatibility fixtures, race-focused registry/dispatcher tests, and fuzz/property coverage for arbitrary nested HostValue and HostType envelopes.

- Follow-up hardening: added `ValueCodec.DecodeMany`, sharing one node budget across the entire argument batch; the dispatcher now uses it instead of resetting the codec budget for each argument. Added exact-limit and over-limit regression coverage.


## Latest continuation — Runtime Codec hardening (2026-11-30)

- Added recursive structural validation for decoded semantic type descriptors. The wire decoder now rejects invalid type kinds, missing required children, incompatible/extraneous members, empty or duplicate record field names, empty or duplicate function parameter names, missing function returns, and table types whose row descriptor is not a record.
- Type descriptors now consume the same MaxDepth and aggregate MaxNodes budget as surrounding HostValue trees on both encode and decode. This closes the prior accounting gap where a small `type` value could contain an arbitrarily large nested descriptor tree without consuming the value-node budget.
- Added regression cases for malformed type shapes, aggregate type-node limits, nested type depth limits on both encode and decode, and rejection of unknown nested JSON fields.
- Implementation commits: `f7ee8a15c2bff1a442e844ae3b582ead6e339401` (codec hardening), `b1bdda3fb9e9aa78376da8a69652d77ec24559c8` (codec tests), `5ff5e68295dffc28dd8e5f709ae6f7b49ce6e459` (nested decode-depth and strict-JSON tests).
- Validation caveat: the GitHub contents API was used to commit source and tests; it does not execute Go tooling. A current-HEAD CI result has not yet been confirmed. Do not treat this task as test-passing until the workflow for the resulting main-branch commit succeeds.


## Latest continuation — Host stdio transport and registry concurrency (2026-11-30)

- Added `runtime/host_stdio.go`: a standard-library-only NDJSON adapter over the existing transport-neutral `HostDispatcher`.
- The stdio server processes one JSON request per line and emits one response line per non-empty frame. It does not own or close the input/output streams or the function registry.
- Added an 8 MiB default frame bound, configurable per server. Oversized frames are drained to the next newline and rejected so a following request can still be processed.
- Malformed JSON and oversized frames receive stable transport error responses; unknown JSON fields and multiple JSON values in one frame are rejected.
- Added tests for multiple requests, blank lines, EOF, malformed JSON recovery, oversized-frame recovery, context cancellation, writer failures, and concurrent registry register/resolve/release/close lifecycle.
- New commits: `151d1f06c75b066f2ba2d8977787d2490d6f8a05` (stdio adapter), `d99d1e664bc65f9ee487eb05cbf5e74d5241f860` (stdio tests), `00636270936163585e4bc8be8ec915c73619de72` (registry concurrency tests).
- Important semantics: release prevents subsequent handle resolution; a function value already resolved by an in-flight dispatch is not forcibly interrupted. Registry close revokes all handles and prevents future registration/resolution.
- Validation remains pending: the GitHub contents API commits source and tests but does not run `gofmt`, `go test ./...`, `go test -race ./...`, or `go vet ./...`. No passing CI result is claimed.


- Follow-up documentation: added `docs/HOST_PROTOCOL.md` with the Go setup example, NDJSON framing contract, opaque-handle lifecycle, security boundary and the limitation that context cannot interrupt a generic blocking `io.Reader`. Added regression tests for unknown JSON fields, multiple JSON values per line, and a final frame without a newline.


## Expanded runtime slice — Host client, initial standard library and CI (2026-11-30)

- Added `runtime/host_client.go`: a full-duplex NDJSON Go client with serialized writes, monotonically unique request IDs, pending-call correlation, concurrent callers, bounded frames, strict response decoding, remote error mapping, release support, and connection shutdown that wakes in-flight callers.
- Added `NewHostProtocolClientWithLimit` for a fixed per-connection frame bound. Cancellation abandons the local wait; it cannot retract a request already written to the peer.
- Added `runtime/host_client_test.go`: concurrent round trips (48 simultaneous callers), remote handle release/error mapping, and request deadline behavior using only `net.Pipe`.
- Added `runtime/stdlib.go`: versioned initial module records for Number, Logical, Text, List and Record. Initial functions include exact-rational numeric operations/conversion, logical operations, Unicode-code-point text length and common text operations, list higher-order operations (Transform/Select/Accumulate), and record field helpers.
- Added `runtime/stdlib_test.go`: parser-to-runtime tests for all five modules, higher-order closures, exact decimal conversion and type rejection.
- Added `docs/STANDARD_LIBRARY.md` and expanded `docs/HOST_PROTOCOL.md` with client setup, concurrency and cancellation semantics.
- Extended the canonical `.github/workflows/go.yml` with `go test -race ./...`; it also formats all Go sources, runs `go test ./...`, regenerates and verifies pinned Unicode tables, runs the 5-minute lexer fuzz campaign, and executes `go vet ./...`.
- Updated README and development plan/status. This remains an initial standard-library slice; higher-order list operations currently materialize inputs and return eager lists, and the complete M library is not claimed.
- Validation: workflow has been added, but its run result for the latest commit has not yet been confirmed. Do not treat the tests as passing until GitHub Actions reports success.

- Host client follow-up: added a default 1,024 in-flight request cap to bound pending-call metadata; frame size is fixed at client construction.


## Expanded runtime slice — Sections and tables (2026-11-30)

- Added `runtime/section.go`: `EvaluateProgram` evaluates expression documents or section documents; `EvaluateSection` creates mutually visible lazy member bindings and exports only `shared` members.
- Section member expressions remain unevaluated until referenced. Forward references work; cyclic dependencies surface the existing `ErrCyclicThunk` error. Multiple sections are represented by a record keyed by section name, and `SectionName!Member` resolves through the program scope.
- Added `runtime/table.go`: immutable-by-convention table snapshots with ordered schema, materialized record rows, required/optional columns, and validation for duplicate schema names, missing required fields and unknown row fields.
- Added first-class `KindTable` values and bounded HostValue codec support for table schemas and rows.
- Added initial Table standard-library functions: `FromRecords`, `RowCount`, `ColumnNames`, `ToRecords`, `SelectRows`, `AddColumn`, `Sort`, `SelectColumns`, `RemoveColumns`, `RenameColumns`, and `Distinct`; exposed `Order.Ascending` and `Order.Descending`, and aligned `Table.Sort` with list-based multi-key comparison criteria and an optional comparer.
- Added section, table, standard-library integration, and table codec tests.
- Boundaries at the initial table milestone: rows were materialized and execution was eager. The follow-up now adds synchronous repeatable iterators and lazy filtering/column transformation. Column TypeName remains descriptive metadata rather than full M type enforcement; joins, full transform option semantics, connector paging/back-pressure, and `#table` syntax remain unimplemented. Cross-section references currently use the parsed section-access form; no connector loading or import system is implied.
- Validation: source and tests are committed; formatting, full tests, race tests and vet must pass on the exact HEAD before this slice can be called validated.
- Table follow-up: added ordered projection, simultaneous/swap-safe column renaming, column removal, and stable first-occurrence row de-duplication. Added parser/runtime tests for the corresponding M calls.


## Lazy table execution (2026-11-30)

- Added repeatable `TableIteratorFactory` and `TableRowIterator` contracts with schema validation on consumption.
- Added cancellation-aware `CountRows`, explicit `Materialize`, bounded row materialization, and lazy `SelectRows`, `AddColumn`, and `TransformColumns` pipelines.
- HostValue encoding materializes lazy tables under the codec node budget; row count and ToRecords standard-library operations consume iterators.
- Eager sort, projection, rename, remove and distinct operations now materialize lazy inputs before operating, avoiding silent empty-result behavior.
- Tests cover repeatable source factories, short-circuit predicate execution, transform laziness, cancellation, materialization bounds, codec round trips and composed M expression pipelines.
- Validation remains pending on current main; no test or CI pass is claimed.


## Lazy table execution (2026-11-30)

- Added repeatable `TableIteratorFactory` and `TableRowIterator` contracts with schema validation at consumption boundaries.
- Added cancellation-aware `CountRows`, explicit `Materialize`, bounded row materialization, and lazy `SelectRows`, `AddColumn`, and `TransformColumns` pipelines.
- HostValue encoding materializes lazy tables under the codec node budget; row-count and ToRecords standard-library operations consume iterators.
- Eager sort, projection, rename, remove and distinct operations materialize lazy inputs rather than silently dropping rows.
- Tests cover repeatable traversal, predicate short-circuiting, transform laziness, cancellation, materialization limits, codec round trips and composed M expression pipelines.
- Validation remains pending on current main; no test or CI pass is claimed.


## Relational Table operations (2026-11-30)

- Added `Table.NestedJoin` for multi-key matching with Inner, LeftOuter, RightOuter, FullOuter, LeftAnti and RightAnti join kinds.
- Added `JoinKind` enumeration module and `Table.ExpandTableColumn` for flattening nested join results.
- Added direct runtime tests for duplicate matches, unmatched outer rows, anti joins, and M-level NestedJoin/ExpandTableColumn integration.
- Historical note: the initial pairwise algorithm was superseded by P5-09 hash indexing for supported scalar keys. Inputs remain materialized; streaming joins, comparer/culture options and full M join conformance remain open.
- Current validation status is pending; no test pass is claimed until CI results are available.


## Table grouping and nested aggregation (2026-11-30)

- Added `Table.Group` with multi-column keys, global grouping and contiguous `GroupKind.Local` grouping.
- Aggregation callbacks receive a materialized subgroup table; output schema preserves key column metadata and optional aggregate type labels.
- Added `GroupKind.Global` / `GroupKind.Local` module values and exposed `Table.AggregateTableColumn` to replace nested tables with computed aggregate columns.
- Added runtime and M-expression tests for global/local grouping, group counts, nested aggregation, and invalid inputs.
- Grouping and nested aggregation currently materialize input data; aggregate callback behavior and comparer/type semantics still require broader conformance coverage. CI/test execution remains unverified.


## P5-09 — Hash-assisted joins and global grouping

### Implemented
- Added canonical, unambiguous composite keys for null, logical, exact rational number, and text values.
- Table.NestedJoin builds a right-side hash index for supported scalar keys, retaining source order and many-to-many matches.
- Table.Group uses hash buckets for global scalar-key grouping while preserving first-seen group order.
- Composite/list/record and other unsupported key kinds deliberately fall back to the existing semantic equality path; no stringification-based approximation is used.
- Added regression coverage for canonical keys, unsupported-key fallback, join order, and duplicate matches.

### Boundaries and remaining work
- These operators still materialize both inputs and retain all output/group rows in memory; no spill-to-disk or shared execution budget exists yet.
- Unsupported key kinds and any group containing them use equality scans and can remain quadratic.
- Comparer callbacks, culture-aware equality, and specification-level null/key semantics require conformance fixtures.
- Run gofmt, go test ./..., go test -race ./..., and go vet ./... on this exact commit; validation is pending.


## P5-10 — Cancellation boundaries and Table.Buffer

### Implemented
- Added cancellation checks throughout NestedJoin input indexing, left-row matching, candidate comparisons and unmatched-right processing.
- Added cancellation checks during Group row partitioning and subgroup aggregation, and during nested-table aggregation.
- Added `Table.Buffer` as an eager materialization operation that returns an independent, materialized snapshot.
- Exposed `Table.Buffer` through the M standard library and added direct snapshot and parser/runtime integration tests.

### Remaining
- The current `Materialize(context, 0)` call sites still have no shared evaluation-wide row or memory budget; a per-evaluation budget is the next priority.
- `Table.Buffer` currently has no optional buffering mode or folding semantics. This runtime has no query-folding planner, so it does not claim to reproduce external folding barriers.
- Run gofmt, unit tests, race tests and vet on the exact current main commit; validation is pending.


## P5-11 — Shared evaluation row budget (2026-11-30)

### Implemented
- Added a configurable, evaluation-wide row budget to `EvaluationContext`, defaulting to 1,000,000 row-consumption units.
- Added `NewEvaluationContextWithRowLimit`, `RowLimit`, and `RowsConsumed` for host/runtime configuration and observability.
- Every row yielded through a schema-validating table iterator consumes the same budget. Materialize, CountRows, Table.Buffer, lazy filters/transforms, joins, grouping, nested aggregation and HostValue table materialization therefore share one bound when they reuse the same evaluation context.
- Budget exhaustion returns the stable `ErrEvaluationRowLimit` sentinel and preserves cancellation/deadline errors.

### Validation
- Source and tests are committed through the GitHub file API; this does not execute Go tooling.
- The exact main-branch snapshot still requires gofmt, `go test ./...`, `go test -race ./...`, the pinned Unicode regeneration/fuzz workflow and `go vet ./...`.

## P5-12 — Shared evaluation byte budget and HostValue payload bounds (2026-11-30)

### Implemented
- Added a shared byte budget to EvaluationContext, defaulting to 64 MiB, with host-configurable row and byte limits through NewEvaluationContextWithLimits.
- Added ByteLimit, BytesConsumed and a stable ErrEvaluationByteLimit sentinel.
- ValueCodec now enforces a per-envelope MaxBytes limit (64 MiB by default) on Encode and DecodeMany.
- Successful HostValue encodes charge the serialized envelope size to the shared evaluation byte budget, preventing repeated encodes in one evaluation from bypassing the cumulative cap.
- Added tests for encode/decode payload caps and cumulative byte-budget exhaustion.

### Boundaries
- The codec cap measures the serialized JSON envelope, not Go heap allocation overhead. DecodeMany receives already-materialized HostValue objects, so it cannot prevent allocations performed by an upstream JSON decoder; transport frame limits remain a separate first-line defense.
- Byte accounting is currently applied to HostValue serialization, not every in-memory string/list/record allocation in the evaluator.
- Current-main formatting, unit, race, Unicode/fuzz and vet validation remains pending.


## P5-13 — Relational output-cardinality budget (2026-11-30)

### Implemented
- Join match rows and emitted outer join rows now charge the shared EvaluationContext row budget, bounding many-to-many nested join expansion before output materialization.
- Group creation and emitted aggregate rows charge the same shared budget, bounding high-cardinality grouping.
- ExpandTableColumn and AggregateTableColumn charge produced output rows.
- Added regression tests proving join and group output expansion fails with ErrEvaluationRowLimit instead of growing without bound.

### Boundaries
- The row budget is a conservative work/cardinality budget: source traversal, nested matches, groups and final output each consume units. It is not an exact heap-byte estimator.
- Join hash buckets and group key maps still have per-key allocation overhead; P5-12 byte accounting does not yet cover these internal allocations.
- Follow-up fixes added qualified standard-library aliases, corrected NativeFunction test signatures and join text assertions, and normalized HostValue validation expectations.
- Latest main CI run confirms `go test ./...` and pinned Unicode verification pass; lexer fuzzing, vet and race checks are still running.


## P5-14 — Flat Table.Join (2026-11-30)

### Implemented
- Added the flat Table.Join runtime API and exposed it as Table.Join in the M standard library.
- Reuses the existing multi-key hash-assisted NestedJoin implementation and expands the nested result into a flat left-schema-then-right-schema layout.
- Supports Inner, LeftOuter, RightOuter, FullOuter, LeftAnti and RightAnti join kinds, preserving source order and many-to-many matches.
- Retains both left and right key columns. Duplicate output column names are rejected with an actionable error; rename columns before joining.
- Added direct tests for all six join kinds, output schema/order, duplicate-name rejection and parser-to-runtime M invocation.

### Semantics and boundaries
- This first flat join deliberately requires disjoint left/right output column names; it does not silently invent prefixes or overwrite columns.
- Right-side key columns are retained, matching the explicit two-input schema model used by this runtime.
- The implementation currently materializes through NestedJoin; streaming joins, comparer callbacks, key-equality comparer lists, and full normative M conformance remain future work.
- CI must validate the exact latest main commit; earlier workflow runs were cancelled after subsequent commits and do not count as complete validation.


## P5-15 — Direct flat hash join (2026-11-30)

- Replaced the flat `Table.Join` implementation's `NestedJoin → ExpandTableColumn` pipeline with a direct left-major/right-source-order flat join.
- The direct path builds the scalar-key hash index once, retains semantic equality fallback for composite keys, preserves all six JoinKind behaviors, and emits the final concatenated schema without nested table values.
- Shared row-budget accounting now charges source materialization and final output rows, without separately charging nested match tables and expanded intermediate rows.
- Added exact-budget and many-to-many ordering regression tests.
- Hash-index byte accounting, bounded hash-state allocation, and benchmark evidence remain open. CI validation on the exact latest main commit is required before marking this slice validated.


## P5-16 — Relational hash-state byte accounting (2026-11-30)

- Added conservative, deterministic byte-budget charges for retained hash-index state in flat `Table.Join`, `Table.NestedJoin`, and global `Table.Group`: index base overhead, retained canonical key bytes, bucket/slice overhead estimate, row-index references, and right-match flags.
- Hash maps are no longer pre-sized to the full input row count, avoiding a large unaccounted up-front map allocation.
- Composite-key fallback drops a partially built join index; Group drops its partial global hash index when it switches to semantic equality scans. Charges remain cumulative for allocation work already performed.
- Added byte-budget regression tests for flat Join and Group, plus scalar and skewed-key Join benchmarks.
- The estimate is deliberately conservative and deterministic, not an exact Go heap profiler. Output-record allocation, source materialization, map growth variability and all other evaluator allocations are not comprehensively metered.
- Exact current-HEAD CI validation is pending; benchmark numbers have not yet been collected.


- Follow-up optimization: right-side match flags are allocated and charged only for RightOuter, FullOuter, and RightAnti joins; Inner, LeftOuter, and LeftAnti avoid that unnecessary state.


## P5-17 — Streaming flat Join (2026-11-30)

- Added `Table.JoinLazy`, a repeatable lazy relational plan with independent iterator state per traversal.
- The right/build side is materialized and indexed only on first row consumption; the left/probe side is consumed incrementally and is not eagerly materialized.
- Supports all six JoinKind variants, scalar hash lookup, semantic equality fallback for composite values, stable left-major output ordering, and unmatched right-side tail emission for right/full/right-anti joins.
- Routed eager `Table.Join` through the streaming plan, preserving its materialized API while sharing the streaming execution path.
- Added tests for demand-driven left pulls, right outer unmatched rows, and repeated traversals.
- This is a build-side-buffered hash join, not a fully bounded-memory symmetric streaming join. The right side and its index still need to fit the evaluation budgets.


## P5-18 — Unified eager transforms with lazy iterators (2026-11-30)

- Refactored eager `Table.SelectRows` and `Table.AddColumn` to build on their lazy iterator counterparts and materialize only at the eager API boundary.
- This fixes the prior behavior where calling the eager row transforms directly on a lazy source would inspect the source's empty materialized row slice and silently return an empty result.
- Predicate/generator evaluation now shares iterator cancellation, schema validation, and evaluation row-budget behavior.
- Added regression coverage proving eager APIs consume lazy sources and still return materialized tables.


## P5-19 — Lazy schema/projection operators (2026-11-30)

- Added `SelectColumnsLazy`, `RemoveColumnsLazy`, and `RenameColumnsLazy`.
- Operators preserve column order/metadata, validate unknown and duplicate names at plan construction, and transform records only when consumed.
- Operators compose with existing lazy filter, add-column, transform-column, and Join pipelines without opening the source during planning.
- Added tests for composition, deferred source opening, output values, and schema validation.


## P5-20 — Deferred Group operator (2026-11-30)

- Added `Table.GroupLazy`, a repeatable lazy table plan that defers grouping until the first output row is requested.
- Validates group keys, aggregation names/functions and output schema when constructing the plan.
- Each traversal owns independent iterator state; the source is reopened and grouped independently on repeat traversal.
- The first `Next` currently performs the complete existing grouping operation before yielding its first row. This is explicitly a blocking/deferred operator, not incremental or bounded-memory streaming aggregation.
- Existing shared row/byte budgets and cancellation checks are reused by the grouping implementation.
- Added tests for deferred source opening, first-consumption execution, aggregation output and repeat traversal.
- Incremental aggregate states, byte accounting for retained group row slices/key values, and broader cancellation/error-path tests remain open.



## P5-21 — Allocation-free semantic Join fallback (2026-11-30)

- Removed the per-left-row candidate-index slice used when Join keys cannot be represented by the scalar hash-key encoder.
- Composite/list/record key fallback now scans the already-buffered right side by integer position and invokes the existing semantic row matcher.
- Hashed joins continue to traverse their bucket index; output ordering and all JoinKind behavior are unchanged.
- Added regression coverage for duplicate semantic matches, a non-match, and the absence of fallback candidate storage.
- This removes one avoidable O(right rows) allocation per fallback probe row. It does not change the build-side buffering requirement or claim fully bounded-memory joins.
- Exact-HEAD CI validation is pending.


## P5-22 — Group retained-state byte accounting (2026-11-30)

- Added deterministic byte-budget charges for retained group descriptors, key-value slices, row-slice headers, and each retained row value.
- Charges apply to both global and local grouping, including semantic-equality fallback for composite keys.
- Added a regression test showing repeated rows in a composite-key group stop at the shared byte limit.
- The accounting is a conservative deterministic estimate; Go slice capacity growth and all output-record allocations are not exact heap measurements.
- Exact-HEAD CI validation is pending.


## P5-23 — Incremental Group accumulator API (2026-11-30)

- Added the opt-in `Table.GroupIncremental` execution path and the `TableAccumulator` / `IncrementalTableAggregation` contracts.
- The source is consumed through its row iterator exactly once. Each group retains only key values and accumulator states; source rows are not collected into subgroup slices or materialized subgroup tables.
- Supports global and contiguous-local grouping, stable first-seen output order, scalar hash lookup, and semantic equality fallback for composite keys.
- Reuses cancellation, row-budget, and deterministic group-state byte-budget accounting. Accumulator errors are annotated with row/group and aggregation context.
- The existing `Table.Group` API remains unchanged for arbitrary M aggregation functions that require access to the complete subgroup table.
- Added tests for global/local semantics, composite-key fallback, lazy-source single traversal, row-budget enforcement, and invalid accumulator factories.
- This is an explicit host/runtime API extension; M standard-library aggregate registration and optimized built-in Count/Sum/Min/Max accumulator implementations remain follow-up work.
- Exact-HEAD CI validation is pending.


## P5-24 — Lazy schema transforms in the M standard library (2026-11-30)

- Routed `Table.SelectColumns`, `Table.RemoveColumns`, and `Table.RenameColumns` through their lazy iterator implementations.
- These schema transforms now preserve deferred source consumption and compose with lazy filters/computed columns instead of eagerly walking rows at the standard-library boundary.
- Schema validation and output column ordering remain plan-time behavior; row projection/renaming occurs during iteration.
- Added parser-to-runtime tests proving all three functions leave a lazy source unopened during planning and consume it once on materialization.
- The direct Go eager convenience methods remain available for callers that explicitly need an immediate snapshot.
- Exact-HEAD CI validation is pending.


## P5-25 — Built-in incremental numeric aggregators (2026-11-30)

- Added `CountRowsAccumulator` for row-count aggregation without subgroup retention.
- Added exact-rational `SumColumnAccumulator`, `MinNumberColumnAccumulator`, and `MaxNumberColumnAccumulator`.
- Numeric aggregators skip nulls; empty/all-null numeric groups return null. CountRows counts every row, including rows with null values.
- Non-null non-numeric values and missing columns return contextual errors instead of coercing values.
- Added tests for exact fractional arithmetic, null-only groups, row counts, missing columns, and type errors.
- These are host/runtime accumulator building blocks. Automatic lowering of arbitrary M `Table.Group` aggregation lambdas to these implementations is deliberately not enabled yet.
- CI for the current HEAD is pending.


## P5-25 follow-up — Accumulator retained-state budget (2026-11-30)

- Added the optional `TableAccumulatorMemory` contract. Accumulators can report a deterministic retained-byte estimate without expanding the base accumulator interface.
- `GroupIncremental` charges only positive growth deltas after each `Add`, so custom accumulators remain source-compatible and growing exact-number states are covered by the shared evaluation byte budget.
- Exact-rational Sum/Min/Max accumulators report numerator/denominator storage estimates plus fixed bookkeeping overhead.
- Added a regression test proving a large rational accumulator state trips the evaluation byte limit.
- The estimate is deterministic accounting, not an exact Go heap measurement.


## P5-26 — Lazy Table.Distinct standard-library path (2026-11-30)

- Added `Table.DistinctLazy` and a dedicated iterator that preserves first-occurrence order and defers source consumption until iteration.
- Scalar rows use canonical hash keys; composite rows switch to semantic equality fallback rather than relying on string formatting.
- Retains only distinct rows and accounts retained row/key estimates against the shared evaluation byte budget.
- Routed the M standard-library `Table.Distinct` function through the lazy implementation; the existing eager Go convenience method remains available.
- Added integration coverage for deferred source opening, stable result order, single-pass materialization, and composite-key fallback.
- Exact-HEAD CI validation is pending.


## P5-26 follow-up — Lazy pipeline composition regression (2026-11-30)

- Added a composition regression covering `SelectRowsLazy → AddColumnLazy → TransformColumnsLazy → DistinctLazy`.
- The test asserts that pipeline construction does not open the source and materialization opens it exactly once while preserving distinct output.
- The preceding CI run for commit `1925b9e` passed formatting, all unit tests, and pinned Unicode-table verification; fuzz/static/race stages were still running when the next commit superseded it.


## P5-27 — Streaming Join iterator lifecycle (2026-12-01)

- Made the streaming flat-join iterator's `Close` operation idempotent and cached the underlying source's close error.
- Cached build-side initialization failures so repeated `Next` calls return the original error instead of re-entering a partially initialized iterator.
- A closed join iterator now reports exhaustion on subsequent `Next` calls instead of continuing to consume the probe side.
- Added regression tests for exactly-once source closure, post-close iteration, close-error preservation, and stable initialization errors.
- This hardens early termination and cancellation cleanup; it does not change join buffering strategy, row ordering, or JoinKind semantics.


## P5-27 follow-up — Streaming Join semantic matrix (2026-12-01)

- Added a table-driven regression matrix for Inner, LeftOuter, RightOuter, FullOuter, LeftAnti, and RightAnti joins.
- Fixtures include duplicate keys on both sides, unmatched rows, and deliberately non-sorted key order; assertions cover multiplicity and the established left-major ordering with unmatched right rows appended in right-source order.
- Added a composite List-key case to exercise semantic equality fallback rather than scalar hash-key encoding.
- The first CI attempt exposed a malformed null-kind assertion in the new test itself; corrected it in commit `4b2310e`. Validation of the corrected HEAD is pending.


## P5-28 — Streaming Join build-memory estimation and acceptance (2026-12-01)

- Added the public `JoinBuildMemoryEstimate` result and `EstimateJoinBuildMemory` helper for already-materialized build tables. The estimate separates materialized row references, right-match tracking, hash-index base, distinct hash-key storage, and bucket row-index entries.
- The estimate is deterministic and architecture-independent by design; it is not an exact heap measurement and explicitly excludes source Value payload ownership, map growth slack, allocator classes, and temporary allocations.
- Composite keys report the first fallback row and stop estimating hash bucket state beyond the point where the current executor abandons hash indexing.
- Added byte-budget boundary tests for right-match tracking and hash-index initialization, cancellation coverage during build-side materialization, and benchmark cases for scalar/composite keys with unique and high-duplicate distributions.
- The estimator is an observational planning API only. It does not change build/probe orientation or join output ordering.
- Exact-HEAD CI validation is pending.


### P5-28 follow-up — estimator/runtime accounting reconciliation (2026-12-01)
- Added an exact test comparing the estimator's budget-accounted components against the streaming iterator's actual `EvaluationContext.BytesConsumed` after build initialization. The test explicitly excludes the row-reference estimate because the current runtime does not charge those references to the shared byte budget.
- Expanded join benchmarks with low-selectivity scalar and composite-fallback cases, including a 1,024-row scalar workload. These are measurement workloads, not timing assertions.


## P5-29 — Core List standard-library expansion (2026-12-01)

### Implemented
- Added `List.Contains` and `List.PositionOf` using the runtime's recursive structural equality, including nested list/record values. PositionOf returns the first zero-based match or -1.
- Added order-preserving `List.Distinct` with structural equality fallback and `List.RemoveNulls`.
- Added `List.Sum` and `List.Average` using exact `big.Rat` arithmetic. Both ignore nulls; Sum returns zero for empty/all-null input and Average returns null.
- Added parser-to-runtime integration tests for nested structural values, duplicate preservation, null handling, exact fractions, empty inputs and type errors.

### Boundaries
- These list functions currently materialize finite lists. `List.Distinct` uses a straightforward equality scan (worst-case O(n²)); a hash path can be introduced only for values with a proven canonical representation.
- Optional comparer/equation criteria and non-default occurrence modes are not implemented by this slice.
- Exact-HEAD CI validation is required before this slice is marked validated.


## P5-30 — List range and splice operations (2026-12-01)

### Implemented
- Added count-based `List.FirstN` and `List.LastN` with clamping when the requested count exceeds list length.
- Added `List.InsertRange`, `List.RemoveRange` and `List.ReplaceRange` with zero-based offsets, non-negative integer validation and strict range bounds.
- All operations preserve element order and produce new list values; the source list is not mutated.
- Added parser-to-runtime tests for empty ranges, insertion at the end, replacement with a longer list, oversized take counts, fractional/negative counts and out-of-range spans.

### Boundaries
- FirstN/LastN predicate overloads and lazy-list preservation are not implemented in this slice; finite inputs are materialized through the existing list API.
- Exact-HEAD CI validation is required.


## P5-31 — List set algebra and partitioning (2026-12-01)

### Implemented
- Added `List.Union`, `List.Intersect` and `List.Difference` over a list of lists, with structural equality, stable output order and duplicate elimination.
- Added `List.Split` for fixed-size consecutive partitions; page size must be a positive integer and the final page may be shorter.
- Composite values retained by set operations are converted to eager snapshots to avoid retaining lazy record thunks.
- Added parser-to-runtime tests for multiple input lists, duplicates, nested records, empty intersections/differences, partition tails and invalid arguments.

### Boundaries
- Set operations currently use structural linear scans (quadratic worst-case behavior) and do not yet support equation criteria.
- List.Split and set operations materialize finite inputs; lazy streaming variants remain future work.
- Exact-HEAD CI validation is required.


## P5-35 — Exact integer and combinatoric Number operations (2026-12-01)

- Added `Number.IntegerDivide` with exact rational quotient and truncation toward zero, null propagation, and explicit zero-divisor errors.
- Added `Number.IsEven` and `Number.IsOdd`; non-integral numbers are not classified as even or odd.
- Added exact `Number.Factorial`, `Number.Combinations`, and `Number.Permutations` using `math/big.Int`.
- Combinations and permutations use the documented nullable selection-size arguments; null operands propagate null.
- Added parser-to-runtime integration and invalid-input tests, including negative/fractional inputs, out-of-range selection sizes, and divide-by-zero.
- A deterministic input cap of 10,000 protects factorial/combinatoric execution from unbounded resource consumption. This is an implementation limit, not an M language semantic limit.
- The optional precision argument of `Number.IntegerDivide` remains unimplemented. Exact-HEAD CI validation is pending.


## P5-36 — Text split and delimiter extraction (2026-12-01)

- Added `Text.Split` with exact multi-character separator matching and preservation of empty fields.
- Added `Text.BeforeDelimiter` and `Text.AfterDelimiter` with zero-based occurrence selection from the start or end.
- Added `Text.BetweenDelimiters` with independent start/end occurrence selectors.
- Added the `RelativePosition` module constants `FromStart` and `FromEnd`.
- Added parser/runtime tests for repeated delimiters, trailing empty fields, supplementary-plane Unicode, occurrence selection from either end, and invalid/missing delimiters.
- CI for this exact HEAD must still be checked before declaring the batch verified.


## P5-37 — Record transformation and table conversion (2026-12-01)

### Implemented
- Added `Record.ReorderFields` with positional reordering semantics: unspecified fields retain their original positions.
- Added `Record.TransformFields` for a single transformation pair or a list of pairs, invoking M closures with the field value and supporting `MissingField.Error/Ignore/UseNull`.
- Added `Record.ToTable` and `Record.FromTable` with ordered Name/Value rows and duplicate-name validation.
- Added the `MissingField` module with numeric constants 0, 1, and 2.
- Added tests for pair/list operation syntax, callback execution, positional ordering, null insertion, record-table round trips, invalid operations, and duplicate names.

### Compatibility boundaries
- TransformFields does not yet claim complete error-record, lazy-field, or all optional-argument compatibility.
- Record.FromTable requires a table with Name and Value columns and text Name values.
- Exact-HEAD CI validation is required before marking this batch verified.


## P5-38 — Record inspection and list conversion (2026-12-01)

### Implemented
- Added `Record.FieldCount`, counting declared eager or lazy fields without evaluating field thunks.
- Added `Record.FieldValues` and `Record.ToList`, preserving field declaration order.
- Added `Record.FromList`, accepting either a text field-name list or a record type.
- Added validation for non-text/duplicate field names, unsupported type arguments, and mismatched value/field counts.
- Added M source integration tests for empty records, order preservation, record type construction, and invalid inputs.

### Compatibility boundary
- Record.FromList uses the currently normalized semantic record type; expression-backed/dynamic type forms remain outside the supported type grammar.
- Exact-HEAD CI must complete before this batch is marked fully verified.


## Latest continuation — 2026-12-01 (P5 List expansion)

- Added `List.Repeat(item, count)`: preserves the supplied M value (including null), supports zero count, validates non-negative integral counts, and enforces a documented 10,000,000-element runtime allocation ceiling.
- Added `List.Zip(lists)`: validates a list-of-lists input, zips values by position, and truncates to the shortest input list as required by the operation's positional semantics. Empty outer input and empty inner lists return an empty result.
- Added parser-to-runtime tests for ordinary values, null values, zero counts, unequal list lengths, empty lists, invalid member types, fractional/negative counts, and the allocation boundary.
- Updated the standard-library inventory and README capability summary. The implementation remains pure Go and introduces no external dependencies.
- Validation for this exact snapshot: pending GitHub Actions; do not infer success from prior commits.


## Latest continuation — 2026-12-01 (P6 type values and list slicing)

- Fixed runtime evaluation of `ast.TypeValueExpr`: first-class M type expressions now become runtime `KindType` values through the semantic type normalizer. This addresses the prior CI failure in `Record.FromList(..., type [...])`.
- Added `List.Take`, `List.Skip`, and count-based `List.Range`; the latter accepts an omitted/null count to return the remaining suffix.
- Added runtime tests for primitive, nullable, list, record, and table type values, plus list slicing boundaries and invalid arguments.
- Predicate-based Take/Skip/Range overloads remain explicitly out of scope for this batch.
- CI for the preceding commit `1080124` failed in `TestStandardLibraryRecordFieldInspectionAndListConversion` because `TypeValueExpr` was not handled by the evaluator. The fix is committed in this batch; new CI result is pending.


## P6-39 — Higher-order list generation and text repetition (2026-12-01)

### Implemented
- Added `List.TransformMany`: invokes collection and result closures, flattens nested finite lists in stable encounter order, and annotates callback failures with source/nested indices.
- Added `List.Generate`: supports initial, condition, next, and optional selector functions, emitting the state sequence until condition becomes false.
- Added a 1,000,000-item generation ceiling to prevent non-terminating conditions from exhausting memory.
- Added `Text.Repeat` with non-negative integer validation, a repetition ceiling, and result-size overflow protection.
- Added parser-to-runtime tests for ordinary generation, selector projection, immediate termination, flattening, empty nested collections, callback/type failures, and text repetition boundaries.

### Compatibility boundaries
- List.Generate and TransformMany currently materialize finite results; streaming/infinite list consumption is not implemented.
- The generation/repetition ceilings are runtime resource policies, not M language limits.
- Exact-HEAD CI validation is pending.


## P6-40 — Structured Error standard-library module (2026-12-01)

### Implemented
- Added the `Error` module with `Error.Record`, `Error.Reason`, `Error.Message`, and `Error.Detail`.
- `Error.Record` constructs a structured record with required text Reason/Message fields and an optional Detail field; it does not raise the error until used with the M `error` expression.
- The accessors validate record shape and required text fields, preserve arbitrary Detail values, and read only the requested field from lazy records. Missing optional Detail returns null.
- Added parser-to-runtime tests for record construction, accessors, error raising/catching, detail preservation, and invalid inputs.

### Compatibility boundaries
- This slice implements the core structured error record helpers; it does not claim complete parity for all Power Query diagnostics, host exception categories, or culture-specific error formatting.
- Exact-HEAD CI validation is required before marking this batch verified.


## P6-41 — Runtime Value and Type operations (2026-12-01)

### Implemented
- Added `Value.Is`, `Value.As`, `Value.ReplaceType`, and `Type.Is` to the standard library.
- Added runtime checks for primitive, nullable, list, structural record, function, and table row types.
- List elements are validated in index order; record validation reads only declared fields; table validation checks schema and materialized rows.
- Added parser-to-runtime tests for primitive/nullable/list/record types, optional and open record fields, assignability, successful casts, and invalid type arguments.

### Compatibility boundaries
- `Value.ReplaceType` is currently a validated identity operation because persistent declared-type metadata is not yet represented in runtime values.
- Type checks are strict and do not coerce values. Culture-specific and additional M primitive types remain future work.
- Exact-HEAD CI validation is required before this batch is marked verified.


### P6-41 verification note
- The first CI run was superseded by subsequent documentation commits before the unit-test step completed. A fresh run against the consolidated main-branch state is required; no CI pass is claimed yet.


## P6-42 — Declared runtime type metadata (2026-12-01)

- Added immutable-by-convention declared type metadata to runtime `Value` snapshots, exposed through `DeclaredType` and `WithDeclaredType`.
- `Value.ReplaceType` now validates the value against the requested type and returns a value carrying a deep-copied declared type annotation; the underlying scalar/container representation and diagnostic string remain unchanged.
- Metadata is stored as an immutable deep-copied semantic type pointer, so ordinary `Value` copies preserve it without copying mutexes or mutable runtime state.
- Added tests for metadata retrieval, defensive copying, value preservation, and incompatible replacements.
- Metadata propagation through transformations that construct new values, serialization, and full table-column enforcement remain follow-up work; this batch does not claim complete M type-system compatibility.
- Exact-HEAD CI validation is pending.


## P6-43 — Structural type assignability corrections (2026-12-01)

- Corrected record assignability: an open source record can no longer be assigned to a closed target because the source may contain undeclared fields; a closed source with compatible known fields can still satisfy an open target.
- Corrected function optional-parameter variance: a source function must accept omission whenever the target contract marks a parameter optional; a source accepting an optional parameter can satisfy a target requiring that parameter.
- Added a structural compatibility matrix for lists, tables/row records, nullable values, Any, Unknown, and primitive mismatches, plus focused regressions for open records and optional function parameters.
- Unknown remains permissive in this semantic layer to avoid cascading inference diagnostics; this is an explicit current policy, not a claim that Unknown is equivalent to Any.
- Exact-HEAD CI validation is pending.


## P6-44 — Typed Table column enforcement (2026-12-01)

- Added an optional structured `*semantic.Type` annotation to `TableColumn`; legacy `TypeName` remains available for compatibility.
- `NewTable` now validates present values against declared column types. Optional missing columns continue to normalize to null; this synthesized null is treated as absence by the current row representation.
- Lazy table schemas retain deep-copied type annotations, and the existing validating iterator checks each row as it is consumed. Type mismatches therefore surface during iteration rather than forcing full materialization at construction.
- `Value.Is(value, type table [...])` now checks declared column compatibility and validates rows through an iterator instead of materializing the entire table.
- Added tests for materialized mismatch rejection, lazy per-row mismatch detection, and optional-column normalization.
- This does not yet infer types from M table expressions or automatically infer output types for every table transformation; those remain follow-up work.
- Exact-HEAD CI validation is pending.


## P6-47 — Nullable schema propagation for outer joins

- `Table.JoinLazy` now widens declared column types on the side that can be synthesized as null for left/right/full outer and anti joins.
- Existing nullable types are preserved without double wrapping; untyped legacy columns remain untyped.
- This aligns the output schema with the rows produced by the join iterator, preventing valid unmatched rows from failing typed-table validation.
- Added regression coverage for typed left/right/full outer joins and unchanged inner-join schemas.
- Exact-HEAD CI is pending.
## P6-46 — Lazy Table.TransformColumnTypes

- Added the M standard-library entry point `Table.TransformColumnTypes` with `{ {"Column", type number} }`-style operation parsing and optional culture argument validation.
- Added a lazy conversion pipeline for `number`, `text`, and `logical` primitive types and nullable variants. Number parsing uses exact `big.Rat` values and is culture-invariant.
- Typed output columns are checked by the existing table schema validator as rows are consumed. Conversion errors include row and column context; unsupported target types fail explicitly.
- Culture-specific parsing and date/time, binary, and structured conversions remain out of scope for this slice.
- Exact-HEAD CI is pending; no validation pass is claimed until the workflow for this commit completes.
- CI run [#46551552977](https://github.com/jilieryuyi/go-m/actions/runs/46551552977) exposed an optional-argument edge case: omitted `culture` is normalized to null by the standard-library binder. The handler now accepts null and empty text, while rejecting non-empty culture values until locale-aware conversion is implemented.
## P6-45 — Typed column transformation propagation (2026-12-01)

- Added `Table.AddColumnTypedLazy` for host-side computed columns with structured output types; generated values are validated by the normal lazy table schema iterator.
- Extended `TableColumnTransform` with a structured `*semantic.Type` output annotation. `TransformColumnsLazy` now propagates that annotation and validates transformed cells when consumed.
- Existing untyped `AddColumnLazy` remains source-compatible and delegates to the typed implementation without an annotation.
- Added tests for successful typed add/transform operations and rejection of generated values that violate their declared types.
- M-language `Table.AddColumn` and `Table.TransformColumns` syntax has not yet been extended to accept type arguments; this batch adds the runtime API surface first.


## P6-48 — Streaming local table grouping (2026-12-01)

- Added `Table.GroupLocalStreaming`, a repeatable lazy iterator for `GroupKind.Local`. It buffers only the current contiguous key run plus one lookahead row, so the first group can be emitted without consuming the complete source.
- Routed the M standard-library `Table.Group(..., GroupKind.Local)` path through the streaming implementation. Global grouping continues to use the existing deferred blocking operator; its hash-assisted grouping still requires retaining global group state.
- Added tests for bounded lookahead consumption, group aggregation results, argument validation, and the M expression-to-runtime standard-library path.
- This does not make global grouping streaming, nor does it eliminate memory proportional to the largest single local group. Exact-HEAD CI and `go vet` validation are pending.


## P6-49 — Preserve scalar hash grouping when composite keys occur (2026-12-01)

- Improved Table.GroupIncremental global grouping: scalar keys continue to use the hash index even when other rows contain composite keys that require semantic equality.
- Composite-key groups are tracked in a dedicated fallback index. A composite key no longer disables hash lookup for all scalar keys seen before or after it.
- Preserved first-seen group order and semantic equality checks within each candidate set.
- Added mixed scalar/list-key regression coverage, including repeated scalar and composite keys.
- Memory accounting includes the retained index entry for each composite-key group.
- Exact-HEAD formatting, unit tests, fuzzing and go vet have not yet been confirmed; this change must not be treated as CI-validated.


## P6-50 — Expand exact incremental numeric group accumulators (2026-12-01)

- Added `AverageColumnAccumulator`, computing the arithmetic mean with exact `big.Rat` arithmetic and ignoring null values; empty/all-null groups return null.
- Added `CountNonNullColumnAccumulator`, counting present non-null values independently of their value kind. Missing fields remain errors.
- Both accumulators are usable through `Table.GroupIncremental`; average reports retained-state memory for evaluation-budget accounting.
- Added grouped integration tests for exact fractional averages, null-only groups, non-null counts, and type/missing-column behavior.
- These are host/runtime accumulator APIs; they do not silently replace arbitrary M aggregation callbacks in `Table.Group`.
- Exact-HEAD formatting, tests, fuzzing and `go vet` remain unverified.


## P6-51 — Mixed-key streaming Join indexes (2026-12-01)

- `JoinLazy` now retains hash buckets for hashable build-side keys while storing composite-key rows in a separate fallback row-index list.
- Hashable probe keys inspect only their matching bucket; composite probe keys inspect only the composite fallback list. A composite key no longer disables the hash path for unrelated scalar keys.
- Preserved duplicate-key multiplicity, left probe order, right-side unmatched tracking, and semantic equality checks.
- Extended `JoinBuildMemoryEstimate` and runtime budget accounting to include composite fallback indexes, including composite rows that appear after hashable rows.
- Added mixed scalar/composite join correctness and memory-estimation regression tests; updated the all-composite fallback test to assert the dedicated index.
- Exact-HEAD CI is pending; formatting, unit tests, fuzzing, race detector and static analysis must be verified by the workflow.


## P6-52 — Mixed-key NestedJoin index parity (2026-12-01)

- Extended the dual-index strategy to `Table.NestedJoin`: scalar keys remain in hash buckets while composite-key build rows are tracked in a separate row-index list.
- Composite-key probes compare only against the composite fallback rows; scalar probes continue to use their hash bucket even when the build side contains composite values.
- Preserved nested-table output shape, left row order, duplicate matches, join-kind handling, and semantic equality checks.
- Added a regression test with scalar and list-valued keys interleaved in the same build table.
- Exact-HEAD CI is still running; this change is not marked accepted until formatting, unit tests, fuzzing, static analysis, and race checks complete.


## P6-53 — Fuse consecutive lazy row filters (2026-12-01)

- Consecutive SelectRowsLazy calls now share one source iterator and one fused filter iterator instead of nesting one iterator wrapper per predicate.
- Predicates remain strictly ordered and short-circuit per row. Each predicate maintains its own logical input-row index, preserving nested-pipeline error locations.
- The fused plan remains lazy and repeatable; source iteration starts only when a consumer opens the result.
- Added regression coverage for predicate order, short-circuit behavior, source-open count, and the fused plan shape.
- This is a targeted execution-plan optimization. It does not yet fuse filters across intervening projections or transformations.
- Exact-HEAD CI and static analysis are pending.


## P6-54 — Lazy projection and adjacent projection fusion (2026-12-01)

- Added SelectColumnsLazy to project lazy table rows without materializing the source.
- Adjacent lazy projections are composed into one projection over the original source while preserving requested column order and schema metadata.
- Projection construction does not open the source iterator; source traversal begins only when a consumer requests rows.
- Added tests for laziness, projection composition, column order, and resulting values.
- Projection fusion is deliberately limited to adjacent projections. It does not move projection across filters or transformations, where doing so could change predicate visibility or evaluation behavior.
- Exact-HEAD CI is pending.


## P6-55 — Projection/filter pipeline fusion (2026-12-01)

- Fixed a duplicate SelectColumnsLazy method definition found by CI; the canonical implementation remains in table_projection_lazy.go.
- Consecutive SelectColumnsLazy calls now compose against the original source, preserving requested output order and schema metadata while avoiding stacked projection iterators.
- A SelectRowsLazy immediately after a lazy projection now uses a combined projection/filter iterator. Predicates receive only the projected record, preserving the observable row shape and preventing accidental access to removed columns.
- Subsequent adjacent filters rebuild one ordered predicate chain over the same projected input; tests cover the chained path, laziness, output values, and hidden-column isolation.
- Projection pushdown across arbitrary transformations is intentionally not performed; dependency analysis is required before such rewrites are safe.
- CI is being rerun on the latest commit after correcting the duplicate declaration.


## P6-56 — Execution plan diagnostics (2026-12-01)

- Added `Table.Plan()` to return a detached structured operator tree for the execution pipeline represented by a table.
- Added `Table.Explain()` for deterministic, indented diagnostics suitable for logs and regression tests.
- Current plan nodes identify materialized/lazy sources, composed projections, and fused filter stages; filter nodes report predicate counts while keeping host closures opaque.
- Output schema columns are included at each node. Plan snapshots do not expose mutable table internals.
- This is execution-plan introspection, not a claim of general expression dependency analysis or automatic dead-column elimination. Closure-based predicate dependencies cannot safely be inferred without explicit expression metadata.
- Exact-HEAD CI is pending.


## P6-56 — Execution plan diagnostics (2026-12-01)

- Added `Table.Plan()` to return a detached structured operator tree for the execution pipeline represented by a table.
- Added `Table.Explain()` for deterministic, indented diagnostics suitable for logs and regression tests.
- Current plan nodes identify materialized/lazy sources, composed projections, and fused filter stages; filter nodes report predicate counts while keeping host closures opaque.
- Output schema columns are included at each node. A Project node reports its narrowed output schema; its LazySource child correctly reports the source's original schema. This distinction is intentional and is not column leakage.
- This is execution-plan introspection, not a claim of general expression dependency analysis or automatic dead-column elimination. Closure-based predicate dependencies cannot safely be inferred without explicit expression metadata.
- CI initially exposed an incorrect test expectation that treated the source node's original schema as projection leakage. The regression now asserts both schemas independently. Exact-HEAD CI must pass before this batch is considered validated.


## P6-57 — Adjacent lazy table window fusion (2026-12-01)

- Consecutive host-side `SliceRowsLazy`, `TakeRowsLazy`, and `SkipRowsLazy` windows are now composed into one offset/limit operator over the original source.
- Composition preserves the intersection of row bounds: offsets accumulate with integer-overflow protection; a prior finite limit is reduced by the later offset; exhausted windows collapse to a zero-row window.
- `Table.Plan()` and `Table.Explain()` now expose a single `Window` node with its effective offset and limit, rather than a stack of nested window nodes.
- The fused iterator remains lazy and repeatable; zero-row windows still avoid opening the source.
- Added regression coverage for chained windows, bounded/unbounded composition, exhausted ranges, plan shape, and source-open count.
- These are Go host APIs, not new M standard-library function signatures. Exact-HEAD CI, formatting, unit tests, race checks, and static analysis remain pending; no pass is claimed.


## P6-58 — Table iterator lifecycle and deterministic close (2026-12-01)

- The schema-validating iterator now owns the upstream iterator lifecycle and closes it exactly once on normal exhaustion, source errors, cancellation, row-budget failures, and row-schema validation failures.
- Explicit early `Close` remains supported and idempotent. A subsequent `Next` reports clean exhaustion (or the stored close error) without touching the source again.
- A close failure at normal end-of-stream is surfaced to the caller. When both iteration and close fail, the primary iteration error remains discoverable through `errors.Is`; the close failure is retained as diagnostic context.
- Added lifecycle tests for exhaustion, repeated close, early close, cancellation, shared row-budget exhaustion, source errors, and close errors.
- The lifecycle contract is enforced at the public iterator returned by `Table.Iterate`; internal pipeline wrappers continue to delegate `Close` upstream.
- Exact-HEAD CI is pending; formatting, unit tests, race checks, and vet have not yet been confirmed for this milestone.


## P6-59 — Preserve terminal iterator errors across repeated reads (2026-12-01)

- The public schema-validating table iterator now caches the primary terminal iteration error. Calling `Next` again after a source, cancellation, row-budget, or schema-validation failure returns that terminal error instead of silently reporting clean exhaustion.
- When closing also fails, the first returned error joins both failures so callers can inspect either with `errors.Is`; the primary iteration error remains the terminal error on subsequent reads.
- Normal EOF remains a clean terminal state, except that a failure from the upstream `Close` is returned and cached as the close result.
- Added regression coverage through the streaming Join initialization-error path and a direct primary-error-plus-close-error case.
- Exact-HEAD CI is pending; no validation pass is claimed until the workflow completes.


## P6-60 — Per-traversal Table execution statistics (2026-12-01)

- Added `Table.IterateWithStats()`, which opens a normal schema-validating traversal and returns a live statistics handle for that specific iterator.
- `TableExecutionStats.Snapshot()` reports public-boundary `Next` calls, rows delivered to the consumer, Next errors, closed state, close error text, last error text, and elapsed duration.
- Snapshots are protected by a mutex and may be read while the traversal is active. The iterator itself retains the same single-consumer contract as `TableRowIterator`.
- Statistics intentionally do not claim to measure internal rows scanned or rejected by filters, windows, joins, or other operators. Such per-operator counters require instrumentation at each operator boundary and will be added separately rather than inferred from final output counts.
- Added tests for successful exhaustion, live snapshots, early close, primary iteration errors, and close errors.
- Exact-HEAD CI is pending; no pass is claimed until all workflow jobs complete.


## P6-61 — Operator-level execution counters (2026-12-01)

- Extended per-traversal statistics with detached, race-safe operator snapshots keyed by operator name.
- Instrumented fused Filter, Project+Filter, standalone SelectColumns projection, and lazy Window iterators.
- Filter reports rows entering/leaving the operator, rejected rows, and actual predicate invocations (including short-circuit behavior). Project reports rows read and projected. Window reports rows consumed, skipped, and delivered.
- The observer is attached to the concrete iterator chain created for one traversal. It does not modify the reusable Table plan or share counters across traversals.
- Added an integration test for Project -> Filter -> Window, including short-circuit-safe counters and snapshot map isolation.
- Operator counters are currently implemented for these iterator nodes only; unsupported/opaque host iterators remain visible only through public-boundary statistics.
- Exact-HEAD CI is pending; no pass is claimed until all jobs complete.


## P6-62 — Join and local Group execution counters (2026-12-01)

- Extended per-operator snapshots with Join build/probe rows, candidate pairs, matches, unmatched-left and unmatched-right counts.
- Join build rows count the materialized right/build input; probe rows count left rows pulled; candidate pairs count pairs actually passed to semantic key comparison after hash/fallback candidate selection.
- Unmatched-left counts left rows with no matching build row. Unmatched-right is observable only on join kinds that track build-side matches (right/full outer and right anti); other join kinds do not allocate a match bitmap solely for diagnostics.
- Added counters to contiguous GroupLocalStreaming: source rows consumed, rows assigned to groups, emitted groups, output rows and aggregation invocations.
- GroupLazy remains a deferred blocking/materializing operation and is not represented as bounded-memory streaming. It is not included in this streaming Group instrumentation.
- Added integration tests for right-outer Join and local streaming Group counters.
- Exact-HEAD CI is pending; no full validation claim is made until all jobs complete.


## P6-63 — Stable plan IDs and ExplainAnalyze (2026-12-01)

- TablePlanNode now carries deterministic path IDs (`n0`, `n0.0`, ...), assigned to each detached plan snapshot. IDs are stable for an unchanged plan topology and do not depend on process-global counters.
- Added `Table.ExecuteExplainAnalyze(stats)` to render the plan tree, per-operator observed totals, and public traversal counters in one diagnostic report.
- Operator counters are currently aggregated by operator kind. The report labels that aggregation explicitly and does not copy a kind-level total onto multiple same-kind plan nodes.
- Added regression coverage for stable IDs and lazy Window -> Filter execution counts; the test asserts that the Window limit prevents unnecessary upstream reads.
- Exact-HEAD CI is pending; full validation is not claimed until completion.


## P6-64 — Machine-readable ExplainAnalyze (2026-12-01)

- Added `TableExplainAnalyzeReport` and `Table.ExecuteExplainAnalyzeJSON(stats)` using the Go standard library JSON encoder.
- The JSON report captures a detached plan snapshot and a race-safe statistics snapshot at call time; nil stats are supported and produce a plan-only report with zero-value stats.
- Added JSON validity and report-content regression coverage.
- Fixed the prior ExplainAnalyze test expectation to include the explicit `skipped=0` field. The previous CI failure was an assertion-format mismatch; observed counters themselves matched expected values.
- Exact-HEAD CI is running; validation remains pending.


## P6-65 — Operator timing and versioned diagnostics (2026-12-01)

- Added inclusive wall-clock timing for instrumented Filter, Project, Window, Join, and Group iterator `Next` calls. Timings accumulate per traversal and per operator kind in nanoseconds.
- Timing is inclusive: a parent operator's `Next` may include time spent requesting rows from child iterators. Nested operator timings therefore overlap and must not be summed as disjoint CPU time. No per-node attribution is claimed.
- Added `schemaVersion: 1` to `TableExplainAnalyzeJSON` so downstream tooling can evolve against an explicit report contract.
- Added regression coverage for timing accumulation, snapshot isolation, and the JSON schema version.
- Exact-HEAD CI is pending; no validation pass is claimed until the workflow completes.


## P6-66 — Blocking Group visibility and observer benchmarks (2026-12-01)

- Added `GroupLazy` iterator instrumentation for output groups/rows and inclusive elapsed time. The first `Next` timing includes its deferred blocking build and aggregation work.
- Kept the measurement boundary explicit: current GroupLazy metrics do not claim source-row counts or exact retained heap bytes. Those require instrumentation inside the materializing `Table.Group` implementation.
- Added regression coverage for GroupLazy output counters and elapsed time.
- Added `BenchmarkTableExecutionStatsOverhead` comparing ordinary iteration with `IterateWithStats` for filtered tables at two input sizes; the benchmark reports allocations as well as runtime.
- Exact-HEAD CI is pending; benchmark numbers have not yet been collected or interpreted.


## P6-67 — Blocking Group retained-state diagnostics (2026-12-01)

- Routed `GroupLazy` through the shared internal `groupWithStats` implementation; the public `Table.Group` signature and behavior remain unchanged.
- Instrumented the blocking grouping loop to report `RowsIn` for rows materialized into the grouping phase.
- Added `GroupRetainedRows` and `GroupRetainedBytes` operator counters. They account for retained row values and deterministic group descriptor/key/row-slot estimates at the point those entries are retained.
- The byte counter is an execution-budget-oriented estimate, not an exact heap measurement. It does not include all Go map/bucket allocator overhead, slice capacity growth, or transitive memory reachable from M values.
- Added a regression assertion for a two-group/three-row input: 3 source rows, 3 retained row values, and 296 accounted bytes.
- Exact-HEAD CI, race checks, vet, and benchmark results remain pending; no validation pass or performance conclusion is claimed.


## P6-68/P6-69 — Group hash-index memory diagnostics (2026-12-01)

- Added `GroupHashIndexBytes` to per-operator execution snapshots. It is separate from `GroupRetainedBytes` and accounts for each distinct encoded hash-key entry plus each group-index slot retained in the hash buckets.
- The metric follows the existing deterministic evaluation-budget accounting model; it is not a Go heap profile and excludes allocator capacity growth and runtime map overhead beyond the documented estimate.
- Extended the GroupLazy execution-stat regression: two distinct one-character text keys and three input rows account for 200 hash-index bytes (2 × (4-byte encoded key + 88-byte entry estimate) + 3 × 8-byte index slots).
- Shared memory reservations and early-release semantics are deliberately not introduced until operator ownership and cancellation cleanup can be audited together.
- Exact-HEAD CI is pending; no validation pass is claimed.


## P6-70 — Join build-state memory diagnostics (2026-12-01)

- Added `JoinHashIndexBytes`, `JoinMatchTrackingBytes`, and `JoinFallbackIndexBytes` to operator snapshots.
- The lazy streaming Join records these counters alongside the exact `EvaluationContext.consumeBytes` charging points: the hash-map base estimate, distinct encoded key entries, per-row hash bucket indexes, composite-key fallback indexes, and right-side match tracking.
- Added a deterministic right-outer join regression: two distinct numeric keys produce 264 estimated hash-index bytes and 66 match-tracking bytes.
- These values describe the runtime's deterministic budget model, not actual process heap usage; source row payloads, allocator overhead, and map growth slack remain excluded.
- Exact-HEAD CI is pending; no validation pass is claimed.


## P6-71 — Stable hash-assisted Table.Distinct (2026-12-01)

- Reworked eager Distinct: scalar rows are encoded with the existing exact type-tagged tableValuesKey and deduplicated through a hash index; first-seen row order is unchanged.
- Rows with non-hashable composite values use valuesEqualWithContext against a separate fallback set, preserving structural equality without disabling hashing for unrelated scalar rows.
- Hash index and fallback entries are charged to EvaluationContext using deterministic estimates. These are budget estimates, not heap measurements.
- Added a 2,000-row/100-unique scalar regression and a composite-list equality regression.
- A dedicated streaming DistinctLazy remains the next step; current lazy Distinct still materializes its source before eager deduplication.
- Exact-HEAD CI is pending; no test pass is claimed.


## P6-72 — Streaming DistinctLazy (2026-12-01)

- Added a repeatable `DistinctLazy` iterator that consumes the source incrementally and returns each first-seen row as soon as it is known to be unique; it no longer materializes the full source before deduplication.
- Scalar rows use exact type-tagged hash keys. Composite rows retain a semantic-comparison fallback. State grows with distinct cardinality; this is streaming output, not constant-memory deduplication.
- Added deterministic budget accounting for the hash-index descriptor, unique key entries, and fallback rows.
- Added `Distinct` plan visibility and per-traversal RowsIn/RowsOut, elapsed-time, and retained-index estimate counters.
- Added regressions proving the first output is produced after consuming only the first source row, duplicate rows are skipped correctly, and stats report expected counts and budget estimates.
- Exact-HEAD CI is pending; no validation pass is claimed.


## P6-73 — Incremental Group retained-state diagnostics (2026-12-01)

- `GroupLocalStreaming` now reports retained row slots and deterministic byte estimates at the same points where its evaluation byte budget is charged, including the one-row lookahead boundary.
- The counters describe charged operator state, not Go heap usage. The current model uses 24 bytes per retained row slot and does not attempt to estimate the retained M-value payload or slice allocator capacity.
- Added a regression asserting three input rows produce three retained row slots (72 estimated bytes), three scanned/group rows, and two output groups.
- The prior P6-72 CI run exposed duplicate `DistinctLazy` declarations and an invalid `big.Rat.Int64` test call; both have been corrected in subsequent commits. A fresh exact-HEAD CI run is required before treating the repair as validated.


## P6-74 — Incremental Group execution diagnostics (2026-12-01)

- Added `GroupIncrementalWithStats` while preserving the existing `GroupIncremental` signature and behavior.
- Per-execution statistics now include source rows, groups, output rows, accumulator `Add` and `Result` calls, global group hash-index costs, group descriptor/key costs, and accumulator-reported retained-byte deltas.
- `GroupAccumulatorBytes` is sourced from the optional `TableAccumulatorMemory` contract. It reports only the accumulator's declared deterministic estimate; accumulators that do not implement that interface report zero.
- Byte figures are budget estimates, not heap profiles. They exclude allocator overhead and payload not represented by an accumulator's `RetainedBytes` implementation.
- Added a regression for a three-row/two-group global aggregation, including exact descriptor estimate and operation counts.


## P6-75 — Group iterator lifecycle correctness (2026-12-01)

- Corrected `GroupIncremental` cleanup so source iterator close errors are no longer silently discarded. The stats-enabled API inherits the same behavior because both paths share the implementation.
- If execution and close both fail, both errors are retained through `errors.Join`, preserving `errors.Is`/`errors.As` behavior.
- Added a regression with an empty source whose iterator returns an error from `Close`.
- This is the first lifecycle-hardening step, not yet a repository-wide guarantee; other blocking operators still require an audit.


## P6-76 — ExplainAnalyze execution report (2026-12-01)

- Added `TableExplainAnalyzeResult` and `Table.ExecuteExplainAnalyze`. The API captures `Plan()` before execution, consumes the iterator without materializing rows, and returns the statistics from that exact traversal.
- Partial reports remain available with errors such as cancellation and budget exhaustion. Iterator close failures are joined with the primary error.
- Operator elapsed times are inclusive; nested operator times may overlap and should not be summed as exclusive CPU time.
- Added successful Distinct analysis and cancelled-execution regressions.

- Extended lifecycle cleanup to `Materialize` and `CountRows`: a primary traversal error and a secondary iterator close error are now joined rather than silently dropping the cleanup failure.
- Added a regression for early materialization-limit termination with a failing source `Close`; both error identities remain discoverable.

- Extended the existing text `ExplainAnalyze` output to show accumulator calls, group retained state, group/distinct/join index estimates, fallback estimates, and inclusive operator elapsed nanoseconds. Added a formatter regression.


## P6-77 — Unified Table resource accounting (2026-12-01)

- Added `chargeTableResource`, a shared internal primitive for deterministic retained-state estimates. It validates charge kinds and non-negative values, charges the shared `EvaluationContext` byte budget first, and records operator statistics only after a successful charge.
- Migrated retained-state accounting in streaming Group, GroupIncremental, Distinct, and Join. The public byte-budget semantics and existing per-operator counter categories are preserved.
- Added tests proving successful charges update budget and stats together, failed budget charges update neither, and invalid charges do not mutate the budget.
- Estimates remain deterministic budget accounting, not heap measurements. Other operators and per-plan-node resource attribution remain future work.


## P6-78 — Lazy operator composition (2026-12-01)

- Added `filterProjectTableIterator` for Filter → Project. Predicates continue to observe the full source record; projection occurs only for rows accepted by all predicates. Filter and Project counters remain separately attributable.
- Added `projectDistinctTableIterator` for Project → Distinct. It hashes the projected record, so rows differing only in removed columns still collapse exactly as `SelectColumns(...).Distinct()` requires. It retains stable first-seen order and emits incrementally.
- Added tests for projected distinct semantics, incremental source consumption, plan shape, Filter/Project counters, and output schema.
- These are targeted pipeline fusions, not a general cost-based optimizer. More chains and comparative benchmarks remain open.


## P5-35 — Lazy table pipeline composition and fusion (2026-12-01)

- Added/expanded a fused Filter -> Project iterator. Predicates run against the correct row shape: source rows for Filter -> Project, projected rows for Project -> Filter. Consecutive filters retain source order and per-stage row indexes.
- Added Project -> Distinct fusion. The iterator projects only the selected fields required for output and distinct-key evaluation, preserving first-seen order and structural-equality fallback behavior.
- Added Filter -> Project fusion and operator counters for input/output/rejected rows, predicate evaluations, and elapsed time. `Plan` / `ExplainAnalyze` expose deterministic plan structure and observed operator totals.
- Added regression coverage for projected distinct semantics, streaming first-row production, fused filter/project semantics, and counter behavior. The latest main commits on 2026-12-01 include the Filter -> Project fusion sequence and a follow-up correction to use the runtime text-value constructor in tests.
- Validation caveat: source commits are visible on main, but this continuation has not independently confirmed the exact-HEAD GitHub Actions result. Do not infer a passing test suite from commit creation.

### Next implementation batch

1. Extend safe fusion across adjacent `Filter -> Project -> Distinct` and window boundaries without changing predicate row shape, error order, cancellation, or first-seen semantics.
2. Add plan-level assertions and benchmarks comparing fused and unfused paths for allocations, rows consumed, and throughput.
3. Attribute execution counters to stable plan-node IDs rather than only aggregating by operator kind; preserve the current aggregate view for compatibility.
4. Run `gofmt`, `go test ./...`, `go test -race ./...`, `go vet ./...` and the pinned Unicode/fuzz workflow on the exact final HEAD.

- Follow-up benchmark commit: `9d4ea436f24efe61503b3f8df6771e665c442b5f` adds allocation-reporting benchmarks for Filter -> Project -> Distinct and Project -> Filter -> Distinct full-consumption paths. These are baselines only; no performance claim is made until benchmark results are collected and compared.


## P5-36 — Project -> Filter -> Distinct fusion (2026-12-01)

- Added `filterProjectDistinctTableIterator` for the Project -> Filter -> Distinct pipeline shape. It reads source rows once, projects the requested columns, evaluates predicates against projected records, and performs stable first-occurrence deduplication before emitting rows.
- The fused path avoids materializing intermediate projected/filtered tables and preserves the observable predicate row shape. Filter predicate order, short-circuit behavior, per-predicate row indexes, cancellation checks, exact scalar keys, and composite-value equality fallback are retained.
- Wired the fused iterator into `DistinctLazy` when its input is a filtered projection; the logical plan remains Distinct -> Filter -> Project -> source.
- Added instrumentation wiring for Project, Filter, and Distinct counters/timing, plus tests for plan shape, streaming first output, source consumption, operator counters, and repeatable traversals.
- Validation caveat: implementation and tests are committed through the GitHub contents API. No Go test, race test, vet, or current-HEAD CI pass is claimed until GitHub Actions confirms it.

### Next batch

1. Add a direct fused Filter -> Project -> Distinct path test and compare both operator orderings against an unfused semantic reference.
2. Extend window composition tests across Filter/Project/Distinct boundaries; only push down a window when row-order and predicate semantics prove it safe.
3. Add plan-node-addressable statistics without duplicating aggregate counters or attributing inclusive elapsed time as exclusive cost.
4. Benchmark all pipeline orderings and collect real `ns/op`, `B/op`, and `allocs/op` before making optimization claims.


## P5-37 — Both filter/project/distinct orderings (2026-12-01)

- Added a second fused iterator for Filter -> Project -> Distinct. Its predicate receives the complete source record, while projection and stable first-seen distinct operate on the selected output columns.
- Wired the new path into `DistinctLazy` when the projection directly follows a filtered table. The existing Project -> Filter -> Distinct path remains separate because moving a predicate across projection changes which fields it can observe.
- Added instrumentation for the new fused iterator and a regression test that verifies hidden source-column visibility, projected distinct keys, streaming first output, source consumption, plan shape, and per-operator counters.
- The two orderings now have separate execution paths with explicit semantic boundaries. Window pushdown remains deliberately disabled across filters: `Filter -> Take(n)` and `Take(n) -> Filter` are not generally equivalent.
- Validation is pending for this exact commit until the GitHub Actions workflow completes.

### Next implementation batch

1. Compare both fused orderings against explicitly composed reference pipelines, including predicate errors and cancellation.
2. Test distinct/window order in both directions and retain only transformations proven equivalent.
3. Introduce node-addressable statistics using stable plan IDs while preserving the aggregate-by-kind compatibility view.
4. Run full unit, race, vet, fuzz and benchmark checks before claiming performance improvements.


## P5-38 — Window/Distinct semantic and lifecycle boundaries (2026-12-01)

- Added regressions proving Distinct -> Take(n) and Take(n) -> Distinct are non-commutative, including non-zero offset composition.
- Verified a window above Distinct stops after the requested number of distinct outputs, preserving streaming short-circuit behavior.
- Added source-error propagation while the window is skipping rows, cancellation propagation during offset processing, and close-on-error coverage.
- Added adjacent-window offset-overflow coverage to protect the composition arithmetic.
- No optimizer rewrite is introduced: Distinct and Window remain in their declared order unless equivalence can be established.
- Exact-HEAD GitHub Actions validation is pending; no test pass is claimed until the workflow completes.

### Next implementation batch

1. Add per-plan-node statistics keyed by stable TablePlanNode.ID, while retaining operator-kind aggregates as a compatibility view.
2. Establish an explicit mapping between logical plan nodes and physical iterators, including fused operators; do not infer attribution from operation names alone.
3. Compare fused and reference pipelines for error order, cancellation, and close-error behavior.
4. Run full tests, race, vet, Unicode verification, fuzz and benchmark workflows on the exact final HEAD.


## P5-39 — Stable plan-node execution statistics (2026-12-01)

- Extended each traversal statistics snapshot with a Nodes map keyed by deterministic TablePlanNode.ID, while preserving the existing Operators map unchanged for compatibility.
- IterateWithStats now captures the same logical plan used for node attribution. Operator deltas and inclusive elapsed time are copied to a node only when that operation kind occurs exactly once in the plan.
- When multiple plan nodes share an operation kind, the aggregate remains available under Operators and the operation name is listed in UnattributedOperators. This intentionally avoids assigning an inseparable aggregate to an arbitrary node.
- Added regression coverage for Window, Filter and Project node IDs, detached snapshot behavior, ambiguous repeated operation kinds, and Distinct node data in ExecuteExplainAnalyze.
- Extended text ExplainAnalyze and the JSON report to expose node statistics. Node timings retain the existing inclusive semantics.
- Exact-HEAD formatting, unit, race, vet, Unicode and fuzz validation remains pending; no test pass is claimed from the GitHub contents commits alone.

### Follow-up

1. Add explicit physical-to-logical mappings for repeated same-kind operators and multi-node fusion rather than relying on unique-operation attribution.
2. Expand node statistics to all join/group execution paths where the logical plan exposes those operators.
3. Collect benchmark results and run the complete validation workflow on the exact final commit.


## P5-40 — ExplainAnalyze node metadata and JSON contract (2026-12-01)

- Added NodeOperations to each execution statistics snapshot. Consumers can resolve stable node IDs to operation names even when a node has no observed counters yet.
- ExplainAnalyze text output now labels each node counter with both its stable ID and logical operation, e.g. n0 Window.
- Added JSON regression coverage for Distinct node totals, aggregate compatibility, node-operation metadata, and ambiguous repeated-operation attribution.
- Repeated operation kinds remain in the aggregate Operators view and are listed as unattributed until an explicit physical-to-logical mapping exists.
- Exact-HEAD validation is pending; no test pass or benchmark result is claimed.


## P5-41 — Physical iterator tree and logical-plan candidates (2026-12-01)

- Added PhysicalNodes to traversal snapshots. Each package-owned iterator node receives a deterministic per-traversal physical ID (p0, p0.0, ...), iterator-kind label, represented logical operation kinds, candidate logical node IDs, and an explicit mapping status.
- The physical tree is collected from the concrete iterator graph created by IterateWithStats, not inferred solely from operator counters.
- Added explicit mappings for fused Filter, Project+Filter, Filter+Project, Project+Distinct, both three-stage Project/Filter/Distinct fusion orders, Window, Distinct, Join, Group and supported transform iterators.
- Validating wrappers are transparent in the physical tree. Opaque or unsupported host iterators remain omitted rather than being mislabelled as package-owned physical operators.
- Candidate logical IDs are stable-sorted. A mapping is marked exact only for a one-operation/one-node correspondence. Fused physical iterators that represent multiple logical operations are marked candidate even when each operation has a unique candidate; repeated same-kind logical nodes are marked ambiguous.
- Added tests for fused two-operation mapping, repeated-node ambiguity and deep snapshot detachment.
- PhysicalNodes are diagnostic topology/candidate metadata; operator counters are not yet split per logical node when one physical iterator represents multiple logical operations. Exact-HEAD CI is pending and no test pass is claimed here.


## P5-42 — Direct logical-node handles for fused operator statistics (2026-12-01)

- Added direct node-targeted counter and elapsed-time update methods. They update the backward-compatible aggregate-by-operation totals and, when supplied, the exact logical node bucket in the same critical section.
- Added immutable operator-to-node handle lookup during iterator instrumentation; handles are attached to fused Filter, Project+Filter, Filter+Project, Project/Filter/Distinct fusion iterators.
- Fused iterators now send each operator's counters through its own logical-node handle rather than relying on a later operation-name attribution pass.
- Added an end-to-end Project -> Filter fusion test asserting independent Filter and Project node totals, including input/output/rejection/predicate counts and aggregate compatibility.
- Repeated same-kind logical operators remain deliberately unattributed until iterator construction can carry an unambiguous per-instance plan identity; no counters are distributed heuristically.
- CI for the exact current HEAD is pending; no full validation pass is claimed yet.


## P5-43 — Join and Group direct node attribution; CI regression repair (2026-12-01)

- Fixed the P5-42 compile regression: helper-method rewrites had also touched non-fused Transform, Distinct and ProjectDistinct iterators. Those paths now use their existing stats API; only iterator types that define per-operation helpers call them.
- Join iterator now carries its logical node handle and attributes build rows, probe rows, candidate pairs, matches and unmatched-side counters directly to that node.
- Blocking Group and local streaming Group iterators carry a logical node handle. Their elapsed, row, group and aggregation counters are written to the exact node when the plan has one unambiguous Group node; deeper group aggregation internals retain the existing aggregate path, which already attributes unique operation kinds.
- Extended end-to-end Join and local Group stats tests to assert node-level totals as well as aggregate totals.
- Exact-HEAD CI is running after the compile fix; do not treat the earlier failed P5-42 run as validation.


## P5-44 — Conservative fused-iterator attribution (2026-12-01)

- Tightened the physical/logical mapping contract: a fused physical iterator representing multiple logical operators is now marked `candidate`, not `exact`, even when each operation kind has one candidate node.
- Reserved `exact` for a one-operation/one-logical-node mapping. Repeated same-kind candidates remain `ambiguous`; unsupported mappings remain `unmapped`.
- Added regression coverage for fused candidate mappings, exact one-to-one mappings, and repeated-operation ambiguity.
- This is a diagnostic-contract correction; it does not change query results or operator execution.
- Exact-HEAD CI is pending.

## P5-45 — Restore fused Project/Filter/Distinct instrumentation build (2026-12-01)

- GitHub Actions run #1272 exposed a compile failure: `filterProjectDistinctTableIterator` called the shared node-attribution helpers but did not declare the `nodeIDs` handle map used by those helpers and assigned by iterator instrumentation.
- Added the missing per-operator logical-node handle field to the fused iterator. This aligns it with the other fused pipeline iterators and keeps counter/timing attribution on the same direct-node path.
- The failure was a compile-time instrumentation wiring defect; no query semantics or optimizer ordering changed.
- Exact-HEAD CI must complete successfully before this repair is considered validated.
 
## P5-46 — Join/Group logical plans and node-stat attribution

- Added explicit logical-plan metadata to lazy Table operators so execution diagnostics describe the operators actually executed rather than treating them as generic lazy sources.
- Join plans now include a Join node with both left and right input subplans. Blocking Group and local streaming Group plans include a Group node and their source subplan; details identify grouping mode, keys and aggregation count.
- Preserved plan metadata when Table values are cloned. Stable node IDs are therefore assigned consistently by Plan() and consumed by the existing Join/Group iterator instrumentation.
- This closes the root cause behind the zero-valued Join/Group node statistics seen in CI: those operators previously had no corresponding logical plan nodes, so no node handle could be resolved.
- Existing end-to-end tests already assert Join and Group node counters; exact-HEAD CI remains the acceptance gate.


## P6-79 — Semantic Join/Group plan descriptions (2026-12-01)

- Replaced numeric Join and Group kind values in logical-plan details with stable semantic labels.
- Join plans now display both sides of each paired key list, so multi-key joins can be diagnosed without inspecting the call site.
- Group plans distinguish global and local grouping explicitly; local streaming retains its dedicated execution-mode description.
- Added plan regressions for full-outer multi-key Join inputs, global Group metadata, and all six Join kind labels.
- This is an explainability/diagnostic improvement; it does not alter join matching, grouping, or optimizer execution.


## P6-80 — Local streaming Group iterator lifecycle (2026-12-01)

- Made the local streaming Group iterator's Close operation idempotent and cached the underlying close error.
- Next now returns exhaustion after Close and does not pull additional source rows.
- Added a regression test covering repeated Close calls, error preservation, and Next-after-Close behavior.
- This aligns the local streaming Group lifecycle with the existing Join iterator contract without changing grouping semantics.


## P6-81 — Repair Group iterator lifecycle regression build (2026-12-01)

- Added the missing closed-state and cached-close-error fields to localGroupStreamingIterator.
- Made the lifecycle regression test self-contained with a dedicated test iterator instead of relying on a helper from another test file.
- The preceding CI failure was a compile-time regression-test/struct mismatch; this correction addresses both reported causes before further Table Engine work.


## P6-82 — Close local streaming Group sources on terminal errors (2026-12-01, CI repair)

- Restored terminal-error cleanup in localGroupStreamingIterator.Next; cancellation is checked before the first source read.
- Cleanup errors are joined with the primary execution error so callers can inspect both causes with errors.Is/errors.As.
- Close drops the retained lookahead row and remains idempotent; evaluation-scoped resource accounting is not refunded.
- This revision addresses the two failing lifecycle assertions from GitHub Actions run #1284.


## P6-83 — Release Join build state on iterator close (2026-12-01)

- Stream Join Close now releases the materialized build table, hash buckets, fallback index, match bitmap, candidate list and current probe row after closing the left source.
- Terminal errors from cancellation, build initialization, probing, key comparison or output construction now trigger immediate Close.
- Cleanup errors are joined with the primary Join error so both causes remain discoverable through errors.Is/errors.As.
- Added a regression test covering combined probe/close errors, exactly-once source closure and retained-state release.
- Exact-HEAD CI is the acceptance gate; no full validation result is claimed in this entry.


## Join iterator lifecycle regression follow-up (2026-12-01)

- The first CI run for the Join terminal-error cleanup regression failed because its fixture started with `haveLeft=true` and a populated candidate list. That path correctly emitted a match without reading the configured failing probe iterator, so the test was not exercising the failure it claimed to cover.
- Corrected the fixture to start before loading a probe row. The next call now reaches the injected source read error, allowing the test to assert that both the read and close errors are preserved and retained build/probe references are released.
- This is a test-fixture correction only; no new runtime behavior is claimed by this follow-up. The exact commit must pass the full CI workflow before validation is considered complete.


## P6-84 — Distinct plan-node resource and counter attribution (2026-12-01)

- Extended the shared Table resource charge helper with an optional logical-node target. Existing call sites remain source-compatible and continue to update the aggregate operator view.
- Distinct iterator statistics now attribute input/output/rejected rows, retained hash/fallback estimates, and inclusive elapsed time to the Distinct logical node when the mapping is unambiguous.
- Wired the Distinct node handle through standalone Distinct and all three fused projection/filter/distinct iterator paths.
- Composite-key duplicate rejection now uses the same node-aware counter path as scalar hash duplicates.
- Extended the Distinct execution-stat regression to assert node-level counters and hash-index estimates match the aggregate operator totals.
- This change improves observability only; it does not change row order, equality semantics, materialization behavior, or resource budget limits.
- Exact-HEAD CI, race, vet, and benchmark validation remain pending; no validation pass is claimed.


## P6-85 — Streaming Group and Join resource attribution (2026-12-01)

- Local streaming Group now records retained-row estimates against its Group logical plan node, in addition to the aggregate operator view.
- Local streaming Group elapsed time is now attributed to the same node handle; previously its row counters were node-aware but timing and retained-state charges were aggregate-only.
- Stream Join now passes its logical node handle into all hash-index, composite-key fallback-index, and right-side match-tracking resource charges.
- Extended execution-stat regressions to compare Group and Join node-level resource estimates with aggregate operator totals. The local Group test also verifies node timing is populated.
- This is diagnostic attribution only. Evaluation byte budgets, retained-state estimates, join matching and grouping semantics are unchanged.
- Exact-HEAD CI and local Go test/race/vet validation remain unverified; no passing test result is claimed.


## P7-01 — Structural type compatibility and cancellable validation (2026-12-01)

- Tightened structural record assignability: a source record with an additional optional field can no longer be assigned to a closed target record, because the field may be present at runtime. Open targets continue to accept that source shape.
- Normalized absent nested list-item, table-row, and function-return descriptors as Unknown during compatibility checks, applying the semantic package's documented permissive unknown-type rule consistently.
- Made recursive Value.Is / Value.As / Value.ReplaceType validation normalize nil evaluation contexts and observe cancellation while traversing lists, records, and tables.
- Extracted table row validation into an incremental helper. It checks schema compatibility before reading rows, avoids full materialization, and preserves iterator-close errors instead of silently discarding them.
- Added semantic compatibility regressions for closed/open records and unknown nested types, plus runtime regressions for cancellation, nil contexts, and table row validation.
- This begins the M type-system compatibility phase; it does not claim complete Microsoft M type semantics. Exact-HEAD Go tests, race, vet, and CI remain unverified.

## P7-02 — M Type reflection library expansion (2026-12-01)

- Expanded the Type module with Type.IsNullable, Type.NonNullable, Type.ListItem, Type.TableRow, Type.RecordFields, Type.FunctionParameters, and Type.FunctionReturn.
- Record-field and function-parameter introspection returns descriptor records containing Type and Optional, preserving declared order and parameter names. Unnamed function parameters receive deterministic argN labels.
- Invalid type values and incompatible type kinds produce explicit errors instead of silently returning empty descriptors.
- Bumped StandardLibraryVersion to 2 because the public intrinsic function surface has expanded.
- Added expression-level tests for nullable/list/table/record/function introspection and invalid argument kinds.
- This adds structural type reflection; expression-backed type construction and complete Microsoft M type semantics remain future work. Exact-HEAD tests, race, vet, and CI are not yet verified.

## P7-03 — Structural M type constructors and runtime inference (2026-12-01)

- Added Type.ForNullable, Type.ForList, Type.ForRecord, Type.ForTable, Type.ForFunction, and Type.ForValue.
- Record/function constructors accept both direct type descriptors and the [Type, Optional] descriptor records returned by reflection APIs, preserving field/parameter order and optionality.
- Type.ForValue now infers primitive, nested list, record, table-schema, and function types; it preserves explicit metadata attached by Value.ReplaceType.
- List inference merges compatible element types, represents null-containing lists with nullable item types, and falls back to any for incompatible heterogeneous elements. Empty lists retain an unknown item type.
- Inference is context-cancellable and bounded by a nesting-depth guard; lazy list and record values are evaluated through the existing EvaluationContext.
- Added constructor, invalid-descriptor, inference, and reflection round-trip tests. StandardLibraryVersion is now 3.
- These constructors cover the currently represented runtime value model; full M type semantics (including all native primitive/type extensions and specification edge cases) remain incomplete. Exact-HEAD Go tests, race, vet, and CI must still be verified.


## P7-04 — Record and table type construction/validation (2026-12-01)

- Extended Type.ForRecord with its optional open-record flag; null/omitted means closed, logical true permits additional fields, and non-logical values are rejected.
- Added a shared schema-name normalizer for TableColumn.TypeName, including primitive, any, null, unknown and nullable primitive labels.
- Type.ForValue now uses the same schema-name normalizer when inferring table row types, avoiding a split between declared Type metadata and textual schema labels.
- Value.Is / Value.As / Value.ReplaceType table checks now validate textual column schema labels as well as explicit semantic Type metadata before scanning rows. Unknown labels remain permissive rather than producing false incompatibility.
- Added coverage for open/closed record construction, invalid open flags, nullable table schema inference, and rejecting a table whose declared text column cannot satisfy a numeric row type.

## P7-05 — Unified M invocation argument binding (2026-12-01)

- Added one shared argument binder for native Go functions and interpreted M closures.
- Positional arguments must precede named arguments; named parameters are resolved by declared name; duplicate, unknown, missing-required and excess arguments are rejected consistently.
- Omitted optional parameters are represented by M null values, including optional parameters between supplied positional/named arguments.
- Evaluator invocation now delegates both callable kinds to the same binder, removing duplicated binding logic.
- Added tests for named optional-parameter omission, native named calls, and invalid positional-after-named ordering.
- StandardLibraryVersion is now 4 because Type.ForRecord's public signature gained the optional open flag.

## P7-04/P7-05 validation boundary

- Source and regression tests have been committed, but exact-HEAD formatting, Go tests, race tests, vet, and GitHub Actions have not yet been observed for these commits. No passing validation is claimed.
- The shared binder applies to NativeFunction and Closure; other third-party Callable implementations retain positional-only invocation unless they expose a future named-argument contract.


### P7-05 follow-up — Optional native argument validation

- Native parameter validators are skipped for omitted optional arguments materialized as null. This matches the optional-parameter contract: omission must not fail a validator intended for supplied non-null values.
- Added a regression test for a required-type validator on an optional numeric parameter when omitted.
- CI initially caught a missing runtime-local semantic type pointer helper in the new type constructor file; the helper was added immediately. The failed run stopped at compilation, before unit tests. A fresh exact-HEAD run is pending.


### P7-05 CI feedback

- The first compile run exposed two package-local helper omissions (typePointer and typeOrUnknown); both helpers are now implemented in runtime.
- The next unit run reached the new invocation tests and found that the native named-call fixture used an environment without the standard library installed. The fixture now uses the standard-library test harness; this was a test setup issue, not a runtime invocation failure.
- Full exact-HEAD CI is being rerun after these corrections.


## P7-06 — Lazy interpreted function arguments (2026-12-01)

- Interpreted M closures now receive argument expressions as memoizing Thunks instead of eagerly evaluated Values.
- An unused argument is not evaluated; a demanded argument is evaluated in the caller's lexical environment and shares the caller's EvaluationContext, preserving cycle detection, cancellation and error propagation.
- Named argument reordering is performed on thunk references, so an unused named argument remains unevaluated.
- Omitted optional parameters are represented by lazy null thunks.
- Closure.InvokeWithContext remains source-compatible for callers supplying already-evaluated Values; it adapts those Values to completed thunks. Added InvokeWithThunks for evaluator-level delayed invocation.
- Native functions intentionally retain eager argument evaluation because their current NativeParameter API has no lazy contract; this avoids silently changing host-function behavior.
- Added tests for unused/demanded argument errors, named lazy arguments, memoized repeated reads and omitted optional parameters.
- Exact-HEAD CI is required to validate this batch; no validation result is assumed from an earlier commit.


## P7-07 — Opt-in lazy native functions (2026-12-01)

- Added `LazyNativeImplementation` and `NativeFunction.Lazy`; host integrations can now explicitly opt into receiving memoizing argument Thunks.
- Added `NativeFunction.InvokeWithThunks`, which preserves the shared EvaluationContext, validates arity and applies each parameter validator only when that argument is forced.
- Evaluator dispatches lazy native functions through the same named/positional argument binder used by interpreted closures. Existing eager and contextual native implementations keep their previous eager behavior.
- Omitted optional arguments are represented as null thunks; unreferenced argument expressions and validators are not evaluated.
- Added tests for unused failing expressions, named lazy arguments, demand-time type validation and error propagation.
- API boundary: the legacy `Callable.Call([]Value)` path cannot represent lazy expressions; lazy native functions must be invoked through the evaluator or `InvokeWithThunks`.
- Exact-HEAD CI status is tracked separately; no success is assumed before the workflow finishes.


## P7-08 — Lazy Record.FieldOrDefault (2026-12-01)

- Added `Record.FieldOrDefault(record, field, optional defaultValue)` using the opt-in lazy-native function contract introduced in P7-07.
- The record and field-name expressions are evaluated only when demanded. The default expression is evaluated only when the requested field is absent; an omitted default produces M null.
- Named and positional arguments share the common thunk binder, and memoization/cancellation/error propagation remain governed by the caller's EvaluationContext.
- Added tests for present fields with failing unused defaults, missing fields, omitted defaults, named arguments, and errors in each demanded argument.
- Bumped StandardLibraryVersion to 5 for the public standard-library surface expansion.
- Exact-HEAD formatting, Go tests, race tests, vet, and GitHub Actions remain to be verified; no validation pass is claimed.


## P7-09 — Lazy List.First and List.Last fallbacks (2026-12-01)

- Replaced the eager `List.First(list)` and `List.Last(list)` registrations with lazy-native implementations accepting an optional `defaultValue`.
- Non-empty lists return the first/last item without evaluating the fallback expression. Empty lists evaluate the supplied fallback; an omitted fallback returns M null.
- Both functions use the shared lazy argument binder, so positional and named calls retain consistent arity, memoization, cancellation and error semantics.
- Added tests for both non-empty and empty paths, named arguments, unused failing defaults, and errors in demanded list/default expressions.
- Bumped StandardLibraryVersion to 6 for the expanded public signatures.
- Exact-HEAD formatting, Go tests, race, vet and GitHub Actions are pending; no validation pass is claimed.


## P7-10 — Lazy List.Single (2026-12-01)

- Added `List.Single(list, optional defaultValue)` to the lazy List intrinsic family.
- A one-element list returns its element; an empty list evaluates the optional fallback (or returns M null when omitted); lists containing multiple elements return an explicit cardinality error.
- The fallback remains unevaluated on the one-element path, including when it contains an error expression. Named and positional calls use the shared thunk binder.
- Added regression coverage for all cardinality branches, named calls, unused failing defaults, and demanded list/default errors.
- Bumped StandardLibraryVersion to 7 for the expanded public standard-library surface.
- Exact-HEAD formatting, Go tests, race, vet and GitHub Actions remain pending; no validation pass is claimed.


## P7-11 — Demand-driven List element access (2026-12-01)

- Refactored the lazy implementations of `List.First`, `List.Last`, and `List.Single` to use `Value.ListLength` and `Value.ListItem` rather than `ListWithContext`.
- First now forces only the first item; Last forces only the final item; Single checks cardinality first and forces its only item only when the length is exactly one.
- For multi-item Single inputs, the cardinality error is returned without evaluating any list element. This prevents unrelated element errors and avoids unnecessary materialization.
- Added regression tests for skipped head/tail elements, demanded single elements, and cardinality checks that must not force list contents.
- Validation remains pending for the exact HEAD; no formatting/test/race/vet/CI pass is claimed.

## P7-12 — Demand-driven List metadata and higher-order iteration

- `List.Count` and `List.IsEmpty` now read list length without forcing element thunks.
- `List.Transform`, `List.Select`, and `List.Accumulate` no longer call `ListWithContext` up front. They demand one item at a time, invoke the callback, then proceed to the next item.
- This preserves left-to-right error ordering and avoids evaluating the unvisited suffix when a callback or demanded element fails.
- Regression tests cover non-forcing cardinality checks and first-item failures that must prevent later-item evaluation.
- Exact-HEAD Go tests, race, vet, formatting, and GitHub Actions have not yet been verified.


## P7-13 — Lazy List slicing views

- Implemented `List.FirstN`, `List.LastN`, `List.Skip`, and `List.Range` as lazy slice views over existing lists.
- Source elements are not forced while constructing the view. A downstream consumer forces only the selected indexes it actually reads.
- Slicing numeric ranges preserves their compact range representation rather than allocating one thunk per element; a billion-element range can be sliced and counted without materializing its values.
- Current signatures support numeric offset/count arguments. Predicate-based `countOrCondition` behavior is not yet implemented.
- `StandardLibraryVersion` is now 8. Regression tests cover lazy selection boundaries and argument validation. Exact-HEAD Go tests, race, vet, formatting, and GitHub Actions remain unverified.

- Implemented `List.FirstN`, `List.LastN`, `List.Skip`, and `List.Range` as lazy slice views over existing lists.
- Source elements are not forced while constructing the view. A downstream consumer forces only the selected indexes it actually reads.
- Slicing numeric ranges preserves their compact range representation rather than allocating one thunk per element.
- Current signatures support numeric offset/count arguments. Predicate-based `countOrCondition` behavior is not yet implemented.
- Regression tests cover lazy selection boundaries and argument validation. Exact-HEAD Go tests, race, vet, formatting, and GitHub Actions remain unverified.


## P7-14 — Lazy reverse views and signed numeric ranges

- `List.Reverse` now returns a lazy view and no longer calls `ListWithContext` on the source list.
- Numeric ranges carry a signed step. Reverse of a range changes the starting value to the former final value and negates the step; list indexing and slicing preserve this direction.
- Billion-element numeric ranges can be reversed, indexed at either end, counted, and composed with FirstN/LastN/Skip without allocating a billion-element list.
- `StandardLibraryVersion` is now 9. Regression tests cover laziness and range composition. Exact-HEAD Go tests, race, vet, formatting, and GitHub Actions remain unverified.


## P7-15 — Unified List iteration and indexed lazy views

- Added `ListIterator` with source-order, one-item-at-a-time traversal, remaining-count reporting, and host cancellation checks.
- `Value.ListWithContext`, `List.Select`, and `List.Accumulate` now traverse through the common iterator.
- Added constant-size indexed list views with optional transformation. `List.Transform`, `List.Reverse`, `List.FirstN`, `List.LastN`, `List.Skip`, and `List.Range` can compose without allocating per-element Thunks for ordinary lists or numeric ranges.
- `List.Transform` now delays both source-item access and function invocation until downstream code requests that index. Billion-item range count and first-item tests cover the no-materialization path.
- `StandardLibraryVersion` is 10. Regression tests have been added but not executed in this environment. Exact-HEAD tests, race, vet, gofmt, and CI remain unverified.


## P7-16 — Lazy list concatenation and zipping

- `List.Combine` and `List.Zip` are now registered standard-library functions.
- `List.Combine` stores source segments plus cumulative end offsets; lookup uses binary search and forces only the requested source element.
- `List.Zip` stores source lists and the minimum input length; each requested result row is built on demand from the corresponding source indexes.
- Both representations integrate with the common list length/item/iterator APIs and can be wrapped by existing lazy views. `List.Combine` can represent a concatenation of two billion-item numeric ranges without expanding the underlying elements.
- Regression tests added; they have not been executed in this environment. `StandardLibraryVersion` is 11. Exact-HEAD tests, race, vet, gofmt, and CI remain unverified.


## P7-17 — Dynamic lazy lists and streaming higher-order combinators

- Added `listGeneratorData`: synchronized append-only cache, demand callback, completion flag, and cached failure. Dynamic indexed access advances the producer only to the requested index.
- `ListIterator` now streams generator-backed lists without forcing a length calculation. `Value.ListWithContext` also materializes dynamic lists through the iterator rather than pre-counting them.
- `List.Generate` is demand-driven. `initial`, `condition`, `selector`, and `next` are evaluated as elements are requested, with the existing one-million-item limit preserved.
- `List.TransformMany` now incrementally consumes the outer list and each transformed collection, then computes result values only when requested.
- Dynamic streams compose through `List.Transform`, `List.FirstN`, `List.Skip`, and `List.Range`. `List.First` can stop after the first item; `List.Single` checks at most two items; `List.Last` completes the stream because it needs the tail. `List.Count`, `List.LastN`, and `List.Reverse` necessarily complete unknown-length inputs.
- Added regression tests for laziness, composition, termination, empty/single/multiple values, and error propagation. Tests have not been executed in this environment.
- `StandardLibraryVersion` is 12. Exact-HEAD tests, race, vet, gofmt, and CI remain unverified.



## P7-18 — List-to-Table streaming integration (2026-12-01)

- Added runtime/table_from_records_lazy.go with TableFromRecordsValue and recordsTableIterator.
- Replaced the M standard library Table.FromRecords eager ListWithContext materialization with the Value-based lazy adapter. The existing Go TableFromRecords([]Value) API remains unchanged.
- Schema inference reads the first record's field names without forcing its field thunks. Empty lists produce an empty lazy table.
- Each table traversal opens a fresh positional list iterator. Dynamic-list cached prefixes are reused; later source records are not requested until the table iterator needs them.
- Each consumed record has its lazy fields forced in declaration order, is converted to a materialized record, and then passes through the existing schema-validating TableRowIterator wrapper.
- Added tests for lazy field forcing, deferred source-tail errors, repeatable traversal, invalid later records, and M-level composition through Table.SelectRows and Table.RowCount.
- StandardLibraryVersion is 13.
- Validation not yet performed on this exact commit: gofmt, go test ./..., go test -race ./..., go vet ./..., and CI are unverified.
- Remaining: budget propagation audit, cancellation/Close lifecycle tests, broader Table operator composition, heterogeneous/missing-field semantics, and M specification conformance.

## Project-wide progress reporting requirement (2026-12-01)

- Added docs/DEVELOPMENT_RULES.md as the durable development contract: complete capability-chain delivery, no patch fragmentation for its own sake, required quality gates, and mandatory end-of-batch reporting.
- Added docs/PROJECT_PROGRESS.md with a capability-weighted provisional baseline: approximately 38% whole-project engineering completion (plausible range 33–43%, low confidence). This is explicitly not a claim of 38% M specification compatibility.
- Every subsequent development batch must report whole-project completion separately from current milestone completion, capability-area estimates, remaining work, exact validation state, and the latest commit.

- Follow-up: transient context cancellation/deadline errors in dynamic list production are returned without being memoized as terminal generator failures, allowing a later traversal with a live context to resume. Added a retry regression test.

- P7-18 workstream progress estimate: approximately 35% (low confidence); the initial lazy Table.FromRecords source adapter and first M-level composition path are in place, while broader operator, budget, lifecycle, and specification validation remain open.

## P7-19 — Lazy list compatibility and cardinality semantics (2026-12-01)

- Removed an invalid variadic slice expansion from the standard-library module literal; list helper functions are installed through the existing module-assembly append path.
- Removed superseded eager registrations that conflicted with lazy List.Zip, List.FirstN, and List.LastN implementations. Restored List.Take as a lazy prefix view so the prior public/tested operation remains available.
- List.Single now uses known list cardinality before forcing any element: empty lists demand the optional fallback, multi-item lists return the cardinality error without evaluating their contents, and one-item lists demand only that item. Dynamic unknown-length lists still inspect at most two positions.
- List.IsEmpty now answers from known list metadata without forcing the first element; unknown-length generated lists retain the demand-driven fallback.
- Corrected the reverse/LastN regression fixture to assert the actual final three elements of a reversed sequence ({3, 2, 1}), rather than an incorrect expectation from the original ascending source.
- Strengthened the cancellation retry fixture so cancellation and recovery both pass through TableFromRecordsValue, then consume a row through the resulting table iterator.
- No public standard-library inventory expansion was made in this repair batch; StandardLibraryVersion remains 13.
- Whole-project estimate remains approximately 38% (low confidence); P7-18 remains approximately 35% pending its broader budget, lifecycle, operator-composition, and M-conformance acceptance.
- Validation on source commit a2fb09fab0c9f19cb99e3eac45df8d3849a59f8c: GitHub Actions run #1478 has passed formatting, go test ./..., and pinned Unicode table regeneration. The five-minute lexer fuzz campaign is still running; go vet ./... and go test -race ./... have not yet run. These results do not apply to subsequent documentation-only commits until their exact-HEAD workflow completes.


## P7-20 — Table.FromRecords schema options and iterator lifecycle (2026-12-01)

- Added optional M parameters `columns` and `missingField` to `Table.FromRecords`; the original public Go helper remains source-compatible and delegates to the default behavior.
- Implemented explicit column-name lists, default `MissingField.Error`, and `MissingField.UseNull`; `MissingField.Ignore` is rejected as required by the published M contract. Typed table-value columns are not implemented yet.
- Explicit columns establish the table schema without probing the source list. Row production selects only schema columns through `FieldWithContext`, so unselected lazy field thunks are not forced and extra fields are ignored.
- Missing selected fields fail on demand by default or become null under `MissingField.UseNull`. Schema columns are marked optional only for that mode.
- `recordsTableIterator.Close` is now terminal and idempotent; `Next` after close returns exhaustion. A closed traversal does not affect a newly opened independent traversal.
- Added direct runtime tests for close/reopen behavior, required/missing fields, UseNull normalization, and lazy selected-column projection; added M-level calls using `MissingField.UseNull` and explicit columns.
- Bumped `StandardLibraryVersion` from 13 to 14.
- P7-18 remains incomplete: row/byte budget audit, broad Table operator composition, and full specification conformance remain open.
- Whole-project estimate remains approximately 38% (range 33–43%, low confidence); P7-18 workstream estimate advances provisionally to approximately 45% (low confidence).
- Exact final source commit before this documentation update: `e991b3e23825cae7bc842b359be2edb98f94e15b`. Its GitHub Actions run was queued when last inspected; no formatting, test, race, vet, or CI pass is claimed for this exact source snapshot yet.


### P7-20 follow-up — typed table schemas

- Extended the optional `columns` argument to accept a `type table [ ... ]` value as well as a list of column names.
- Table row record fields now preserve declared semantic types and optional-field metadata; the existing lazy row validator checks values against the declared column types as rows are consumed.
- Added M-level regression coverage for typed schema construction with `MissingField.UseNull` and rejection of values that violate a declared column type.
- Remaining P7-18 gaps are resource-budget propagation, broad operator composition, and full conformance; typed table schema input is no longer an outstanding item.


## P7-21 — Shared evaluation context through table type validation (2026-12-01)

- Added an internal context-aware table constructor; the existing public NewTable API remains source-compatible and delegates with a fresh default context.
- The lazy table validating iterator now normalizes each row with the caller's EvaluationContext. Nested type checks therefore share the traversal's cancellation and byte budget rather than silently receiving an unlimited context.
- List type validation obtains dynamic list length with ListLengthWithContext and propagates errors. ListLength itself is now non-evaluating for dynamic generators; explicit generation requires the context-aware method.
- Dynamic list generation now treats ErrEvaluationByteLimit as a transient per-evaluation failure, alongside cancellation/deadline errors. A failed budget attempt is not memoized as a permanent source failure; a later traversal with a larger budget can retry.
- Added a regression test that triggers byte-budget exhaustion inside a generated nested list during typed table row validation, then retries the same source successfully with a larger budget.
- This closes one concrete context/budget escape path. It does not complete the broader audit of source production, field forcing, all operators, or nested table/list materialization.
- Whole-project estimate remains approximately 38% (range 33–43%, low confidence). P7-18 workstream advances provisionally from 50% to approximately 55% (low confidence).
- Baseline commit e02087fbcd28fbf148722b55ff135ba8f11a4a91 passed its complete GitHub Actions workflow. The new source snapshot at 5b192cfa20456e0f399d803cfe5c79d787b79d3e has a workflow queued/in progress; no validation result is claimed for this exact snapshot yet.


### P7-21 follow-up — dynamic list length and consumer-context propagation (2026-12-01)

- Changed ListLength so it reports only statically known lengths and never executes a dynamic generator with an implicit default context. Callers that need the actual length must use ListLengthWithContext, which normalizes and forwards the caller's EvaluationContext.
- Updated List.LastN to calculate dynamic source length with the caller's context. A zero count returns an empty list without forcing the source.
- Updated List.Combine and List.Zip to obtain both the outer list length and each inner list length with the caller's context, allowing dynamic outer and inner sources while preserving cancellation and byte limits.
- Updated runtime value type inference to traverse dynamic list values with ListLengthWithContext and propagate resource/cancellation errors instead of silently inferring an empty/unknown list.
- Added ListIterator.NextWithContext. Lazy List.Transform, List.FirstN, List.Take, List.Skip and List.Range adapters now use the context of the consumer that forces the result, rather than retaining only the context present when the lazy view was constructed.
- Regression tests cover non-forcing ListLength, dynamic List.LastN budget failure and same-source retry, zero-count short-circuit, dynamic List.Combine/List.Zip, type inference budget propagation, and consumer-context inheritance across lazy adapters.
- This is a targeted List-path audit, not a complete audit of every Record/Table source or every operator. Resource accounting across nested structures and all Table operators remains open.
- Whole-project estimate remains approximately 38% (range 33–43%, low confidence); P7-18 remains approximately 55% (low confidence). No percentage increase is claimed for this hardening batch.
- Source commit 14810c7523ffb2ed03e184f5a1c6b44a73207783 passed Go formatting, go test ./..., and pinned Unicode verification. Lexer fuzz is still running; vet and race checks have not run yet. Documentation commit is pending publication after the current validation run.


### P7-21 follow-up — retryable Record thunks (2026-12-01)

- Fixed a cross-cutting memoization issue in Thunk.Force: cancellation, deadline, evaluation row-budget and evaluation byte-budget errors are scoped to the active EvaluationContext and are no longer memoized as permanent source failures.
- A thunk that fails under a restricted/cancelled context returns to the pending state and retains its evaluator. A later caller with a live context or sufficient budget can retry; successful values and genuine source errors remain memoized.
- Added regression coverage for byte-budget, row-budget and cancellation failures followed by successful retry, including verification that the successful retry is memoized.
- This is a shared primitive fix that benefits lazy Record fields and other thunk-backed values. The broader Record/Table nested materialization and operator audit remains open.
- Overall progress remains approximately 38% (range 33–43%, low confidence); P7-18 remains approximately 55%. No overall percentage increase is claimed.
- Exact current source HEAD: 2e37457e66167b069fc2f78637933645eff313fe. CI run 46638262636 was in progress at documentation time; only the exact run's completed steps may be reported as passing.


### P7-21 follow-up — lazy Record.ToTable (2026-12-01)

- Changed Record.ToTable from eager field materialization to a repeatable lazy table iterator. Table creation reads only record shape/field names; each row forces only its corresponding field when consumed.
- The iterator uses the active consumer EvaluationContext for cancellation and field thunk forcing. The standard validating table iterator continues to enforce shared row budgets and closes the source on exhaustion/error.
- Added regression coverage proving construction forces no field, reading row one forces only field one, and reading row two then forces field two. Updated row-count coverage to use CountRows because RowCount intentionally reports only already-materialized rows.
- This improves Record-to-Table memory behavior and makes field evaluation demand-driven. Record.FromTable still materializes by design; broader Record/List/Table conversion and all operator paths remain under audit.
- Overall project estimate remains approximately 38% (33–43%, low confidence); P7-18 remains approximately 55%. No overall percentage increase is claimed.
- Source HEAD during documentation update: 09004fb002992e4b4331b86b885747aa4db69480. Its exact-HEAD workflow is pending; no CI success is claimed yet.


### P7-21 follow-up — lazy Record transformations (2026-12-01)

- Added a record-field descriptor helper that exposes names and thunks without forcing values. Materialized fields are adapted to constant thunks.
- Record.ReorderFields now rearranges field descriptors and returns a lazy record; reordering and MissingField.UseNull construction do not evaluate source field values.
- Record.TransformFields now validates operation metadata and missing-field policy up front, then defers selected field evaluation and transformation until that output field is read. Unselected fields retain their original thunks. Transform errors are contextualized and follow thunk retry/memoization rules.
- Added regression coverage for no evaluation during reorder/transform construction, targeted field access, and selected transformation results.
- Record.FromTable remains eager at its table traversal boundary because it must validate all names and duplicate keys; revisit only with a streaming validation/cache design that preserves repeatable table semantics and shared budgets.
- Overall estimate remains approximately 38% (33–43%, low confidence); P7-18 remains approximately 55%. No overall percentage increase is claimed.
- Code/test HEAD: 3e4a7e0e79a9397613ca827d91fe8bce27118e6f. CI for this exact source commit is pending; format has passed and unit tests are in progress at documentation time.


### P7-21 follow-up — lazy Record/List conversion and formatting (2026-12-01)

- Record.FieldValues and Record.ToList now return a lazy list backed by the source record field thunks. Creating the list evaluates no field; indexing or iterating forces only the requested field and uses the consumer EvaluationContext through the existing ListIterator/Thunk path.
- Record.ReorderFields and Record.TransformFields preserve field thunks; selected transforms execute on demand. Record.ToTable remains row-lazy. Record.FromTable remains eager because it must validate duplicate names and all rows before constructing a valid Record.
- Value.String now renders finite lazy records and lazy lists as their diagnostic values by materializing them with a fresh default EvaluationContext; if evaluation fails, it retains the lazy diagnostic marker. This preserves existing test/debug output conventions, but callers needing cancellation/error handling must use explicit context-aware accessors rather than String.
- Regression tests cover lazy FieldValues/ToList field access, lazy transform/reorder, and lazy Record.ToTable traversal.
- CI investigation found and fixed the introduced issues: rational test assertions now use RatString; lazy Record and lazy List String formatting preserves the established readable representations. On code HEAD 5fcbef3, format, unit tests and Unicode checks passed; Fuzz was still running and Vet/Race had not started at documentation time.
- Overall project estimate remains approximately 38% (33–43%, low confidence); P7-18 remains approximately 55%. No overall percentage increase is claimed.


### P7-22 — Record/List/Table conversion completion slice (2026-12-01)

- `Record.FromList` now validates the field-name shape and duplicate names without forcing known-length lazy list elements, then returns a lazy Record whose fields retrieve the corresponding list item on demand using the consuming EvaluationContext. Dynamic generator lists still need their length discovered before record construction, so length discovery may consume/cache the generator.
- `Record.FromTable` now traverses the table iterator directly instead of first materializing a second table snapshot. It validates Name/Value rows, duplicate field names, context cancellation and row budgets while streaming; it closes the iterator on success and all error exits. The resulting Record is materialized because duplicate-name validation must complete before a valid Record can be returned.
- Added regression tests for lazy Record.FromList field forcing, successful streaming Record.FromTable, and early stop/close on duplicate names.
- Latest source commit `f4f9d58` passed Go formatting, `go test ./...`, and Unicode-table verification in Actions; Fuzz was still running at documentation time, with Vet and Race pending.
- Overall project estimate remains approximately 38% (33–43%, low confidence); P7-18 remains approximately 55%. No overall percentage increase is claimed.


### P7-23 — Lazy Table.ToRecords list adapter (2026-12-01)

- `Table.ToRecords` now returns a lazy M list backed by the table's repeatable row iterator instead of eagerly materializing every row at function invocation.
- The list generator caches produced rows, so repeated access to an already-read index does not reopen or re-execute the table pipeline. New indexes advance the same iterator.
- Iterator failures caused by cancellation/deadline or evaluation-byte limits remain retryable: the adapter closes the failed iterator, opens a fresh traversal, and replays the already-cached prefix before continuing. This relies on the existing TableIteratorFactory repeatability contract.
- Added tests proving construction opens no iterator, first access reads only the requested prefix, cached accesses do not reopen the source, and cancellation can be retried without losing list position.
- Code/test commits: `e47a458` and `f4c84a2`. The workflow for the code commit was cancelled by the subsequent test commit; the exact latest workflow `46643278765` was pending at documentation time. No CI pass is claimed.
- Overall project estimate remains approximately 38% (33–43%, low confidence); P7-18 remains approximately 55%. No overall percentage increase is claimed.


### P7-23 verification follow-up — lazy Table.ToRecords compatibility (2026-12-01)

- The first CI run after switching `Table.ToRecords` to a lazy list exposed callers/tests that used `Value.List()` (materialized-list-only accessor) and expected eager row-budget charging at list construction. These were updated to use `ListWithContext` at the consumption boundary and to pass the consuming EvaluationContext, which is required for lazy evaluation and correct shared budget accounting.
- Updated coverage includes table iterator sort/transform consumers, Distinct/Take and window slicing, plus lazy ToRecords-specific tests.
- Exact latest code/test commit `93dc748` was queued/running in Actions at the time of this update; previous exact code/test run `87c9355` failed on the context-accounting assertion in `TestTableSliceRowsLazyConsumesOnlyRequestedWindow`, now corrected. No green CI claim is made until the latest exact commit completes.
- `Table.ToRecords` remains lazy by design; callers requiring a concrete Go slice must explicitly call `ListWithContext` with the active evaluation context.


## P7-24 — Lazy Table.Column budget recovery

- Unified dynamic-list transient error classification with the thunk retry policy, including row-budget exhaustion.
- `Table.Column` now supports recovery after transient iterator failures by closing the interrupted iterator, reopening the repeatable source, replaying the cached prefix, and continuing under the new consumer context.
- Permanent errors and close failures remain terminal. Added regression coverage for shared row-budget exhaustion and successful retry.
- Implementation commits: `5d6756bc17c24779370447e8a4571b95e06a232d` and `2ef8630ea33136380c53f3174ab58eb162e8d242`. Exact-HEAD CI pending; local Go commands were not run in this workflow.


## P7-25 — Join → streaming Group → aggregation composition

- Added an integration fixture composing a lazy inner join with contiguous local streaming grouping and a nested-table row-count aggregation.
- Verified output group order and counts, logical plan ancestry, source iterator closure after complete traversal, and deterministic cleanup when the consumer closes after the first group.
- CI at implementation commit `f3624dd4e578786ea17ab076839eb5cc7fa0cc9c`: Go formatting, `go test ./...`, and pinned Unicode table verification passed. Lexer fuzz campaign was still running at the time of this status update; static analysis and race detection had not yet started.
- Overall progress remains approximately 38% (estimated range 33–43%, low confidence). The project still needs broad M specification conformance and differential testing.


## P7-26 — Window / Filter / Project / Distinct composition acceptance

- Added `runtime/table_pipeline_composition_acceptance_test.go` to validate a multi-operator lazy pipeline from row window through predicate filtering, projection, and distinct elimination.
- Assertions cover logical plan ancestry, no source consumption during pipeline construction, stable output values, and exactly-once source closure after full traversal.
- Added a cancellation regression through `Window → Filter` to verify the cancellation error reaches the consumer and the upstream iterator is closed.
- This is composition and lifecycle coverage, not a new M-language compatibility milestone. Exact-HEAD CI is pending; no pass is claimed until the workflow completes.


## P7-27 — Join / Filter / Project / Group / Aggregate composition

- Added an end-to-end pipeline acceptance test that joins two lazy sources, filters joined rows, projects the grouping key, and performs local streaming grouping with a row-count aggregation.
- The test asserts plan ancestry, exact grouped output, and exactly-once cleanup of both join inputs.
- Exact-HEAD CI is pending. Earlier runs for the immediately preceding test-only commits were superseded/cancelled by subsequent pushes; do not report those as full green CI.


## P7-27 CI failure and P7-28 cancellation regression

- Exact-HEAD workflow 46654213731 for commit b74bd17f2e1104d72f1bc89104eb3dbd76e837e2 completed with failure. The failure was a Go compile error: runtime/table_join_group_pipeline_test.go:4:2: "math/big" imported but not used.
- The format step passed. The runtime package did not compile, so the complete unit-test suite did not pass; Unicode regeneration, fuzzing, static analysis and race detection were skipped.
- Removed the unused import and added a cancellation regression for JoinLazy → Filter → Project → GroupLocalStreaming. Cancellation is triggered during the first joined-row predicate; the test checks errors.Is(err, context.Canceled) and exactly-once closure of both input sources.
- This follow-up is not considered validated until the new exact-HEAD workflow completes. Do not count workflow 46654213731 as green.


## P7-29 Join build-budget failure lifecycle

- Added a regression for a 63-byte evaluation budget: right/build materialization succeeds, but the initial 64-byte hash-index reservation fails with ErrEvaluationByteLimit.
- Asserted both build and probe source iterators close exactly once; the terminal budget error remains discoverable on repeated Next; explicit Close does not repeat cleanup; failed reservation leaves BytesConsumed unchanged.
- CI status must be taken from the workflow attached to the resulting exact HEAD. This is not marked green until the full workflow completes.


## P7-30 GroupIncremental accumulator budget failure

- Added two failure-path regressions: factory-created accumulator state cannot fit after the group descriptor; and an accumulator that grows by 16 bytes per Add exceeds the budget on its second update.
- Growth test asserts `BytesConsumed` and `GroupAccumulatorBytes` remain at the successfully charged 168/16 bytes; the accumulator reaches 32 bytes internally but is discarded because the grouping call aborts. Both tests assert exactly-once source closure.
- These tests verify deterministic accounting and failure cleanup; they do not claim process-heap measurement or compatibility completion. Exact-HEAD CI remains the acceptance gate.


## P7-31 — Table.ToRecords close-error propagation

- Found an inconsistency between Table.Column and Table.ToRecords: the latter ignored Close() errors on source failure, replay failure, and EOF, potentially allowing a transient failure to be retried after unsuccessful cleanup.
- Updated tableRecordsListState to centralize iterator closure and failure classification. A transient execution error is retryable only when iterator cleanup succeeds; a close failure is joined with the primary error and makes the adapter terminal.
- EOF now checks and surfaces close failures. Repeated close is delegated to the iterator's idempotent lifecycle; the adapter does not reopen after terminal cleanup failure.
- Added tests for primary source error plus close error, EOF close error, exactly-once close, and no reopen after terminal failure.
- Implementation commit: 46903f4; regression-test commits: 2a4f2ca and 84f2079.
- Exact-HEAD validation has not yet been observed. No Go test, formatting, fuzz, vet, race, or CI pass is claimed in this status entry.


## P7-32 — Table.Column lazy-list lifecycle acceptance

- Audited the adjacent conversion implementations before expanding the test surface: `Record.FromTable` already joins iterator-close failures into its returned error; `Record.FieldValues`/`Record.FromList` expose lazy values without owning a Table iterator; `ListIterator` is a value cursor and has no external resource to close. These are materially different ownership models and should not be forced into one generic Close abstraction.
- Added `runtime/table_column_list_lifecycle_test.go` covering transient cancellation followed by successful retry, terminal behavior when cancellation cleanup fails, and EOF close-error propagation.
- The tests assert source open/close counts, preserve `errors.Is` discoverability for cancellation and close failures, and ensure no reopen after terminal cleanup failure.
- Implementation scope this batch is regression/acceptance coverage; no new production API was introduced.
- Exact-HEAD formatting, unit tests, Unicode verification, fuzz, vet, and race results are pending. No CI pass is claimed until the workflow for the resulting HEAD completes.


## P7-33 — Dynamic List.Skip / List.Range partial-progress retry fix

- Reproduced a state bug in `runtime/stdlib_list_slices.go`: when a dynamic source was partially consumed by the offset/skip loop and a transient cancellation or evaluation-budget error occurred, the retry restarted the loop from zero even though the underlying `ListIterator` had advanced. This silently skipped additional elements.
- Changed both dynamic adapters to keep an `int64` count of successfully skipped items. The checkpoint advances only after a successful source item and therefore survives transient failure without advancing on the failed read.
- Added `TestDynamicListSkipAndRangeResumePartialOffsetAfterBudgetFailure`, which gives the first evaluation enough budget for one source item only, then retries the same lazy result with a fresh context and verifies the output starts at 4 and continues at 5.
- Production change: `runtime/stdlib_list_slices.go`; regression test: `runtime/stdlib_list_slice_test.go`.
- Exact-HEAD validation is pending; do not infer test success from the commit or workflow start.


## P7-34 — Nested dynamic-list cancellation recovery tests

- Added M-source tests for nested `List.Transform(List.Skip(dynamic, 3), each _ + 100)` and `List.Transform(List.Range(dynamic, 3, 3), each _ * 10)` pipelines.
- The source generator cancels the active host context immediately after yielding its first item. The offset phase therefore fails after making real partial progress; the same lazy result is then consumed using a fresh context.
- The tests assert exact resumed values (`104, 105` and `40, 50`) so both lost-prefix and duplicate-consumption regressions are observable across nested adapters.
- This batch adds regression coverage only; no additional production behavior was changed beyond P7-33's resumable skip cursor.
- Exact-HEAD CI is pending. No test or race pass is claimed until the workflow completes.


## P7-35 — Concurrent lazy-list consumer contract

- Audited the concurrency boundary: `listGeneratorData.item` serializes cache extension and indexed reads under its mutex; a `ListIterator` owns a mutable index with no independent synchronization.
- Defined `ListIterator` as a single-consumer cursor. Separate iterators over the same dynamic list are supported; concurrent indexed reads share the generator's ordered memoized cache.
- Added a concurrent indexed-consumer regression that requests indices in reverse goroutine launch order, verifies every returned value, and asserts the generator produces each item exactly once plus one EOF probe.
- Added a separate-iterator contract test and documented the API-level concurrency limitation.
- The previous exact-HEAD CI run failed in Unit tests; formatting passed and all downstream checks were skipped. This batch adds missing test imports and new coverage, but acceptance remains pending the new exact-HEAD workflow.


## P7-36 — Consumer cancellation isolation

- The first P7-35 CI run exposed a test expectation error, not a runtime defect: requesting indices 0–63 does not require an additional EOF probe, so the generator should run exactly 64 times, not 65. Corrected the assertion to match indexed-demand semantics.
- Added a cancellation-isolation regression using two independent iterators over the same dynamic source. One iterator's context is canceled after its first successful item; its next read returns cancellation, while the other iterator reuses the cached first item and continues through the remaining values to EOF.
- This test validates that consumer cancellation is not stored as a permanent generator error and that independent cursors remain usable.
- Exact-HEAD CI for the corrected tests is pending; no race or full-suite pass is claimed.


## P7-37 — Dynamic-list evaluation-budget isolation

### Delivered in this batch
- [x] Add a same-source, two-iterator regression where the first consumer exhausts its row budget after one cached item.
- [x] Verify the limited consumer receives ErrEvaluationRowLimit, while a second iterator with a larger budget reuses the cached prefix and generates the remaining suffix.
- [x] Assert exactly one source production per item and normal EOF for the healthy consumer.

### Acceptance still required
- [ ] Run formatting and go test ./... on the exact resulting HEAD.
- [ ] Run pinned Unicode verification, lexer fuzz, go vet ./..., and go test -race ./... on the exact resulting HEAD.
- [ ] Add budget interruption through nested M-source Transform → dynamic generator composition.
- [ ] Continue auditing dynamic adapter ownership and verify Zip/Combine behavior under budget failures.
- [ ] Confirm exact-HEAD GitHub Actions completion before accepting P7-37.


## P7-38 — TransformMany transient-failure checkpointing

### Delivered
- [x] `List.TransformMany` now retains the consumed outer item until collection transformation and inner iterator creation succeed.
- [x] It retains the consumed inner item until result transformation succeeds, preventing a transient callback failure from dropping an output.
- [x] Both outer and inner iterator reads use the active consumer EvaluationContext.
- [x] Added a regression that exhausts a one-row budget on the second result callback, then retries the same lazy output index with a fresh context and expects the second inner value rather than EOF.

### Acceptance
- [ ] Exact-HEAD formatting, full unit tests, Unicode verification, fuzz, vet, and race workflow must complete.
- [ ] Add collection-transform failure/retry and nested TransformMany composition coverage.
- [ ] Continue Zip/Combine audit; no claim of their completion in this batch.

## P7-38 CI correction and follow-up

- The first exact-HEAD workflow failed at Format Go sources: runtime/stdlib_higher_order_test.go contained literal escaped newline/tab characters in the import block. Unit tests and all later checks were skipped; this was a test-source generation defect, not a runtime test failure.
- Fixed the import block in commit 03543957c06c398179b3e7ea8cdb1d8bda53b565.
- Added collection-transform retry coverage in commit d02b88c900d8640e44cf1572dfcb025e34ab36fb: a transient row-budget failure after consuming an outer item must retry the collection callback for that same outer item and emit both expected inner results.
- P7-38 remains unaccepted until the exact latest HEAD completes formatting, unit tests, Unicode verification, fuzzing, vet, and race checks.

## P7-39 — Nested Transform retry and Generate state checkpoints

- [x] Fixed dynamic List.Transform to retain the source item until its transform callback succeeds; transient callback failure no longer loses an input item.
- [x] Added M-source regression coverage for TransformMany → Transform under row-budget failure and fresh-context retry.
- [x] Added List.Generate selector retry coverage: after next succeeds, a selector failure must retry the same state and must not advance twice.
- [ ] Validate collectionTransform retry, nested composition, and Generate state semantics on the exact latest HEAD through the full CI matrix.
- [ ] Audit cancellation and callback side-effect behavior; retries may re-invoke a callback that failed transiently, so host callbacks should be pure or idempotent where retries are possible.


## P7-40 — Nested higher-order retry acceptance (2026-12-01)

- Added end-to-end M-source coverage for nested `List.TransformMany → List.TransformMany` composition.
- The regression forces a transient row-budget failure in the outer result transform, then retries the same output index with a fresh context. It verifies the pending inner value is not lost and later output order remains exact.
- Added a `List.Generate` callback-phase matrix covering initial-state, condition, next-state and selector callbacks. Each phase is interrupted by a one-row evaluation budget and resumed through the same lazy list.
- Callback invocation counts are asserted to detect duplicated initial/next transitions and repeated successful selector work.
- This batch expands acceptance evidence for lazy runtime retry semantics; it does not increase the whole-project compatibility estimate. Exact-HEAD validation is pending.


## P7-40 validation correction

- Exact-HEAD workflow 46664196154 passed Go formatting and compiled/tested the non-runtime packages, but the runtime suite failed in the new List.Generate phase-retry fixture.
- The failure was caused by the fixture: it applied a one-row limit to every callback, while a successful generated item necessarily executes multiple callbacks (Initial, Condition, Selector). Therefore the test's final retry could never succeed under that same limit.
- Replaced the budget-shaped fixture with deterministic one-shot transient failures injected independently into Initial, Condition, Next, and Selector. Each failure is retried with a fresh evaluation context; callback counts assert that completed phases are not repeated.
- This is a test correction, not a production runtime fix. P7-40 remains pending until the corrected exact-HEAD workflow completes all CI checks.

## Development execution requirements

- Advance work in cohesive, end-to-end feature chains rather than isolated micro-patches. Prefer completing implementation, M-source/API tests, lifecycle/error-path coverage, and documentation together.
- At the end of every development batch, update the progress/status/plan records and report an overall completion percentage with a confidence range, plus exact-HEAD validation status.
- Never report tests, race checks, fuzzing, or static analysis as passing unless the exact commit has completed those checks successfully. Keep the overall percentage conservative; additional tests or commits alone do not imply broad compatibility progress.


## P7-41 — Streaming List membership and position search

- Replaced eager ListWithContext materialization in List.Contains and List.PositionOf with a shared iterator-based first-match search.
- Search now forces one item at a time and stops immediately after a match, so a generated list can be searched without forcing its entire tail; this also permits a match in a potentially unbounded generated sequence.
- Deferred errors remain observable when the search must continue past the preceding items and no earlier match exists.
- Added regression tests for both intrinsics: first-item matches must not request the failing second item, while a no-match search must propagate the deferred tail error.
- Overall project estimate remains approximately 38% (33–43%, low confidence); this is not a broad compatibility milestone.
- Exact-HEAD formatting, unit tests, Unicode verification, fuzz, vet, and race validation remain pending.


## P7-42 — Streaming List numeric aggregates

- Reworked List.Sum and List.Average to traverse with ListIterator and accumulate exact rational values incrementally.
- Preserved null-skipping semantics, exact arithmetic, type errors with item indices, empty Sum = 0, and Average = null when no numeric values remain.
- Added tests over generated lists containing rational values and nulls, asserting exact Sum/Average results and full source consumption through EOF.
- This reduces intermediate list materialization; it is not a broad compatibility milestone. Overall estimate remains approximately 38% (33–43%, low confidence).
- Exact-HEAD formatting, unit tests, Unicode verification, fuzz, vet, and race validation remain pending.


## P7-43 — Demand-driven List.Combine and List.Zip

- List.Combine now flattens with an outer ListIterator plus a current inner ListIterator. Result values are produced only when requested; inner dynamic lists are no longer fully counted/materialized up front.
- Combine retains its current inner cursor across transient cancellation/resource-budget failures; retrying the same output index resumes the same source item rather than skipping it.
- List.Zip now materializes only the outer list-of-lists (the number of columns), then generates zipped rows by index. It no longer computes each inner list's complete length at construction time.
- Zip stops at the first source that reports end-of-list, preserving shortest-input behavior and avoiding reads from subsequent sources after that boundary is known.
- Regression tests cover lazy construction, generated-list inputs, Combine transient retry, Zip shortest-input behavior/no over-read, and the empty outer list.
- Overall estimate remains approximately 38% (33–43%, low confidence); these are runtime execution improvements, not a broad M compatibility milestone.
- Exact-HEAD formatting, unit tests, Unicode verification, fuzz, vet, and race validation are pending.

## P7-44 — Dynamic List filter and distinct streaming

- Added runtime/stdlib_list_stream.go with demand-driven dynamic-list implementations for List.RemoveNulls, List.Select, and List.Distinct.
- List.Select checkpoints a fetched item until its predicate succeeds; a transient callback failure can be retried without skipping the item.
- List.Distinct preserves first-occurrence order, compares against retained snapshots incrementally, and checkpoints both the current item and comparison cursor when equality evaluation fails transiently.
- List.RemoveNulls skips nulls as the consumer requests output and stops without forcing the remaining source tail.
- Finite non-generator lists retain their previous eager path to avoid changing existing finite-list result formatting and compatibility behavior. A future finite-lazy-list representation can remove this distinction.
- Added runtime/stdlib_list_stream_test.go covering dynamic source demand, stable distinct output, type errors and transient source retry.
- Validation state: GitHub source edits and commits completed; no local Go toolchain/test execution was performed in this workflow. Exact-HEAD CI status still needs checking; do not treat implementation or commit success as test acceptance.

## P7-45 — Generated-input List.Union

- Added listUnionValue in runtime/stdlib_list_stream.go. It traverses the outer list-of-lists and each inner list incrementally, emitting a stable first-occurrence union.
- Dispatch uses the streaming path when the outer list is generated or a finite outer list contains a generated inner list. All-finite input keeps the existing eager path and string/result representation.
- The generator retains the current outer-list value, inner iterator, pending element and comparison cursor across transient errors. Structural equality and snapshotDistinctValue preserve existing composite-value semantics.
- Added generated-input demand tests and transient inner-read retry coverage in runtime/stdlib_list_stream_test.go.
- Intersect and Difference still materialize their inputs because their membership decisions depend on later collections; this batch does not claim those operations are streaming.
- Validation: repository edits committed, but no local Go test/format run was performed. Exact-HEAD CI/status has not returned a workflow run or status check; acceptance remains pending.


## P7-46 — Streaming set filters for generated first inputs

- Added `listSetFilterValue` for dynamic-first-input `List.Intersect` and `List.Difference`.
- Materializes each later membership list once, then streams candidates from the first list; preserves stable order, structural equality, de-duplication and composite snapshots.
- Retains pending candidate and seen/membership comparison cursors across transient failures.
- Keeps all-finite input behavior unchanged. Dynamic outer lists and dynamic later membership lists are still materialized by this path; full set-operation streaming remains open.
- Added tests for no eager first-input reads, stable output and transient first-input retry.
- Validation: edits committed; local Go tests and formatting were not run. Exact-HEAD CI is pending/unconfirmed.


## P7-47 — Set-operation comparison retry coverage

- Added tests for transient generated-list failures during membership equality checks for both Intersect and Difference.
- Added tests for transient generated-list failures during duplicate comparisons against previously emitted values. On retry, the pending candidate must be re-evaluated and duplicate suppression must remain stable.
- This strengthens the evidence for P7-46's comparison cursor retention; implementation semantics and remaining materialization limits are unchanged.
- Validation: repository changes committed; local gofmt/go test were not run. Exact-HEAD GitHub Actions must finish before acceptance.

## P7-48 — Scalar-indexed List set operations

- Added runtime/stdlib_list_set_index.go with a shared typed scalar-key index for invalid, null, logical, text and exact-rational number values.
- The index key includes the runtime kind, so values from different M kinds never collide. Rational numbers use canonical RatString() values, preserving exact numeric equality across equivalent spellings.
- List and Record values are retained in a structural fallback slice and compared through valuesEqualWithContext; the cursor advances only after a successful comparison. Transient errors therefore leave the current structural pair available for retry.
- Integrated the index into finite and generated List.Distinct, List.Union, List.Intersect and List.Difference paths. Generated paths retain their pending-item/comparison checkpoints; later Intersect/Difference membership lists are still materialized as before.
- Added tests for scalar equality and kind separation, composite structural equality, retry after a transient nested generated-list failure, and a 10K scalar lookup benchmark.
- Performance scope: scalar membership is indexed; composite List/Record equality remains a potentially linear fallback. The benchmark is committed but has not been run, so no measured speedup is claimed.
- Validation: repository edits are committed on main; no local Go toolchain execution was available in this workflow. Exact-HEAD CI and all acceptance checks remain pending until their results are observed.

### P7-48 validation follow-up

- List.Generate now retains a successfully evaluated condition when the selector fails transiently, preventing duplicate condition callback execution. Its Next transition uses a temporary result and updates state only after success, preventing a failed callback from replacing the prior state with an invalid value.
- Updated existing list tests to account for intentionally lazy Combine/Zip results by explicitly materializing only where full output is asserted. Corrected Difference and composite equality retry fixtures.
- Known remaining limitation: List.Skip over the current generator-backed List.Combine output consumes the skipped value, so a deferred error in that discarded value is still observed. List.Count over generator-backed Combine also walks the output rather than using a known-length fast path. These are not claimed as solved by P7-48.
- Validation state: GitHub Actions formatting has completed on earlier exact heads; unit-test runs caught issues and the fixes are committed. The latest exact-HEAD workflow run is queued/pending; no final pass is claimed.

## P7-49 — Indexed concatenation for known-length List.Combine

- Added `listConcatValue` to construct a `listConcatData` value when all segments are lists with known finite lengths and the cumulative length fits in int64.
- `List.Combine` uses this path only when the outer list is already strict (`Value.List()` succeeds). It copies segment descriptors, records cumulative end offsets, and leaves segment contents unevaluated.
- Existing `Value.ListItem` routing through `listConcatData` and `ListLength` metadata now allow indexed access, `List.Count`, and `List.Skip` views to avoid traversing discarded segment items.
- If the outer list is lazy/dynamic, any segment has unknown length, a segment is not a list, or length arithmetic would overflow, Combine retains its generator-backed fallback. It does not force dynamic segment lengths merely to optimize.
- Regression coverage verifies that skipped deferred errors remain unforced, Count does not evaluate segment elements, and unknown-length generated segments still stream.
- Validation: awaiting exact-HEAD CI; no local Go test execution is claimed.

## P7-50 — Table iterator retry safety

- `validatingTableIterator` now has a pending-row slot. After the inner iterator yields a row, transient errors in row-budget charging or schema normalization leave that row pending for the next call.
- The pending row is cleared only after successful normalization and emission. A successfully charged row remembers the `EvaluationContext` pointer so a retry in that same context does not charge the same row twice; a new context is charged independently.
- Non-transient errors retain the prior terminal-close behavior. Transient errors from the inner iterator are returned without closing the validating wrapper.
- Regression test added in `runtime/table_iterator_test.go`: `TestTableIteratorRetainsRowWhenSharedBudgetIsExhausted`.
- Remaining boundary: fused filter/project/transform iterators may themselves consume a row before a user callback fails transiently. Their per-operator pending-input state and retry guarantees still need a systematic audit.
- Validation for the exact latest HEAD is pending; no test pass is claimed for this batch until CI completes.


## P7-51 — Retry-safe fused table filter chains

- Fused consecutive Table.SelectRows iterators now retain the current source row and the first predicate that has not completed successfully. A transient callback failure no longer advances to the next source row or repeats earlier successful predicates.
- The fused Project → Filter path retains both the source row and its projected record across transient predicate failures. The projection is not rebuilt when retrying a predicate, and predicates continue to see only the projected columns.
- Added regression tests for a two-filter chain where the second predicate fails transiently, and for Project → Filter where the predicate fails transiently. Tests assert exact row order, callback counts, and a single source traversal.
- Scope is deliberately limited: Filter → Project, TransformColumns/AddColumn, Distinct, Group, Join and field-level projection retry state still require their own audit. A callback that returns a permanent error is not made resumable by this change.
- Exact-HEAD formatting, full tests, Unicode verification, fuzz, vet, race and CI must be checked before acceptance. No validation pass is claimed here.


### P7-51 follow-up — M-source and close-path coverage

- Added an integration regression that evaluates an M expression using Table.SelectColumns followed by Table.SelectRows with a host predicate that fails transiently once. Retrying the same iterator returns the original first row and invokes the predicate exactly twice.
- Fused Filter and Project → Filter Close methods now clear retained row/projection state before closing upstream, preventing an explicitly closed iterator from retaining pending records.
- The M-source test extends the evidence beyond direct Go adapter tests. Exact-HEAD CI remains the acceptance gate; no local test execution is claimed. 

## P7-52 — Retry-safe Join build initialization

- Changed the streaming Join build phase to construct its materialized right side, hash buckets, composite-key fallback index, and optional match bitmap in local temporary state. The iterator publishes this state only after all build steps and resource charges succeed.
- Transient cancellation/deadline/evaluation-budget failures during right-side materialization, key evaluation, or index allocation leave the Join iterator open and uninitialized. A later Next with a fresh EvaluationContext can retry the build without reusing a partial index.
- Resource statistics for the build are committed once, after successful initialization, avoiding duplicate BuildRows/index-byte totals across retries.
- Added `TestStreamJoinBuildBudgetFailureCanRetryWithFreshContext`: the initial context can pay the fixed index header but not the first key entry; retrying the same iterator with a larger byte budget returns the first joined row.
- Probe-side failures retain their separate close/release behavior; initialization failures that are not transient remain stable terminal errors.
- Exact-HEAD CI is the acceptance gate. Unit tests passed on the previous head; this new commit still requires its own complete workflow, including fuzz, static analysis and race detection.

## P7-53 — Join probe cursor recovery

- The Join iterator now retains the successfully materialized right-side snapshot across transient index-budget failures. This matters because materialization consumes and closes a lazy right source; retrying index construction must reuse that snapshot rather than reopen an exhausted source.
- Left probe-key extraction is now checkpointed. If forcing a lazy left key hits a transient evaluation budget, the current left row remains retained and the next call resumes key extraction without advancing the left source.
- Candidate comparison now advances the candidate cursor only after the comparison succeeds. A transient failure while forcing/comparing a right-side lazy key therefore retries the same candidate instead of silently skipping it.
- Byte- and row-budget failures in the Join build/probe path remain retryable with a fresh EvaluationContext. Cancellation/deadline and permanent source errors retain terminal cleanup behavior.
- Added regression coverage for build-budget retry with lazy left/right sources and candidate-comparison retry with a transient right-key thunk. Tests assert source close counts, candidate cursor position, thunk call count and emitted row.
- Exact-HEAD CI is required before acceptance; earlier runs were cancelled by subsequent commits or failed on the superseded terminal-budget expectation. No full validation pass is claimed yet.

P7-54 — Lazy Group budget retry

- `groupLazyIterator.initialize` no longer permanently caches evaluation byte/row budget exhaustion as a terminal initialization error. It resets initialization state so the same iterator can retry with a fresh EvaluationContext.
- The source iterator created by `groupWithStats` is closed on failure; retry opens a fresh traversal from the repeatable Table source. Non-budget errors remain stable initialization failures.
- Added `TestGroupLazyBudgetFailureCanRetryWithFreshContext`, which exhausts the first row budget and then consumes both groups successfully with a larger context.
- This change is limited to deferred blocking Group initialization. Local streaming Group still needs row/key/aggregation checkpointing; that is a separate follow-up.
- Exact-HEAD CI is required; no test pass is claimed before the workflow completes.


P7-55 — Local Streaming Group checkpointed execution

- Reworked `GroupLocalStreaming` as a resumable state machine with separate active-group and lookahead-candidate checkpoints.
- Key extraction now resumes at the failed key column; key equality resumes at the failed comparison. A pulled row remains retained until it is charged and committed to either the current group or the next group.
- Aggregation execution preserves the completed subtable, completed fields and callback cursor. A later callback or output-row budget failure does not rerun earlier successful callbacks.
- Byte/row budget errors are retryable on the same iterator with a fresh EvaluationContext; cancellation and permanent errors retain terminal cleanup behavior.
- Added regressions for retained lookahead across budget retry and avoiding repeated completed aggregations.
- Exact-HEAD CI is required; no pass is claimed until all workflow jobs complete successfully.


P7-56 — Local Streaming Group source retry and lifecycle cleanup

- Verified the streaming Group wrapper preserves its checkpoint when the underlying source iterator reports a retryable byte/row budget error; added a source iterator regression that fails once, then resumes and emits the expected group.
- `Close` now clears schema, key, aggregation, candidate, active-group and completed-result references in addition to closing the source exactly once.
- The exact-HEAD run for the preceding P7-55 snapshot was superseded/cancelled when later commits arrived; it is not a passing validation. Current changes require a fresh exact-HEAD CI run.


## P7-57 — Local Streaming Group retry-context resource accounting

- Retained rows in a checkpointed local Group are now charged against each new EvaluationContext used to resume the same iterator. A fresh context can no longer bypass the byte budget merely because rows were charged in an earlier context.
- Recharging is atomic through the shared table-resource helper. If the new context cannot cover the complete retained checkpoint, it consumes no partial bytes and the Group iterator remains resumable.
- Retry-context recharges do not inflate cumulative retained-byte statistics; those statistics continue to describe the iterator's retained state rather than the sum of repeated budget reservations.
- Added TestGroupLocalStreamingRechargesRetainedRowsForFreshContext, covering an active group plus a charged lookahead row, a too-small retry context, and a successful later retry without repeating a completed aggregation.
- Exact-HEAD CI is required. The preceding run reached the runtime package tests but the runner received a shutdown signal (exit 143); it did not establish a passing or failing assertion result for that package.


## P7-58 — Indexed scalar distinct counting in incremental Group accumulators

- Replaced the quadratic all-values scan in `CountDistinctColumnAccumulator` with an equality-safe scalar-key index using the same exact M-value key encoding as table grouping.
- Kept List/Record and other non-hashable values on the existing evaluation-context-aware structural equality path; scalar and composite values remain type-distinct.
- Preserved null as a distinct value and added cardinality overflow checks on both insertion paths.
- Updated retained-memory estimates to account for the scalar index and composite fallback descriptors. Estimates remain deterministic governance estimates, not heap measurements.
- Added coverage for duplicate and unique text/number/null values, repeated composite lists, mixed scalar/composite values, and a 10K scalar high-cardinality benchmark.
- Validation: source and test changes are committed, but this environment did not execute Go commands. Exact-HEAD GitHub Actions is the acceptance gate; report its outcome separately.


## P7-59 — List.Count and List.NonNullCount

- Added the M List module functions `List.Count` and `List.NonNullCount` with strict list argument validation.
- `List.Count` returns a known list length without forcing lazy elements; for dynamically generated lists it walks the iterator and propagates evaluation/cancellation/budget errors with the failing item index.
- `List.NonNullCount` iterates values and counts every non-null value, preserving null filtering semantics for generated lists as well as eager lists.
- Added tests for empty, mixed, all-null and generated lists; non-list inputs; and the important laziness guarantee for known-length lists.
- Incremented `StandardLibraryVersion` from 15 to 16 because the public intrinsic inventory changed.
- Exact-HEAD CI remains the acceptance gate; no local Go execution is claimed.


## P7-60 — List emptiness and distinctness predicates

- Added `List.IsEmpty` and `List.IsDistinct` to the public List module.
- `List.IsEmpty` uses known cardinality metadata without forcing values; for generated lists it requests only the first item.
- `List.IsDistinct` scans in source order, stops at the first duplicate, uses scalar hash indexing and context-aware structural equality for lists/records, and snapshots retained composite values.
- Added tests for empty/null lists, scalar and composite duplicates, non-list arguments, no-force behavior, and early termination on generated lists.
- Incremented StandardLibraryVersion from 16 to 17.
- Exact-HEAD CI remains the acceptance gate.


## P7-61 — List.Buffer shallow snapshot

- Added `List.Buffer(list)` to the public List module. It consumes the outer list under the active EvaluationContext and returns an independent eager list snapshot.
- Buffering is deliberately shallow: nested list and record values are retained as values rather than recursively traversed.
- The implementation uses the context-aware list iterator, reports source failures with the item index, and enforces the standard-list allocation ceiling.
- Added source-level and runtime tests for empty/mixed values, lazy thunk forcing, generated-list consumption, repeatable buffered reads, source-error propagation, and non-list rejection.
- Incremented StandardLibraryVersion from 17 to 18.
- Exact-HEAD CI is the acceptance gate; no local Go execution is claimed.


## P7-62 — List.FirstN / List.LastN condition overloads

- Incremented StandardLibraryVersion from 18 to 19 because the public List call signatures now accept condition functions as well as counts.
- Added condition-function overloads for List.FirstN and List.LastN while retaining their existing numeric-count forms.
- FirstN predicate mode is demand-driven, stops at the first false result, and retains pending source values across transient predicate/context failures.
- LastN predicate mode scans backward from the end and returns the trailing consecutive matching suffix; dynamic lists are completed when their end is not known.
- Added coverage for true/false predicates, boundaries, lazy source consumption, early stop, retry after evaluation-budget failure, invalid predicate results, and predicate errors.
- Exact-HEAD CI remains the acceptance gate.


## P7-63 — List.MaxN / List.MinN top-N selection

- Added List.MaxN and List.MinN with bounded O(N) selection memory rather than materializing and sorting the full input.
- Results are ordered greatest-first or least-first; equal values retain source encounter order.
- Supports default ordering for numbers, text, logical values and null, plus an optional M comparison function returning -1, 0 or 1.
- Count zero returns immediately without forcing a dynamic source. Input traversal uses the caller EvaluationContext and propagates indexed source/comparison errors.
- Added regression coverage for top-N ordering, empty/zero counts, nulls, text/logical values, invalid counts, heterogeneous default comparisons, custom criteria and lazy zero-count behavior.
- Corrected the stale FirstN/LastN predicate-overload note in STANDARD_LIBRARY.md.
- Incremented StandardLibraryVersion from 19 to 20 for the two new public List intrinsics.
- Exact-HEAD CI pending; no local Go test result claimed.


## P7-64 — List extrema and complete MaxN/MinN overloads

- Added List.Max and List.Min with optional default, one-argument key-selector comparison criteria, and includeNulls.
- Corrected List.MaxN / List.MinN comparisonCriteria to the documented one-argument key-selector contract.
- Added numeric count, predicate, and null (single-result) countOrCondition modes; predicate mode sorts candidates and returns the initial matching run.
- includeNulls defaults to true; false excludes null candidates before selection.
- Key selectors are evaluated once per candidate. Numeric top-N retains bounded O(N) selection state; predicate mode necessarily sorts all candidates.
- Added regression tests for extrema, empty/default/null behavior, selectors, predicate overloads and invalid inputs.
- Incremented StandardLibraryVersion from 20 to 21.
- Exact-HEAD CI pending; no local Go test result claimed.


### P7-65 — List.Sort
- Added stable List.Sort with default ascending order, unary key selectors, explicit Order ascending/descending pairs, and binary three-way comparers.
- Key selectors are evaluated once per source item; sorting uses cached keys and propagates selector/comparer failures and cancellation.
- The default comparer currently supports homogeneous number, text, logical and null keys. Culture-aware text ordering and additional temporal value kinds remain outside the current value model.
- StandardLibraryVersion advanced from 21 to 22. Exact-HEAD CI is the acceptance gate.


### P7-66 — Shared ordering semantics
- Extracted shared scalar sort ordering for null, number, text and logical values.
- Aligned List.Sort/Max/Min/MaxN/MinN and Table.Sort default comparisons; null and logical values now sort consistently.
- Added Table.Sort cancellation checks, duplicate-criterion validation, and contextual comparer errors.
- Added regression coverage for null/logical ordering, stability, descending order and heterogeneous-key rejection.
- StandardLibraryVersion remains 22: this is a semantic correction to existing APIs, not a new exported function.


## P7-67 — Value.Compare
- [x] Expose the shared scalar sort comparator as `Value.Compare`.
- [x] Return exactly -1, 0, or 1.
- [x] Cover null, exact numeric, ordinal text, and logical ordering.
- [x] Reject unsupported structured and heterogeneous comparison inputs.
- [x] Advance StandardLibraryVersion to 23.
- [ ] Run exact-HEAD formatting, unit, race, static-analysis, Unicode and fuzz checks.
- [ ] Confirm the full GitHub Actions run for the exact commit.

Status: implementation and regression tests committed; exact-HEAD validation pending.


## P7-68 — List logical aggregation

- Added `List.AllTrue` and `List.AnyTrue` to the List module, advancing StandardLibraryVersion from 23 to 24.
- Both functions use the context-aware list iterator and short-circuit at the first decisive value; empty-list identities are true for AllTrue and false for AnyTrue.
- Non-logical values fail only when demanded, and source/cancellation/budget failures retain the item index in the error.
- Added source-level tests for empty/all-true/mixed/all-false cases, generated-list short-circuiting, and non-logical values.
- Exact-HEAD formatting, full tests, race, vet, Unicode/fuzz checks and CI remain to be verified; no local Go execution is claimed.


## P7-69 — Table.FromList baseline conversion

- Added the M `Table.FromList` intrinsic for the no-splitter path, including the default `Column1` name and explicit single-column names.
- Preserves null cells, empty inputs, source evaluation errors and evaluation-context resource limits by consuming through `ListWithContext` and constructing rows with the shared table validator.
- Explicitly rejects custom splitters and multiple output columns rather than silently applying incorrect splitting semantics.
- Added M-source tests for default/custom names, nulls, empty lists, invalid source types, unsupported splitter arguments and invalid schemas.
- Advanced StandardLibraryVersion from 24 to 25.
- Exact-HEAD CI is pending; no local Go execution is claimed.


## P7-70 — Splitter callback and multi-column Table.FromList

- Added the Splitter module and `Splitter.SplitByNothing()`, returning an ordinary M callable.
- `Table.FromList` now invokes supplied M splitter functions (including lambdas), consumes their list results, infers ColumnN names or validates explicit column names, and creates multi-column records.
- Added tests for SplitByNothing, lambda splitters, inferred/explicit columns, nulls, empty input, invalid splitter return values, width mismatches and duplicate names.
- StandardLibraryVersion advanced from 25 to 26.
- Exact-HEAD CI and full Go validation remain pending.


## P7-71 — Delimiter splitters and CI compile repair

- Fixed both invalid `ListValue([]Value{...})` calls in the P7-70 implementation; `ListValue` accepts variadic `Value` arguments. This repairs the concrete Runtime compile errors reported by exact-HEAD CI.
- Added `Splitter.SplitByDelimiter` and `Splitter.SplitTextByDelimiter` as callable factories that integrate with the existing `Table.FromList` callback contract.
- Added `QuoteStyle.Csv` / `QuoteStyle.None`; CSV mode supports quoted fields and doubled quote escapes, while None uses literal splitting.
- Preserves empty, adjacent and trailing fields; validates non-empty delimiters, quote-style values, text inputs and unterminated quoted fields.
- Added source-level tests for multi-character delimiters, CSV quotes, quote escaping, empty fields, invalid inputs and Table.FromList integration.
- StandardLibraryVersion advanced from 26 to 27.
- The preceding exact-HEAD CI failed at Runtime compilation due to the two ListValue argument mismatches; AST, Lexer, Parser, Semantic and genunicode tests passed. This batch requires a fresh exact-HEAD workflow. No local Go test run is claimed.


## P7-72 — Table list conversion and row-shape policies

- Added `Table.ToList(table, optional combiner)`, using the table's schema order and repeatable row iterator; callback and iterator errors retain row context.
- Added `Combiner.CombineTextByDelimiter` with CSV and literal quote styles.
- Completed core `Table.FromList` options: default comma/CSV splitter for text items, integer or named columns, default-value padding, and `ExtraValues.List/Error/Ignore`.
- Added regression cases for default splitting, uneven row widths, excess-value policies, custom combiner callbacks, CSV default joining, and non-text default-combiner errors.
- StandardLibraryVersion advanced from 27 to 28.
- Exact-HEAD CI validation remains pending. The preceding workflow's Runtime tests were interrupted by runner shutdown (exit 143), not a reported Go test assertion.


## P7-73 — Table row/column conversion chain

- Added `Table.ToRows` and `Table.ToColumns`, preserving schema and row order while traversing through the table iterator.
- Added `Table.FromRows` with inferred ColumnN names and optional name-list or table-type schemas; inconsistent row widths and schema mismatches are rejected.
- Added `Table.FromColumns` with optional name-list or table-type schemas. Unequal finite column lists are padded with null, and inferred/name-list schemas permit the synthesized values.
- Added parser-to-runtime round-trip, empty-shape, ragged-column, invalid-shape, and schema-width regression coverage.
- StandardLibraryVersion advanced from 28 to 29.
- Exact-HEAD CI remains pending. The previous run's Unit tests step ended with exit 143 and an explicit runner shutdown signal after AST, Lexer, and Parser packages completed; no assertion failure was reported, but Runtime completion remains unverified.


## P7-74 — Typed table constructor validation and CI repair

- Fixed the compile failure in Table.ToColumns: a local slice named result shadowed the named Value return parameter. The replacement uses columnLists.
- Added typed-schema regression tests for Table.FromRows and Table.FromColumns, including retained column types, optional-field metadata, nullable padding behavior, empty typed tables, and incompatible values.
- Existing constructors already route rows through newTableWithContext; this batch strengthens conformance tests around that shared schema validation rather than adding a parallel validation path.
- Previous exact-HEAD CI run 46787802242 failed deterministically at Runtime compilation (stdlib_table_rows_columns.go:100:9, :100:12, :102:9, :104:19). AST, Lexer, Parser, Semantic and genunicode passed; remaining stages were skipped. This was a compile error, not a runner interruption.
- StandardLibraryVersion remains 29 because no public intrinsic was added or changed.
- Exact-HEAD validation for the repair and added tests is pending.


## P7-75 — Table schema inspection

- Added schema-only `Table.HasColumns`, `Table.ColumnsOfType`, and `Table.Schema` intrinsics.
- The functions inspect declared schema only and do not open lazy table iterators. `ColumnsOfType` uses exact declared-type matching; untyped columns are not guessed from row values.
- `Table.Schema` emits core column metadata. Precision, maximum length, variable-length and native type metadata remain null because the current table model has no provider metadata contract.
- StandardLibraryVersion is now 30.
- Exact-HEAD CI status must be checked separately; this entry records implementation scope, not a claim of green validation.


## P7-76 — Culture-aware numeric type conversion

- Replaced the previous unconditional rejection of non-empty Culture with an explicit culture-to-separator map for common decimal-dot and decimal-comma locales.
- Text-to-number conversion now normalizes decimal/group separators and validates three-digit grouping before constructing an exact rational number. French narrow/non-breaking space grouping is supported.
- Culture validation occurs while building the lazy plan; it does not open the source iterator. Row conversion remains lazy and errors retain the row/column context supplied by the table transform iterator.
- Added M-source coverage for `de-DE`, direct tests for `en-US`, `fr-FR`, invariant parsing, invalid cultures and malformed grouping.
- Date/time/datetime conversion remains intentionally unsupported pending dedicated runtime temporal values; no false type-tag-only support was added.
- StandardLibraryVersion remains 30; no public intrinsic was added.
- Exact-HEAD CI status is pending and must be reported independently.


## P7-78 — Lazy Table.ReorderColumns

- Added `Table.ReorderColumns` to the pure-Go standard library and advanced StandardLibraryVersion from 31 to 32.
- The operation reorders requested columns first and appends unrequested source columns in their original relative order.
- Implemented all three MissingField policies: Error, Ignore, and UseNull.
- Existing column type metadata is retained; UseNull creates absent columns with an `any` type.
- The operation is lazy, repeatable, schema-validated, and represented in the table execution plan.
- Added M-source tests for ordering, omitted-column behavior, missing-field policies, plan visibility, repeat traversal, and invalid inputs.
- Exact-HEAD acceptance remains pending; no local Go test execution has been performed in this session.
- Detailed scope: [P7-78 Table.ReorderColumns](P7-78_TABLE_REORDER_COLUMNS.md).


## P7-79 — Lazy table column operations

- Added and registered `Table.RenameColumns`, `Table.RemoveColumns`, and `Table.DuplicateColumn`.
- All three use the repeatable lazy iterator pipeline and publish plan metadata.
- Rename preserves schema order and column type metadata, validates mapping collisions, and supports missing-field Error/Ignore.
- Remove preserves retained-column order and metadata, accepts a scalar or list of names, and supports all MissingField policy values.
- Duplicate follows M argument order (source name, then new name), appends the new column, and retains source type metadata.
- Added integration, row/schema, missing-field, invalid-input, repeatability, and plan tests.
- StandardLibraryVersion advanced from 32 to 33.
- Exact-HEAD validation is pending; this session has not executed the Go toolchain locally.
- Detailed scope: [P7-79 Table column operations](P7-79_TABLE_COLUMN_OPERATIONS.md).


## P7-81 — Table.TransformColumns missing-field semantics

- Extended the M intrinsic signature with optional `missingField` while retaining the optional default transformation.
- Implemented Error, Ignore and UseNull policies. Ignore drops transformations targeting absent columns; UseNull adds optional `any` columns initialized to null and applies the requested transformation to those values.
- Preserved declared output type annotations, lazy repeatable row traversal, column-specific row errors, and execution-plan metadata.
- Added parser-to-runtime coverage for all policies, default transformation, typed operation tuples, repeat traversal, and invalid inputs.
- StandardLibraryVersion advanced from 34 to 35.
- Exact-HEAD CI validation is pending; no local Go test run is claimed.

## P7-80 — Table.SelectColumns missing-field semantics

- Extended the intrinsic signature to accept the optional third `missingField` argument.
- Implemented `MissingField.Error`, `MissingField.Ignore`, and `MissingField.UseNull` behavior; the output schema follows the requested column order and Ignore omits absent names.
- UseNull creates nullable `any` columns and synthesizes null values lazily per row; existing column type metadata is preserved.
- Added M-source tests for order, all missing-field modes, synthesized nulls, invalid requests, repeatable traversal, and execution-plan metadata.
- Standard library inventory version advanced from 33 to 34.
- Exact-HEAD CI validation remains pending; no local Go test run is claimed.


## P7-82 — Table.ReplaceValue and Replacer functions

- Added lazy `Table.ReplaceValue(table, oldValue, newValue, replacer, columnsToSearch)` with schema/order/type metadata preservation, selected-column validation, repeatable row traversal, column-specific errors, and execution-plan metadata.
- Added `Replacer.ReplaceValue` for scalar equality replacement and `Replacer.ReplaceText` for literal text substitution. Custom three-argument replacer functions are supported.
- Added parser-to-runtime tests for scalar replacement, text replacement, custom replacers, selected-column isolation, repeatability, plan metadata, and invalid arguments.
- StandardLibraryVersion advanced from 35 to 36 for the new public intrinsics.
- Exact-HEAD CI validation is pending; no local Go test run is claimed.


## P7-83 — Table.Combine

- Added `Table.Combine(tables, optional columns)` as a lazy, repeatable concatenation pipeline.
- Without an explicit column list, output schema is the stable first-seen union of input schemas. Rows retain table order and row order; missing fields are synthesized as null.
- An explicit list selects and orders output columns. Duplicate, empty, non-text names and non-table inputs are rejected.
- Compatible column type metadata is retained; incompatible type annotations fall back to `any`. Output columns are optional when at least one input table does not contain them.
- Added tests for heterogeneous schemas, explicit column order, empty input, repeatability, plan metadata, and invalid arguments.
- Fixed the malformed P7-81 `TableColumnTransform` declaration and duplicate trailing fragment in `runtime/table_iterator.go`, which had stopped CI at gofmt before unit tests.
- StandardLibraryVersion advanced from 36 to 37.
- CI validation is pending for the latest commit; no local Go test run is claimed.


## P7-84 — Typed Table.AddColumn

- Extended `Table.AddColumn` with the optional fourth `columnType` argument while preserving the original three-argument form.
- Type values are retained in the output schema and validated when generated rows are consumed; invalid type arguments fail during plan construction.
- Added explicit AddColumn plan metadata and source linkage.
- Added M-source tests for typed/untyped calls, lazy source opening, generated values, invalid types and duplicate names.
- StandardLibraryVersion advanced from 37 to 38.
- Exact-HEAD CI validation is pending; no local Go execution is claimed.
- Detailed scope: [P7-84 Typed Table.AddColumn](P7-84_TABLE_ADD_COLUMN.md).


## P7-85 — Retry-safe table row transformation boundary (2026-12-02)

- Hardened the shared `transformTableIterator` used by lazy table column transformations and replacements.
- The iterator now checkpoints the upstream row before invoking a transformation callback. If the callback fails transiently because of cancellation or an evaluation budget, retrying the same iterator with a fresh `EvaluationContext` re-runs the pending transformation against the same row instead of silently skipping it.
- A successful callback commits the row and advances the output index exactly once. `Close` releases the retained row and closes the upstream iterator.
- This change does not broaden the M intrinsic inventory; it strengthens correctness for `Table.SelectColumns`, `Table.ReplaceValue`, and other operations built on the shared transform adapter.
- Regression tests and exact-HEAD CI are pending. No local Go execution is claimed; do not mark this milestone accepted until transient retry, cleanup, race, and full CI checks are confirmed.


## P7-86 — Text cleaning and character selection

- Added the M text intrinsics `Text.Clean` and `Text.Select`.
- `Text.Clean` removes Unicode control code points while preserving ordinary whitespace and printable Unicode characters.
- `Text.Select` accepts a text character set or a list of text fragments, preserves source order and duplicate occurrences, and reports invalid list members with their index.
- Added M-source regression coverage for control characters, non-ASCII text, empty character sets and invalid arguments.
- StandardLibraryVersion advanced from 41 to 42. This expands the public standard-library surface but remains a focused Text slice; whole-project progress is not revised until a spec-weighted inventory is completed.
- Exact-HEAD Go tests, race checks and CI remain unverified in this execution.


## P7-87 — Unicode-aware text range editing

- Added `Text.RemoveRange(text, offset, optional count)` and `Text.ReplaceRange(text, offset, count, newText)`.
- Offsets and lengths are measured in Unicode code points, consistent with the existing Text.Start/End/Range/Insert implementation rather than UTF-8 byte offsets.
- Both functions validate integer/non-negative offsets and reject offsets beyond the source length. Counts extending beyond the remaining text are clipped to the available suffix.
- Added regression coverage for multi-byte Unicode, omitted counts, zero-length replacement, oversized counts and invalid arguments.
- StandardLibraryVersion advanced to 43. Exact-HEAD tests, race checks and CI still require confirmation.


## P7-88 — Any-character text splitting

- Added `Text.SplitAny(text, separators)`, splitting on any Unicode code point in the separator set.
- Preserves empty segments from adjacent, leading, and trailing separators; an empty separator set returns the original text as a single-item list.
- Added M-source runtime fixtures for multi-separator input, empty segments, Unicode, empty input, and invalid argument types.
- Exact-HEAD CI and broader M compatibility acceptance remain pending.


## P7-89 — Text position search

- Added `Text.PositionOf` and `Text.PositionOfAny` with First (0), Last (1), and All (2) occurrence modes.
- Results use zero-based Unicode code-point positions; missing matches return -1, while All returns a list (including an empty list when no matches exist).
- Added M-source tests for first/last/all, missing matches, Unicode positions, and invalid argument types/occurrence values.
- The optional comparer argument from the full M signatures is not implemented; culture- and comparer-sensitive matching remains out of scope for this increment.
- Exact-HEAD CI and broader M compatibility acceptance remain pending.

- Added the `Occurrence` constants record (`First`, `Last`, `All`) so M expressions can use named modes instead of numeric literals.


### P7-90 — Number.ToText initial formatting support

- Added `Number.ToText(number, optional format, optional culture)` to the Number module.
- Terminating rational values are rendered as exact decimal strings; recurring rationals use a bounded 15-significant-digit general representation.
- Initial accepted format is `G`; accepted culture identifiers are `en`, `en-US`, `iv`, and `invariant`. Other format strings and cultures fail explicitly rather than silently producing misleading output.
- StandardLibraryVersion: 46.
- This is an initial invariant-format implementation, not full .NET/M numeric format-string or locale support. Exact-HEAD CI and compatibility fixtures remain pending.

### P7-91 — Text.From scalar conversion

- Added `Text.From(value, optional culture)` for text, logical, number, and null values.
- Number conversion shares the exact terminating-decimal / bounded recurring-decimal formatter used by `Number.ToText`.
- The initial culture subset is `en`, `en-US`, `iv`, and `invariant`; unsupported cultures and non-scalar conversions fail explicitly.
- Date/time/duration values, locale-specific formatting, and list/record/table serialization remain unsupported because the runtime does not yet model those conversions.
- StandardLibraryVersion: 48 (after the subsequent Number.FromText extension). Exact-HEAD CI and M compatibility fixtures remain pending.

### P7-92 — Number.FromText culture-aware signature

- Extended `Number.FromText` with an optional culture argument and centralized parsing/validation.
- Supports the same initial culture identifiers as `Text.From` and `Number.ToText` (`en`, `en-US`, `iv`, `invariant`).
- Parsing remains based on the runtime's exact rational invariant syntax; localized grouping and decimal separators are not implemented. For example, `1,25` is not interpreted as `1.25`.
- StandardLibraryVersion: 48. Exact-HEAD CI and compatibility fixtures remain pending.

### P7-93 — Number.From scalar conversions

- Added `Number.From(value, optional culture)` for the runtime's scalar value kinds: numbers pass through unchanged, logical values map to 1/0, text uses the exact invariant number parser, and null propagates.
- Collection, record, table, date/time, and duration conversions are not implemented.
- Culture identifiers are validated against the current limited set (`en`, `en-US`, `iv`, `invariant`); localized separators are not interpreted.
- StandardLibraryVersion: 49. Exact-HEAD CI remains pending.

### P7-94 — Value.FromText expression evaluation

- Added `Value.FromText(text, optional culture)`: parses one M expression with the existing parser and evaluates it with the standard library installed.
- Reuses the caller's `EvaluationContext`, preserving cancellation and evaluation budgets across nested calls.
- Syntax diagnostics are returned as errors; section documents are rejected because this entry point currently evaluates expressions only.
- Culture identifiers are validated against the current limited set (`en`, `en-US`, `iv`, `invariant`); culture-specific lexical rules are not implemented.
- Tests cover arithmetic, let expressions, records, lists, standard-library calls, invalid source, invalid culture and section input.
- Hard-limits source text to 64 KiB before parsing and charges accepted source bytes against the caller's shared evaluation byte budget. Cancellation is checked before parser entry.
- StandardLibraryVersion: 50.

### P7-95 — Value.FromText parser resource accounting

- Added a 64 KiB per-call source-size ceiling to bound parser input and reduce pathological nesting/oversized-source exposure.
- Charges source bytes to the existing `EvaluationContext` byte budget before invoking the parser; nested `Value.FromText` calls share the same cumulative budget.
- Rejects oversized input before parsing and preserves `context.Canceled` / byte-budget errors through the standard runtime error path.
- Added regression tests for budget exhaustion, non-consuming failed charges, oversized input and cancellation.
- No public M intrinsic signature changed; StandardLibraryVersion remains 50. Exact-HEAD CI must still be green before acceptance.

- Added `Value.FromText(text, optional culture)`: parses one M expression with the existing parser and evaluates it with the standard library installed.
- Reuses the caller's `EvaluationContext`, preserving cancellation and evaluation budgets across nested calls.
- Syntax diagnostics are returned as errors; section documents are rejected because this entry point currently evaluates expressions only.
- Culture identifiers are validated against the current limited set (`en`, `en-US`, `iv`, `invariant`); culture-specific lexical rules are not implemented.
- Tests cover arithmetic, let expressions, records, lists, standard-library calls, invalid source, invalid culture and section input.
- StandardLibraryVersion: 50.

## P2-03 — Parser recursion safety (2026-12-02)

- Added a shared recursive nesting counter for expression and type parsing.
- Parsing stops descending at `MaxParseDepth` (256) and emits a source-positioned diagnostic instead of continuing unbounded recursion.
- Added regression tests for deeply nested parenthesized expressions, deeply nested nullable types, and ordinary nesting below the limit.
- This is a defensive parser bound, not a grammar restriction on valid ordinary M programs. Exact-HEAD test and CI results remain pending.


## P4-xx — Shared evaluator depth budget (2026-12-02)

- Added a shared nested-evaluation depth counter to `EvaluationContext` with a conservative default limit of 512 frames.
- Every `EvaluateWithContext` frame reserves and releases one slot, so nested expressions and recursive closure evaluation share the same budget across thunk boundaries.
- Exceeding the limit returns `ErrEvaluationDepthLimit`; host cancellation is checked before entering a frame.
- Added tests for over-limit ASTs, ordinary nesting, and ensuring the counter is restored after success or failure.
- Exact-HEAD Go test results are pending CI; no passing result is claimed.


## P4-xx — Configurable execution-depth budget (2026-12-02)

- Added `NewEvaluationContextWithExecutionLimits` so embedders can configure the shared row, byte, and nested-evaluation limits together; non-positive values select safe defaults.
- Added regression tests for custom limits, defaulting behavior, ordinary expression nesting, and actual recursive M closure calls (`@loop`).
- Recursive closure calls preserve the same `EvaluationContext` and therefore consume one shared depth budget instead of resetting the limit on each invocation.
- Exact-HEAD CI is still pending; runner startup failures have prevented test execution. No test-pass claim is made.


## P4-xx — List iterator row-budget propagation (2026-12-02)

- `ListIterator.NextWithContext` now charges each successfully requested list item to the active shared evaluation row budget, aligning list traversal with table row accounting.
- Charges are applied before advancing the cursor. If the budget rejects an item, the iterator retains its position so the same item can be retried with a later evaluation context without skipping data.
- Added tests for exact budget exhaustion, consumed-row accounting, cursor preservation, and successful retry under a fresh context.
- Full exact-HEAD test validation remains pending; the latest GitHub Actions run failed before allocating a runner (`runner_id=0`, no steps executed), so this is not evidence of a code/test failure or a passing test run.


## P4-xx — Generated list length budget enforcement (2026-12-02)

- Routed `ListLengthWithContext` for dynamic/generated lists through `ListIterator`, ensuring that counting a generated list consumes the same shared row budget as other list traversal paths.
- The terminal EOF probe is not charged as a row; each delivered element is charged exactly once per traversal. If the budget rejects an item, generated data remains memoized and a fresh context can retry without re-running the generator.
- Added regression coverage for row-limit exhaustion, exact accounting, memoized retry, and EOF behavior.
- Exact-HEAD validation remains pending; recent Actions jobs have failed before runner allocation, so no Go test result is available.


## P4-xx — Repeat constructor budget enforcement (2026-12-02)

- List.Repeat atomically reserves its logical item count and a conservative 24-byte-per-Value backing-slice estimate before allocation.
- Text.Repeat atomically reserves the exact UTF-8 output byte count before calling strings.Repeat.
- Both constructors preserve their public M signatures and surface shared row/byte budget errors with function context.
- Regression tests cover row and byte rejection, exact accounting, and zero-length output.
- Exact-HEAD CI remains unverified when Actions fails before runner allocation; no test-pass claim is made.


## P4-xx — List range and split allocation budgets (2026-12-02)

- Added pre-allocation byte reservations for List.InsertRange, List.RemoveRange, and List.ReplaceRange output slices.
- List.Split accounts for both copied page elements and the outer page slice before creating page values.
- Added budget-exhaustion regression coverage for all four operations.
- The byte model is a deterministic estimate for Value slice backing storage, not an exact Go heap measurement.
- Exact-HEAD CI is still unverified where GitHub Actions fails before assigning a runner.


## P4-xx — List output copy accounting refinement (2026-12-02)

- Refined List range/split byte estimates to include both intermediate slices and the copies made by ListValue.
- List.InsertRange, List.RemoveRange, and List.ReplaceRange account for two Value backing slices.
- List.Split accounts for copied page elements plus both the intermediate and final outer page slices.
- Regression thresholds were updated to prove that the second copy is included in the budget.


## P4-xx — Table conversion and Native cancellation follow-up (2026-12-02)

- Table.FromList reserves each output row after the splitter has established its actual column count; inferred-width rows are included.
- Table.ToRows, Table.ToColumns, and Table.ToList reserve estimated output storage before constructing each row result.
- NativeFunction eager and lazy invocation check host cancellation before entering user-provided callbacks.
- Regression tests cover conversion budget exhaustion and canceled legacy/contextual/lazy native callbacks.
- These are runtime safety improvements and do not increase the project's M compatibility estimate without broader conformance evidence.


## P4 runtime consistency correction — List.IsEmpty and List.Generate registration

- Removed an accidental duplicate registration of `List.Generate`; the established implementation in `listHigherOrderFunctions` remains authoritative, including its generation ceiling and callback-phase retry behavior.
- Restored `StandardLibraryVersion` to 50 because this correction does not add a new public intrinsic.
- Routed dynamic `List.IsEmpty` through `ListIterator.NextWithContext`, so the first-item probe obeys the consumer's shared row budget and cancellation context while preserving short-circuit behavior.
- Added regression tests for duplicate-free standard-library installation and empty/non-empty dynamic lists under row-budget exhaustion and retry.
- Exact-HEAD CI and local Go test execution remain pending; no test-pass claim is made.


## P7-96 — List.Zip iterator and retry semantics

- Replaced indexed direct ListItem access with one independent ListIterator per input list, so input traversal consistently applies the active consumer row budget and cancellation context.
- Checks consumer cancellation before resuming a row, releases pending references at EOF, and retains already-read values for the current output row when a later input or output-allocation budget fails; retry resumes the same row without advancing earlier inputs twice.
- Uses known finite input lengths to cap output at the shortest input without probing longer dynamic inputs past that boundary.
- Accounts for both temporary and returned row Value slices before constructing each zipped row.
- Added M-runtime regression tests for budget failure/retry, exactly-once source production, shortest-input behavior and avoiding unnecessary reads.
- Exact-HEAD CI and local Go test execution remain pending; no test-pass claim is made.


## P7-97 — Table.TransformColumnNames

- Added the M intrinsic `Table.TransformColumnNames(table, nameGenerator, optional options)` for schema-aware column renaming.
- Applies the M callback once per declared column during schema planning, validates text/non-empty/unique output names, and preserves existing column type and optionality metadata.
- Keeps row traversal lazy and repeatable, transforms record field names during consumption, and publishes a TransformColumnNames execution-plan node.
- Explicitly rejects non-null options until comparer and MaxLength semantics are implemented; it does not silently ignore unsupported options.
- Added M-source tests for callback behavior, schema/type preservation, lazy source opening, repeatable traversal and invalid outputs.
- StandardLibraryVersion advanced from 50 to 51. Exact-HEAD CI and local Go test execution remain pending.


## P7-98 — Table.FillDown

- Added the M intrinsic `Table.FillDown(table, columns)` for carrying the previous non-null value downward independently in each selected column.
- Validates selected names, rejects empty/duplicate/missing columns, and preserves the source schema and column metadata.
- Uses a per-traversal stateful lazy iterator; source rows are not opened during planning and repeated traversals start with fresh fill state.
- Commits fill state only after a complete output record has been constructed, avoiding partial state updates when row transformation fails.
- Adds M-source, invalid-column, laziness, execution-plan and repeated-traversal regression coverage.
- StandardLibraryVersion advanced from 51 to 52. Exact-HEAD Go test, race and vet results remain pending until a functioning runner is available.


## P7-99 — Table.ExpandRecordColumn

- Added the M intrinsic `Table.ExpandRecordColumn(table, column, fieldNames, optional newColumnNames)` to replace a nested record column with selected fields at the same schema position.
- Supports explicit output names, validates source/field/output names and output-name collisions before opening the source, and preserves the order of unaffected columns.
- Expands null record values to null cells; non-null values must be records and each requested field must exist.
- Uses a repeatable lazy row adapter and exposes an ExpandRecordColumn execution-plan node; no source rows are read during planning.
- Added M-source, null-record, custom-name, invalid-input, lazy-source and repeatability tests.
- StandardLibraryVersion advanced from 52 to 53. Exact-HEAD Go test, race and vet results remain pending until a functioning runner is available.


## P7-100 — Table.ExpandListColumn

- Added `Table.ExpandListColumn(table, column)`, preserving the selected column position while emitting one row per list item.
- Empty lists emit no rows; null cells emit one row with null; non-list non-null cells fail with a contextual error.
- The source row and each fetched list item are retained until the corresponding output row is successfully constructed, allowing transient evaluation/budget failures to be retried without silently skipping values.
- Uses a per-traversal list iterator and lazy table iterator; repeated traversals receive independent cursors and the execution plan exposes ExpandListColumn.
- Added M-source, empty/null-list, invalid-cell, laziness and repeated-traversal regression tests.
- StandardLibraryVersion advanced from 53 to 54. Exact-HEAD Go test, race and vet results remain pending until a functioning runner is available.


## P7-101 — Table.FillUp

- Added `Table.FillUp(table, columns)` with independent next-non-null state for each selected column; leading nulls are filled while trailing nulls remain null.
- Because future rows are required, each traversal buffers its source on first demand, then fills in reverse and emits rows in original order. The source is not opened during planning.
- Buffering charges the evaluation row budget through the source iterator and reserves estimated retained bytes before accepting each row. A rejected byte reservation retains the pending row for retry with a later context.
- Reverse transformation commits each completed row and carry-forward state atomically, retaining reverse progress across transient failures.
- Added M-source, laziness, repeatability, and invalid-column tests. StandardLibraryVersion advanced from 54 to 55.
- Exact-HEAD Go test, race and vet results remain pending until a functioning runner is available.


## P7-102 — TransformColumnNames options and comparer module

- Implemented the optional options record for `Table.TransformColumnNames`: `MaxLength` (positive integer, truncation by Unicode code point) and `Comparer` (two-text function returning a numeric comparison result).
- Duplicate-name validation now uses the supplied comparer and runs after MaxLength truncation. Default behavior remains ordinal, case-sensitive exact comparison.
- Added `Comparer.Ordinal` and `Comparer.OrdinalIgnoreCase` standard-library functions and exposed the Comparer module.
- Added option validation, Unicode truncation, comparer collision, and composed table-pipeline regression coverage. StandardLibraryVersion advanced to 56.
- Corrected the FillUp expectation to assert next-following-value semantics for an interior null.
- Exact-HEAD tests remain unverified because the hosted runner is failing before runner allocation.


## P7-103 — Table.PromoteHeaders / Table.DemoteHeaders and nested field metadata

- Added `Table.PromoteHeaders(table, optional options)` with `PromoteAllScalars` and validated `Culture` options. Text headers are promoted by default; numeric/logical scalars are promoted when requested. Numeric header formatting observes supported culture separators.
- Header inspection reads only the first source row to establish the result schema. Each result traversal opens an independent source iterator and skips its own header row; the skip is deferred to the traversal context. Empty input preserves its schema.
- Added `Table.DemoteHeaders(table)`, emitting the original column names as the first row and renaming columns to Column1...ColumnN. Both operations expose plan nodes and repeatable iterators.
- `Table.ExpandRecordColumn` now carries declared nested record field types into expanded schema as nullable field types, accounting for null parent records.
- Added M-source, culture, repeatability, duplicate/invalid option, and nested type metadata tests. StandardLibraryVersion advanced to 57.
- Exact-HEAD Go test execution remains pending due to hosted runner allocation failures.


- Follow-up hardening: header row skipping now occurs inside each traversal's evaluation context, and both header adapters retain pending source rows if field access or record reconstruction fails transiently. Added a combined PromoteHeaders → TransformColumnTypes culture pipeline test and repeated DemoteHeaders traversal coverage.


## P7-104 — Table.Combine retry safety

- Hardened the streaming `Table.Combine` iterator: once an input iterator yields a row, the row is retained until its fields have been read and the normalized output record has been constructed successfully.
- A transient failure while reading a lazy record or constructing the combined output no longer advances to the next source row on retry. Pending row references are released after successful emission or iterator close.
- Preserved sequential input traversal, stable union-column order, missing-column null fill, and existing compatible-schema propagation. StandardLibraryVersion advanced to 58.
- Hosted Actions still fails before runner allocation; this change has not yet been verified by an actual Go test run.


## P7-105 — Table.Combine explicit table-type schema

- Added support for the optional Table.Combine columns argument as either a list of names or a semantic table type.
- A supplied table type controls output column order and retains declared field types; source-only fields outside the declared schema are omitted.
- Missing fields across inputs still become null, and output fields are marked optional when any input table lacks them.
- Added M-source regression coverage for declared schema order, type metadata and projection.
- StandardLibraryVersion advanced to 59. Exact-HEAD Go tests remain unverified until a runner is available.


## P7-106 — Table.Transpose and table shape inspection

- Added `Table.Transpose(table, optional columns)` with the three principal schema forms: output column count, explicit column-name list, and closed table type.
- Transpose drops original column headers, generates `Column1...` names by default, validates output-name uniqueness and schema width, and preserves declared field types/optionality when a table type is supplied.
- The operation materializes through the caller's evaluation context because the transposed schema depends on source row count; output rows and estimated retained bytes are charged to the same resource budget. Empty input yields an empty zero-column table.
- Added `Table.ColumnCount` as a schema-only operation and `Table.IsEmpty` as a first-row short-circuit operation that closes its iterator without full materialization.
- Added M-source tests for default, numeric, named and typed transpose schemas, invalid schemas/type mismatches, empty input, and table shape inspection.
- StandardLibraryVersion advanced from 59 to 60.
- Exact-HEAD Go tests, race detection, vet and CI remain unverified until a functioning runner executes this snapshot.


## P7-107 — Lazy table row range operators

- Added `Table.Range(table, offset, optional count)` on the existing composable lazy window pipeline. Omitted/null count means the remainder of the source; out-of-range offsets yield an empty result.
- Added `Table.AlternateRows(table, offset, count, repeatInterval)` as a repeatable streaming take/skip iterator with constant retained state.
- Both operators preserve schema and defer source traversal until consumption; iterator close and source errors propagate.
- Added parser-to-runtime coverage for bounded/unbounded ranges, offsets beyond the end, alternating blocks, zero repeat interval and invalid arguments.
- StandardLibraryVersion advanced from 60 to 61. Exact-HEAD Go tests, race, vet and CI are not yet confirmed.



## P7-108 — Streaming table unpivot

- Implemented `Table.Unpivot` and `Table.UnpivotOtherColumns` with a shared lazy iterator.
- Selected columns are converted into attribute/value rows; retained key columns preserve schema metadata and order.
- Null-valued unpivot entries are omitted in accordance with Microsoft Learn examples. Output ordering is source row order followed by source column order.
- The iterator retains only one source row, supports repeatable traversal, preserves a row across transient field-evaluation errors, and closes upstream resources.
- Added M-level examples, null handling, empty retained-column list, invalid names/columns and repeatability coverage.
- StandardLibraryVersion advanced from 61 to 62. Exact-HEAD CI and full test suite are pending.


## P7-109 — Table.ReverseRows

- Added `Table.ReverseRows(table)` as a blocking row-order operator. It consumes the source through the caller's evaluation context, reverses the materialized row sequence, and preserves the source schema.
- The input remains unchanged; the result includes a `ReverseRows` plan node.
- Added M-level output coverage plus direct runtime checks for schema retention, source immutability, plan metadata, and nil-table rejection.
- StandardLibraryVersion advanced from 62 to 63. Exact-HEAD tests, race, vet and CI remain unverified; the hosted Actions job currently reports failure without exposing step summaries or logs through the available GitHub API integration.


## P7-110 — Table row insertion and replacement

- Added `Table.InsertRows(table, offset, rows)` and `Table.ReplaceRows(table, offset, count, rows)` with record-list inputs, zero-based offsets, schema validation, and caller-context materialization/resource accounting.
- Inserted rows are checked against the source schema, including optional fields and declared column types; extra fields and non-record items fail explicitly. ReplaceRows clamps count to the remaining source rows.
- Both operators preserve schema metadata, leave the source table unchanged, and expose plan nodes. Added M-level examples and negative cases plus direct schema/source immutability checks.
- StandardLibraryVersion advanced from 63 to 64. Exact-HEAD Go tests, race, vet and CI remain unverified; hosted Actions diagnostics are currently unavailable through the job endpoints.


## P7-111 — Table.RemoveRows

- Added `Table.RemoveRows(table, offset, optional count)` with a default count of one, zero-based offsets, non-negative integer validation, and clamping at the table boundary. An offset beyond the end removes no rows.
- The operation materializes through the caller's evaluation context, preserves column/type/optional metadata, leaves the source unchanged, and exposes a `RemoveRows` plan node.
- Added M-level tests for default count, explicit count, zero count, offsets beyond the end, invalid values, schema preservation, source immutability, and plan metadata.
- StandardLibraryVersion advanced from 64 to 65. Exact-HEAD Go tests, race, vet and hosted CI remain unverified.


## P7-112 — Table.SplitAt

- Added `Table.SplitAt(table, count)`, returning a two-item list containing the `Before` and `After` tables.
- Both sides are lazy windows over the source table, preserving schema and avoiding eager source consumption at split creation. Negative and non-integer counts are rejected; offsets beyond the source length produce an empty `After` table.
- Added M-level tests for middle, zero, beyond-end and invalid-count behavior.
- StandardLibraryVersion advanced from 65 to 66. Exact-HEAD Go tests, race, vet and hosted CI remain unverified.


## P7-113 — Matching row operations

- Added `Table.RemoveMatchingRows` and `Table.ReplaceMatchingRows`, including default partial-record matching, explicit text/list column criteria, repeated matches, and ordered replacement rules.
- Both operators preserve source order, schema metadata and source immutability; evaluation uses caller-context materialization and exposes an execution-plan node.
- Added M-level positive/negative cases and direct schema/source checks. Function key selectors and custom comparer functions remain unsupported and are documented as compatibility gaps.
- StandardLibraryVersion advanced from 66 to 67. Exact-HEAD Go tests, race, vet and hosted CI remain unverified.


## P7-114 — Pivot and table membership

- Added `Table.Pivot` with stable key grouping, dynamic text pivot columns, null fill for absent cells, and optional M aggregation functions for duplicate cells.
- Added `Table.Contains`, `Table.ContainsAny` and `Table.ContainsAll` with partial-record matching and explicit text/list column criteria.
- Added regression cases for basic and aggregated pivots, duplicate-cell errors, keyless pivots, membership truth tables, and invalid criteria. StandardLibraryVersion advanced to 68.
- Known limits: pivot headers/attribute values are text-only; unlisted attribute values fail; function-based equation criteria and custom comparers remain unsupported. Exact-HEAD Go tests, race, vet and hosted CI remain unverified.


## Latest continuation plan (2026-12-02)

- Added `docs/TABLE_RUNTIME_CONTINUATION_2026-12-02.md` from the current main-branch baseline (standard-library version 68). The next implementation batch is P7-115: complete equation-criteria semantics for table membership and matching-row operations, with callback/error/resource-lifecycle tests. Follow-on acceptance work covers Pivot conformance, iterator lifecycle matrices, schema/type propagation, and differential M fixtures.
- This is a roadmap update only; it does not claim that P7-115 or the follow-on items are implemented or validated. The current exact-HEAD Go test, race, vet, fuzz, and CI status must be checked independently.


## P7-115 — Table equation-criteria comparer support (implementation added 2026-12-02)

- Added binary row-comparer support to `Table.Contains`, `Table.ContainsAny`, `Table.ContainsAll`, `Table.RemoveMatchingRows`, and `Table.ReplaceMatchingRows`.
- The comparer receives `(sourceRow, lookupRow)` and must return a logical value. Interpreted closures and native functions are invoked through the active evaluation context; invalid return types are rejected.
- Existing omitted/text/list-of-column-name criteria remain on the established structural-equality path. Comparers are not treated as hash keys.
- Added M-source regression cases for membership, removal, replacement, and invalid comparer return values.
- This is a focused implementation batch, not completion of the full equation-criteria specification. Exact-HEAD formatting, Go tests, race, vet, fuzz, and CI must be checked before acceptance; no validation pass is claimed here.


## P7-116 — Pivot conformance hardening (initial test slice, 2026-12-02)

- Added regression tests proving duplicate cell values reach aggregation functions in source encounter order (`List.First` and `List.Last`).
- Added coverage for a present null cell and explicit rejection of null/non-text attribute values.
- Corrected the standard-library reference so it no longer claims that comparer functions are unsupported for membership and matching-row operations.
- This is test/documentation hardening, not full P7-116 acceptance. Empty-input behavior, budget-failure coverage, aggregation error behavior, and typed pivot-column policy remain open.
- Validation: not run in this environment; exact-HEAD CI is required.


## P7-116 — Pivot schema and resource-safety slice (2026-12-02)

- Pivot-generated columns inherit `TypeName` and the structural M type from the input value column; their schema is marked optional to represent absent key/attribute combinations normalized to null.
- Added tests for typed output columns, missing pivot cells, empty input with declared output schema, row-budget exhaustion while reading a lazy source, and aggregation callback error propagation.
- The implementation still requires broader conformance work for exact Microsoft type semantics, aggregation callback error/cancellation behavior, and retained-byte accounting.
- Validation: not run locally; exact-HEAD CI remains pending.


## P7-117 — Iterator factory partial-initialization cleanup (2026-12-02)

- Hardened `Table.Iterate`: when an iterator factory returns both a non-nil partially initialized iterator and an error, the runtime now closes that iterator before returning.
- If cleanup also fails, the returned error preserves both the factory failure and the close failure through `errors.Join`, so callers can inspect either with `errors.Is`.
- Added regression tests for partial iterator cleanup, combined initialization/cleanup errors, and factory errors that return no iterator.
- This closes one lifecycle gap only; the broader P7-117 operator matrix remains open. Tests have not been run locally in this environment.


## P7-117 — Fused Filter → Project retry safety (2026-12-02)

- The fused source-row Filter → Project iterator now retains the current source row and a predicate cursor when a callback or projection step returns a transient evaluation error.
- A retry resumes at the first uncommitted predicate; predicates that already succeeded are not re-executed, and the upstream source is not advanced until the retained row is emitted or rejected.
- Closing the fused iterator clears its pending row and cursor before closing the upstream iterator.
- Added a regression test that injects a transient byte-budget error on the first predicate attempt and verifies the same row is emitted on retry without advancing the source twice.
- Moved fused operator row counters to successful projection completion to prevent retry attempts from double-counting emitted rows.
- Validation: not run locally; exact-HEAD Go tests and CI remain pending.


## P7-117 — Fused projection field-level retry (2026-12-02)

- Extended both Project → Filter and Filter → Project fused iterators with a projection-field cursor and retained field buffer.
- If evaluating a later lazy record field fails with a transient evaluation error, a retry resumes at that field instead of re-reading earlier projected fields.
- Successful projected field values are retained only for the pending row; they are cleared when the row is emitted, rejected, or the iterator is closed.
- Added regression coverage for both fusion orders. The test forces the second lazy field to fail once, then verifies the first field is not evaluated again, the second field is retried, and the upstream row is not consumed twice.
- Validation: not run locally; exact-HEAD Go tests and CI remain pending.


- CI observation for commit `216662292567caa9ae01bcaf28feb974480604a0`: GitHub Actions reported the workflow as failed before any job steps were recorded (runner ID 0; no step summaries or retrievable job logs). This is an infrastructure/startup failure signal, not evidence that the Go tests passed or failed. A fresh push will provide a new run to inspect.


## P7-118 — Distinct retry safety and fused projection checkpoints (2026-12-02)

- `distinctTableIterator` now retains the current source row if key evaluation or hash/fallback-index resource reservation fails transiently. A retry with a fresh evaluation context resumes that row instead of advancing the source and silently dropping it.
- Distinct row indexes and RowsIn/RowsOut/RowsRejected statistics are committed only after the duplicate decision and any required resource reservation succeed. Retried budget failures therefore do not inflate row counts or operator statistics.
- `projectDistinctTableIterator` now retains its input row and projected fields across transient projection or distinct-index failures, with a field cursor and deterministic cleanup on close.
- The Project → Filter → Distinct and Filter → Project → Distinct fused iterators now checkpoint projected fields individually. Filter RowsOut is recorded only after Distinct accepts/rejects the projected row successfully, avoiding retry double-counting.
- Added regression tests for direct Distinct and Project → Distinct: the first context can allocate the base index but fails reserving the first key; a fresh context retries and emits the same row exactly once with consistent source consumption and statistics.
- Validation: tests have been added but not yet executed locally. GitHub Actions status is pending inspection for the latest commit.

- Extended the retry acceptance coverage to the Project → Filter → Distinct fusion path. It verifies a Distinct index budget failure does not re-run the predicate, re-read the source row, or double-count Project/Filter/Distinct operator statistics.

- CI follow-up for commit `3988e060b5b93ce10786e8a1c632d82d6cfcd358`: workflow run `46886744317` failed before runner allocation completed; its only job has `runner_id=0`, no runner name, and an empty steps list. Multiple consecutive pushes show the same infrastructure-level failure. No Go test result is available from GitHub Actions for this batch.


## P7-119 — GroupLazy retries all context-scoped failures (2026-12-02)

- Fixed `groupLazyIterator.initialize` to use the shared `isTransientEvaluationError` classification instead of recognizing only row- and byte-budget exhaustion.
- Lazy grouping now resets its initialization state after depth-limit exhaustion, host cancellation, and deadline expiration as well as row/byte budget errors. A repeatable source can therefore be evaluated again using a fresh EvaluationContext instead of permanently caching a context-scoped failure.
- Added a regression test with a lazy group-key thunk that returns `ErrEvaluationDepthLimit` once and succeeds on the next force. The test verifies the same GroupLazy iterator can be retried and produce its group.
- Validation: regression test added; local execution unavailable in this environment. GitHub Actions status must be checked separately; recent workflow runs have failed before runner allocation and have not produced test results.


## P7-120 — Join probe-side transient failures remain retryable (2026-12-02)

- Extended the streaming Join iterator's transient-error guard from build initialization to the complete probe lifecycle.
- Previously, byte/row budget failures were retryable during probing, but depth-limit, cancellation, and deadline errors after successful build initialization fell through to terminal cleanup. A failed probe-key/candidate comparison could therefore close the iterator even though its row/candidate cursor was intentionally retained.
- Now every error classified by `isTransientEvaluationError` leaves the Join iterator alive. Existing checkpoint behavior keeps `leftKeyPending`, `haveLeft`, and `candidateIndex` unchanged until the relevant operation succeeds.
- Added `TestStreamJoinProbeDepthFailureCanRetryWithoutClosing`, covering a lazy composite probe key that fails once with `ErrEvaluationDepthLimit` and succeeds on retry without pulling the left source row again.
- Validation: regression test added; local Go execution unavailable. GitHub Actions has repeatedly failed before runner allocation (runner_id=0, no steps), so CI has not yet executed tests.


## P7-121 — GroupLocalStreaming retries all transient context failures (2026-12-02)

- Aligned the local streaming Group iterator with the shared transient-error policy already used by GroupLazy and Join.
- Previously, GroupLocalStreaming preserved its active group and lookahead checkpoint only for row/byte budget errors. Depth-limit exhaustion, cancellation, and deadline errors were treated as terminal and closed the source, even though key extraction, comparison, and aggregation cursors were retained for retry.
- The iterator now keeps its state for every error recognized by `isTransientEvaluationError`; non-transient failures still close upstream resources and release retained state.
- Added a regression test that injects a one-shot depth-limit failure while evaluating a lazy group key, then retries the same iterator and verifies the row is emitted without losing the candidate checkpoint.
- Validation: regression test committed but not executed locally. GitHub Actions runner allocation has repeatedly failed before test steps; exact-HEAD Go test status remains unverified.

## P7-115 — Empty membership-set short-circuit (2026-12-02)

- `Table.ContainsAny(table, {})` now returns `false` and `Table.ContainsAll(table, {})` returns `true` before materializing or opening the source table.
- This preserves the empty-set truth table while avoiding unnecessary evaluation, source I/O, and unrelated upstream errors for lazy tables.
- Added a regression test asserting both results and proving the lazy iterator factory is never invoked.
- Commits: `1cb2d7e` (implementation), `82a606f` (regression test).
- Exact-HEAD CI and local Go test/vet execution have not been run in this editing session; validation is pending.

## P7-122 — Streaming table membership (2026-12-02)

- Replaced eager `Table.Materialize` membership evaluation with a single-pass `Table.Iterate` scan.
- `Table.ContainsAny` stops on the first matching source row. `Table.ContainsAll` stops as soon as every requested record has been matched; one source row may satisfy multiple requested records.
- Comparison criteria and record/schema validation are prepared before opening the source iterator, preserving early validation and avoiding unnecessary source acquisition for invalid requests.
- The scan retains the existing column-list and binary comparer semantics, and closes the iterator on success, early exit, exhaustion, and error. Iterator close failures are joined with the primary result/error.
- Avoided wrapping the same iterator close failure twice when the validating iterator had already surfaced it during exhaustion/error handling.
- Added regression coverage for first-match short-circuiting, multi-record matches on one row, ContainsAll early completion, source error propagation, and close-error propagation.
- Commits: `02e5a2f` (streaming implementation), `6a176a9` (multi-record row semantics correction), `ec024f6` (streaming regression tests), `e3705a4` (cleanup-error test).
- Exact-HEAD Go tests, vet, and CI have not been executed in this editing session; validation remains pending.

## P7-123 — Lazy matching-row operators (2026-12-02)

- Added `RemoveMatchingRowsLazy` and `ReplaceMatchingRowsLazy`; both return repeatable lazy table pipelines and do not open/materialize the source during operator construction.
- Standard-library `Table.RemoveMatchingRows` and `Table.ReplaceMatchingRows` now return lazy tables. Existing Go eager methods remain eager wrappers and preserve plan metadata/schema behavior.
- Added a streaming iterator that retains the current row and rule cursor when a comparer returns a transient error, preserves ordered first-match replacement semantics, and closes its source iterator on downstream close.
- Added tests for deferred source opening, streamed removal, first-rule-wins replacement, and empty-rule pass-through. Existing standard-library tests cover comparer, schema, and validation behavior.
- Added an eager replacement regression test to ensure the compatibility wrapper retains `ReplaceMatchingRows` plan metadata and optional-column schema.
- Commits: `da73e11` (lazy operators), `d9ebc15` (streaming tests), `a21a84c` (exact numeric assertions), `ca0e799` (eager plan metadata preservation), `325ed1f` (replacement plan/schema test).
- Exact-HEAD Go tests, vet, and CI have not been executed in this editing session; validation remains pending.


## P7-124 — Lazy Table.RemoveRows (2026-12-02)

- Added `Table.RemoveRowsLazy`, implemented as a repeatable streaming iterator that skips the requested prefix, discards the requested interval, and emits the remaining rows without materializing the source.
- The M standard-library `Table.RemoveRows` builtin now returns the lazy pipeline. The existing Go `RemoveRows(context, offset, count)` method remains eager and materializes the lazy result for API compatibility.
- The iterator preserves its skip/discard counters across transient evaluation errors, closes the upstream iterator on exhaustion/error/downstream close, and retains source schema metadata in the lazy table plan.
- Added tests for deferred source opening, streaming behavior, optional schema preservation, zero-count pass-through, eager API compatibility, and invalid negative arguments.
- Exact-HEAD Go tests, vet, and CI have not been executed in this editing session; validation remains pending.


## P7-125 — Deferred Table.ReverseRows (2026-12-02)

- Added `Table.ReverseRowsLazy`. Reverse remains inherently blocking because the final source row is the first output row, but the source scan is now deferred until the first iterator read instead of occurring when the M builtin is evaluated.
- The reverse iterator retains its buffered prefix and upstream iterator across transient evaluation errors, then emits rows from last to first after EOF. It closes the source iterator after loading and on downstream close.
- M's `Table.ReverseRows` builtin now returns the lazy pipeline. The existing Go `ReverseRows(context)` API remains eager and materializes the lazy result for compatibility.
- Added tests for deferred source scan, reverse ordering, source iterator cleanup, schema metadata, and plan metadata. Existing standard-library tests cover M-visible ordering and source immutability.
- Exact-HEAD Go tests, vet, and CI have not been executed in this editing session; validation remains pending.


## P7-126 — Eager Go API for Table.RemoveLastN (2026-12-03)

- Added `Table.RemoveLastNRows(context, count)` as the eager Go counterpart to `RemoveLastNRowsLazy`, matching the compatibility pattern used by `RemoveRows` and `ReverseRows`.
- The wrapper delegates to the bounded look-behind lazy pipeline, materializes with the caller's `EvaluationContext`, and restores the `RemoveLastN` plan node and details on the eager result.
- Added regression coverage for row ordering, optional-column schema metadata, plan metadata, and negative-count validation.
- M's standard-library path remains lazy; this addition is for Go callers that expect eager table methods. Exact-HEAD tests, vet, and CI remain unverified.

- Also added eager `Table.RemoveFirstNRows(context, count)` over `SkipRowsLazy`, with matching `RemoveFirstN` plan metadata and tests for order, validation, and plan output.


## P7-127 — Eager Go API for Table.LastN (2026-12-03)

- Added `Table.LastNRows(context, count)` as the eager Go counterpart to `LastNRowsLazy`. It delegates to the bounded ring-buffer iterator and materializes with the caller's evaluation context.
- The eager result retains the `LastN` plan node and its bounded-buffer details, while preserving source schema metadata.
- Added regression coverage for output ordering, optional-column schema, plan metadata, and negative-count validation.
- The M standard-library `Table.LastN` path remains lazy. Exact-HEAD tests, vet, and CI have not been executed in this editing session.


## P7-128 — Eager Go APIs for predicate row windows (2026-12-03)

- Added `Table.FirstNRowsByCondition(context, predicate)` and `Table.SkipRowsByCondition(context, predicate)` as eager Go counterparts to the existing lazy APIs.
- Both methods delegate to the lazy streaming implementations and materialize with the caller's evaluation context; M standard-library execution remains lazy.
- Eager results retain explicit `FirstNByCondition` / `SkipByCondition` plan nodes and source links, and preserve the source schema including optional-column metadata.
- Added regression coverage for predicate boundary semantics, output ordering, optional schema, plan metadata, invalid predicate values, and nil receiver handling.
- Exact-HEAD Go tests, vet, and CI have not been executed in this editing session; validation remains pending.


## P7-129 — Optimize Table.Pivot key lookup (2026-12-03)

- Replaced the linear scan over all pivot attribute names with a precomputed name-to-index map.
- Added hash-bucket lookup for hashable pivot group keys, preserving first-seen group order and semantic equality checks within collision buckets.
- Kept a separate fallback list for unhashable composite keys so those values retain the existing structural-equality behavior without disabling indexed lookup for scalar keys.
- The operation remains blocking because it must assemble all key/attribute cells and resolve duplicate cells before producing output.
- Regression suite and CI status for this exact revision remain pending.

## P7-115 — Table equation-criteria function semantics (2026-12-03)

- Implemented explicit unary key-selector and binary logical-comparer dispatch for function-valued `equationCriteria`.
- Unary selectors are invoked for each compared source/lookup row pair and their returned values are compared through `valuesEqualWithContext`; callback failures remain errors.
- Binary comparers continue to receive two row records and must return a logical value.
- Host-provided Callable implementations without introspectable signatures retain the previous binary-comparer fallback for source compatibility.
- Function signatures outside arity one or two are rejected before row iteration.
- Added M-source tests for Contains, ContainsAny, ContainsAll, RemoveMatchingRows and ReplaceMatchingRows with unary selectors, binary Contains comparison, and unsupported arities.
- Expanded tests to cover nested-record, null and exact-rational keys; binary comparers in both matching-row operations; callback-error propagation; missing columns and duplicate criteria.
- StandardLibraryVersion remains 68 because no public intrinsic was added.
- Exact-HEAD tests, race, vet and CI have not yet been run; acceptance is pending.


## P7-116 — Table.Pivot resource and cancellation hardening (2026-12-03)

- Added pre-allocation byte-budget reservation for the requested pivot output-name/index structures.
- Added cancellation checks while validating output columns and assembling result rows.
- Added deterministic byte-budget charging for the temporary list passed to duplicate-cell aggregation callbacks; callbacks are not invoked when the argument reservation fails.
- Added regression cases for pivot metadata budget exhaustion, cancellation, and aggregation-argument budget failure.
- StandardLibraryVersion remains 68. This is resource-safety hardening, not a new intrinsic or a material increase in whole-project compatibility.
- Exact-HEAD Go tests, race, vet and CI remain pending until executed on this commit.


## P7-117 — Lazy Table operator lifecycle matrix (2026-12-03)

- Added a shared lifecycle regression matrix across SelectRows, AddColumn, TransformColumns and Distinct lazy pipelines.
- Each case verifies lazy source opening, early consumer close, exactly-once upstream close, a fresh independent second traversal, complete second-traversal results, and unchanged source row values.
- Added a composed SelectRows pipeline case proving upstream iterator close failures survive wrapper layers and are surfaced at exhaustion without duplicate Close calls.
- Existing retry tests remain the evidence for pending-row preservation across transient byte/row budget and lazy-field failures; this matrix complements rather than replaces those focused tests.
- No public intrinsic changed; StandardLibraryVersion remains 68.
- Acceptance is pending exact-HEAD gofmt, full tests, race, vet, fuzz and CI. GitHub Actions run #2334 failed twice; job log retrieval returned no artifact, so the cause is currently unknown. Do not treat the retry as validation.


### P7-118 — Extended lazy Table lifecycle acceptance

- Extended the repeatability/early-close matrix to SliceRowsLazy, RemoveRowsLazy, ReverseRowsLazy, GroupLocalStreaming, and GroupLazy, in addition to the initial Select/AddColumn/Transform/Distinct operators.
- Every matrix case verifies deferred source opening, early-close propagation, exactly-once upstream cleanup, and a fresh complete second traversal.
- Added close-failure acceptance for the blocking Reverse and global Group adapters; both must surface the upstream close error and must not close the source twice.
- Exact-HEAD formatting, full Go tests, race, vet, fuzz, and CI remain required before this workstream is considered accepted.


### P7-119 — Join probe lifecycle acceptance

- Added JoinLazy lifecycle coverage for deferred probe-source opening, early Close before build/probe consumption, exactly-once upstream cleanup, and independent repeated traversal.
- Added explicit probe Close error propagation coverage after a joined row has been produced.
- Existing join tests already cover build-side budget retry, candidate-comparison retry, cancellation, terminal-error cleanup, semantic fallback, all join kinds, and build-state release; the new tests connect these cases to the public lazy Table iterator lifecycle.
- Exact-HEAD gofmt, full tests, race, vet, fuzz, and CI remain pending; no pass is claimed from unavailable runner logs.


### P7-120 — Stable terminal error and cleanup-error replay

- Fixed the shared validating table iterator so its cached terminal error includes both the original read/validation failure and any upstream Close failure.
- Repeated Next calls after terminal failure now replay the complete joined error; repeated Close remains idempotent and retains the cleanup error.
- Added a regression test asserting both error causes remain discoverable with errors.Is across repeated Next and Close, and upstream cleanup occurs exactly once.
- Exact-HEAD gofmt, full tests, race, vet, fuzz, and CI remain pending. The previous run failed but GitHub's job-log endpoint returned BlobNotFound, so the failure stage is still unknown.


### P7-121 — Validation failure cleanup replay

- Extended the shared iterator terminal-error regression matrix beyond source-read failures to schema/row validation failures.
- The new case verifies that a malformed row triggers cleanup, the cleanup error remains discoverable on repeated Next calls, the terminal error text is stable, and upstream Close runs exactly once.
- Exact-HEAD formatting, full tests, race, vet, fuzz, and CI remain pending; hosted logs have continued to return BlobNotFound.


## P7-124 — Join/group/filter/project composition

- Added an end-to-end public pipeline regression for JoinLazy → GroupLocalStreaming → SelectRowsLazy → SelectColumnsLazy.
- Verified group aggregation output is consumed by the downstream predicate, output projection preserves the expected group order, and early Close releases both Join inputs exactly once.
- Repeated traversal reopens both lazy source factories and returns the complete filtered/projected result; each traversal closes both sources exactly once.
- This is composition/lifecycle coverage, not a claim of full Table.Group or Power Query compatibility.
- Exact-HEAD Go tests, race, vet and CI remain pending; the latest Actions run is marked failed but exposes no steps or downloadable logs, so its failure stage cannot be attributed.


## P7-130 — Table schema conformance matrix (2026-12-03)

- Added constructor-level schema cases for ordered row normalization, synthesized optional fields, explicitly nullable typed fields, unknown fields, missing required fields, and primitive type mismatches.
- Added lazy-source acceptance proving schema validation is deferred until traversal, malformed rows close the upstream iterator, and the cached terminal error replays both the type failure and source cleanup failure.
- This is regression coverage for existing schema enforcement; it does not claim new M-language compatibility.
- Exact-HEAD gofmt, `go test ./...`, race, vet, fuzz, and CI remain pending. The new test commit has not been executed in a Go environment during this editing session.

- Follow-up coverage also verifies schema metadata is deeply detached from caller-owned type values and returned `Columns()` snapshots, and rejects empty/duplicate column names.


## P7-131 — Aggregation and outer-join schema contracts (2026-12-03)

- Extended `TableAggregation` with an optional structural result type annotation, retaining the legacy `TypeName` field for compatibility.
- Propagated aggregation result annotations through materialized Group, deferred GroupLazy, bounded-state GroupLocalStreaming, and AggregateTableColumn output schemas. Existing NewTable / lazy iterator validation now rejects callback results that violate declared output types.
- Added execution-mode parity tests for valid typed aggregations and wrong-type rejection.
- Fixed outer Join schema metadata so nullable wrapping updates both the structural Type and legacy TypeName (for example, `number?`), not just one representation.
- Added left/full outer join schema tests, including null cells for unmatched rows.
- Exact-HEAD gofmt, `go test ./...`, race, vet, fuzz, and GitHub Actions remain pending; repository writes have not been executed in a local Go environment during this session.

- Follow-up audit caught and corrected a missed propagation site in GroupLocalStreaming; all three Group execution modes now publish the declared aggregation Type in their output schema.


## P7-132 — Table.Combine type reconciliation (2026-12-03)

- Kept the existing stable union-column order and optionality rules, and made the widened fallback schema explicit as semantic `any` rather than leaving a missing structural type annotation.
- Compatible input columns retain their common declared type; incompatible or partially unknown schemas widen to `any`. Explicit table-type schemas continue to define the requested output contract and are validated as rows are consumed.
- Added regression coverage for preserving a shared structural type and widening mixed numeric/text inputs.
- Runtime execution and exact-HEAD CI remain pending.

## P7-133 — Pivot / Unpivot type propagation (2026-12-03)

- Unpivot now derives the output value column's type from the selected source columns: identical declared types are retained; mixed or partially unknown types widen to semantic `any`. The generated attribute column now carries an explicit text type.
- Pivot without a custom aggregator continues to preserve the source value-column type. When an arbitrary aggregation callback is supplied, the generated columns widen to `any` because the callback has no declared return-type contract; retaining the source type would be unsound.
- Added tests for homogeneous/mixed/unknown Unpivot schemas and conservative Pivot aggregation widening.
- Runtime execution and exact-HEAD CI remain pending.

- Follow-up regression test verifies that an explicit `Table.Combine` table type is enforced when the lazy result is consumed, rather than only when the plan is constructed.
- GitHub Actions runs for commits `35d44d2` and `fbbdebf` both failed before a runner was assigned (`runner_id=0`, no steps executed). This is an infrastructure/startup failure, not evidence of a Go test failure; local Go execution remains unavailable in this session.


## P7-134 — TransformColumns output type contracts (2026-12-03)

- `Table.TransformColumns` now normalizes declared output types into both structural `semantic.Type` and the legacy `TypeName` field. A supplied structural type is canonical; a recognized TypeName-only annotation is upgraded to a structural type.
- An unannotated per-column callback widens only its transformed column to semantic `any`. An unannotated default callback widens every column it may transform. This avoids retaining an input type that an arbitrary callback can invalidate.
- Explicit output types continue to be enforced by the normal lazy table row validator at consumption time, without opening the source while planning.
- Added regression tests for wrong callback return types, typed and untyped callbacks, default transforms, and TypeName/structural metadata consistency.

## P7-135 — AddColumn schema metadata parity (2026-12-03)

- `AddColumnTypedLazy` now publishes the declared type in both `Type` and `TypeName`; unannotated AddColumn retains its existing unknown-type behavior for compatibility.
- Added a regression test for typed AddColumn metadata parity.

### Validation status

- GitHub Actions push runs through commit `de8520b` continue to fail before runner assignment (`runner_id=0`, no steps executed). This is an Actions infrastructure/startup failure; it provides no evidence about Go compilation or test results.
- No local Go toolchain execution was available during this session. The new and existing tests remain unverified until a runner executes them.


## P7-136 — Nested Record/List expansion schema propagation (2026-12-03)

- `Table.ExpandRecordColumn` now distinguishes field optionality from nullability. Optional record fields remain Optional in the expanded schema; a nullable outer Record makes each expanded field nullable. Unknown nested Record schemas widen explicitly to `any`.
- Updated the Record expansion regression matrix to cover required/optional fields and nullable outer records.
- `Table.ExpandListColumn` now propagates the declared List item type to the expanded column. Nullable/optional source lists make the expanded item nullable; unknown item types are represented as `any`.
- Added tests for List item type propagation and nullable List behavior.

## P7-137 — Table.ExpandTableColumn (2026-12-03)

- Implemented and registered `Table.ExpandTableColumn` with lazy one-to-many row expansion.
- Outer row values are repeated for each nested row; null and empty nested tables produce no rows.
- Expanded fields replace the nested table column in its original schema position. Duplicate names, missing columns, invalid field lists, and output-name collisions are rejected before iteration.
- Nested Table row Record types propagate to output columns, including Optional field metadata; unknown nested schemas widen to `any`.
- Added coverage for language-level execution, null/empty nested tables, schema propagation, output ordering, laziness/repeatability, and invalid requests.

### Validation status

- These commits have not yet been verified by a Go runner. Previous GitHub Actions runs failed before runner allocation; do not interpret those runs as successful tests or code failures.


## P7-138 — Recursive semantic type reconciliation for Table.Combine (2026-12-03)

- Added a shared recursive semantic type merger for primitive, nullable, List, Record, and Table types.
- Table.Combine now reconciles nested schemas instead of requiring top-level type-string equality. For example, list<record{id: number}> combined with list<record{label: text}> becomes list<record{optional id: number, optional label: text}>.
- Conflicting primitive types widen only the affected nested field to any; compatible sibling fields retain their precise types.
- Nullable input types remain nullable, and a column marked Optional by any input remains Optional in the combined schema. Missing columns continue to make the output column Optional.
- Explicit output table types remain authoritative and continue to be enforced by row validation during consumption.
- Added regression coverage for nested List/Record union, local field widening, nullable propagation, Optional metadata, and TypeName/structural-Type consistency.
- Exact-HEAD gofmt, go test ./..., race, vet, fuzz, and GitHub Actions remain pending; no test pass is claimed.


## P7-139 — Group and NestedJoin structural schema propagation (2026-12-03)

- Table.NestedJoin now publishes a structural `table<record{...}>` type for its nested result column, derived from the right-side table schema. Nested field types and Optional flags are retained; the schema is not reduced to the generic `table` label.
- IncrementalTableAggregation now accepts an optional semantic result Type, and GroupIncremental preserves it on the output aggregation column. Existing TypeName-only declarations remain compatible.
- Added tests for NestedJoin nested-table schema and GroupIncremental structural aggregation metadata.
- Existing GroupLazy and blocking Group paths already preserve `TableAggregation.Type`; this batch closes the metadata gap in the incremental API.
- Exact-HEAD formatting and tests are pending. No local Go toolchain validation is available in this session; GitHub Actions result will be checked separately.

- Centralized aggregation output-column construction across blocking Group, GroupLazy/local streaming Group, and GroupIncremental. When a structural Type is supplied without legacy TypeName, TypeName is now derived from the semantic type; absent annotations retain the `any` fallback.


## P7-140 — Outer-join nullable schema fallback

- Updated nullableJoinColumns so outer/anti joins preserve nullability in legacy TypeName-only schemas instead of silently leaving those columns declared non-nullable.
- Structural semantic types remain authoritative: nullable Type metadata now always synchronizes TypeName, including inputs that were already nullable but carried a stale legacy name.
- The helper remains non-mutating and idempotent; columns with no type information remain unknown rather than receiving an invented type.
- Added regression tests for legacy names, already-nullable structural types, stale TypeName, unknown types, input immutability, and JoinLazy outer-join schema propagation.
- Validation: changes are committed to main; exact-HEAD Go formatting/tests/CI have not yet been confirmed. No test pass is claimed.


## P7-141 — AggregateTableColumn schema normalization

- Routed AggregateTableColumn result-column construction through aggregationResultColumn, matching blocking Group, GroupLazy/local Group, and GroupIncremental.
- Structural semantic Type now supplies a missing TypeName and overrides a stale legacy TypeName; type metadata is cloned consistently.
- Added a regression test covering both derived and stale TypeName values on aggregation result columns.
- Validation: committed to main. CI status and local Go tests have not been verified in this environment; no test pass is claimed.


## P7-142 — Unify eager and lazy ExpandTableColumn semantics

- Replaced the separate eager expansion algorithm with an adapter over the existing lazy operator, followed by materialization in the caller's evaluation context.
- Eager and lazy APIs now share validation, output ordering, structural nested-row schema propagation, and one-to-many behavior.
- Fixed behavioral divergence: null and empty nested tables now consistently contribute zero rows instead of the eager API rejecting nulls or synthesizing a null-valued output row for empty tables.
- Fixed empty-outer-table schema loss: selected output column types and Optional flags now come from the declared nested table/record type, even when no data rows are available.
- Added regression tests comparing eager and lazy results for populated/null/empty nested tables and checking declared schema propagation with an empty outer table.
- Validation: commits are on main. Exact-HEAD Go formatting/tests and CI still need a working runner; no test pass is claimed.


## P7-143 — Eager adapters for record/list expansion (2026-12-03)

- Added public `Table.ExpandRecordColumn` and `Table.ExpandListColumn` convenience methods.
- Both methods delegate validation, row semantics, type propagation, and iterator lifecycle to the existing lazy standard-library operators, then materialize with the caller's EvaluationContext. No second eager algorithm was introduced.
- Added parity tests for eager versus lazy row results, null record/list cells, empty lists, selected-field type and Optional metadata, and empty outer tables with nullable structural record schemas.
- The new methods complement P7-142's eager Table expansion adapter and establish one consistent API pattern across all three expansion kinds.
- Validation: commits are on main. GitHub Actions for the latest test commit is queued; exact-HEAD gofmt, go test, race, vet, and CI are not yet verified. No test pass is claimed.


## P7-144a — TransformColumns missing-field and schema consistency

- Fixed duplicate operation validation in `TransformColumnsWithMissingFieldLazy`: duplicate column transformations are now rejected consistently for all MissingField modes, including Ignore when the referenced column is absent from the declared input schema.
- Added regression coverage for the previously accepted duplicate-missing-column case.
- Added a schema/value contract test for MissingField.UseNull: the synthesized output field remains Optional, retains its declared nullable semantic Type and matching TypeName, and materializes as null.
- Scope is intentionally narrow: this is the first concrete correction from the P7-144 schema audit, not a claim that all table operators have completed the audit.
- Validation: source and tests are committed on main. Exact-HEAD Go tests and CI have not yet been confirmed; no test pass is claimed.


## P7-144b — Canonical structural column type metadata (2026-12-03)

- Fixed the table schema boundary in `newTableWithContext`: when a `TableColumn.Type` is explicitly supplied, it is authoritative and the compatibility `TypeName` is normalized to `Type.String()`.
- This prevents contradictory schema descriptions from surviving construction and later being interpreted differently by operators that consult the structural type versus the legacy name.
- Added a regression test constructing a text-typed column with a stale legacy `TypeName: "number"`; the accepted schema now exposes consistent `Type` and `TypeName`.
- This normalization deliberately does not infer structural types from legacy TypeName-only columns, avoiding an unrequested tightening of historical validation behavior.
- Commits: `206f6e5ba43d675983908e7ef03a3983402d0f55` (implementation), `bde2f887962bb5259c3e0368190f379cc112e489` (regression test).
- Validation: GitHub Actions continues to report failures, but the job log endpoint has not exposed diagnostics in this session. Exact-HEAD local Go tests, race, and vet are not verified; no pass is claimed.


## P7-144c/d — Nullable conversion boundaries and optional-field expansion (2026-12-03)

- Added TransformColumnTypes regression coverage for nullable targets: null values remain null, non-null text values are converted using the underlying primitive target, and the output schema retains the nullable type.
- Added the complementary non-nullable boundary test: a null source value is rejected by the output table's declared non-nullable schema during materialization.
- Fixed Table.ExpandRecordColumn so a selected field declared Optional in the source record type may be absent at runtime; expansion emits null for that output cell. Missing required or undeclared fields still produce an error.
- Applied the same rule to Table.ExpandTableColumn using the nested table's declared row-record type. Optional nested fields that are absent are represented as null; required fields remain errors.
- Added a regression row to the eager/lazy record expansion parity test where the optional nested field is omitted entirely.
- Commits: `1bbf922336402afdbe82cc0cd8972267e205a5b1` (nullable conversion tests), `eb955bc31931d66fd85a5c1ef31955a95ed457e0` (record expansion fix), `4f21d714ce7ec2658308650de21536ee395214e7` (nested table expansion fix), `665b4b4f493d007c4f8b90a9594bf8dbee7f5c5b` (optional-field regression test).
- Validation: GitHub Actions reports failure on these pushes, but the job endpoint provides neither steps nor logs, so the failing stage and cause cannot be established. No local Go test result is available; do not treat the CI result as a pass.


## P7-144e — Explicit schema optionality and Table.Schema nullability (2026-12-03)

- Fixed Table.Combine with an explicit table type: it no longer marks every declared output column Optional. Required/Optional metadata from the supplied table type is preserved instead of silently weakening the caller's schema contract.
- Fixed Table.Schema's IsNullable field to report semantic type nullability only. An Optional field is not automatically a nullable-typed field; the two concepts remain distinct throughout schema inspection.
- Added regression coverage for required explicit Combine columns and for Optional-but-non-nullable versus nullable type metadata.
- Validation: source and tests are committed on main. The latest Actions job is marked failed but exposes steps: null; local Go execution is unavailable in this editing session, so no test pass is claimed.


## P7-144f — Pivot nullability contract (2026-12-03)

- Corrected `Table.Pivot` output schema: each generated pivot field is present in every output record, while key/attribute combinations without a cell carry `null`. The generated field is now required with a nullable value type (`number?`, etc.), rather than being marked Optional.
- Arbitrary aggregation callbacks still widen their output to `any` when no return annotation is available; `any` already admits null and is not redundantly wrapped.
- Added regression coverage for typed pivot columns and missing-cell materialization, including the distinction between Optional and Nullable metadata.
- Validation: implementation and regression tests are committed to `main`; GitHub Actions has historically returned failed jobs with `steps: null`, so this turn does not claim a passing CI run.


## P7-144g — Unpivot optional-field semantics (2026-12-03)

- `Table.Unpivot` / `Table.UnpivotOtherColumns` now distinguish an absent Optional field from an absent required field. An absent selected Optional field is treated like a null cell and omitted from unpivot output, matching the existing null-cell behavior.
- An absent Optional retained/key field remains absent in the emitted record rather than causing a false missing-column error. Required missing fields continue to fail.
- Added lazy-source regression coverage for both selected and retained Optional fields.
- Validation: implementation and tests are committed on `main`; CI status will be checked after the documentation commit. No local test execution is available in this session.


## P7-144h — Unpivot value nullability inference (2026-12-03)

- `Table.Unpivot` and `Table.UnpivotOtherColumns` omit null-valued cells. Their generated value column therefore no longer inherits nullable wrappers from source columns when all selected columns share the same underlying type.
- Structural `TypeNullable` metadata and legacy `TypeName` suffixes are both normalized before common-type comparison. A nullable and non-nullable source column of the same base type now infer that base type; genuinely mixed types still widen to `any`.
- Added regression cases for structural nullable types, mixed nullable/required columns, and legacy TypeName-only metadata.
- Validation: changes are committed on `main`; CI status is pending. This session cannot run Go tests locally.

## P7-125 — Unpivot iterator lifecycle regression coverage (2026-12-03)

- Added an end-to-end lifecycle regression for the lazy `Table.Unpivot` adapter.
- The test consumes one output row, closes early, verifies exactly-once upstream cleanup, then traverses the same unpivot result again and verifies all rows are returned from a fresh source iterator.
- The test also asserts source-row immutability across both traversals.
- This is additional acceptance coverage for the existing streaming implementation; no runtime behavior or intrinsic registration changed.
- Exact-HEAD formatting, unit tests, race tests, vet and CI have not been run from this GitHub-only editing session. Do not treat the test as passed until the matching workflow completes.

## P7-126 — Unpivot terminal cleanup error preservation (2026-12-03)

- Fixed `unpivotTableIterator.finish` to join source and upstream-close failures with `errors.Join`, preserving both error identities for `errors.Is` callers.
- Cache the complete joined terminal error so repeated `Next` calls replay the same source and cleanup causes. A cleanup-only failure is also cached consistently.
- Added a regression test for repeated terminal-error replay and exactly-once upstream close.
- The earlier P7-125 lifecycle test remains committed; the corresponding Actions run failed, and the connector did not expose its logs/steps. The cause is unknown. Exact-HEAD validation for P7-126 is pending; no local Go test result is claimed.

## P7-127 — Filter transient-error row retention (2026-12-03)

- Updated the row-at-a-time `filterTableIterator` to retain its current source row when predicate evaluation fails. A retry with a fresh EvaluationContext now re-evaluates the same row instead of advancing past it.
- Predicate row numbering advances only after a successful logical result; rejected rows are committed and cleared exactly once.
- `Close` now releases any retained row and safely handles a nil upstream iterator.
- Added regression tests for retry-after-budget-error, source cursor stability, successful pending-row release, and explicit-close cleanup.
- Validation: code and tests are committed on `main`; no local Go test execution is available in this session. CI will be checked against the exact resulting commit.


## P7-145 — ExpandTableColumn declared-field validation (2026-12-03)

- `Table.ExpandTableColumn` now rejects requested fields absent from a known nested table row-record schema during lazy plan construction.
- This closes a zero-row validation hole: an empty outer table no longer suppresses errors for misspelled or undeclared nested fields.
- Optional field metadata continues to be read from the declared nested row schema. If the nested schema is unknown, validation remains deferred to row consumption.
- Added a zero-row regression test.
- Validation remains pending: GitHub Actions runs fail before runner allocation (`runner_id=0`, no steps); no local Go test result is available. No passing test claim is made.


## P7-146 — Table.Combine absent-field semantics (2026-12-03)

- The Combine iterator now omits source fields that are absent from an input row. The central table-schema boundary then normalizes Optional omissions to null.
- This avoids confusing a missing Optional field with a present explicit null, which must still obey the declared column nullability.
- Added a regression test for disjoint input schemas, inferred Optional non-nullable columns, successful materialization, and normalized null reads.
- Validation is pending on exact HEAD; this session has no local Go test execution.


## P7-147 — Table.Combine iterator lifecycle (2026-12-03)

- Explicit Combine iterator closure now caches and replays the upstream close error; repeated Close calls do not re-close the same iterator.
- Natural exhaustion detaches the upstream iterator before closing it, preventing duplicate cleanup when a close failure propagates through the outer validating iterator.
- Added regression tests for close-error identity and exactly-once upstream cleanup.
- Exact-HEAD validation is pending; this session cannot execute Go tests locally.


## P7-148 — TransformColumns typed UseNull contract (2026-12-03)

- Locked down typed `MissingField.UseNull` behavior: generated columns remain Optional while retaining the declared non-nullable output type.
- The callback receives an explicit null for the inserted value and may convert it to the declared type; returning null unchanged must fail during row consumption.
- Added positive and negative regression tests. Runtime implementation required no change in this increment.
- Exact-HEAD CI validation is pending; local Go tests were not executable in this session.


## P7-149 — Semantic type merge correction (2026-12-03)

- Corrected the common-supertype rule so `any` and `unknown` absorb nullable concrete types as `any`, rather than producing the redundant and misleading `any?`.
- Preserved nullable lifting for concrete types and recursive record-field merging.
- Added tests for operand order, unknown types, nullability, and nested record optionality.
- Exact-HEAD CI validation is pending; local Go tests were not executed in this session.


### P7-149 follow-up

- Also canonicalized nullable wrappers around `any` and `unknown` before type joins, with dedicated regression cases. These wrappers are semantically redundant and must not produce `any?`.

## P7-148 — Table.Combine retry after lazy row conversion failure (2026-12-03)

- Added a regression test where a lazy source-row field fails once with a transient byte-budget error and succeeds on retry under a fresh evaluation context.
- Verified the Combine adapter retains the pending source row, does not advance or reopen the source, evaluates the field once per attempt, and closes the upstream iterator exactly once after exhaustion.
- The test exercises the existing pending-row checkpoint; it does not claim all Table iterator families are retry-safe.
- Exact-HEAD CI must pass before acceptance. The initial workflow attempt failed; its failed job was explicitly re-run. No passing result is claimed while the retry is pending.

## P7-159 — Table.Combine terminal-error cleanup

- Permanent source-read, lazy-row conversion, and output-record construction errors now enter one terminal cleanup path.
- The active upstream iterator is closed on permanent failure; a cleanup failure is joined with the primary error rather than masking it.
- The terminal error is retained for repeated Next calls. Context-scoped transient failures continue to preserve the active iterator and pending row for retry.
- Added regression tests for combined read/close error causes, exactly-once cleanup, and non-repeated evaluation after a permanent lazy-field failure.
- Commits: `7761764` (runtime state handling), `54ec9c1` (errors.Join import), `4057817` (regression tests).
- Validation: Actions jobs for these commits report failure with zero steps; logs are unavailable. This is an infrastructure/runner signal, not proof of a source test failure, and no passing test is claimed.

## P7-160 — Table.FromRecords iterator error contract (2026-12-04)

- Permanent list-item, row-shape, selected-field, and row-construction failures are now retained as terminal iterator errors.
- Transient evaluation failures preserve the current record index for retry under a fresh EvaluationContext.
- Row position advances only after the complete output row is successfully constructed.
- Added regression tests for permanent lazy-field failure (exactly-once evaluation) and transient lazy-field retry (same row returned).
- Commits: `9438f06` runtime; `932a1df` tests.
- Validation: the repository's workflow is configured for gofmt, full tests, Unicode reproducibility, lexer fuzzing, vet, and race tests. No workflow run is currently visible for the test commit; no passing result is claimed.

## P7-161 — Table.Column / Table.FromRecords error-state consistency (2026-12-03)

- Table.Column now caches terminal read and cleanup errors. Repeated access to the failed list index returns the same error instead of silently reporting exhaustion.
- Transient Table.Column failures remain retryable only after successful iterator cleanup; the cached prefix is replayed on a fresh traversal.
- Table.FromRecords now emits explicit null for every missing selected field under MissingField.UseNull, including optional typed columns.
- Added regression coverage for persistent primary+cleanup error visibility and exactly-once Close.
- Commits: `0a0882f`, `13bfe46`, `ca0aba7`, documentation `91843e3`.
- Validation remains pending: Actions run `47111425594` exposes no job steps and no downloadable logs; local checkout was blocked by DNS resolution failure. No test pass is claimed.

## P7-162 — Eager table conversion cleanup errors (2026-12-03)

- Table.ToRows, Table.ToColumns, and Table.ToList now join primary conversion/read failures with iterator Close failures instead of formatting cleanup errors with `%v` and losing their error identity.
- Close failures after otherwise successful conversion remain returned to the caller.
- Added a shared regression matrix verifying both read and Close errors remain discoverable and Close occurs exactly once for all three conversions.
- Updated Table.Column terminal lifecycle tests to verify repeated reads return retained terminal errors.
- Commits: `52f9222`, `e727430`, `7648098`, `cd6c6dd`.
- Validation: Actions run `47111912320` exposes no job steps; logs are unavailable. Exact-HEAD Go tests remain unverified.

## P7-163 — Table.FromRows incremental allocation budget (2026-12-03)

- Reworked Table.FromRows to avoid staging every row in a second full matrix before creating records.
- Each output row now reserves bytes before allocating its RecordField slice and record; the output slice no longer preallocates from the input row count.
- Preserved explicit schema, empty input, width validation, and zero-column rejection behavior.
- Added a partial-budget regression proving the first row is charged and the next row is rejected before allocation.
- Commits: `c68b4ec`, `864b105`, `c993b2f`, `b8c77f3`.
- Actions run `47112488081` failed without step summaries or logs; no test pass/failure attribution is possible.

## P7-164 — Table.FromColumns incremental output allocation budget (2026-12-03)

- Changed Table.FromColumns from one all-rows reservation to incremental per-row reservations before RecordField/Record allocation.
- Removed eager row-slice capacity allocation; rows are appended only after the current row passes its budget check.
- Preserved ragged-column null padding, Optional inference, explicit schema handling, and empty shapes.
- Added a regression asserting 112 bytes consumed for the first row and rejection of the second under a 150-byte budget.
- Commits: `f43f37a`, `16aafea`.
- Actions run `47112807894` was queued at inspection time; no test result is claimed yet.
- Remaining allocation limitation: source column lists are materialized to slices before output rows are built.

## P7-165 — Table.FromColumns source matrix removal (2026-12-03)

- Replaced outer and per-column `ListWithContext` materialization with indexed access.
- Retain only source column Values and their lengths; removed the full `[][]Value` input staging matrix.
- Preserve row budget charging for known-length lists and avoid double-charging generated lists whose length traversal already charges items.
- Output records remain incrementally byte-budgeted.
- Added generated inner/outer list round-trip cases using `List.Select`.
- Commits: `b66da39`, `9edb4a3`.
- Dynamic list lengths still require full traversal to determine maximum row count and Optional metadata; known-length source cells are no longer copied into a second matrix.

- Follow-up: direct indexed access now checks host cancellation at outer-column, row, and cell boundaries (`859db09`).

## P7-166 — FromRows / FromList indexed input consumption (2026-12-03)

- `Table.FromRows` no longer materializes the full outer rows list or each row's values slice. It uses indexed access after resolving finite lengths and keeps incremental output byte reservations.
- `Table.FromList` no longer materializes its full input list or each splitter result into staging slices. It preserves `ExtraValues.Error`, `Ignore`, `List`, and default padding behavior.
- Added generated outer/inner list regression cases for FromRows and generated outer/splitter-result plus ExtraValues tests for FromList.
- Added incremental FromList budget test: 150 bytes allows the first two-column row (112 bytes) and rejects the next.
- Commits: `bc2e554`, `f886130`, `c79f793`, `8ecccac`, `3578fbe`.
- Latest commit had no associated Actions run returned; local tests were not run, so test status remains unverified.

## P7-167 — Budget nested ExtraValues.List output

- Fixed a byte-budget gap in `Table.FromList`: values retained by `ExtraValues.List` now reserve storage before the nested list backing slice is allocated.
- Avoided a second slice copy by constructing the nested List Value directly, and added cancellation checks while collecting overflow values.
- Added a regression test proving the nested list is rejected before allocation when the byte budget is exhausted.
- Commits: `0597ff0`, `523830c`. Latest Actions run was not available; local tests remain unverified.

- Follow-up optimization: default CSV and scalar splitter paths now construct their newly owned List backing slices directly, avoiding `ListValue`'s second copy (`66c536d`).
- CI diagnosis: latest Actions job failed before starting a runner (`runner_id=0`, no steps, no downloadable logs). This does not establish a test failure; tests remain unverified.


## P7-191 — Repair fused table iterator source integrity (2026-12-04)

- Inspected the exact `main` HEAD after the P7-187 work. `runtime/table_pipeline_fusion.go` contained three malformed splice fragments and a duplicated implementation block; the duplicate declared the Filter → Project → Distinct iterator using the wrong type name.
- Removed only the malformed/duplicated source region, preserving the two intended iterator implementations and their existing retry/terminal cleanup logic.
- Structural source check: one package declaration, one import block, and exactly one declaration for each fused iterator type.
- Previous HEAD `acb0890` and repaired exact HEAD `41123e5` both have failed Actions runs with `runner_id=0`, no runner name, and no job steps. This indicates runner allocation/startup failure; it does not establish a source/test failure. Local Go execution was unavailable, so formatting, unit tests, fuzzing, vet, and race remain unverified.
- This repair does not change the overall compatibility estimate. Next: verify the repair commit through full CI, then extend differential coverage for permanent source-read failures, close-error replay, cancellation between stages, and EOF cleanup.


## P7-192 — Fused table iterator EOF lifecycle (2026-12-04)

- Fixed both fused operator orders to close the upstream iterator when it returns EOF.
- EOF cleanup is idempotent; the first Close error is returned and cached as the terminal Next result. Repeated Next/Close calls do not close the source again.
- Added regression coverage for both fused iterators, repeated Next, repeated Close, and exactly-once upstream cleanup.
- Actions for test commit `83b3a518` failed before runner allocation (`runner_id=0`, no steps); the failed job has been re-queued. No Go test pass is claimed.
- Next: verify the rerun, then cover permanent source-read errors and cancellation between pipeline stages.


## P7-193 — Fused iterator source-error lifecycle (2026-12-04)

- Added regression tests for both fused operator orders: permanent upstream read errors close the source exactly once, combine read and cleanup errors, and replay the terminal result; transient read errors leave the source open and allow a later retry.
- Runtime behavior was already implemented through the terminal `fail` path; this batch strengthens direct coverage rather than claiming a new runtime capability.
- Test commit: `7be5596e8c7e7ab0ee31335a9172d99b34a00425`.
- Local Go tests, gofmt, race, and vet were not run. Previous Actions attempts failed before runner allocation (`runner_id=0`, no steps); exact-HEAD CI remains unverified.
- Next: cancellation at fused stage boundaries and differential lifecycle comparisons with unfused operators.


## P7-194 — Cancellation between fused stages (2026-12-04)

- Added a stage-boundary regression for Filter → Project → Distinct: a predicate commits successfully and cancels the host context before projection/distinct completes.
- The test asserts the current source row is retained, the committed predicate is not rerun, the source is not reread or prematurely closed, and a fresh context can resume the row.
- This is regression coverage for the existing pending-stage cursor contract; no production runtime code changed.
- Local Go tests/gofmt/race/vet were not run. Exact-HEAD Actions status is pending; earlier jobs repeatedly failed before runner allocation.
- Next: exercise cancellation at Project → Filter → Distinct boundaries and add a lifecycle differential matrix for fused versus unfused compositions.


## P7-195 — Project-first fused cancellation boundary (2026-12-04)

- Added the symmetric Project → Filter → Distinct cancellation regression: projection and predicate complete, then cancellation interrupts Distinct key construction.
- The test verifies the pending projected row survives, the committed predicate is not replayed, the source is not reread or closed, and a fresh context completes the same row.
- No production runtime code changed; this extends stage-boundary coverage for the second fused operator order.
- Local Go tests/gofmt/race/vet were not run. Actions runner allocation has repeatedly failed before any job step; exact-HEAD CI remains unverified.
- Next: test cancellation during Distinct key generation itself (including nested/lazy values), and add fused/unfused lifecycle differential assertions.

## P7-196 — Fused Distinct fallback budget retry (2026-12-04)

- Added both fused operator orders to the composite-key fallback budget retry matrix.
- A 128-byte evaluation budget permits Distinct index initialization but rejects retaining the composite fallback key; the iterator must retain the projected row and retry with a fresh larger-budget context.
- Assertions cover exactly one source read, no premature close, no repeated predicate evaluation, successful output after retry, and exactly-once explicit cleanup.
- No production runtime code changed. Local Go tests/gofmt/race/vet were not run; CI runner allocation remains unreliable, so the new regression is not yet confirmed by execution.
- Next: differential-check the same budget/cancellation sequence against unfused Project/Filter/Distinct composition and audit accounting/statistics consistency.

## P7-197 — Fused/composed lifecycle differential matrix (2026-12-04)

- Added a differential matrix for both Project → Filter → Distinct and Filter → Project → Distinct.
- Each case drains fused and unfused iterator compositions over the same multi-row duplicate/rejection fixture, then compares complete row values and first-occurrence order.
- The matrix also compares predicate invocation counts and upstream Next counts, and verifies the lifecycle distinction explicitly: fused iterators close upstream at EOF; composed wrappers release upstream on explicit Close; both end with exactly one upstream Close.
- This is successful-path lifecycle parity coverage, not yet a transient-error parity claim. The unfused wrappers do not necessarily commit the same internal stage cursors as the fused implementation under all failures.
- No production runtime code changed. Local Go tests/gofmt/race/vet were not run; Actions runner allocation remains unverified.
- Next: build a failure/retry differential fixture only where the composed operators' retry semantics are equivalent, and compare resource-budget accounting without asserting false parity.


## P7-198 — Fused Distinct operator-statistics semantics (2026-12-04)

- Added explicit accounting assertions for both fused operator orders using the same nine-row fixture.
- Filter must report 9 input rows, 9 predicate evaluations, 7 accepted rows, and 2 rejected rows.
- Distinct must report 7 input rows, 4 unique outputs, and 3 duplicate rejections.
- Project accounting is order-sensitive by design: Project → Filter processes all 9 rows; Filter → Project processes only the 7 accepted rows.
- This batch adds regression coverage only; no production statistics logic changed. Local Go tests/gofmt/race/vet were not run; Actions runner startup remains unverified.
- Next: compare resource-byte accounting for scalar/hashable and composite/fallback Distinct keys, including transient retry, and review whether fused/unfused instrumentation reports equivalent logical work.


## P7-199 — Distinct fallback budget retry accounting (2026-12-04)

- Extended both fused composite-key budget-retry cases with TableExecutionStats assertions.
- After the 128-byte context accepts the 64-byte Distinct index initialization but rejects the 72-byte fallback retention, stats must show DistinctHashIndexBytes=64 and DistinctFallbackBytes=0.
- After retry with a fresh larger-budget context, stats must show DistinctHashIndexBytes=64 and DistinctFallbackBytes=72, proving the failed charge is not reported and the successful retained entry is counted once.
- The test also preserves prior guarantees: one source read, one predicate evaluation, no premature close, successful retry, and exactly-once explicit cleanup.
- No production runtime code changed. Local Go tests/gofmt/race/vet were not run; Actions runner allocation remains unverified.
- Next: audit equivalent accounting for hashable keys and multi-row fallback comparisons, then compare fused/unfused resource estimates only where retained-state contracts match.


## P7-200 — Distinct hashable-key resource accounting (2026-12-04)

- Added a direct iterator regression with two unique scalar keys and one repeated key.
- The expected DistinctHashIndexBytes total is the fixed 64-byte initialization plus one (encoded-key length + 96-byte entry estimate) charge per unique key.
- The repeated key must be rejected without another hash-index charge; fallback bytes remain zero.
- The test also checks 3 input rows, 2 outputs, 1 duplicate rejection, source EOF observation, and exactly-once cleanup.
- Test-only change; no production code changed. Local Go tests/gofmt/race/vet were not run and Actions runner startup remains unverified.
- Next: add hashable-key budget failure/retry assertions and multi-row fallback equality accounting, then inspect whether comparison work needs explicit stats.

## P7-201 — Distinct hashable-key budget retry (2026-12-04)

- Added a regression for a scalar/hashable Distinct key whose entry reservation fails after the fixed 64-byte index initialization charge.
- The test verifies the pending source row survives a fresh-context retry, the failed charge is not counted, the successful key is charged once, a duplicate adds no charge, and source cleanup occurs exactly once.
- Test-only change; no production code changed. Local gofmt, tests, race, and vet were not run; exact-HEAD Actions validation is pending.
- Next: cover multiple composite fallback keys, duplicate comparisons, retained-byte accounting, and retry after a later fallback reservation failure.

## P7-202 — Distinct fallback unique-value accounting (2026-12-04)

- Added a four-row fixture containing two unique list-valued keys, each repeated once, to pin fallback equality and retained-state accounting.
- The test expects the fixed 64-byte hash-index initialization plus 72 bytes for each unique fallback entry; duplicates must not add fallback bytes. It also checks first-occurrence output order, row counters, EOF observation, and exactly-once source cleanup.
- Test-only change; no production code changed. Local formatting/tests/race/vet were not run; exact-HEAD CI remains unverified.
- Next: force a later fallback-entry budget failure after an earlier fallback value has committed, then verify retry preserves prior state and does not double-charge.

## P7-203 — Distinct fallback reservation retry (2026-12-04)

- Added a two-stage fallback budget regression: a 180-byte context commits the initial 64-byte index and first 72-byte fallback value, then rejects the second 72-byte entry.
- A fresh larger context must resume the pending second row without rereading the source, preserve the first entry, account the second exactly once, and suppress a later duplicate without extra bytes.
- Test-only change; no production code changed. Local gofmt/tests/race/vet and exact-HEAD Actions remain unverified.
- Next: compare fallback equality/comparison work across fused and unfused Distinct pipelines, then cover cancellation during nested composite equality.

## P7-204 — Distinct fallback comparison observability (2026-12-04)

- Added `DistinctFallbackComparisons` to the public table operator statistics and wired it through stats aggregation.
- The Distinct fallback equality loop counts each deep comparison attempt, including work repeated after a transient retry. Hash-map lookups are intentionally excluded.
- Updated P7-202/P7-203 regressions to assert four comparisons for their respective fixtures. Production runtime and tests changed; local gofmt/tests/race/vet and exact-HEAD Actions remain unverified.
- Next: assert fused/unfused comparison-count parity and test cancellation/error propagation during nested equality.

## P7-205 — Fused Project/Distinct comparison metrics (2026-12-04)

- Added a regression through `projectDistinctTableIterator` using four source rows and two unique List-valued keys.
- The test checks projection output shape, two unique outputs, four fallback comparisons, row counters, and exactly-once source closure.
- This validates that the comparison counter is visible through the fused Project → Distinct path. Local gofmt/tests/race/vet and exact-HEAD Actions remain unverified.
- Next: cover Filter/Project/Distinct fused orders and cancellation during nested composite equality.

## P7-206 — Distinct fallback cancellation boundary (2026-12-04)

- Distinct now checks the host context before each fallback equality attempt. Cancellation returns before comparison accounting or input-index advancement, preserving the pending row for retry.
- Added a regression asserting `context.Canceled`, unchanged fallback/index state, and zero comparisons when cancellation is already active at the comparison boundary.
- Local gofmt/tests/race/vet and exact-HEAD Actions remain unverified. Next: cancellation during one deeply nested equality traversal and retry through the public iterator.

## P7-207 — Project/Distinct lifecycle parity (2026-12-04)

- `projectDistinctTableIterator` now closes its source at EOF and on permanent failures, caches terminal errors, and joins cleanup failures with primary errors. Transient failures preserve pending projection/Distinct state for retry.
- Added Project → Distinct to the shared fused lifecycle regression matrix, covering permanent source errors and EOF close errors.
- Local gofmt/tests/race/vet and exact-HEAD Actions remain unverified. Next: explicit transient-error retry coverage for the fused Project → Distinct path.

## P7-208 — Project/Distinct terminal-path completion (2026-12-04)

- Corrected the current `projectDistinctTableIterator.Next` implementation: EOF now closes the source; permanent source/projection errors close and cache the terminal result; transient source errors remain retryable without cleanup.
- Added Project → Distinct to EOF close-error regression coverage; shared lifecycle matrix also exercises permanent errors and transient source-read retry.
- Local gofmt/tests/race/vet and exact-HEAD Actions remain unverified.

## P7-209 — Projection retry cursor (2026-12-04)

- Added lazy-record regression: a later projected field cancels transiently after an earlier field succeeded. Retry preserves the source row, completed field buffer, and projection cursor; it evaluates only the pending field and emits the expected record.
- No runtime change was required; the existing cursor/buffer state machine is now covered. Test execution and CI remain unverified.

## P7-210 — Project/Distinct fallback budget retry (2026-12-04)

- Added fused regression for a non-hashable projected key whose fallback retention reservation fails after one earlier key has committed. Retry with a fresh larger budget reuses the pending projection, does not re-read the source or force the key thunk again, and commits once.
- Final assertions cover 144 fallback bytes, four comparisons including retry, 3 input / 2 output / 1 rejected, and exactly-once source cleanup. Runtime code unchanged; test execution and CI remain unverified.

## P7-211 — Project/Distinct hash-index budget retry (2026-12-04)

- Added a lazy scalar-key regression for hash-index reservation failure after an earlier key has committed. It verifies no byte-stat mutation on failed reservation, pending projected-row retention, no repeated source/thunk work, exactly-once hash-index accounting on retry, and EOF cleanup. Runtime unchanged; tests and CI remain unverified.


## P7-212 — Fused Filter/Project/Distinct budget retry parity (2026-12-04)

- Added a four-case regression matrix covering both fused stage orders (Project → Filter → Distinct and Filter → Project → Distinct) with hashable scalar and non-hashable composite keys.
- Each case commits an earlier unique key, fails the next key's hash-index/fallback reservation, retries with a larger budget, and verifies the pending projection, predicate cursor, source cursor, and key thunk are not replayed.
- The matrix then checks duplicate suppression, final Distinct row counters, resource accounting, fallback comparison accounting (including the repeated comparison after retry), and exactly-once EOF cleanup.
- No production runtime behavior changed; this closes a focused regression-coverage gap rather than adding a new M language feature.
- Local gofmt, unit tests, race, and vet have not been run. Exact-HEAD Actions validation remains unverified.


## P7-213 — Fused Filter multi-predicate retry cursor (2026-12-04)

- Added a two-order regression for Project → Filter → Distinct and Filter → Project → Distinct with two predicates on the same row.
- The first predicate succeeds; the second returns transient cancellation once. Retry with a fresh context must resume at the second predicate without replaying the first or advancing/closing the source.
- Assertions cover emitted row identity, predicate invocation counts, Filter predicate-evaluation and row counters, and exactly-once explicit cleanup.
- No production runtime code changed; this is additional coverage for the existing predicate cursor state machine.
- Local gofmt, unit tests, race, and vet have not been run. Exact-HEAD Actions validation remains unverified.

## P7-214 — Fused Filter short-circuit and permanent-error semantics (2026-12-04)

- Added regression coverage for both Project → Filter → Distinct and Filter → Project → Distinct.
- Short-circuit case verifies a false first predicate skips later predicates for that row, proceeds to the next source row, and produces consistent Filter counters.
- Permanent-error case verifies non-transient predicate failures are terminal, repeat Next returns the cached error, and the source is closed exactly once.
- No production runtime behavior changed; this expands semantic regression coverage for existing fused iterators.
- Local gofmt, unit tests, race, and vet have not been run. Exact-HEAD Actions validation remains unverified.

## P7-215 — Fused predicate and cleanup error preservation (2026-12-04)

- Added both fused stage orders to a regression where a permanent predicate failure is accompanied by a source Close failure.
- Verifies `errors.Is` can identify both the primary predicate error and the cleanup error in the terminal result.
- Verifies repeated Next and Close calls do not replay the predicate or close the source more than once.
- No production runtime behavior changed; this locks down the existing `errors.Join` failure path.
- P7-214 Actions run reported a failed job, but GitHub exposed neither step summaries nor job logs; cause remains unknown. Local gofmt, tests, race, and vet have not been run.

## P7-216 — Filter iterator EOF cleanup (2026-12-04)

- Fixed `filterTableIterator` and `fusedFilterTableIterator` to close their upstream source when EOF is observed, matching the finalization behavior of other pipeline iterators.
- Cleanup errors become cached terminal results and are replayed consistently; repeated Close remains idempotent.
- Added regression coverage for both wrappers, including EOF cleanup failure and exactly-once source closure.
- Local gofmt, unit tests, race, and vet have not been run; exact-HEAD GitHub Actions validation is pending.

## P7-217 — Pipeline iterator EOF and error finalization (2026-12-04)

- Fixed Project → Filter, Filter → Project, and transform iterators to close upstream sources on EOF and preserve cleanup failures as terminal results.
- Fused projection/filter wrappers now finalize permanent predicate and projection errors while preserving retryable transient failures and pending-row state.
- Added EOF cleanup regressions for both fused projection/filter orders and the transform wrapper.
- Local gofmt, tests, race, and vet have not been run; exact-HEAD Actions validation remains unverified.

## P7-218 — CountRows cleanup error consistency (2026-12-04)

- Fixed `CountRows` to avoid joining the same iterator Close error twice when EOF finalization has already surfaced it from `Next`.
- Preserved independent cleanup failures when cancellation or another primary error has already occurred.
- Added regressions for EOF close failure (single error composition and exactly-once close) and pre-cancelled context plus close failure (both causes preserved, source not advanced).
- Local gofmt, unit tests, race, and vet have not been run; exact-HEAD GitHub Actions validation remains unverified.

## P7-219 — Distinct iterator EOF cleanup (2026-12-04)

- Fixed `distinctTableIterator` to close its upstream source when EOF is observed, matching the lifecycle contract used by other iterator wrappers.
- EOF cleanup errors are retained and replayed by subsequent `Next` calls; explicit repeated `Close` remains idempotent.
- Added regression coverage for source advancement once, exactly-once close, terminal close-error replay, and explicit Close after EOF.
- Local gofmt, unit tests, race, and vet have not been run; exact-HEAD GitHub Actions validation remains unverified.

## P7-220 — Lazy Group iterator finalization (2026-12-04)

- Fixed `groupLazyIterator` to close its materialized result iterator at EOF and preserve cleanup failures for subsequent `Next` calls.
- Non-transient result-read errors now finalize the wrapper and join primary and cleanup errors; transient evaluation errors remain retryable.
- Cleanup releases grouped source-plan, key, and aggregation references.
- Added regressions for EOF close-error replay, exactly-once close, reference release, and combined read/cleanup errors.
- Local gofmt, unit tests, race, and vet have not been run; exact-HEAD GitHub Actions validation remains unverified.

## P7-221 — Streaming Group EOF and failure cleanup (2026-12-04)

- Fixed `localGroupStreamingIterator` to close its upstream source as soon as EOF is known, including empty input and the final-group path.
- The final successful group row is preserved; a close failure is replayed by the following `Next` or explicit `Close`.
- Permanent aggregation failures retain both the primary cause and any source cleanup failure; transient context-scoped failures remain retryable.
- Added regressions for final-group EOF cleanup, empty-input cleanup, close-error replay, and aggregation-plus-cleanup error preservation.
- Local gofmt, unit tests, race, and vet have not been run; exact-HEAD GitHub Actions validation remains unverified.

## P7-222 — Group output-budget retry checkpoint (2026-12-04)

- Added a regression proving successful Group aggregation callbacks are not repeated when the final output-row budget charge fails and the iterator is retried with a fresh context.
- Confirmed by source audit that `Table.Materialize` closes iterators on successful completion and early exits; existing tests cover joined materialization-limit and cleanup errors.
- Confirmed that failed retained-row recharge occurs before aggregation resumes, preserving the completed aggregation checkpoint.
- Local gofmt, unit tests, race, and vet have not been run; exact-HEAD GitHub Actions validation remains unverified.

## P7-223 — Table.Sort allocation-budget ownership (2026-12-04)

- Charged the detached row snapshot, ranking records/key vectors, and final output slice before allocation.
- Routed result construction through the caller's EvaluationContext so row/schema validation preserves cancellation and resource limits.
- Added byte-budget and row-budget regression tests in runtime/table_sort_budget_test.go.
- Documented the audit in docs/P7-223.md.
- Local gofmt, unit tests, race, and vet have not been run; exact-HEAD GitHub Actions validation remains unverified.

### P7-223 validation follow-up

- GitHub Actions runs #3080 (SortBy source change) and #3081 (budget regression tests) reported failure. The job-log download endpoint returned BlobNotFound, so the failing step could not be diagnosed from the available run data.
- Run #3080 was re-queued once and again reported failure. The later documentation-only commits did not produce a new validation run.
- Treat P7-223 as committed but not accepted. Formatting, unit tests, five-minute lexer fuzzing, vet, and race validation still require a successful exact-HEAD run.

## P7-224 — Sort comparer cancellation and failure semantics (2026-12-04)

- SortBy now checks the shared evaluation context immediately after a custom comparer returns and stops before additional comparisons when the comparer has cancelled evaluation.
- Added runtime/table_sort_comparer_test.go for wrapped comparer-error preservation and non-numeric comparer rejection.
- Documented in docs/P7-224.md.
- P7-223 GitHub Actions failures remain undiagnosed because the job-log endpoint returns BlobNotFound; P7-224 is committed but not CI-validated.

## P7-225 — Distinct allocation ownership and sort-test fixture repair (2026-12-04)

- Table.Distinct now charges its retained working set and per-row field vectors, checks cancellation between rows, and constructs output with the caller's EvaluationContext.
- Added runtime/table_distinct_budget_test.go for caller row-budget enforcement and first-seen order.
- Repaired SortBy test fixtures: the repository exposes NewTable, not the previously referenced TableFromRecords helper.
- The latest GitHub Actions check still reports failure with one annotation; the annotation endpoint is inaccessible through the current GitHub fetch integration and job logs return BlobNotFound. Exact failing step remains unconfirmed.
- Details: docs/P7-225.md. Do not treat this HEAD as CI-validated.

## P7-226 — Incremental Group output context ownership (2026-12-04)

- `Table.GroupIncremental` now constructs its final materialized result through `newTableWithContext`, preserving the caller's cancellation and resource budgets instead of creating an implicit fresh context.
- Added a regression proving final output schema allocation cannot escape the caller's byte budget.
- Details: `docs/P7-226.md`.
- GitHub Actions remains unvalidated: the check fails without accessible step/log data; local Go tests, vet, race, and fuzz have not been run.

## P7-227 — Blocking Group output context ownership (2026-12-04)

- Materialized `Table.Group` now uses the caller EvaluationContext for each aggregation subtable and the final output table.
- `Table.AggregateTableColumn` now preserves the caller context at its final output constructor.
- Added cancellation regression proving a Group callback cannot cancel the caller context and still return a successful result through an implicit fresh context.
- Details: `docs/P7-227.md`. CI validation remains unavailable; do not mark as passing.

## P7-228 — NestedJoin evaluation-context ownership (2026-12-04)

- `Table.NestedJoin` now uses the caller EvaluationContext for matched nested tables, right-only nested tables, and the final outer result.
- This closes another resource-budget/cancellation escape through implicit `NewTable` contexts.
- Context ownership audit now also covers Distinct, GroupIncremental, materialized Group, and AggregateTableColumn.
- Details: `docs/P7-228.md`. Tests and exact-HEAD CI remain unverified.

## P7-229 — Context-aware eager schema projection (2026-12-04)

- Added `RenameColumnsWithContext`, `RemoveColumnsWithContext`, and `SelectColumnsWithContext`; legacy signatures remain compatible wrappers.
- Lazy inputs materialize with the supplied context; output construction preserves it.
- Added deterministic working-set byte reservations, int64 overflow guards, and host-cancellation checks before/during row projection.
- Added regression coverage for caller row budgets and canceled contexts.
- Details: `docs/P7-229.md`. Local Go validation and successful exact-HEAD CI remain outstanding.

## P7-230 — Lazy column projection resource budgets (2026-12-04)

- `Table.RemoveColumns`, `Table.RenameColumns`, and `Table.DuplicateColumn` now reserve schema metadata before publishing the lazy result and reserve each transformed row's owned field vector before constructing the output record.
- `Table.DuplicateColumn` now reads the source field from the already-materialized field vector rather than traversing the record twice.
- Added overflow and byte-budget regression tests for all three lazy projection operators.
- Details: `docs/P7-230.md`. Local Go tests and exact-HEAD CI validation are still outstanding.

## P7-231 — Streaming Join output allocation budget (2026-12-04)

- Streaming Join now reserves the output Record descriptor and field-vector estimate before constructing matched and outer-join output rows.
- The reservation checks integer overflow and is retry-safe: a failed reservation leaves the current left-row/candidate state uncommitted.
- Anti-join pass-through rows are not charged as combined output Records because no new combined Record is allocated.
- Added exact-budget, one-byte-short, and output-cursor preservation tests. Details: docs/P7-231.md.
- Local Go tests and successful exact-HEAD CI validation remain outstanding.

## P7-232 — Retry-safe streaming Join output reservations (2026-12-04)

- Output byte reservations are now retained for the pending Join candidate/outer row and reused on retries with the same EvaluationContext, preventing duplicate charging after transient lazy-field failures.
- A different EvaluationContext is charged independently; reservation ownership is cleared after emission or Close.
- Applied to matched, left-outer, and right-outer output construction; added an exact-budget same-context retry regression.
- Details: docs/P7-232.md. Local Go tests and successful exact-HEAD CI remain outstanding.

## P7-233 — Transactional Join index reservations (2026-12-04)

- Join index construction now rolls back successful match-tracking/hash/fallback resource reservations if initialization exits before publishing its local state.
- The materialized right-side snapshot and its materialization budget remain retained across retries; only abandoned unpublished index reservations are refunded.
- Added a same-EvaluationContext retry test for a transient lazy build-key failure after the hash-index header reservation.
- Details: docs/P7-233.md. Local Go tests and exact-HEAD CI validation remain outstanding.

## P7-234 — Transactional NestedJoin index reservations (2026-12-04)

- NestedJoin now treats its right-side match bitmap, hash entries/bucket slots, and composite fallback slots as one reservation transaction.
- An unsuccessful operation refunds only unpublished index reservations; materialized input snapshots and row traversal charges remain accounted.
- Added a transient lazy build-key failure regression verifying snapshot-only accounting and successful retry with the same EvaluationContext.
- Details: docs/P7-234.md. Local Go tests and exact-HEAD CI validation remain outstanding.

## P7-249 — Shared projection and transformation row working set (2026-12-04)

- `transformTableIterator` now reserves a deterministic per-row temporary working set before invoking projection/transformation callbacks.
- A reservation failure leaves the input row pending and does not execute user code; callback errors and success release the temporary reservation.
- Added retry regression proving exactly-once callback execution and zero temporary bytes after completion.
- Details: `docs/P7-249.md`.

## P7-250 — Overflow-safe dynamic Table working-set estimates (2026-12-04)

- Added `tableWorkingSet.ReserveItems` to reject negative and overflowing count × item-size estimates before charging the EvaluationContext.
- Migrated ExpandListColumn, Unpivot, Combine, and ExpandRecordColumn collection-sized reservations to checked arithmetic.
- Split composite estimates into independent reservations to avoid overflow before the budget manager sees them.
- Details: `docs/P7-250.md`.

## P7-251 — Cancellation and retry cleanup for transformation iterators (2026-12-04)

- Added cancellation-after-reservation regression for the shared transformation iterator.
- Confirms cancellation releases the working set while retaining the source row for retry with a fresh EvaluationContext.
- Details: `docs/P7-251.md`.

## P7-252 — Deep transformation pipeline working-set pressure test (2026-12-04)

- Added a 16-stage nested transform pipeline using one EvaluationContext.
- The test uses the exact aggregate per-stage working-set budget and verifies all reservations unwind to zero after row emission and EOF.
- Details: `docs/P7-252.md`.

## P7-253 — Table working-set accounting audit (2026-12-04)

- Audited shared working-set accounting across projection/transformation, ExpandListColumn, ExpandRecordColumn, Unpivot, and Combine.
- Closed a migration gap in ExpandRecordColumn: its outer and expanded field-vector estimates now use overflow-safe `ReserveItems`.
- Confirmed the budget model is deterministic estimated working memory, not a measurement of Go heap usage.
- GitHub Actions has not yet produced a completed test execution: the newest run is queued with no runner and zero steps. Local Go tests, vet, race, and fuzz have not been run.
- Details: `docs/P7-253.md`.

## P7-254 — Saturating Table execution statistics (2026-12-04)

- `mergeTableOperatorStats` now uses saturating uint64 arithmetic for every operator counter and resource estimate.
- Prevents long-lived stats aggregation from wrapping counters into misleading small values; ordinary non-overflowing additions are unchanged.
- Added MaxUint64 boundary and normal-addition regressions.
- Details: `docs/P7-254.md`. Local Go tests and exact-HEAD CI validation remain outstanding.

## P7-255 — Saturating iterator lifecycle counters (2026-12-04)

- Extended saturating uint64 arithmetic to `NextCalls`, `RowsReturned`, and `NextErrors` in TableExecutionStats.
- Added a boundary regression verifying lifecycle counters remain at MaxUint64 rather than wrapping.
- Details: `docs/P7-255.md`. Local Go tests and exact-HEAD CI validation remain outstanding.



## P7-257 — Fused Filter transient retry cursor (2026-12-04)

- Added a regression for a fused two-predicate pipeline where the second predicate encounters a transient byte-budget error.
- Verifies retry resumes at the failed predicate, does not replay the committed first predicate, does not advance the source twice, and returns the retained row.
- Verifies pending state is cleared after success and upstream cleanup remains exactly-once.
- This is regression coverage for the existing fused iterator state machine; no public API changed.
- Details: `docs/P7-257.md`.
- Test execution and race validation remain outstanding; no pass is claimed.

## P7-256 — Concurrent Table execution statistics snapshots (2026-12-04)

- Added an eight-worker regression that concurrently updates TableExecutionStats while snapshots are read.
- Verifies per-counter monotonicity during concurrent observation and exact final totals for 8,000 successful Next calls.
- Adds an exhaustive MaxUint64 regression for every TableOperatorStats field, not only representative counters.
- Uses only the standard library and exercises the existing mutex-protected API; no runtime semantics changed.
- Details: `docs/P7-256.md`.
- The regression is committed but has not been locally executed; exact-HEAD CI and race validation remain outstanding.


## P7-258 — Release iterator-owned execution state on Close (2026-12-04)

- Close now drops retained predicate Values, projection metadata, and transform closures while preserving node-ID routing metadata needed by deferred timing metrics across fused Filter/Project/Distinct and transform iterators.
- Distinct releases key-column metadata as well as duplicate indexes; Project-Distinct also releases projection names and nested key metadata.
- Added table-driven coverage for six iterator families, idempotent Close, exactly-once upstream cleanup, and deferred node-timing attribution at EOF.
- No public API or row semantics changed.
- Details: `docs/P7-258.md`.
- Tests have not been executed locally; exact-HEAD CI and race validation remain outstanding.


## P7-259 — Differential semantics for fused filters (2026-12-04)

- Added a nested-versus-fused differential regression over identical input rows.
- Compares output rows, callback counts, callback order, and error presence with stateful predicates.
- Exercises short-circuit rejection so later predicates see only rows accepted by earlier stages.
- No runtime behavior changed; this locks down optimizer semantics before broader fusion work.
- Details: `docs/P7-259.md`.
- Tests have not been executed locally; CI status is not confirmed.


## P7-259 — Differential semantics for fused filters (2026-12-04)

- Added a nested-versus-fused differential regression over identical input rows.
- Compares output rows, callback counts, callback order, and error presence with stateful predicates.
- Exercises short-circuit rejection so later predicates see only rows accepted by earlier stages.
- No runtime behavior changed; this locks down optimizer semantics before broader fusion work.
- Details: `docs/P7-259.md`.
- Tests have not been executed locally; CI status is not confirmed.


## P7-260 — Differential semantics for fused Project/Filter pipelines (2026-12-04)

- Added differential tests for Project → Filter and Filter → Project.
- Each fused iterator is compared with the equivalent unfused transform/filter composition.
- Compares output rows, error presence, and stateful predicate side-effect order; the fixtures include a column removed by projection.
- No production runtime behavior changed.
- Details: `docs/P7-260.md`.
- Local formatting and Go tests have not been executed; exact-HEAD CI validation remains pending.


## P7-261 — Fused projection working-set accounting (2026-12-04)

- Fixed a resource-semantics gap: fused Project → Filter and Filter → Project now reserve the same 64-byte temporary projection working set as the ordinary projection iterator.
- Reservations are released on all paths; transient budget failures preserve pending rows and projection/predicate cursors for retry.
- Added regression coverage for insufficient budget, no leaked temporary bytes, successful retry, and exactly-once predicate side effects.
- Details: `docs/P7-261.md`.
- CI validation is pending for the exact latest commit; no test pass is claimed yet.


## P7-262 — Lazy-field projection recovery (2026-12-04)

- Added lazy-record regression coverage for Project → Filter and Filter → Project fused execution.
- Exercises a transient byte-budget failure after one field has already been forced, then retries with a fresh context.
- Verifies completed lazy fields are not evaluated again, temporary working-set bytes are released, and Filter → Project does not replay its predicate.
- Details: `docs/P7-262.md`.
- Validation remains pending; no local test pass or green CI result is claimed.


## P7-263 — Cancellation-aware concurrent thunk waits (2026-12-04)

- Fixed a blocking behavior in `Thunk.Force`: callers waiting behind an active thunk evaluation now wake when their own host context is canceled or reaches its deadline.
- The wake-up callback synchronizes on the thunk mutex to avoid a lost condition-variable notification; cancellation of a waiter does not mutate or cancel the owner evaluation.
- Added `TestThunkConcurrentWaitHonorsCallerCancellation` to verify prompt waiter cancellation, owner completion, and preserved memoized result.
- Details: `docs/P7-263.md`.
- No local test execution or green CI result is claimed yet.


## P7-264 — Thunk waiter takeover after transient owner failure (2026-12-04)

- Added `TestThunkWaiterTakesOverAfterTransientOwnerFailure` to cover the handoff after an active evaluator returns a retryable byte-budget error.
- Confirms the owner receives its transient error, a waiting caller takes over and succeeds, and the evaluator executes exactly twice rather than permanently caching the transient failure.
- Details: `docs/P7-264.md`.
- Test has not been executed locally; no green CI result is claimed.


## P7-265 — Thunk waiter takeover after owner cancellation

- Added a concurrent regression in which the active thunk owner is canceled while evaluating and an independent, non-canceled waiter is already requesting the same thunk.
- The owner must receive `context.Canceled`; the waiter must take ownership, compute the value, and publish a memoized result. The evaluator call count must be exactly two.
- This complements P7-264's byte-budget transient failure case and the existing canceled-waiter test: owner cancellation and waiter cancellation are separate contracts.
- Validation: source and regression test are committed, but no local Go toolchain is available in this session. Exact-HEAD Actions must run before claiming tests pass.
- Overall project estimate remains approximately 38% (33–43%, low confidence). This is concurrency/lifecycle hardening, not a new language feature.


## P7-266 — Deterministic thunk waiter synchronization

- Replaced scheduler-dependent sleeps in thunk waiter regressions with a test context that observes the context.AfterFunc registration performed immediately before the condition-variable wait.
- Cancellation and owner-takeover tests now proceed only after the waiter has entered the actual wait path, reducing flaky false positives and making the concurrency contract explicit.
- This is test reliability work; overall project progress remains approximately 38% (33–43%, low confidence).
- Validation remains pending exact-HEAD CI and local Go execution.


## P7-267 — Multi-waiter Thunk takeover

- Added a 12-waiter regression in which all independent callers are confirmed to have registered their cancellation wake-up before the active owner is released into a transient byte-budget failure.
- The test verifies that the original owner receives the budget error, exactly one waiter performs the retry, all remaining waiters observe the same memoized successful value, and subsequent Force calls do not re-evaluate.
- This exercises broadcast/ownership serialization under contention. It does not claim broader M language compatibility; overall estimate remains approximately 38% (33–43%, low confidence).
- Validation remains pending exact-HEAD gofmt, unit tests, race, vet, and fuzz checks; no local Go execution is available in this session.


## P7-268 — Panic propagation to concurrent Thunk waiters

- Added a deterministic 12-waiter regression where the active evaluator panics after all callers have registered their cancellation wake-up and entered the condition wait.
- The owner and all waiters must receive the exact same recovered, memoized error object; no waiter may receive a zero-value success, retry the evaluator, or remain blocked. A later Force must return that same error without reevaluation.
- This pins panic as a permanent evaluator failure, distinct from context-scoped cancellation and resource-budget failures, which remain retryable. Overall estimate remains approximately 38% (33–43%, low confidence).
- Validation remains pending exact-HEAD gofmt, tests, race, vet, and fuzz. No local Go execution is available in this session.


## P7-269 — Isolated cancellation across multiple Thunk waiters

- Added a 12-waiter regression that cancels six callers while the owner remains inside its evaluator, then releases the owner into a transient depth-budget failure.
- Canceled callers must return `context.Canceled` promptly without changing shared thunk state; the six healthy callers must coordinate one takeover and all receive the memoized value.
- The test asserts exactly two evaluator invocations, successful post-takeover memoization, and bounded waits. This is lifecycle/concurrency hardening, not new M language coverage; overall estimate remains approximately 38% (33–43%, low confidence).
- Validation remains pending exact-HEAD formatting, unit, race, vet, and fuzz checks; no local Go execution or CI pass is claimed.


## P7-270 — Thunk state-transition matrix

- Added a table-driven state-machine regression covering successful evaluation, permanent source failure, recovered evaluator panic, and transient byte-budget failure followed by successful retry.
- The test inspects the internal state at each transition and verifies evaluator call counts plus memoized result/error identity. Expected transitions are Pending → Evaluated, Pending → Failed, and Pending → Pending → Evaluated.
- This consolidates the Thunk state contract; it is runtime reliability coverage rather than a new M language feature. Overall estimate remains approximately 38% (33–43%, low confidence).
- Exact-HEAD formatting/tests/race/vet/fuzz remain pending; no local Go execution or CI pass is claimed.


## P7-271 — Concurrent Lazy Record field access

- Added a 16-caller regression against one lazy Record field. Concurrent lookups must share the field's single Thunk evaluation and all observe the same value without blocking.
- Added a laziness assertion proving that looking up one field does not force an unrelated field, and that a missing-field lookup does not force any field.
- This establishes field-level demand semantics and concurrent memoization at the Record boundary. Overall estimate remains approximately 38% (33–43%, low confidence).
- Exact-HEAD formatting, unit, race, vet, and fuzz checks remain pending; no test pass is claimed.


## P7-272 — Concurrent Lazy List item access

- Added a 16-caller regression where all callers request the same lazy list index. The indexed Thunk must execute exactly once and every caller must observe the same value.
- The test synchronizes all callers on the Thunk wait path before releasing the owner, then verifies that requesting a different index remains independent and does not re-evaluate index zero.
- This pins per-element laziness and memoization for concurrent ListItem access. Overall estimate remains approximately 38% (33–43%, low confidence). Exact-HEAD validation remains pending; no test pass is claimed.


## P7-273 — Cross-Section dependency graph regressions

- Added a mutual dependency cycle spanning two Sections. Program initialization must remain lazy, while forcing the exported member must report `ErrCyclicThunk`.
- Added a three-Section forward-reference chain (`Alpha → Beta → Gamma`) to validate deferred cross-section name resolution and shared evaluation-context propagation.
- Added duplicate Section-name rejection coverage.
- These tests validate dependency graph behavior at the Section boundary without changing established evaluation semantics. Overall estimate remains approximately 38% (33–43%, low confidence); execution remains pending.


## P7-274 — Cross-Section failure propagation and retry

- Added a three-Section missing-binding dependency chain and verified the originating `ErrUnknownBinding` reaches the exported Alpha field and is memoized across subsequent reads.
- Added a transient `context.Canceled` failure injected through a parent Environment thunk. The first exported-member read must surface cancellation; a later read with a fresh context must retry the entire dependency chain and return the successful value.
- These tests exercise error behavior through Section exports, nested member bindings, and parent lexical scope. Overall estimate remains approximately 38% (33–43%, low confidence). Runtime execution remains unverified.


## P7-275 — Nested Record/List dependencies across Sections

- Added an end-to-end dependency chain from a shared Section member through a lazy Record field and lazy List elements into another Section's exported members.
- Added a negative-path test proving construction and selection of the outer Record/List remain lazy; a missing dependency is surfaced only when the corresponding list element is forced.
- Both tests reuse one EvaluationContext through each container access, validating dependency-cycle/resource context continuity across nested values.
- Overall estimate remains approximately 38% (33–43%, low confidence). Execution remains unverified.


## P7-276 / P7-277 — Nested-container concurrency and mixed dependency cycles

- Added a 12-caller contention test that enters through a lazy Record field and then forces the same lazy List item. The test synchronizes the 11 non-owner waiters on their cancellation wake-up hooks before releasing the single evaluator, then asserts all callers receive the same value and the item evaluator runs exactly once.
- Added a mixed dependency-cycle regression: an active outer Thunk forces a lazy Record field, then a lazy List item that recursively forces the outer Thunk. The shared EvaluationContext must report `ErrCyclicThunk` across all three layers.
- No production defect was established by these focused regressions, so this batch changes tests only. Overall completion estimate remains approximately 38% (33–43%, low confidence); runtime execution is not yet verified.


## P7-278 — Cancellation isolation through nested containers

- Added one blocked owner plus ten waiters entering through a lazy Record field and lazy List item. Five waiter contexts are canceled and must return before the owner is released; the other five remain eligible to take over.
- The owner is then canceled while evaluating. Its transient cancellation must leave the nested item thunk retryable, and healthy waiters must coordinate exactly one successful second evaluation.
- The test asserts owner cancellation, prompt canceled-waiter completion, healthy-waiter success, and exactly two evaluator attempts. No production change was justified by the current inspection. Overall estimate remains approximately 38% (33–43%, low confidence); execution remains unverified.


### Validation note for P7-276 through P7-278

- GitHub Actions run #3386 for the then-current main HEAD completed with `failure`. The job metadata endpoint returned no step details and the log artifact was unavailable (404), so the failing command and cause could not be established. The failure is not attributed to these tests without diagnostic evidence.
- The newly added regression tests have not been executed locally. A fresh workflow run will be triggered by the subsequent tracking update; its result must be checked separately.


## P7-279 — ListIterator consumer-context switching and cancellation

- Added coverage proving `NextWithContext` evaluates a dynamic item and charges row budget to the active caller context, while a later plain `Next` continues to use the iterator's construction context.
- Added cancellation coverage proving a canceled `Next` neither advances the cursor nor charges a row; a fresh context can resume the same iterator at the same first item.
- Added a dynamic-list budget rejection test proving the produced item is retained by the generator cache and a new context can consume it without re-running the generator.
- These tests target the iterator's documented per-call context semantics. No production code change was made because the implementation already forwards the active context and advances only after successful budget charging. Execution is pending.

- P7-280 adds a dynamic source cancellation/retry regression: a transient `context.Canceled` from the source generator must not poison its memoized prefix or advance the iterator; a fresh consumer context retries the same index successfully.


## P7-281 / P7-282 — Nested streaming pipeline budget and retry

- Added a Select pipeline test where the source stage consumes the final available row and the outer iterator rejects charging the produced output. The generated output must remain cached; retrying with a fresh context must return it without re-running the source or predicate.
- Added a two-stage Select pipeline test proving row budgets account for each stage independently. A one-row budget is consumed by the source iterator; the final iterator's output charge is rejected. A fresh one-row context resumes from the cached output. Intermediate indexed adapter access does not add an iterator row charge.
- These tests define budget accounting as work performed at each iterator stage rather than only final output count. No production behavior change was made; runtime execution remains pending.

## P7-283 — Wrapped dynamic-list exhaustion (2026-12-04)

- `ListIterator.NextWithContext` now recognizes `ErrListIndexOutOfRange` through wrapped errors for dynamic lists, preserving normal EOF behavior when an adapter adds context.
- Added `runtime/list_iterator_wrapped_eof_test.go` to cover first-item delivery, repeated EOF, single exhaustion probing, and row accounting.
- This is a correctness fix, not a new M language capability. Whole-project compatibility estimate remains approximately 38% (33–43%, low confidence).
- Formatting, unit tests, race tests, vet, and exact-HEAD CI have not been executed; no validation pass is claimed.


## P7-284 — Sticky dynamic-list iterator exhaustion (2026-12-04)

- `ListIterator` now remembers terminal EOF locally after a dynamic list returns `ErrListIndexOutOfRange`, including wrapped sentinels.
- Repeated `Next` / `NextWithContext` calls return EOF without re-entering `ListItem`; fixed-length list behavior is unchanged.
- Extended the P7-283 regression to assert the sticky terminal state.
- This is iterator lifecycle hardening, not a new M language capability. Compatibility estimate remains approximately 38% (33–43%, low confidence).
- Formatting, unit tests, race tests, vet, and exact-HEAD CI remain unverified.

- Follow-up: `Remaining()` now returns `0` after sticky dynamic EOF while remaining `-1` before EOF; regression coverage asserts this transition.


## P7-285 — Terminal dynamic-list producer cleanup (2026-12-04)

- `listGeneratorData` now releases its `next` producer closure after EOF or a memoized permanent error.
- Cached generated items and memoized errors remain readable; transient context/resource failures retain the producer for retry.
- Added lifecycle tests for EOF cleanup, permanent-error cleanup, cached-prefix reads, and transient retry.
- This is runtime memory-lifecycle hardening, not a new M language capability. Compatibility estimate remains unchanged.
- Formatting, full tests, race tests, vet, and exact-HEAD CI remain unverified.


## P7-286 — Dynamic List.Transform regression coverage (2026-12-04)

- Added source-level tests confirming List.Transform remains lazy when wrapping a dynamic List.Generate source.
- Added transient row-budget retry coverage to ensure the pending source item is not skipped and output ordering remains stable.
- Added empty dynamic-source coverage proving the transform callback is never invoked.
- This strengthens conformance tests for an existing function; it does not expand the standard-library surface or change the compatibility estimate.
- Formatting, full tests, race tests, vet, and exact-HEAD CI remain unverified.

## P7-286 CI follow-up

GitHub Actions test workflow for commit 0ef9d7d was retried, but the rerun also concluded failure. The job-log endpoint returned BlobNotFound, so the failing step and diagnostic output could not be retrieved. Treat this increment as unverified until the failure is diagnosed and the full suite passes.

## CI diagnosis — runner initialization

Additional CI diagnosis: the failed GitHub Actions job starts and ends within about two seconds, reports runner_id=0 and an empty steps array. The same pre-runner failure pattern is present on the preceding P7-284/P7-285 runs. This points to a workflow scheduling/runner initialization failure rather than evidence that a Go test failed; no source-level test result can be inferred. Logs are unavailable (BlobNotFound).


## P7-287 — TransformMany exhausted-item cleanup (2026-12-04)

- When an inner collection reaches EOF, clear its iterator and prior outer/pending values before advancing the outer source.
- Keep pending values until their callbacks succeed so transient retry behavior is preserved.
- Runtime lifecycle optimization only; no compatibility estimate increase.
- CI remains unavailable: preceding jobs fail before runner allocation (runner_id=0, no steps); this pattern predates P7-287.


## P7-288 — List/Table interoperability coverage (2026-12-04)

- Added M-source tests passing `List.TransformMany` and empty `List.Generate` outputs into `Table.FromList`.
- Assert row count, row order/values via `Table.ToRows`, inferred column names, and empty dynamic input.
- `Table.FromList` remains an eager conversion boundary; this batch adds coverage rather than claiming streaming behavior.
- Tests are unexecuted; GitHub Actions currently fails before runner allocation.


## P7-289 — Table.FromList failure boundaries (2026-12-04)

- Added tests for dynamic List.Generate row-budget exhaustion before table output allocation.
- Added pre-cancelled host-context coverage asserting cancellation and zero output-byte reservation.
- Existing incremental byte-budget coverage remains in `runtime/stdlib_conversion_budget_test.go`.
- Tests are committed but unexecuted; Actions jobs still fail before runner allocation.


## P7-290 — Dynamic List table interoperability (2026-12-04)

- Added M-source tests for lazy outer/inner lists consumed by `Table.FromRows` and `Table.FromColumns`.
- Added rows/columns round-trip cases and exact ordering/value assertions.
- Constructors remain eager; this batch adds compatibility coverage, not streaming behavior.
- Tests are committed but unexecuted because Actions jobs fail before runner allocation.


## P7-291 — Empty table constructor cancellation (2026-12-04)

- Fixed `Table.FromList`, `Table.FromRows`, and `Table.FromColumns` to observe host cancellation before length resolution and output construction.
- This closes a loop-bypass defect for known-length empty inputs.
- Added M-source regression coverage asserting `context.Canceled` and zero output-byte reservation for all three constructors.
- Tests are committed but unexecuted; Actions runner initialization remains unavailable.


## P7-292 — Ragged optional column conversions (2026-12-04)

- Fixed `Table.ToRows`, `Table.ToColumns`, and `Table.ToList` to synthesize `null` for absent optional cells while continuing to reject missing required columns.
- Preserved optional absence internally so typed optional fields are not confused with explicitly supplied null values during schema validation.
- Added regression coverage for ragged rows/columns, typed optional columns, and zero-row explicit schemas.
- Tests are committed but unexecuted; Actions runner allocation remains unavailable.


## P7-293 — Optional cells across lazy table pipelines (2026-12-04)

- Added M-source regressions proving optional cells remain semantically stable through lazy Table.SelectRows and the eager Table.Buffer boundary.
- Verified ToRows/ToColumns expose null for absent optional cells and Buffer preserves optional schema metadata.
- No production implementation changed in this increment.
- Exact-HEAD tests remain unverified; Actions runner initialization is still failing before job steps.


## P7-294 — Demand-driven lazy projection (2026-12-04)

- Added regression tests for projection over lazy records: selected fields are evaluated on demand; omitted fields remain unforced.
- Added chained projection test asserting that only the final requested source field is evaluated.
- Confirmed by code inspection that SelectColumnsLazy currently uses FieldWithContext for selected names; this increment protects existing behavior rather than changing production code.
- Tests remain unexecuted; recent Actions jobs fail before runner allocation and contain no test steps.


## P7-295 — Fused predicate stage ordering (2026-12-04)

- Added tests for multiple sequential predicates inside Project → Filter → Distinct fusion.
- Confirmed later predicates only see rows accepted by prior predicates; row indexes are local to each filter stage.
- Confirmed errors in a later predicate do not advance that stage's successful-row counter.
- No production code changed. Predicate reordering remains prohibited without purity and error-order equivalence proofs.
- Tests remain unexecuted because the observed Actions jobs fail before runner allocation.


## P7-296 — Chained projection optimization (2026-12-04)

- Production change in `SelectColumnsLazy`: adjacent projection resolution now uses a lookup set rather than repeated linear scans.
- Preserves output order, laziness, schema validation, and projection collapse to the original source.
- Added regression tests for ordering, source opens, and removed-column rejection.
- Tests are committed but not executed locally; CI outcome is not yet confirmed.


## P7-297 — Wide projection lookup (2026-12-04)

- Production code now indexes the source table schema once per `SelectColumnsLazy` call instead of linearly searching it for every selected name.
- Expected planning complexity is O(schema width + selected width); lazy row behavior and schema semantics are unchanged.
- Added a 2,048-column / 256-column sparse projection benchmark with allocation reporting.
- Tests and benchmark have not been executed locally.


## P7-298 — Projection pushdown through rename (2026-12-04)

- Added rename lineage metadata to lazy tables.
- A projection directly above a rename now resolves output names to original source names and skips the intermediate full-row rename transform.
- Fused Filter → Project supports output aliases; the projected record retains renamed names.
- Regression coverage includes lazy field non-evaluation, output order/names, and source iterator laziness.
- Execution verification remains pending because Go tests have not been run in this environment.


## P7-299 — Chained rename mapping collapse (2026-12-04)

- Adjacent lazy rename stages now merge their field-name lineage and retain the earliest source for downstream projection.
- Clones preserve rename lineage; static plan output includes Rename nodes.
- Regression coverage exercises two renames followed by clone and projection, including lazy non-evaluation of an unused field.
- Cross-projection rename pushdown is still pending. No test pass is claimed; execution is pending.


## P7-300 — Projection/Rename lineage composition (2026-12-04)

- Completed the targeted `Projection → Rename → Projection` pushdown path for lazy tables.
- Rename lineage is composed with the upstream projection's physical source names; the final projection reads from the original source and preserves renamed output labels.
- Added regression coverage for iterator laziness and unselected-field non-evaluation.
- Validation remains pending because the available CI runs have failed before runner startup; no test pass is claimed.


## P7-301 — Centralized lazy field lineage (2026-12-04)

- `resolveLazyTableFieldLineage` now provides shared Project/Rename lineage resolution.
- Projection and rename composition use the same resolver; mixed chains can resolve through multiple explicit Project/Rename nodes.
- Semantic operators such as Filter remain barriers. Regression tests cover a long mixed chain and Filter preservation.
- Tests remain unexecuted in the current environment.


## P7-302 — Structured column lineage (2026-12-04)

- Table plans now expose ordered `ColumnLineage` entries for lazy Project/Rename operators.
- `Explain` and `ExplainAnalyze` include output-to-source mappings; cloning preserves the metadata.
- Tests cover projection/rename lineage, source operation labels, rendering, and clone behavior.
- Validation remains pending; no test pass is claimed.


## P7-303 — Explicit column-lineage tracing API (2026-12-04)

- Added `Table.TraceColumnLineage(outputName)` to expose the explicit output-to-source mappings already recorded in a table plan.
- The trace follows only uniquely identifiable child paths. It returns an ambiguity error when multiple inputs expose the same source column; it does not inspect predicate closures or infer unrecorded mappings.
- Added regressions for Project → Rename tracing, unmapped paths, ambiguous joins, and invalid receivers/column names.
- Exact-HEAD formatting, unit tests, race tests, vet, and Actions validation are pending. The previous Actions run failed before job steps were available; no test-pass claim is made.


## P7-304 — Schema operator column lineage (2026-12-04)

- `Table.SelectColumns` now records identity lineage for physically selected source columns. MissingField.UseNull synthesized columns intentionally have no source mapping.
- `Table.TransformColumnNames` records each generated output name against its original input name, retaining source names in schema order for linear metadata construction.
- Added focused regression tests for plan metadata and `TraceColumnLineage` results.
- Actions run 47197193282 failed without exposed job steps; its temporary logs were unavailable. Local formatting, full tests, vet, and race validation remain outstanding.


## P7-305 — Explicit multi-input column lineage (2026-12-04)

- Extended `ColumnLineage` with `SourceInputIndex` so multi-input operators can identify the exact source child.
- `Table.JoinLazy` records left/right source mappings for inner/outer joins and the correct single input for left/right anti joins.
- `TraceColumnLineage` follows explicit child indexes and validates source-column presence; legacy mappings without explicit metadata retain the uniqueness-based fallback.
- Added tests for Join mappings and a trace through a right-side lazy rename. Local formatting, full tests, vet, race, and CI validation remain outstanding.


## P7-306 — Nested expansion and grouping-key lineage (2026-12-04)

- Added `ColumnLineage.SourcePath` for nested record/table field dependencies, including defensive copying in plan snapshots.
- `ExpandRecordColumn` and `ExpandTableColumn` now record expanded field paths and identity mappings for unchanged outer columns.
- `GroupLazy` and `GroupLocalStreaming` record grouping-key lineage. Opaque aggregation callbacks intentionally remain unmapped rather than claiming unsupported dependencies.
- Added nested expansion, JSON serialization, and Group key lineage tests. Exact-HEAD formatting, full tests, vet, and race are not locally executable in this session. GitHub Actions run 47198801041 also failed with no exposed job steps or logs; the failure cannot currently be attributed to the code or runner.


## P7-307 — Explicit aggregation dependency metadata (2026-12-04)

- Added `InputColumns` declarations to `TableAggregation` and `IncrementalTableAggregation`; empty declarations intentionally mean unknown dependencies.
- Validates declared input columns against the input schema, rejecting empty, duplicate, and unknown names.
- Materialized Group, GroupLazy, GroupLocalStreaming, and GroupIncremental record aggregate dependency sets in `ColumnLineage.SourceColumns`.
- `TraceColumnLineage` validates declared source columns against the source plan. Explain and ExplainAnalyzeJSON expose them; plan snapshots deep-copy dependency slices.
- Added tests for dependency declarations, invalid input, JSON/Explain output, detached snapshots, and incremental grouping. Exact-HEAD Go formatting/tests/vet/race and CI remain unconfirmed.


## P7-308 — Recursive column dependency graphs (2026-12-04)

- Added `TraceColumnLineageGraph` for recursive, branching column provenance and `TraceTableLineage` for schema-ordered whole-table graphs.
- Aggregate `SourceColumns` now fan out into graph branches; branches recursively follow explicit Rename/Project/Join mappings and source input indexes.
- Nested `SourcePath` is retained in graph nodes. Ambiguous legacy child resolution returns an error; terminal source nodes are explicit.
- Added `runtime/table_lineage_graph_test.go` for aggregate fan-out through Join and Rename, nested path, ambiguous source, and whole-table order. Exact-HEAD Go formatting/tests/vet/race remain unverified.

- Follow-up hardening: graph nodes distinguish physical terminal leaves from unresolved outputs with no recorded source mapping (including synthesized `MissingField.UseNull` columns); added a regression test and clarified P7-308 documentation.


## P7-309 — Lineage graph queries and interchange

- Added graph validation (including cycle rejection) and validated JSON serialization/deserialization.
- Added deterministic upstream/downstream traversal and output-to-input path lookup.
- Added table-scoped source impact analysis via `TraceAffectedColumns`.
- Added tests for traversal, path direction, JSON round-trip/rejection, and projection impact.
- Exact-HEAD Go validation remains pending; no passing CI result is claimed.


## P7-310 — Bounded lineage tracing and multi-source impact

- Added `LineageTraceOptions`, `DefaultLineageTraceOptions`, and `TraceColumnLineageGraphWithOptions` to cap traversal depth and node count; the existing API uses conservative defaults.
- Reworked imported graph cycle validation to iterative Kahn traversal, avoiding recursive stack growth on deeply nested JSON graphs.
- Added `TraceAffectedColumnsBySources` for union impact analysis across multiple terminal source columns; the single-source API delegates to it.
- Added regression coverage for depth/node limits, invalid options, multi-source deduplication, and stable schema-order results.
- Exact-HEAD Go tests, gofmt, vet, and race validation remain pending; the current GitHub Actions jobs have no usable step logs.


## P7-311 — Shared table lineage graph and dependency matrix

- Added `TableLineageGraph` with schema-ordered output roots and de-duplicated plan-node/column vertices and edges.
- Added graph integrity validation for output roots.
- Added `DependencyMatrix` to summarize each output field's terminal source fields and unresolved dependencies.
- Added `Table.ExplainWithLineage` to append the matrix to the ordinary execution plan explanation.
- Added tests for shared-node de-duplication, matrix source mapping, and Explain integration.
- Graph construction currently merges per-output traces; vertices/edges are shared in the result, but traversal work is not yet fused into a single plan walk.
- Exact-HEAD Go tests, gofmt, vet, and race validation remain pending.


## P7-312 — Single-pass table lineage and impact paths

- Reworked `TraceTableLineageGraphWithOptions` to use one shared traversal state across all output roots. Each plan-node/column vertex is expanded once for the table graph; node/depth limits apply to the shared result.
- Added `TraceColumnImpactReport` to return concrete output-to-terminal-source paths for requested source fields.
- Added tests for shared graph resource limits and a Join → Group → Project impact chain with multiple source branches.
- The impact report returns the first deterministic breadth-first path for each output/source pair; it does not claim to enumerate every alternative path.
- Exact-HEAD Go tests, gofmt, vet, and race checks remain unverified.


## P7-322 — Dynamic List.Transform pipeline fusion (2026-12-04)

- Consecutive `List.Transform` calls over dynamic generator-backed lists share one producer pipeline and source iterator.
- The fused producer preserves callback order and retries from the failed stage after transient errors. Fusion stops at filtering/stateful operators such as Select, Distinct, and Skip.
- Terminal EOF and permanent failures release retained pipeline metadata.
- Added integration, retry, terminal cleanup, and depth benchmark coverage. Exact-HEAD local validation and benchmark measurements remain outstanding; no passing CI result is claimed.

## P7-323 — Transform fusion boundary regression (2026-12-04)

- Added an M-expression regression for `List.Generate → List.Transform → List.Select → List.Transform`.
- Verifies Select remains a hard fusion boundary, the final transform creates only a one-stage pipeline, and filtered output order/exhaustion remain correct.
- The regression is committed; gofmt, unit tests, race tests, vet, and exact-HEAD Actions validation remain pending.


## P7-324 — Dynamic transform semantic equivalence (2026-12-04)

- Added a differential regression that evaluates equivalent two-stage `List.Transform` expressions over a literal list and a dynamic `List.Generate` source.
- Confirms the dynamic path fuses two adjacent stages and returns the same ordered values as the eager-list path (`{4, 6, 8}`).
- The test is committed. Formatting, exact-HEAD unit tests, race tests, and vet remain unverified. Go Actions run 3740 failed without exposed steps/logs; retrying the failed job produced no diagnostics, so the failure is not attributed to the code.


## P7-325 — Lazy List.TransformMany (2026-12-04)

- Added `List.TransformMany(list, collectionTransform, resultTransform)` as a lazy generator-backed flattening operation.
- Streams one inner list at a time without materializing the flattened output; the required result selector receives the outer and inner item.
- Added laziness, ordering, selector, invalid collection-result, and required-arity regression tests.
- Bumped `StandardLibraryVersion` to 69.
- Exact-HEAD formatting, unit tests, race tests, vet, and GitHub Actions validation remain pending.


## P7-326 — TransformMany downstream transform pipeline (2026-12-04)

- Added an integration regression for `List.TransformMany → List.Transform → List.Transform`.
- Verifies downstream adjacent transforms share a two-stage pipeline without crossing the TransformMany flattening boundary.
- Verifies incremental demand, one-outer-item consumption, memoized repeated reads, flattening order, and EOF.
- Expected output: `{222, 224, 244, 246}`.
- No public API change. Exact-HEAD formatting, unit tests, race tests, vet, and CI remain unverified.


## P7-327 — Select / Transform / TransformMany streaming composition (2026-12-04)

- Added an integration regression for the mixed pipeline `List.Select → List.Transform → List.TransformMany`.
- Verifies eager-source Select semantics, deferred mapping/flattening, incremental first-item demand, mapping/flattening order, callback counts, and EOF.
- Protects Select and TransformMany as semantic stage boundaries; adjacent Transform fusion must not cross either boundary.
- Expected output: `{24, 25, 26, 27}`.
- No public API change. Local formatting, tests, race tests, vet, and exact-HEAD CI remain unverified.


## P7-328 — Standard-library registration integrity (2026-12-04)

- Found and removed a duplicate `List.TransformMany` export registration between the core List module declaration and `listHigherOrderFunctions`.
- Added a regression test that builds the standard library, asserts exactly one `List.TransformMany` field, and checks installation.
- Kept the public signature unchanged; no StandardLibraryVersion bump.
- Exact-HEAD CI, formatting, full tests, race tests, and vet remain pending.


## P7-329 — TransformMany error index accuracy (2026-12-04)

- Corrected inner-iterator and result-selector diagnostics to report the zero-based outer item that owns the active inner list, rather than the next outer index.
- Kept source advancement, flattening order, callback order, lazy demand, and retry behavior unchanged.
- Added regressions for errors in the first inner iterator and first result-selector invocation.
- No public API change. Local formatting, full tests, race tests, vet, and exact-HEAD CI remain unverified.


## P7-330 — TransformMany retry and concurrent consumption (2026-12-04)

- Added regression coverage for second-outer-item error indices.
- Verified the intended retry contract for transient failures from the collection transform and result selector: the outer or inner pending item remains available for retry.
- Added concurrent-reader coverage asserting memoized output and single producer callback execution for each required item.
- No public API or standard-library version change.
- Local formatting, unit tests, race tests, vet, and exact-HEAD CI are not yet verified.


## P7-331 — TransformMany cancellation recovery and empty collections (2026-12-04)

- Added a retry regression where the inner generator returns context cancellation once; a fresh consumer context successfully resumes the same inner iterator position.
- Added consecutive-empty-collection coverage, verifying outer iteration continues and output order is preserved.
- Verified the TransformMany producer closure is released after flattened EOF.
- No public API or standard-library version change.
- Local formatting, unit tests, race tests, and vet have not been run in this environment.


## P7-332 — Independent ListIterator semantics (2026-12-04)

- Documented and tested the single-consumer contract for an individual ListIterator cursor and the supported use of independent cursors over one immutable dynamic list.
- Added regression coverage showing independent cursors share the generator's memoized values and producer execution rather than recomputing source items.
- Added regression coverage proving cancellation of one cursor does not poison a separate cursor or the shared generator cache.
- No runtime API or standard-library version change.
- Local formatting, unit tests, race tests, and vet have not been run in this environment.


## P7-333 — Lazy list cancellation retry boundaries (2026-12-04)

- Added cancellation-recovery tests for a later stage in a fused List.Transform pipeline, the List.TransformMany collection transform, and the List.TransformMany result selector.
- Tests assert that retry resumes the pending stage/pair without rereading the source item, repeating successful earlier stages, advancing the inner iterator, or invoking downstream callbacks prematurely.
- No public API or standard-library version change.
- Local formatting, unit tests, race tests, and vet have not been run in this environment. CI runs 3804–3806 failed, but GitHub returned no job steps and the log endpoint returned `BlobNotFound`; the failing step and cause remain unknown. Exact-HEAD CI remains required.


## P7-334 — Wrapped EOF handling in lazy list accessors

- Fixed `List.First` and `List.Single` to recognize wrapped `ErrListIndexOutOfRange` with `errors.Is`.
- Added regression coverage for empty dynamic lists, one-item dynamic lists, and cancellation propagation.
- Implementation, tests, and focused decision record are committed on `main`.
- Validation remains pending: this environment has not run the Go toolchain; exact-HEAD Actions must be checked and diagnosed before claiming test success.


## P7-335 — Dynamic List.Last boundary coverage

- Added regression tests for empty and multi-item generator-backed `List.Last` inputs.
- Verified cancellation is propagated rather than treated as an empty list/default case.
- No runtime/API behavior changed; this increment expands accessor conformance coverage.
- Local Go validation remains unavailable in this environment; check exact-HEAD Actions before accepting the tests.


## P7-336 — List.FirstN predicate retry and short-circuit coverage

- Added a dynamic-source regression test for the predicate overload of `List.FirstN`.
- Covers lazy construction, retry of a pending item after transient predicate failure, and immediate termination at the first false result.
- Confirms later source items are not requested after the prefix condition fails.
- Test-only increment; exact-HEAD CI and local Go validation remain outstanding.


## P7-337 — List.Last input contract consistency

- Added explicit list-kind validation to `List.Last`, matching `List.First` and `List.Single`.
- Added a regression test asserting a non-list argument returns `ErrTypeMismatch`.
- Dynamic length scanning, row-budget charging, and cancellation propagation remain unchanged.
- Exact-HEAD CI and local Go test execution are still required; no passing validation is claimed.


## P7-338 — List slicing input validation

- Added explicit source-kind validation for numeric `List.Take`, `List.Skip`, and `List.Range` overloads.
- Added table-driven regression coverage for non-list arguments and `ErrTypeMismatch` propagation.
- Preserved lazy dynamic-list consumption and retry behavior.
- Validation remains pending: no local Go commands were run; exact-HEAD CI must pass.


## P7-339 — List range mutation input contracts

- Added explicit source and secondary-list validation for `List.InsertRange`, `List.RemoveRange`, `List.ReplaceRange`, and `List.Split`.
- Added regression coverage for six invalid source/values/replacement combinations.
- Validation remains pending; no local Go commands were executed in this session.


## P7-340 — Checked List output reservation arithmetic

- Added overflow-safe scaled reservation for List output Value slots.
- Added checked arithmetic for combined output capacities and applied it to List.InsertRange, List.ReplaceRange, and List.Split; List.RemoveRange uses checked scaled reservation.
- Preserved the existing conservative memory reservation factor and added overflow regression tests.
- Validation remains pending: no local Go toolchain was run during this session.


## P7-341 — No-op dynamic List slice adapters

- `List.FirstN(source, 0)` and `List.Take(source, 0)` now return a known-empty list without constructing an iterator.
- `List.Skip(source, 0)` and `List.Range(source, 0)` return the original source value rather than wrapping it in another generator.
- `List.Range(source, 0, 0)` returns empty without demanding source items.
- Added regression coverage for generator non-demand, known-empty results, and identity preservation for no-op operations.
- Validation remains pending; no Go test or formatter was run in this session.


## P7-342 — List.Buffer allocation and retry behavior

- Removed the redundant second backing-slice copy at the end of `List.Buffer`; the buffer now transfers its exclusively owned materialized slice into the eager Value directly. The public `ListValue` constructor retains its defensive-copy behavior.
- Added a budget-failure/retry regression test for a dynamic source. It checks memoized prefix reuse, no repeated production of cached items, and the eager known-length output contract.
- No public intrinsic signatures changed; the standard-library version was not incremented.
- Formatting and Go tests remain pending; exact-HEAD CI has not yet validated this change.


## P7-343 — Table.Buffer snapshot semantics

- Confirmed the existing `Table.Buffer` intrinsic delegates to `Table.Buffer` / `Table.Materialize`; no duplicate public API was introduced.
- Added regression tests for one-pass source consumption, iterator closure, repeatable eager snapshots, and preservation of nested lazy values under shallow buffering.
- Added a budget-exhaustion case verifying that the partially consumed iterator is closed and a later call with a fresh context can produce a complete independent snapshot.
- Formatting and Go tests remain pending; exact-HEAD CI has not validated the new tests.


## P7-344 — Nested List.Buffer / Table.Buffer boundaries

- Added cross-container regression tests proving that Table.Buffer does not force generated lists nested inside row records.
- Added the inverse test proving List.Buffer does not open or materialize a nested lazy table; an explicit subsequent Table.Buffer consumes that table once.
- These tests establish the shallow boundary for both operations: eagerly buffer the outer container while preserving nested runtime values as-is.
- Go formatting and test execution remain pending; current CI runs have not exposed executable job steps.




## P7-345 — Resumable composite equality in Distinct fallback

- Structural equality now uses an explicit pending-pair stack instead of Go recursion, preserving ordered List and Record comparison semantics.
- Distinct retains an in-progress equality state across cancellation and other transient evaluation failures. A retry resumes at the unfinished nested pair rather than repeating completed comparisons.
- Close/releaseState drops the retained comparison stack.
- Added regression coverage for cancellation inside a nested lazy List and successful retry without re-evaluating a completed sibling.
- Validation remains pending: this workflow has not run gofmt, Go tests, race tests, or vet; exact-HEAD Actions must be checked.


## P7-367 — Bounded structural equality traversal work (2026-12-04)

- Structural equality now charges one shared evaluation traversal unit before processing each pending List/Record/scalar pair.
- A row-budget failure leaves the current pair on the explicit work stack; a fresh evaluation context can resume without restarting completed comparisons.
- Added regressions for nested Record equality budget exhaustion, retry, and accounting of Record and scalar pairs.
- Nesting-depth overflow remains a stable terminal error; traversal-budget exhaustion remains caller/context scoped.
- No public M syntax or API change. Go formatting, unit tests, race tests, vet, and exact-HEAD CI remain unverified.


## P7-368 — Structural equality work-stack memory budget (2026-12-04)

- Added conservative byte accounting for pending equality work items.
- List/Record child tasks are reserved atomically before the container checkpoint is removed or children are appended.
- Byte-budget failure preserves the container pair; retry with a fresh context resumes safely.
- Added regressions for atomic failed reservation, checkpoint preservation, and successful retry.
- No public API or M syntax change. Formatting, tests, race, vet, and exact-HEAD CI remain unverified.


## P7-369 — Incremental structural equality cursors (2026-12-04)

- Reworked known-length List and Record equality to retain one cursor per active container instead of materializing all child values and pushing the full width onto the work stack.
- Added indexed RecordFieldAtWithContext and RecordFieldCount APIs; lazy record fields are forced only when their index is reached.
- Child comparison frames are reserved and appended one at a time. Budget/cancellation failures preserve the current parent index for retry.
- Added lazy wide-List and lazy wide-Record tests proving later values are not forced before earlier comparisons complete and each thunk is forced once across retry.
- Dynamic generator Lists still use the existing materialization fallback because safely pairing two independently advancing iterators requires buffered two-sided lookahead. This is explicitly left as follow-up work rather than claiming full streaming support.
- No M syntax change. Formatting, unit tests, race, vet, and exact-HEAD CI remain unverified.


## P7-370 — Streaming dynamic List equality (2026-12-04)

- Removed the dynamic-generator materialization fallback from structural equality.
- Unknown-length Lists now use independent indexed cursors with one-value buffers on each side. The parent frame retains a successfully fetched left/right value if the other side fails transiently.
- End-of-list is detected independently on each side; equal exhaustion completes the container, while one-sided exhaustion reports inequality.
- Added tests for dynamic equality, unequal lengths, transient one-sided failure, row-budget exhaustion between the two reads, and `Table.Distinct` fallback resumption.
- Known-length List and Record comparisons remain incremental from P7-369. All List comparisons now buffer each side independently, preserving read progress across transient failures.
- Formatting, unit tests, race, vet, and exact-HEAD CI remain unverified in this workflow.


## P7-371 — Equality frame lifecycle and reference release (2026-12-04)

- Added explicit frame-pop logic that overwrites the removed equality frame with a zero value before shortening the pending slice.
- Added a finish path that clears every live frame before dropping the work-stack slice on equality success, inequality, and terminal depth failure.
- This prevents completed comparisons from leaving large nested Values reachable through the pending slice's backing array.
- Cancellation and resource-budget errors intentionally retain the pending stack because those states are resumable.
- Added regression tests for reference clearing on successful completion and early mismatch.
- Go formatting, unit tests, race, vet, and exact-HEAD CI remain unverified in this workflow.


## P7-372 — Mixed known/dynamic List equality (2026-12-04)

- Added bidirectional coverage for comparing a generator-backed unknown-length List with a finite known-length List.
- Covered equal values and both length-mismatch orientations (dynamic side shorter; finite side shorter).
- Asserted terminal comparison state releases its pending stack in every case.
- The equality depth cap is 1024, so stack capacity is already bounded; no unaccounted shrink/reallocation was introduced.
- Go formatting, unit tests, race tests, vet, and exact-HEAD CI remain unverified in this workflow.


## P7-373 — Distinct comparison-state cleanup (2026-12-04)

- Extended Distinct close cleanup to release the pending structural-equality checkpoint, key-column configuration, indexes, and source iterator reference.
- Fused Project/Filter/Distinct wrappers now clear predicate closures, projection names, predicate indexes, and node metadata when closed, in addition to releasing their embedded Distinct state.
- Added close-path regression coverage for ordinary Distinct and all three fused Distinct wrapper shapes, including pending equality state and upstream close errors.
- Transient budget/cancellation errors continue to preserve pending equality checkpoints because those iterators remain resumable.
- Go formatting, unit tests, race tests, vet, and exact-HEAD CI remain unverified in this workflow.


## P7-374 — Distinct fallback retained-slot accounting (2026-12-04)

- Replaced the fixed 72-byte fallback entry charge with `distinctFallbackEntryBytes`, derived from `unsafe.Sizeof(Value{})` plus a conservative allowance for slice capacity growth and allocator rounding.
- The estimate covers the additional retained Value slot and fallback slice overhead; it deliberately does not double-charge the transitive row payload already owned by the upstream value graph.
- Added retry-budget and cumulative multi-entry tests. Failed reservation still leaves the row pending and does not append it; retry charges exactly once.
- The estimate is a conservative logical budget, not a claim of exact allocator usage. Go formatting, unit tests, race, vet, and exact-HEAD CI remain unverified in this workflow.


## P7-375 — Shared hash-index budget constants (2026-12-04)

- Centralized deterministic hash-index base, row-slot, and key-entry estimates in `runtime/table_resource.go`.
- Group, Join, and `EstimateJoinBuildMemory` now use the same 64-byte base, 8-byte row/index slot, and encoded-key-plus-88-byte entry estimate. Distinct retains its separate encoded-key-plus-96-byte estimate because it uses a different `map[string]struct{}` index shape.
- Added helper-level tests for empty, short, and longer encoded keys. Existing Join estimate/runtime parity coverage continues to exercise the production accounting path.
- These constants remain deterministic logical estimates; they do not claim to include Go map bucket growth, allocator size classes, or transitive Value payloads.
- Go formatting, unit tests, race, vet, and exact-HEAD CI remain unverified in this workflow.


## P7-376 — Explicit index-slice capacity budgets (2026-12-04)

- Added a deterministic geometric-capacity helper and applied it to Join hash buckets/fallback row indexes, Group incremental hash/fallback indexes, and Distinct semantic fallback Values.
- Each index continues to charge logical entries; additional charges cover only unused capacity slots at growth boundaries. Growth reservation happens before allocation and append.
- Join build-memory estimates now include per-key hash-bucket and composite-fallback slice slack, with new tests for three entries (one spare slot) and runtime/estimate parity.
- This does not estimate Go map bucket growth itself; that remains explicitly outside the current deterministic model. Go formatting, tests, race, vet, and exact-HEAD CI are unverified.


P7-376 follow-up: Distinct now reserves its logical Value entry and any capacity slack atomically; a failed third-entry growth leaves both retained fallback length and byte consumption unchanged. Group reserves each slot plus its growth slack together, and Join rolls back its temporary build-index reservations on initialization failure. Added a regression test for the Distinct failed-growth path.

## P7-378 — Atomic incremental Group and hash-index reservations (2026-12-04)

- Pre-compute outer group-state and global hash-index slice growth before creating a new group.
- Commit group-retained, hash-index, and factory-initialized accumulator-state costs through one evaluation-budget reservation; allocate and append only after success.
- This closes a partial-mutation path where a group descriptor could be appended before a later hash-index budget failure.
- Added a regression test proving an index-budget rejection leaves group count and committed accounting at the previous complete group. Initial accumulator memory reported by TableAccumulatorMemory is included in the same reservation.
- Go map bucket allocation/growth remains outside the deterministic estimate.
- Exact-HEAD CI and local Go test execution remain unverified; no passing test claim is made.


## P7-379 — Composite Group fallback-index capacity accounting (2026-12-04)

- Added exact retained-byte coverage for three distinct composite List keys in global incremental grouping.
- Verified fallback row-index slice geometric growth (capacity 2 to 4), including its unused slot, is charged to GroupHashIndexBytes.
- Verified the outer group-state slice's corresponding spare slot is charged to GroupRetainedBytes.
- Clarified that encoded-key directory-entry estimates include key bytes and a fixed logical entry allowance, but do not measure Go map buckets, load-factor slack, or allocator size classes.
- This preserves the separation between hashable scalar-key directory entries and the composite-key fallback row-index slice.
- Exact-HEAD CI and local Go test execution remain unverified; no passing test claim is made.


## P7-380 — Atomic Join index-entry reservations (2026-12-04)

- Join hashable-key insertion now computes the optional encoded-key entry, row slot, and bucket growth slack before making one combined resource reservation.
- Composite-key fallback insertion similarly reserves its row slot and fallback-slice growth slack as one operation.
- Index allocation and append happen only after the combined reservation succeeds; existing build initialization rollback refunds all unpublished index reservations after later failures.
- Added a one-byte-short fallback-index test covering non-publication, retained snapshot-only accounting, and retry with a fresh evaluation context.
- Go map bucket allocation/growth and allocator size classes remain outside the deterministic logical estimate.
- Local Go tests and exact-HEAD CI remain unverified; no passing test claim is made.


## P7-381 — Explicit Join match-tracking bitmap budget (2026-12-04)

- Named the fixed Join match-bitmap header cost (64 bytes) and per-right-row slot cost (1 byte).
- Centralized size calculation with negative-length and int64-overflow checks.
- Streaming Join initialization and EstimateJoinBuildMemory now share the exact same helper, preventing preflight/runtime drift.
- Added boundary tests for zero, one, multiple, negative, and overflowing row counts.
- Preserved the existing logical estimate; it is not a physical Go heap measurement.
- Local Go tests were not run. The exact-HEAD GitHub Actions job reported failure; available job-step/log endpoints did not expose the diagnostic output, so the failure cause remains unresolved.


## P7-382 — Join index reservation ownership and Close lifecycle (2026-12-04)

- `streamJoinIterator` now records the EvaluationContext and byte total owning its successfully published hash/match/fallback index reservations.
- Successful initialization publishes ownership together with the completed index; failed initialization still refunds unpublished reservations through the existing rollback path.
- `Close` releases the published index reservation exactly once after dropping Join-held references, including on underlying close-error paths.
- Added a lifecycle test for reservation/estimate parity, owner identity, exact release, and repeated Close.
- Output-record and build-snapshot materialization charges remain owned by their respective allocation paths and are not released as Join index bytes.
- Local Go tests and exact-HEAD CI remain unverified.


## P7-383 — Provisional Join output reservation lifecycle (2026-12-04)

- Track the byte count and owning context for a not-yet-emitted Join output reservation.
- Same-context retries retain the reservation; context-switch retries refund the previous context before reserving in the new one.
- Successful emission commits the output charge; Close refunds only a provisional, unpublished output charge.
- Added tests for Close refund, context-switch transfer, and retained emitted-output charge.
- Corrected P7-382 repeated-Close assertion so the build snapshot's independent charge remains retained.
- Local Go tests and exact-HEAD CI remain unverified.


## P7-384 — Nested expansion iterator close-error replay (2026-12-04)

- `expandTableColumnIterator` now caches its first Close result and replays it on repeated Close calls.
- Nested and outer iterators remain closed at most once; both underlying error causes remain discoverable.
- Added tests for combined and single nested close errors.
- Local Go tests were not run. GitHub Actions continues to report failure without accessible step/log diagnostics; CI root cause remains unresolved.


## P7-385 — Join cleanup under probe Close failure (2026-12-04)

- Added regression coverage proving Join Close still drops build/probe references and releases only its owned index reservation when the probe iterator's Close returns an error.
- Verified unrelated context charges remain untouched, the original Close error is replayed, and the upstream iterator is closed once.
- Build Snapshot charges remain retained pending a concurrency-safe reservation token in Materialize; no unsafe BytesConsumed delta accounting was introduced.
- Local Go tests were not run; GitHub Actions failure remains unresolved because diagnostic job output is unavailable.


## P7-386 — Owned reservations for Join build snapshots (2026-12-04)

- Introduced an owner-scoped retained-byte reservation token with synchronized, idempotent release.
- Added an internal Materialize variant that returns the token for detached schema and row-slot charges and rolls back partial work on failure; the public Materialize API remains source-compatible and cumulative.
- Streaming Join now owns and releases its build snapshot token together with its published index, including after retryable index-build failures.
- Added tests for concurrent release, unrelated-charge isolation, post-release rejection, partial materialization rollback, exact snapshot cost, and Join close lifecycle.
- Local Go tests were not run; inspect the latest Actions result before claiming CI success.


## P7-397 — Per-group accumulator preflight admission regression (2026-12-04)

- Added a two-group regression proving that `InitialRetainedBytes` is reserved independently for every group-created accumulator.
- The test admits the first group, rejects the second group's working-set reservation before invoking its factory, checks the first group's statistics, and verifies temporary reservations are released on return.
- Runtime implementation and public APIs are unchanged in this regression-only slice.
- Commit: `aec968e64af4798b9b663c52ca0e2d052560cc2a`; documentation commits: `9437ac5`, `1c7fa34`.
- Validation: the exact test commit's Actions run [#47250542567](https://github.com/jilieryuyi/go-m/actions/runs/47250542567) failed before runner allocation (`runner_id=0`, no steps). This is not evidence of a test failure; no Go test execution is confirmed.


## P7-398 — Incremental grouping source cleanup result handling (2026-12-04)

- Fixed a lifecycle edge case: if the source iterator's `Close` returns an error after result construction, `GroupIncremental` now returns a nil result alongside the joined error instead of exposing a non-nil table.
- Extended `TestGroupIncrementalPropagatesSourceCloseError` to assert both error propagation and nil-result semantics.
- No public API changes or new dependencies.
- Runtime/test commits: `fb7d1c0`, `4b7faf6`; documentation commits are recorded in Git history.
- Validation remains pending; runner-allocation failures with no executed steps are not treated as code-test failures.


## P7-399 — Join cleanup on probe-source close failure (2026-12-04)

- Added a regression test proving streaming Join releases build snapshot and index reservations even when the probe-side iterator's `Close` returns an error.
- The test verifies the close error remains observable, all Join-owned reservations are refunded, and repeated Close does not double-release resources.
- Runtime implementation and public API unchanged; no external dependencies.
- Test commit: `7ed7d58dc682d64c6cb4f96072513f4424a1c3e7`; documentation commits follow in Git history.
- Validation pending CI; runner allocation failures with no executed steps are infrastructure-inconclusive.


## P7-400 — Distinct retained-index budget lifecycle (2026-12-04)

- Streaming Distinct now owns an exact retained-byte reservation for its hash-index base, encoded-key entries, and fallback-index capacity.
- Closing Distinct releases the retained reservation together with duplicate-detection state.
- When iteration resumes under a different EvaluationContext, the full retained balance is reserved in the new context before the old context is refunded; failed transfers preserve the previous owner.
- Added regressions for Close/refund, idempotent Close, and cross-context retry transfer.
- Runtime semantics and output ordering are unchanged; no external dependencies.
- Implementation commit: `fdacb0574613d32ef331f9595b047a1b4a7496b2`; test commit: `ec0b83a93b8e33192d1ec7447c2f3f121a4c7531`.
- Exact-HEAD CI pending; runner allocation failures without executed steps are inconclusive.


## P7-401 — Reservation ownership synchronization (2026-12-04)

- Added a mutex-protected owner-context accessor to retained byte reservations and removed Distinct's direct read of the reservation's mutable context field.
- Added a failed-transfer regression proving the old owner remains charged, the rejected destination remains uncharged, and the pending row can be retried successfully in a later context.
- Successful transfer and Close refund the exact context that owns the reservation.
- Commits: `547de6718a97ad7b6ceed4f2d1bf9d6c7e562713` (reservation accessor), `c14daf096009dbfadace760123e651b64cb91296` (Distinct synchronization), `0d94f2001507ac7545aafc7c7305edabaa0272d2` (regression test).
- Exact-HEAD CI is inconclusive while Actions fails before runner allocation.


## P7-402 — Streaming Join index reservation ownership (2026-12-04)

- Replaced Join's raw index reservation context/byte pair with the shared `retainedByteReservation` owner token.
- Match tracking, hash-index base and entries, and fallback-index growth are now charged through one token before retained structures mutate.
- Failed or cancelled unpublished index builds release the token; published index state releases it on Close. The build snapshot retains its independent token across transient index-build retries.
- Added a Close/refund regression; matching semantics and operator statistics remain unchanged.
- Implementation commit: `a827fe77cc2da4970e06cd955c686c7c44e815c2`; test commits: `7451c9f02f4cc9437a2f975a42f276eaf48f575d`, `b67459e989cba0b8b2530e679a3c0baae74c26e9`.
- Exact-HEAD CI pending; runner allocation failures without executed steps remain inconclusive.


## P7-403 — Temporary table working-set reservation ownership (2026-12-04)

- Refactored `tableWorkingSet` to delegate temporary byte reservations and idempotent refunds to `retainedByteReservation`, removing a second independent owner/balance implementation.
- Sort, GroupIncremental, and other blocking operators using the working-set helper inherit the unified ownership lifecycle without changing public APIs or result accounting.
- Preserved nil-context behavior, including zero-byte reservation rejection; added a regression test.
- Exact-HEAD CI remains inconclusive because the hosted runner did not allocate and no test steps executed.


## P7-404 — Incremental Group reservation arithmetic (2026-12-04)

- Replaced unchecked key/aggregation descriptor arithmetic with checked int64 sizing.
- Added checked addition for group descriptor, hash key entry, bucket slot and capacity-slack reservations before the atomic working-set admission.
- Added overflow and normal-arithmetic regression coverage.
- No public API or grouping behavior changed.
- Exact-HEAD CI status must be interpreted cautiously: runner allocation failures with zero executed steps are inconclusive.


## P7-405 — Sort temporary output reservation (2026-12-04)

- Audited `Table.SortBy` ownership against `newTableWithContext`: the constructor copies the supplied output rows, so SortBy's staging slice is temporary rather than retained by the result.
- Moved the staging-slice charge from permanent context consumption to the Sort working-set reservation, which is refunded on success and failure.
- Updated the byte-accounting regression to require only the detached source snapshot and resulting table to remain charged after return.
- Hosted CI remains inconclusive because the runner is not allocated and no test steps execute.


## P7-406 — GroupIncremental accumulator shrink refunds (2026-12-04)

- Added checked partial refunds to retained byte reservations and temporary table working sets.
- GroupIncremental now refunds accumulator retained-byte decreases after Add, instead of holding historical peak reservations until operator completion.
- Added reservation, working-set, and end-to-end accumulator shrink regressions.
- Accumulator byte statistics remain cumulative admitted growth; the evaluation budget now reflects the current accounted working set.
- Hosted CI remains inconclusive because Actions has not allocated a runner and no test steps have executed.


## P7-407 — Reconcile accumulator memory after Result (2026-12-04)

- GroupIncremental now re-reads `TableAccumulatorMemory.RetainedBytes` immediately after each accumulator `Result` call.
- Result-phase growth is admitted to the active working-set budget; shrinkage is refunded before the next accumulator's Result executes.
- Negative estimates and failed budget adjustments are returned with aggregation context; when Result itself also fails, both errors remain discoverable.
- Added a regression proving that a shrink performed by one group's Result is visible to the next group's Result, and that all temporary bytes are refunded on return.
- Runtime and test commits: `4115aaeb`, `d1c7776f`.
- Exact-HEAD Actions run #4241 (`47253234396`) completed with failure, but its only job remained queued and exposed zero steps; this is an infrastructure/runner-allocation-inconclusive result, not evidence of a Go test failure. Local Go tests were not run. Validation remains pending.


## P7-408 — Result-phase accumulator growth admission (2026-12-04)

- Added a regression for an accumulator that grows its retained state inside `Result`.
- The test verifies that the post-Result growth is charged against the active evaluation byte limit, a rejected growth returns `ErrEvaluationByteLimit`, the partially built result is not exposed, the accumulator is closed, and temporary GroupIncremental reservations are refunded.
- Runtime implementation is unchanged; this closes the failure-path coverage for P7-407's Result-phase accounting.
- Test commit: `3f5cc3ef4b3e842536fd3f5c3919b2203fbaea05`.
- Exact test-commit Actions run #4244 (`47253390244`) failed with zero job steps exposed; no runner/test execution is confirmed, so this is infrastructure-inconclusive rather than a Go test failure. Local Go test validation is also pending.


## P7-409 — Preserve accumulator Result and budget errors (2026-12-04)

- Added a failure-path regression where an accumulator's `Result` both returns its own sentinel error and reports retained-memory growth beyond the EvaluationContext byte limit.
- The test requires both errors to remain discoverable with `errors.Is`, rejects the partial result, verifies accumulator `Close` executes, and confirms temporary working-set bytes are fully refunded.
- Runtime behavior already joined callback and accounting errors in P7-407; this change locks that contract with regression coverage.
- Test commit: `0fe723414aecd38a4eadc5399a9b5dded1abe71b`.
- Actions run #4250 (`47253655213`) failed without exposing any job steps; runner/test execution is not confirmed, so this is infrastructure-inconclusive rather than a Go test failure. Local Go test validation remains pending.


## P7-410 — Preserve accumulator Result and Close errors (2026-12-04)

- Added a lifecycle regression where an accumulator `Result` callback fails and its mandatory `Close` cleanup also fails.
- The test verifies both sentinel errors remain discoverable through `errors.Is`, the partial result is discarded, and `Close` is invoked exactly once.
- Runtime cleanup already joins deferred accumulator-close errors with the operation error; this test makes the error-composition contract explicit.
- Test commit: `eaa93b8ec6b95446258b8e4459aafca075dbaf4d`.
- Actions run #4254 (`47253766635`) failed without exposing any job steps; runner/test execution is not confirmed, so this is infrastructure-inconclusive rather than a Go test failure. Local Go test validation remains pending.


## P7-411 — Preserve cancellation and source iterator cleanup errors (2026-12-04)

- Added `TestGroupIncrementalPreservesCancellationAndSourceCloseErrors`: an accumulator cancels the host context while the source iterator returns a distinct error from `Close`.
- The regression requires both causes to remain discoverable with `errors.Is`, rejects the partial result, and verifies source iterator cleanup runs exactly once.
- This extends the lifecycle matrix from accumulator callbacks/cleanup to the upstream iterator boundary.
- Test commit: `7bb619786d07f6adbf6bbc3d9d4e00bcb713e5b7`.
- Actions run #4261 (`47254033868`) failed without exposing steps or logs; test execution is unconfirmed, so this is infrastructure-inconclusive. Local Go test validation remains pending.


## P7-412 — Reject grouped results after source cleanup failure (2026-12-04)

- Added `TestGroupIncrementalRejectsResultWhenSourceCloseFailsAfterExhaustion`: aggregation and source exhaustion succeed, but the source iterator's `Close` returns an error.
- The test requires the cleanup error to be returned, the otherwise-complete result to be discarded, and `Close` to run exactly once.
- Together with P7-411, this covers both cancellation-plus-cleanup failure and cleanup failure after normal exhaustion.
- Test commit: `7e774d7eca0f4ed7af2554cf94fd49abf3577675`.
- Actions run #4265 (`47254108883`) failed without exposing steps or logs; test execution is unconfirmed, so this is infrastructure-inconclusive. Local Go test validation remains pending.


## P7-413 — Detach upstream iterators on Close (2026-12-04)

- Changed the shared iterator-close helper to take ownership through a pointer, close the upstream iterator once, cache its cleanup error, and clear the wrapper's upstream reference.
- Updated the validating iterator to clear its retained schema after closing; updated the filter iterator to clear its predicate value as well as pending-row state.
- Added regressions for filter, validating, and transform wrappers: after Close, upstream references are nil; validating schema and transform callback are cleared; repeated Close does not close the source twice; the first cleanup error is replayed.
- Runtime implementation commit: `63626cfb3a7523f1b23a97565c6360043a4a9c28` and follow-up pointer-callsite correction: `7ab69e6c339e5c7e061d7d4df810ce79e51022d0`.
- Regression test commits: `1384383b370c0c6cde5dc6a4084e9a557288f86b` and `634fc59f1ebee38c13587b7c16e0c70ff865f781`.
- Actions run #4275 (`47254471514`) completed as failure, but its job exposed no steps and no logs; actual Go test execution is unconfirmed. Local validation could not run because this environment cannot resolve github.com for cloning. Treat CI as infrastructure-inconclusive, not as evidence of a code test failure or success.


## P7-414 — Preserve early Close errors on subsequent Next (2026-12-04)

- Found a follow-on lifecycle defect in P7-413: wrappers cached a source Close error, but several Next methods returned only terminalErr. When callers explicitly closed before EOF, terminalErr was nil and a later Next incorrectly looked like clean EOF.
- Added tableIteratorClosedError to preserve an existing operation error while surfacing the cached Close error when no earlier terminal error exists. Applied it to the filter, fused filter, projection/filter, filter/projection, transform, Distinct, and project-Distinct wrapper paths.
- Made validating iterator Close tolerate a nil upstream iterator while still clearing its retained schema and state.
- Added regressions proving Filter and Transform return the original source Close error on a subsequent Next, without invoking source Close a second time.
- Runtime commits: e5084fad658dabdd3615f8466c9a1fe4626cffb0, 069d486bd9a49567a855c215d4467379e246e812.
- Test commit: bdc23d830ba8f4096aaa8d3b55da535a9acf6850.
- Actions run #4283 (47254768302) completed as failure, but the job exposed no steps and no logs; actual Go test execution is unconfirmed. Local Go tests were not run. This is infrastructure-inconclusive, not evidence of a code test failure or success.


## P7-415 — Nested iterator lifecycle regression matrix (2026-12-04)

- Expanded the existing wrapper lifecycle matrix so every tested wrapper must return the cached upstream Close error from a subsequent Next after explicit Close; this corrects a stale expectation that treated a failed Close as clean EOF.
- Added a nested Filter -> Transform -> source test verifying Close propagates through both wrappers, detaches both upstream references, returns the original source error on later Next, and closes the source exactly once.
- No runtime code change was required in this batch; the tests now enforce the P7-414 contract across wrapper types and nested ownership chains.
- Test commit: a5f93ab5cb5ab4fb32dc2b7bc6971fd2e8812d06.
- Actions run #4289 (47255077762) completed as failure, but its job exposed no steps and no logs; actual Go test execution is unconfirmed. Local Go tests were not run. Treat this as infrastructure-inconclusive, not evidence of a code test failure or success.


## P7-416 — Distinct retained-budget context rebinding (2026-12-04)

- Fixed a context-switch accounting gap: Distinct and ProjectDistinct now transfer their full retained-index reservation at the beginning of every active Next call, before source advancement or pending-decision/EOF paths.
- Migration remains transactional: acquire the full balance in the new EvaluationContext before releasing the old reservation. A too-small new context leaves the old balance and source cursor unchanged.
- Reject negative Distinct retained-resource requests.
- Added regressions for duplicate/EOF and ProjectDistinct resume paths, including failed transfer atomicity and eventual cleanup.
- Runtime commit: 2cd7704a5c49d8b81747fa3df74768dfde6f9ac4; test commit: c3b894d344f37a43778ec1137df444b45adfb9ac.
- Actions run #4296 (47255450005) completed as failure, but its job exposed no steps and no logs; actual Go test execution is unconfirmed. Local Go tests were not run. This is infrastructure-inconclusive, not evidence of test failure or success.


## P7-417 — Join and Distinct composed reservation ownership (2026-12-04)

- Added a cross-operator regression for a streaming Join wrapped by Distinct and resumed under a second EvaluationContext.
- Verified Join's materialized build snapshot/hash index remain charged to their admitting contexts while Distinct's retained duplicate index migrates to the active context.
- Verified failed assumptions are avoided: iterator Close refunds only iterator-owned reservations; output-row charges remain because emitted records escaped to the caller.
- Test commit: b159ba5d4c01685077c90307f583528a7251e0e5.
- Actions run #4303 (47255778750) completed as failure, but the job exposed no steps and no logs; actual Go test execution is unconfirmed. Local Go tests were not run. This is infrastructure-inconclusive, not evidence of test failure or success.


## P7-418 — Join → Distinct → GroupIncremental cancellation lifecycle (2026-12-04)

- Added a composed cancellation regression: lazy streaming Join → Distinct → GroupIncremental; the accumulator cancels the host context during Add.
- Verified cancellation returns no partial result, closes both source iterators exactly once, and releases Join snapshot/index reservations, Distinct index reservation, and GroupIncremental temporary working-set bytes.
- Verified only the emitted four-field Join output record charge (120 logical bytes) remains; this charge belongs to the emitted value, not iterator-owned retained state.
- Test commit: b259964527b155a184e2bb6292b22b2bedfa1785.
- Actions run #4310 (47256146457) completed as failure, but the job exposed no steps and no logs; actual Go test execution is unconfirmed. Local Go tests were not run. This is infrastructure-inconclusive, not evidence of test failure or success.


## P7-419 — Table callbacks stop at source-cancellation boundary

- Added cancellation checks immediately after source-row acquisition in ordinary/fused filter, project-filter, filter-project, and transform iterators.
- The row is retained before returning caller-local cancellation, so a healthy retry resumes without advancing the upstream source or losing input.
- Added runtime/table_iterator_cancellation_test.go covering all five wrapper shapes; canceled turns must not invoke predicates/transforms, and healthy retries process the row exactly once.
- Exact-HEAD Go tests, gofmt, race tests, vet, and CI remain unverified; no test-pass claim is made.


## P7-420 — Retry-safe streaming Join output publication (2026-12-04)

- Added a pending-output checkpoint to streaming Join. Matched, unmatched-left, and unmatched-right output records are retained if lazy field evaluation cancels the consumer before publication.
- Candidate equality now checks cancellation before advancing its cursor or publishing match state. A healthy retry reuses the constructed output rather than rebuilding it.
- The provisional output reservation stays with the pending record and is committed only when publication succeeds; Close drops pending output and refunds uncommitted output reservation.
- Added runtime/table_join_publish_retry_test.go: a lazy payload field cancels during output construction; the test checks no premature cursor/match commit, exactly-once thunk execution, successful retry, and normal EOF.
- Go tests, gofmt, race tests, vet, and exact-HEAD CI remain unverified; no test-pass claim is made.


## P7-421 — Retry-safe streaming Join probe-key preparation (2026-12-04)

- Join now checks cancellation after retaining a fetched left/probe row and before starting key extraction.
- Probe-key extraction checks cancellation after lazy key evaluation but before publishing candidate rows or clearing the pending-key checkpoint.
- Cancellation leaves the probe row and key checkpoint intact; retry with a healthy EvaluationContext resumes without advancing the left source, and memoized key evaluation is not repeated.
- Added runtime/table_join_probe_retry_test.go for lazy-key cancellation, candidate-state non-publication, successful retry, correct output, and exactly-once key thunk evaluation.
- Exact-HEAD gofmt, Go tests, race tests, vet, and CI remain unverified; no test-pass claim is made.

- Extended P7-421 coverage to cancellation inside the probe source's `Next`: Join retains the returned row, does not evaluate its key during the canceled turn, retries without a second source pull, and closes the source exactly once. Added runtime/table_join_source_cancel_retry_test.go.


## P7-422 — Retry-safe Join build-index key evaluation (2026-12-04)

- Added a cancellation boundary after right/build-side lazy key extraction and before local hash/fallback index mutation.
- A canceled build-key evaluation now rolls back its unpublished index reservation and local index state while retaining the completed build snapshot for retry.
- Added runtime/table_join_build_cancel_retry_test.go covering cancellation after a lazy key returns a value, non-publication of index state, snapshot retention, successful retry, exactly-once key evaluation, and reservation release across both contexts.
- Recent Actions runs still report failure without accessible step details; exact-HEAD Go validation remains unconfirmed.


## P7-423 — Retry-safe local streaming Group checkpoints (2026-12-04)

- Local Group now checks host cancellation after retaining a source row, after lazy candidate-key extraction, after key comparison, and after aggregation callbacks, before advancing the corresponding checkpoint.
- Added runtime/table_group_source_cancel_retry_test.go covering source-row cancellation and lazy-key cancellation, retained candidate state, successful retry, memoized key evaluation, and exactly-once source cleanup.
- Exact-HEAD formatting and Go test/race/vet validation remain unconfirmed; recent GitHub Actions jobs expose no usable step summaries or logs.


## P7-424 — Exactly-once Group aggregation callback publication (2026-12-04)

- Added a pending aggregation-value checkpoint. A callback that returns a value and cancels the host context now leaves the value pending; retry publishes it without invoking the callback twice.
- Active-group cleanup clears the pending callback checkpoint.
- Added runtime/table_group_aggregation_cancel_retry_test.go covering cancellation after callback completion, retained result publication, and exactly-once callback execution.
- Actions job metadata shows immediate failures with empty steps and runner_id=0, indicating failure before runner/test execution. Exact-HEAD Go validation remains unconfirmed.

- P7-424 lifecycle follow-up: pending aggregate values are cleared on active-group reset and iterator Close, so cancellation followed by abandonment does not retain the callback result.


## P7-425 — Join → Local Group cancellation recovery (2026-12-04)

- Added a composed regression test in runtime/table_join_group_pipeline_test.go. A Local Group aggregation computes a result and cancels the host context; a healthy retry publishes the saved aggregate, continues to the next group, and completes the streaming Join → Group pipeline.
- Verified in test assertions: no replay of the completed aggregation callback, Join build-side source closed once, left probe source retained while suspended, and both sources closed exactly once at completion.
- This milestone adds regression coverage without changing operator code. The test remains uncompiled/unexecuted; Actions metadata reports runner_id=0 and empty steps before runner/test execution.


## P7-426 — Local Group source-EOF cancellation checkpoint (2026-12-04)

- Local Group now checks host cancellation immediately after the source reports EOF. The EOF checkpoint is retained, but aggregation and final output publication are deferred until a healthy retry.
- Added runtime/table_group_eof_cancel_retry_test.go covering source EOF + cancellation in one Next call, no callback execution in the canceled turn, exactly-once aggregation on retry, final group output, and exactly-once source Close.
- Go compilation and tests remain unconfirmed due to Actions runner-assignment failures (runner_id=0, no executed steps).


## P7-427 — Streaming Join probe-EOF cancellation checkpoint (2026-12-04)

- Added a durable `leftDone` checkpoint to Streaming Join. When the probe iterator returns EOF while canceling the host context, Join now returns cancellation before publishing unmatched build-side tail rows.
- Healthy retry resumes at the right-tail cursor without polling the exhausted probe source again.
- Added `runtime/table_join_eof_cancel_retry_test.go` covering cancellation, retained EOF, right-outer tail publication, and exactly-once source cleanup.
- Go compilation and tests remain unconfirmed because recent Actions jobs fail before runner assignment (runner_id=0, no executed steps).


## P7-428 — Join → Local Group → Filter → Project cancellation recovery (2026-12-04)

- Added a cross-operator retry test covering Lazy Source → Streaming Hash Join → Local Streaming Group → Filter → Project.
- The filter predicate cancels after returning a successful keep decision. The test protects the fused Filter/Project pending-row and pending-decision checkpoint, verifies the upstream Group aggregation is not replayed, and checks build/probe source ownership and exactly-once cleanup.
- This milestone adds composition coverage without duplicating iterator state machinery; the existing checkpoints are tested together.
- Go compilation and tests remain unconfirmed while Actions fails before runner assignment (runner_id=0, no executed steps).


## P7-429 — GroupIncremental cancellation boundaries (2026-12-04)

- GroupIncremental is eager and invocation-scoped, not a resumable iterator. Cancellation aborts the invocation and must release its source, accumulators, and working-set reservations.
- Added post-source-Next checks (including EOF), post-accumulator-factory ownership checks, post-Add checks, and post-Result checks so callbacks cannot silently cancel while the operation continues or publishes a result.
- Added regression tests for source EOF cancellation, Add cancellation, and Result cancellation; tests assert no partial result and exactly-once cleanup.
- Go tests remain unverified because GitHub Actions has been failing before runner assignment; the latest available job reports runner_id=0 and no steps.


## P7-450 — Fused Distinct ordering and rejected-duplicate differential matrix (2026-12-04)

- Extended both fused operator orders with a key that is first rejected and later accepted, followed by a duplicate accepted row; the key must be emitted exactly once.
- Added a multi-key case that verifies stable first-accepted-occurrence order while one key's first appearance is rejected.
- The regression compares complete fused and composed rows, expected identifiers/order, predicate call counts, and exactly-once source cleanup.
- Exact-HEAD Go formatting/tests/race/vet remain unverified. The latest push has no associated workflow run, and earlier runner-allocation failures are not passing evidence.


## P7-451 — Distinct null and composite-key equality (2026-12-04)

- Added a lazy Distinct iterator regression for repeated null keys, separately allocated but structurally equal List keys, and a structurally different List key.
- The test verifies first-occurrence retention and stable output order across scalar hash and composite structural-equality paths.
- Exact-HEAD gofmt, unit tests, race, vet, and CI remain unverified; the commit must be exercised by GitHub Actions or a local Go runner before claiming a pass.


## P7-452 — Nested Record/List keys through Table.Distinct (2026-12-04)

- Added public-API regression coverage for nested Record keys containing a nested Record and List.
- Separately allocated structurally equal keys must collapse; keys differing in a nested list element or nested record field must remain distinct.
- The test verifies first-seen value retention and output order through eager `Table.Distinct`.
- Exact-HEAD gofmt, compilation, unit tests, race, vet, and CI remain unverified.


## P7-453 — Table.Distinct equation criteria (2026-12-04)

- Implemented the optional `equationCriteria` column-name list in the M standard-library `Table.Distinct` function and threaded selected key columns through lazy Distinct iterator plans, including fused Project/Filter/Distinct paths.
- Validates missing and duplicate key columns and rejects empty or non-list criteria.
- Fixed structural fallback to compare only the selected composite key values, rather than entire rows. This matters when non-key columns differ while nested Record/List key values are equal.
- Added M-source regressions for scalar selected keys, nested composite keys, first-row retention, invalid criteria, and default all-column behavior.
- `StandardLibraryVersion` advanced from 69 to 70.
- GitHub Actions previously failed before runner assignment (`runner_id=0`, no steps); exact-HEAD formatting, compilation, unit/race tests and vet remain unverified.


## P7-454 — Table.Distinct comparer functions (2026-12-04)

- Implemented the comparer-function form of M `Table.Distinct` alongside the existing optional column-name list.
- The comparer receives two row records and must return a logical value; errors and non-logical results are surfaced during row consumption.
- Comparer-based distinct uses a linear retained-row index because arbitrary comparers cannot safely share the scalar-key hash index.
- Propagated the comparer through projection/filter fused iterator paths and release it during iterator cleanup.
- Added M-source tests for comparer-based key equality and invalid comparer result types.
- `StandardLibraryVersion` advanced from 70 to 71. Exact-HEAD gofmt, compilation, unit/race tests and vet remain unverified.


## P7-455 — Table.Group comparer support (2026-12-04)

- Added the fifth optional M `Table.Group` comparer parameter while preserving optional `groupKind` at position four.
- Single-column keys are passed to the comparer as scalar values; composite keys are passed as lists in key-column order.
- Comparers return a number; zero denotes equality. Arbitrary comparers disable the hash index and use pairwise group matching.
- Comparer calls run in the active evaluation context, propagate errors/cancellation, and preserve the first group's original key values.
- Added M-source tests for case-insensitive single keys, composite keys, and invalid comparer arguments/results.
- `StandardLibraryVersion` advanced from 71 to 72. Exact-HEAD formatting, compilation and test execution remain unverified.


## P7-456 — NestedJoin key equality comparers (2026-12-04)

- Added the optional seventh M `Table.NestedJoin` argument `keyEqualityComparers`, preserving optional `joinKind` at position six.
- Accepts one two-argument comparer function per key column. Each comparer receives the left and right scalar key values and must return -1, 0 or 1; zero means equal.
- Comparer execution disables hash indexing and uses pairwise matching; the default path retains the existing scalar hash index and composite fallback.
- Comparer errors and host cancellation propagate through the join operation.
- Added M-source tests for case-insensitive nested join plus invalid comparer entries/results.
- `StandardLibraryVersion` advanced from 72 to 73. Exact-HEAD formatting, compilation and test execution remain unverified.


## P7-457 — ExpandTableColumn optional source field semantics (2026-12-04)

- `Table.ExpandTableColumn` now distinguishes an absent optional nested-table field from an absent required field.
- Rows omitting an optional nested-table field are skipped, consistent with null/empty nested tables producing no expanded rows; missing required fields remain errors.
- The iterator retains its retry semantics for transient field evaluation failures.
- Added tests for optional omission, null behavior and required-field rejection. Exact-HEAD test execution remains unverified.

- P7-457 follow-up: added an M-source end-to-end regression path covering `NestedJoin → ExpandTableColumn → SelectColumns → TransformColumns`, including a case-insensitive join comparer. Execution remains unverified.


## P7-458 — NestedJoin comparer and JoinKind matrix (2026-12-04)

- Added a table-level regression matrix applying a per-key case-insensitive comparer to Inner, LeftOuter, RightOuter, FullOuter, LeftAnti and RightAnti.
- The matrix checks outer row counts and nested result cardinality, including unmatched right-side synthetic rows.
- This validates comparer matching across all six currently supported JoinKind branches; M enum wiring and the undocumented comparer contract remain separate compatibility concerns.
- Exact-HEAD test execution remains unverified.


## P7-459 — Standard-library enum module conformance (2026-12-04)

- Audited the current enum module construction and confirmed `JoinKind`, `GroupKind`, `RoundingMode`, `RelativePosition`, and `Occurrence` are already materialized as records in `NewStandardLibrary`; they were not missing implementations.
- Added M-level regression checks for every member of those five enum records and a structural check that every declared standard-library module exists and is a non-empty record.
- Incremented `StandardLibraryVersion` from 73 to 74 because the test-backed public surface contract is now expanded/locked. This does not add enum members; it prevents regressions in the existing module inventory.
- Exact-HEAD execution remains pending CI.

## P7-470 — AddColumn lexical shadowing and row aliases (2026-12-04)

- Static AddColumn dependency analysis now resolves lexical let bindings before recognizing the implicit each parameter, preserving M lexical shadowing.
- Row references can be followed through direct and chained let-bound aliases (for example, `let row = _, alias = row in alias[id]`); literal text item access through an alias (for example, `row["id"]`) is also resolved.
- Computed item access through a row alias remains unresolved; the analyzer does not infer a dependency from a dynamic key.
- Added M-source regressions for row alias chains and a let binding named `_` that shadows the each parameter.
- Binding-identity cycle detection and unused-binding exclusion remain intact.
- Documentation: [P7-470](P7-470.md).
- Exact-HEAD gofmt, Go tests, race, vet, and hosted CI remain unverified. No test-pass claim is made.

## P7-471 — Parenthesized row aliases in AddColumn lineage (2026-12-04)

- Static AddColumn dependency analysis now unwraps parenthesized expressions when checking whether an expression denotes the row value.
- Supports parentheses around let-bound row aliases and around the field-access target, including a mixed field-access/literal-item-access expression.
- Added an M-source regression expecting exactly the `id` and `quantity` dependencies in input schema order.
- Documentation: [P7-471](P7-471.md).
- Exact-HEAD gofmt, Go tests, race, vet, and hosted CI remain unverified; no passing validation is claimed.

## P7-472 — Nested Record/List dependency traversal (2026-12-04)

- Added an end-to-end M regression verifying static dependency traversal through nested Record and List constructors in a generated AddColumn value.
- Expected dependencies are deduplicated and ordered by the source table schema; an unused input column is excluded.
- Normalized formatting in the row-alias resolver.
- Documentation: [P7-472](P7-472.md).
- Previous checkpoint CI failed, but the GitHub job log endpoint returned 404. Current exact-HEAD CI and local test execution are not yet verified.

## P7-473 — Captured row dependencies in nested functions (2026-12-04)

- Nested function bodies in AddColumn expressions are now traversed for captured row-field references.
- Nested function parameters form a shadow-only lexical scope; a nested parameter named `_` correctly shadows the outer each parameter.
- Added M-source regressions for captured row aliases, nested `_` shadowing, and nested parameters shadowing captured row aliases; shadowed dependencies remain conservatively unresolved.
- Dependencies in nested closures are treated as potential dependencies of the generated value; invocation timing is not inferred.
- Documentation: [P7-473](P7-473.md).
- Exact-HEAD gofmt, Go tests, race, vet, and hosted CI remain unverified.

## P7-474 — Shared lexical scopes for nested functions and catch handlers (2026-12-04)

- Unified nested function-body traversal so ordinary nested functions and `try/catch` handlers both introduce parameter shadow scopes.
- Prevents catch parameters from being mistaken for captured outer row aliases during AddColumn dependency analysis.
- Added an M-source regression for a catch parameter named `row` shadowing `let row = _`.
- Dynamic and control-flow-dependent dependencies remain conservative; no runtime path evaluation is inferred.
- Documentation: [P7-474](P7-474.md).
- The exact-HEAD Actions run failed before a runner was assigned (job has `runner_id: 0`, empty `runner_name`, and no steps); retrying the failed job produced the same result. This is an infrastructure-level startup failure, not evidence that Go tests passed or failed. Exact-HEAD Go tests remain unverified.

## P7-475 — Structured column dependency analysis (2026-12-04)

- Added `ColumnDependencyAnalysis` and `AnalyzeColumnDependencies` as a reusable, non-executing analysis API.
- The result exposes schema-ordered proven columns, an explicit completeness flag, and a stable unresolved reason code.
- `Table.AddColumn` now consumes the structured result instead of unpacking the legacy tuple directly.
- Added tests for schema ordering, detached result slices, and incomplete/no-dependency results.
- Current diagnostic reason is deliberately coarse: `dependencies_unresolved`; AST-specific reason codes are the next increment.
- Documentation: [P7-475](P7-475.md).
- Exact-HEAD Go tests remain unverified while hosted Actions jobs fail before runner assignment.

## P7-476 — Source-aware dependency diagnostics (2026-12-04)

- Extended `ColumnDependencyAnalysis` with source-aware `Diagnostics` entries (`Code` + AST `Span`) and retained `Reason` as the first-diagnostic summary.
- Replaced the single generic unresolved reason with explicit codes for dynamic item access, cyclic let bindings, unsupported nested each/AST nodes, invalid function signatures/parameters, optional projections, malformed nodes, empty dependencies, unknown source fields, and invalid inputs/generator kinds.
- Kept the legacy tuple helper as a compatibility wrapper; `Table.AddColumn` continues consuming the structured result.
- Added regressions for dynamic-access source spans, detached diagnostics, and non-function generator classification.
- Documentation: [P7-476](P7-476.md).
- Exact-HEAD Go tests remain unverified because hosted Actions jobs continue failing before runner assignment (`runner_id: 0`, no steps).

## P7-477 — Column reference provenance (2026-12-04)

- Added `ColumnDependencyReference` records to the structured dependency analysis. Each reference preserves the field name, AST source span, and access origin (`implicit_row`, `direct_row`, or `row_alias`).
- The aggregate `Columns` remains deduplicated and schema-ordered; `References` preserves traversal order and repeated occurrences.
- Public analysis results now detach the reference slice as well as columns and diagnostics.
- Added regression coverage for all three access origins, repeated references, source spans, and result isolation.
- Documentation: [P7-477](P7-477.md).
- Exact-HEAD Go tests remain unverified because hosted Actions jobs are failing before runner assignment.

## P7-478 — Expression provenance in table lineage (2026-12-04)

- Persisted proven `ColumnDependencyReference` records on generated `ColumnLineage` entries created by `Table.AddColumn`.
- Added reference metadata to column-lineage graph edges in both single-column and whole-table graph APIs. Edges remain grouped by source column while retaining repeated expression references.
- Reference metadata includes access kind and AST source span; cloning and graph construction preserve detached slices.
- Added end-to-end coverage for implicit row access, explicit row parameter access, let-bound aliases, repeated source references, and graph detachment.
- Documentation: [P7-478](P7-478.md).
- Exact-HEAD Go tests remain unverified pending a hosted runner allocation.

## P7-479 — Lineage propagation through rename and duplication (2026-12-04)

- Added explicit `ColumnLineage` mappings for `Table.RenameColumns`, including old-name to new-name mappings.
- Added mappings for `Table.DuplicateColumn`, including the duplicate output's dependency on its original source field and pass-through mappings for existing columns.
- Existing `SelectColumns`, `TransformColumnNames`, and `TransformColumns` mappings continue to carry structural identity across those operators; expression references remain attached to the originating AddColumn edge in the expanded graph.
- Added end-to-end graph tests for AddColumn followed by RenameColumns and DuplicateColumn.
- Arbitrary transformation closures remain opaque; no cross-column dependencies are inferred from their bodies.
- Documentation: [P7-479](P7-479.md).
- Exact-HEAD CI remains unverified because the hosted runner fails before executing steps.


## P7-480 — Lineage propagation through column removal (2026-12-04)

- `Table.RemoveColumns` now records explicit identity mappings for every retained output column, pointing to the immediate input operation.
- Preserved lazy row execution, missing-field behavior, and deterministic validation order.
- Added an M-source end-to-end regression for `AddColumn -> RemoveColumns`, verifying the complete lineage path, retained expression references, whole-table graph validity, and output schema.
- Removing a column removes it from output roots; it does not erase that column's use in an upstream generated expression.
- Documentation: [P7-480](P7-480.md).
- Exact-HEAD gofmt, Go tests, race, vet, and hosted CI remain unverified. No test-pass claim is made.


## P7-481 — Lineage propagation through column reordering (2026-12-04)

- `Table.ReorderColumns` now records explicit identity mappings for retained input columns in output schema order.
- `MissingField.UseNull` synthesized columns intentionally receive no source mapping; no lineage is fabricated for generated null fields.
- Added tests for `AddColumn -> ReorderColumns` graph traversal and the synthetic-column boundary.
- Documentation: [P7-481](P7-481.md).
- Exact-HEAD gofmt, Go tests, race, vet, and hosted CI remain unverified. No test-pass claim is made.


## P7-482 — Lineage through value and stateful column transforms (2026-12-04)

- Added a shared table identity/remapping lineage builder.
- `Table.ReplaceValue`, `Table.FillDown`, and `Table.FillUp` now preserve same-field provenance.
- `Table.SplitColumn` maps every generated output field to its original split source; untouched fields retain identity mappings.
- Added plan, graph validation, and dependency-matrix regression tests for all four operators.
- Field-level lineage does not claim row-level temporal provenance for FillDown/FillUp or inspect arbitrary splitter function internals.
- Documentation: [P7-482](P7-482.md).
- Exact-HEAD gofmt, Go tests, race, vet, and hosted CI remain pending.


### P7-482 verification note

The GitHub Actions push run for the P7-482 head commit (run 47274394293) was retried. GitHub reported the single `test` job as failed with no step summaries; the job-log download returned `BlobNotFound`. This indicates the run did not provide executable test evidence. It does not establish a source-level test failure. Local `gofmt`, `go test ./...`, `go test -race ./...`, and `go vet ./...` have not been run in this environment.


## P7-483 — Pivot and Unpivot lineage propagation (2026-12-04)

- `Table.Unpivot` and `Table.UnpivotOtherColumns` now record many-to-one source dependencies for generated attribute/value fields; retained fields preserve direct identity mappings.
- `Table.Pivot` now records key-field identity mappings and maps each generated pivot field to both attribute and value input columns.
- Added plan assertions, whole-table graph validation, dependency-matrix tests, and `UnpivotOtherColumns` coverage.
- Field-level dependencies do not claim row-level provenance or inspect arbitrary aggregation internals.
- Documentation: [P7-483](P7-483.md).
- Exact-HEAD gofmt, full Go tests, race, vet, and hosted CI remain unverified.

- Empty Unpivot selection leaves generated outputs explicitly unresolved; added graph-validation and dependency-matrix regression coverage.


## P7-484 — ExpandListColumn lineage propagation (2026-12-04)

- `Table.ExpandListColumn` now records identity lineage for the expanded list field and every pass-through field.
- Added plan mapping, trace, graph validation, and dependency-matrix regression coverage.
- The mapping describes field origin only; it does not claim row-level provenance for one-to-many expansion.
- Documentation: [P7-484](P7-484.md).
- Exact-HEAD gofmt, full tests, race, and vet remain unverified. GitHub Actions run 47279890086 for the latest documentation HEAD completed with failure; the job-log endpoint is unavailable (BlobNotFound), so the failing step/cause could not be established.


## P7-485 — Nested expansion lineage verification (2026-12-04)

- Added typed nested-record and nested-table regression cases for `ExpandRecordColumn` and `ExpandTableColumn`.
- Verified renamed output fields retain the parent source column and exact nested `SourcePath`; pass-through fields retain identity lineage.
- Added graph-level path assertions and graph validation for both expansion operators.
- Field-level nested provenance does not claim row-level provenance for one-to-many table expansion.
- Documentation: [P7-485](P7-485.md).
- Exact-HEAD gofmt, full tests, race, vet, and hosted CI remain unverified.


## P7-486 — Group aggregate lineage graph verification (2026-12-04)

- Extended Group aggregation coverage to validate the whole-table lineage graph.
- Asserted distinct graph dependencies for each declared aggregate input (`amount`, `tax`) and verified the same dependency set in `DependencyMatrix`.
- Existing runtime paths retain declared aggregate inputs across lazy, materialized, local-streaming, and incremental grouping.
- Arbitrary callback reads remain the caller's responsibility to declare through `InputColumns`.
- Documentation: [P7-486](P7-486.md).
- Exact-HEAD gofmt, full tests, race, vet, and hosted CI remain unverified.


## P7-487 — Multi-input column lineage model (2026-12-04)

- Added canonical `ColumnLineageSource` descriptors with input index, source column, source operation, and optional nested path.
- Added `ColumnLineage.Sources` while retaining legacy single-source fields for compatibility; plan cloning now deep-copies descriptors and paths.
- `Table.Combine` now records all input tables contributing each output field, including partial schema overlap.
- `Join` now emits the same canonical source descriptor alongside its legacy mapping.
- Single-column tracing validates all declared source inputs; graph tracing emits one dependency edge per source and carries source paths on edges.
- Added Combine tests for exact input indexes, trace metadata, graph edges, graph validation, and dependency matrix.
- Added graph coverage for nested paths on multi-input source descriptors and deep-copy isolation of those paths.
- Documentation: [P7-487](P7-487.md).
- Exact-HEAD gofmt, full tests, race, vet, and hosted CI remain unverified.


## P7-488 — Qualified dependency matrix identities (2026-12-04)

- Added `TableColumnDependencySource` and `SourceReferences` so terminal dependencies retain graph node ID, plan node ID, operation, column name, and optional path.
- Kept legacy `SourceColumns` name-only and de-duplicated for additive compatibility.
- Extended impact report rows with source plan-node identity and operation.
- Updated `ExplainWithLineage` to render qualified source identities.
- Added regression assertions for same-named fields from separate Combine inputs and for qualified identities in joined Group aggregation impact reports.
- Documentation: [P7-488](P7-488.md).
- Exact-HEAD gofmt, full tests, race, vet, and hosted CI remain unverified.


## P7-489 — Exact-source lineage impact queries (2026-12-04)

- Added `TraceColumnImpactReportBySource(planNodeID, sourceName)` to trace output paths from one exact terminal source.
- Added `TableLineageGraph.OutputsDependingOnSource(planNodeID, sourceName)` to list outputs affected by one source field identity.
- Preserved the name-only impact API and documented its ambiguity for duplicate field names across inputs.
- Added Combine regression coverage proving the two same-named `id` source nodes can be queried independently.
- Documentation: [P7-489](P7-489.md).
- Exact-HEAD gofmt, full tests, race, vet, and hosted CI remain unverified.


## P7-490 — Multi-route lineage impact and graph integrity (2026-12-04)

- Added `TraceColumnImpactPaths` with exact source identity, optional operator input-index path, nested source-path filtering, and a bounded path count.
- Impact results now include full node path, edge path, input-index sequence, and nested source path.
- Fixed table-level graph construction to consume canonical multi-input `ColumnLineage.Sources`; preserved distinct parallel edges by input index and nested path.
- Updated graph validation to distinguish valid parallel edges from duplicate edges.
- Added validated JSON marshal/unmarshal for `TableLineageGraph`.
- Nested path filters retain path segments across successive operators; negative input-index filters fail explicitly.
- Added regression coverage for Combine input selection, two branches reaching one shared source node, nested-path selection, and JSON round trips.
- Documentation: [P7-490](P7-490.md).
- Exact-HEAD formatting and tests have not been run locally; hosted CI result is pending.


## P7-491 — Reusable lineage graph indexes and structural diffs (2026-12-04)

- Added immutable `TableLineageGraphIndex` built from a validated deep snapshot.
- Added table convenience API `LineageGraphIndex()`.
- Added indexed node lookup, upstream/downstream traversal, shortest path, and exact-source dependent-output queries.
- Routed `TableLineageGraph.OutputsDependingOnSource` through the validated index.
- Added `DiffTableLineageGraphs` for added, removed, and changed nodes plus added/removed edges.
- Added regression tests for snapshot isolation, traversal, exact-source queries, and structural diffs.
- Documentation: [P7-491](P7-491.md).
- Exact-HEAD formatting and test commands have not yet been run locally; hosted CI result pending.


## P7-492 — Lineage graph property and fuzz invariants (2026-12-04)

- Added a bounded fuzz target generating acyclic lineage graphs and cross-checking indexed upstream/downstream results against reference graph traversal.
- Added repeated-call deterministic diff assertions for changed nodes and input-qualified edge additions/removals.
- Added invalid-graph index-construction coverage and verified that rejected construction leaves the caller's graph untouched.
- Documentation: [P7-492](P7-492.md).
- Exact-HEAD gofmt, full tests, race, vet, bounded fuzzing, and hosted CI remain unverified.


## P7-493 — Output-level lineage impact summaries (2026-12-04)

- Extended structural lineage graph diffs with per-output added/removed/changed summaries.
- Reports qualified added/removed source dependencies, root identity changes, and unresolved-state transitions.
- Source identity includes plan-node ID, column name, and nested source path; ordering follows output schema and graph discovery order.
- Added tests for dependency replacement, duplicate names across inputs, nested paths, unresolved transitions, added/removed outputs, and unchanged-output omission.
- Documentation: [P7-493](P7-493.md).
- Exact-HEAD gofmt, full tests, race, vet, and hosted CI remain unverified.


## P7-494 — Path-aware dependency matrix (2026-12-04)

- Updated `DependencyMatrix` to accumulate nested source-path segments from lineage edges, not only terminal-node metadata.
- Traverses node-plus-path states so shared nodes retain distinct nested routes while equivalent routes are deduplicated.
- Fixed qualified source-reference de-duplication and preserved legacy name-only source-column ordering.
- Kept terminal-node path fallback for older graph snapshots.
- Added tests for multi-edge paths, equivalent/distinct shared routes, legacy source de-duplication, fallback behavior, and output-level nested-path diffs.
- Documentation: [P7-494](P7-494.md).
- GitHub Actions run 47280259664 completed as failed without step summaries; log retrieval is unavailable. Source-level cause is unknown. Exact-HEAD gofmt, full tests, race, and vet remain unverified.


## P7-495 — Batched exact-source impact queries (2026-12-04)

- Added `TableLineageGraphIndex.OutputsDependingOnSources` to resolve multiple exact terminal source selectors in one traversal pass per output root.
- Added typed `TableLineageSourceImpact` results, preserving selector order and output-root order.
- Exact selectors remain qualified by source plan-node ID and column name; same-named fields from different inputs remain distinct.
- Duplicate selectors are removed; unmatched selectors return empty output lists; invalid selectors and nil indexes return errors.
- Routed the existing single-source query through the batch implementation without changing its signature.
- Added tests for duplicate names across inputs, shared outputs, duplicate/missing selectors, and invalid inputs.
- Documentation: [P7-495](P7-495.md).
- GitHub Actions run 47280651044 for the latest code checkpoint completed as failed; the job returned no step summaries and the log endpoint is unavailable. A retry was accepted by GitHub, but no passing result is confirmed. Exact-HEAD gofmt, full tests, race, and vet remain unverified locally.


## P7-496 — Reusable indexed impact-path queries (2026-12-04)

- Added bounded route-aware impact-path traversal to `TableLineageGraphIndex`.
- Kept `Table.TraceColumnImpactPaths` source-compatible and delegated it through a reusable index snapshot.
- Supports exact source identity, optional input-index path and accumulated nested-source-path filters, and distinct simple-route enumeration.
- Returns detached node/edge/path snapshots; repeated queries cannot mutate index internals.
- Added tests for shared-source multi-route traversal, route filters, negative indexes, path limits, invalid inputs, nil indexes, and result snapshot isolation.
- Documentation: [P7-496](P7-496.md).
- GitHub Actions run 47281171046 for the latest documentation HEAD completed as failed; the job-log endpoint returned BlobNotFound and no step summaries were available. A failed-job retry was accepted, but no passing result is confirmed. Exact-HEAD gofmt, full tests, race, and vet remain unverified locally.


## P7-497 — Iterative deep-graph impact traversal (2026-12-04)

- Replaced recursive indexed impact-path enumeration with an explicit DFS frame stack to avoid recursive call-stack growth.
- Preserved deterministic depth-first order, simple-route cycle protection, exact-source matching, accumulated nested paths, route filters, and MaxPaths behavior.
- Added a 12,000-node deep-chain regression and a reusable-index allocation benchmark.
- Existing multi-route and snapshot-isolation tests continue to cover route semantics.
- Documentation: [P7-497](P7-497.md).
- Exact-HEAD gofmt, full tests, race, vet, and benchmark execution remain unverified locally; hosted CI must be checked independently.


## P7-498 — Position-indexed BFS and reusable batch traversal buffers (2026-12-04)

- Added stable node positions to the immutable lineage index.
- Replaced indexed reachability and shortest-path string queues/maps with integer queues and position-indexed visitation/predecessor slices.
- Batch exact-source impact queries now reuse one queue across roots and use generation-stamped visitation rather than allocating a map per root.
- Added differential tests against reference graph traversal and allocation-reporting benchmarks for upstream, downstream, shortest path, and batch impact.
- Documentation: [P7-498](P7-498.md).
- Benchmarks have not been executed; exact-HEAD formatting, full tests, race, and vet remain unverified locally.


## P7-499 — Shared-root lineage impact propagation (2026-12-04)

- Cached a deterministic topological order in the immutable lineage graph index.
- Batched exact-source impact queries now propagate output-root membership once through shared DAGs using uint64 bitsets, rather than traversing the same shared edges independently for each root.
- Capped temporary membership storage at 64 MiB and retained a per-root BFS fallback for larger graphs.
- Added a 70-root regression crossing the bitset word boundary and a 512-root shared-subgraph benchmark.
- Documentation: [P7-499](P7-499.md).
- Benchmark execution and exact-HEAD formatting/full tests/race/vet remain unverified pending CI.


## P7-500 — Reverse output-to-source lineage queries (2026-12-04)

- Added an indexed API to retrieve exact terminal source descriptors for selected output roots.
- Results retain plan-node identity, operation, column name, and nested source paths; output and source ordering are deterministic.
- Duplicate output selectors and equivalent source identities are de-duplicated. BFS queue and generation-stamped visitation storage are reused across requested outputs.
- Added shared-subgraph, nested-path, selector-order, empty-output, detached-snapshot, and validation tests.
- Documentation: [P7-500](P7-500.md).
- Exact-HEAD gofmt, full tests, race, vet, and benchmark execution remain unverified locally.


## P7-501 — Randomized lineage query conformance and sparse-terminal indexing (2026-12-04)

- Added deterministic randomized DAG differential tests for forward batch impact and reverse output-to-source queries against independent BFS reference implementations.
- Cached terminal node positions in the immutable graph index and reused them in both query directions, reducing full-node scans for sparse-terminal graphs.
- Added a 512-root/96-terminal reverse-query allocation benchmark.
- Documentation: [P7-501](P7-501.md).
- Exact-HEAD gofmt, full tests, race, vet, and benchmark execution remain unverified locally.


## P7-502 — Path-consistent reverse lineage traversal (2026-12-04)

- Reverse output-to-source queries now accumulate edge-level nested source paths, matching DependencyMatrix fallback semantics.
- Distinct routes to shared terminals are retained; equivalent node/path states are de-duplicated with collision-free length-prefixed path identities.
- Results preserve graph node order and traversal order for multiple paths to one terminal; traversal continues through terminal nodes.
- Added cross-API regression tests, graph-order and path-key tests, and a path-aware shared-root benchmark.
- Documentation: [P7-502](P7-502.md).
- Exact-HEAD formatting, tests, race, vet, and benchmarks remain unverified locally; hosted CI diagnostics remain unavailable.

## P7-502 — Path-consistent reverse lineage traversal (2026-12-04)

- Corrected reverse output-to-source queries to accumulate nested source-path segments from graph edges, matching DependencyMatrix semantics.
- Distinct paths reaching the same shared terminal remain distinct source references; equivalent node/path states are de-duplicated.
- Added an unambiguous length-prefixed path identity key. Results preserve graph node order, with multiple routes to a terminal retained in traversal order.
- Added cross-API regression coverage, graph-order and path-key tests, and a path-aware shared-root benchmark.
- Documentation: [P7-502](P7-502.md).
- Exact-HEAD gofmt, full tests, race, vet, and benchmark execution remain unverified locally. Hosted Actions has missing job step/log data and remains unresolved.

## P7-503 — Bounded reverse lineage source expansion (2026-12-04)

- Added configurable limits for distinct (node, accumulated-source-path) traversal states and emitted terminal source descriptors.
- Added SourcesDependingOnOutputsWithOptions; retained SourcesDependingOnOutputs as a source-compatible wrapper with defaults of 250,000 states and 10,000 source paths per output.
- Limit checks occur before retaining a new state or emitting a new source descriptor. Existing nested-path accumulation, terminal fallback, graph-node order, and detached results are preserved.
- Added invalid-limit, nil-index, state-limit, path-limit, and ordering tests.
- Documentation: [P7-503](P7-503.md).
- Exact-HEAD formatting, unit tests, race, vet, and benchmarks remain unverified; inspect the workflow for the final commit before acceptance.

## P7-504 — Interned path-prefix storage (2026-12-04)

- Replaced reverse-query path-slice copying on every edge with query-local immutable path nodes and exact (parent path ID, segment) interning.
- Traversal states now carry integer path IDs; path slices are materialized only for terminal results.
- Added an independent MaxPathSegments budget (1,000,000 by default) to cap interned prefix storage even when a single edge carries a very long path.
- Preserved P7-503 resource limits, deterministic ordering, edge path semantics, fallback behavior, and detached results.
- Added regression coverage for empty path segments; existing route-distinction and DependencyMatrix parity tests remain applicable.
- Documentation: [P7-504](P7-504.md).
- Exact-HEAD gofmt, full tests, race, vet, benchmarks, and CI remain unverified.

## P7-505 — Reusable reverse-lineage query workspace (2026-12-04)

- Reused query-local queue, visited states, path arena/interner, terminal path maps, and source de-duplication map across output roots.
- Scratch memory remains invocation-local; result slices and path snapshots remain detached.
- Preserved per-output state, path, and interned-segment budgets.
- Added shared-prefix reuse and multi-output workspace-isolation tests.
- Documentation: [P7-505](P7-505.md).
- Prior Actions job failed and its log endpoint returned 404; exact-HEAD gofmt, tests, race, vet, and benchmarks remain unverified.

## P7-506 — Cancellable reverse-lineage queries (2026-12-04)

- Added context-aware reverse query APIs, including a variant with caller-selected resource budgets.
- Existing APIs remain source-compatible and use context.Background internally.
- Cancellation is checked before query work, between output roots, during BFS state processing, and while materializing terminal sources.
- Nil contexts are rejected; cancellation returns ctx.Err() without partial results.
- Added tests for pre-cancellation, nil context, cancellation during traversal, and normal completion.
- Documentation: [P7-506](P7-506.md).
- Hosted Actions continues to fail before runner allocation (runner ID 0, no steps); local gofmt/tests/race/vet/benchmarks remain unverified.

### P7-506 batch impact cancellation

- Extended context cancellation to batched exact-source impact queries with `OutputsDependingOnSourcesWithContext`.
- Existing `OutputsDependingOnSources` remains source-compatible.
- Added pre-cancel, nil-context, in-propagation cancellation, and success tests.

## P7-507 — Shared lineage graph BFS engine (2026-12-04)

- Added one deterministic integer-position BFS implementation for the immutable graph index.
- Centralized queue order, visited-state tracking, traversal direction, predecessor recording, and early-stop visitor support.
- Refactored indexed Upstream, Downstream, and FindPath to share the engine.
- Added regression coverage for diamond graphs, traversal direction/order, shortest-path tie-breaking, same-node paths, and unreachable paths.
- Documentation: [P7-507](P7-507.md).
- Hosted CI runner provisioning and local test execution remain unresolved; no passing test or benchmark claim is made.

## P7-508 — Context-aware and budgeted indexed traversal (2026-12-04)

- Added exported traversal options with maximum depth and state limits.
- Added context-aware Upstream, Downstream, and FindPath methods.
- Shared BFS now polls cancellation inside adjacency processing.
- Previous-node arrays are allocated only for shortest-path reconstruction.
- Budget exhaustion is explicit; no silent partial reachability results.
- Tests added for cancellation, nil context, both budgets, and successful bounded traversal.
- Documentation: [P7-508](P7-508.md).
- Local Go execution and hosted CI runner remain unavailable; tests are not claimed as passing.

## P7-509 — Batch lineage fallback migration (2026-12-04)

- Migrated the large-root-membership fallback in batch source-impact queries to the shared BFS engine.
- Preserved per-root terminal matching and ordering.
- Standardized traversal option validation, including missing-node and same-node boundaries.
- Added regression coverage for invalid negative limits.
- Reverse source traversal intentionally remains specialized because path-prefix identity is part of its visited-state key.
- Documentation: [P7-509](P7-509.md).
- Test execution remains pending a functioning Go runner.

## P7-510 — Payload-aware shared lineage traversal (2026-12-04)

- Added a generic BFS kernel with caller-defined comparable state identity.
- Migrated reverse output-to-source traversal to the shared kernel using (node position, interned path ID) as the identity.
- Preserved path interning, path budgets, terminal path ordering, and source materialization.
- Added tests for distinct payloads at the same node and maximum-state enforcement.
- Fixed the traversal error variable scope after static review.
- Reused the generic traversal queue and visited map across output roots to preserve the earlier query-local workspace optimization.
- Documentation: [P7-510](P7-510.md).
- Added a path-heavy reverse-lineage benchmark (32 roots, six chained diamonds) and a repeated-run workspace isolation test.
- Go 1.23.2 exists in the execution container, but the repository checkout could not be fetched because outbound DNS/network access to GitHub is unavailable. Full gofmt, go test, and benchmarks have therefore not been run; hosted Actions has also failed before runner allocation.
- Documentation: [P7-511](P7-511.md).

## P7-512 — BFS enqueue hot-path optimization (2026-12-04)

- Replaced per-state enqueue closures with a reusable typed enqueuer object.
- Removed queue/map local copy-back via defer; traversal mutates the query-local workspace directly.
- Preserved Context checks, state-key semantics, FIFO order, and MaxStates accounting.
- Updated reverse-query and walker tests to the new internal callback contract.
- Static source review completed; Go tests, formatting, and benchmarks remain unexecuted because hosted Actions fails before runner allocation.
- Documentation: [P7-512](P7-512.md).

## P7-513 — Clear retained payloads in reusable lineage BFS workspaces (2026-12-04)

- Fixed a duplicate `lineageTraversalState` type declaration found during exact-HEAD source inspection.
- Workspace reset now clears live queue entries before reusing the backing array, preventing generic payload references from being retained after a traversal.
- Added a regression test checking queue entry zeroing, empty visited state, and retained queue capacity.
- Documentation: [P7-513](P7-513.md).
- Source and test changes are committed; execution, gofmt, race, vet, and benchmark validation remain unverified because hosted Actions has not allocated a runner.

## P7-514 — Release queued lineage payloads on every traversal exit (2026-12-04)

- The shared generic BFS kernel now clears the queue and resets its length on every return path, including cancellation and callback errors.
- Queue backing capacity and visited-map allocation remain reusable across output roots; queued payloads and visited keys are cleared on every exit.
- Added a regression test that aborts traversal after enqueuing pointer payloads and verifies the entire backing array is zeroed.
- Documentation: [P7-514](P7-514.md).
- Source and test are committed; test execution, formatting, vet, race, and benchmarks remain unverified.

## P7-515 — Unify indexed lineage traversal on the shared BFS kernel (2026-12-04)

- Replaced the indexed graph's private BFS implementation with the generic traversal kernel.
- Forward and reverse traversal now share queue cleanup, visited-state management, cancellation, and maximum-state enforcement.
- Preserved discovery-time visitor callbacks, early stop, deterministic adjacency order, previous-node tracking, and depth limits.
- Added forward/reverse early-stop regression coverage; existing context and budget tests cover default unlimited budgets and bounded traversals.
- Documentation: [P7-515](P7-515.md).
- Code and tests are committed; hosted Actions remains unverified because jobs fail without retrievable logs.

## P7-516 — Randomized differential coverage for indexed lineage queries (2026-12-04)

- Added 24 reproducible random DAG cases with 24 nodes each.
- Compared indexed and reference upstream/downstream traversal results for every node.
- Compared indexed and reference shortest paths for every ordered node pair, including disconnected pairs and same-node paths.
- Documentation: [P7-516](P7-516.md).
- Test source is committed; test execution, gofmt, vet, race, and benchmark validation remain unverified because hosted Actions logs are unavailable.

## P7-517 — Randomized traversal-budget and cancellation conformance (2026-12-04)

- Added 12 reproducible random DAG cases with 20 nodes each.
- Compared state-budget and depth-budget boundary behavior against independently derived reachable-state counts and shortest depths.
- Added cancellation-during-expansion coverage to ensure the shared BFS observes context cancellation between adjacency entries.
- Documentation: [P7-517](P7-517.md).
- Test source is committed; hosted Actions does not expose retrievable logs, so execution, formatting, vet, race, and benchmarks remain unverified.

## P7-518 — Indexed lineage BFS shape benchmarks (2026-12-04)

- Added 4,096-node chain, sparse, and high-fan-out benchmarks for the shared indexed BFS kernel.
- Benchmarks report allocations and exclude graph/index construction from the timed region.
- Documentation: [P7-518](P7-518.md).
- Benchmark source is committed but has not been executed; no performance figures are claimed.

## P7-519 — Dense visited-state storage for indexed lineage BFS (2026-12-04)

- Added opt-in dense `[]bool` visited-state storage for indexed graph traversal, whose state identity is a node position.
- Kept map-backed state-key semantics for generic traversals with composite or payload-aware identities.
- Unified visited membership and state-budget accounting across both strategies.
- Added dense-versus-map differential coverage and a 4,096-node chain benchmark comparing the two strategies.
- Documentation: [P7-519](P7-519.md).
- Tests and benchmarks are committed but have not been executed; hosted Actions logs remain unavailable.

## P7-520 — Adaptive visited storage for local and broad lineage traversals (2026-12-04)

- Added a deterministic graph-size/state-budget selector: small graphs and tight-budget local traversals use map-backed visited state; broad traversals of large graphs use dense positions.
- Added selector boundary tests and concurrent BFS coverage mixing local and full-graph traversals on the same index.
- Added 4,096-node benchmarks for a 32-node local traversal and a full-graph traversal.
- The one-eighth coverage threshold is an initial heuristic, not a measured optimum.
- Documentation: [P7-520](P7-520.md).
- Tests, race checks, and benchmarks have not been executed; hosted Actions logs remain unavailable.

## P7-521 — Pooled lineage workspaces and generation-stamped visited state (2026-12-04)

- Replaced dense boolean marks with generation-stamped `[]uint32`; resets invalidate marks in O(1), with a full clear only on uint32 wraparound.
- Added a concurrency-safe `sync.Pool` for indexed BFS workspaces, with exclusive checkout/return per traversal.
- Added retention limits based on queue capacity, dense-array capacity, and peak visited-state count.
- Added generation reuse, stale-mark, wraparound, and concurrent traversal regression tests.
- Documentation: [P7-521](P7-521.md).
- Tests, race checks, vet, formatting, and benchmarks have not been executed; hosted Actions logs remain unavailable.

## P7-522 — Batched lineage traversal (2026-12-04)

- Added context-aware and convenience batch APIs for upstream/downstream traversal from multiple starting node IDs.
- Batch results are the graph-order union of independent per-root traversals; duplicate and unknown start IDs are ignored, and all valid start nodes are excluded from results.
- Reused one exclusively owned BFS workspace sequentially across all roots in a batch.
- Added tests for union semantics, shared descendants, duplicate/missing starts, per-root budgets, and cancellation.
- Added a 4,096-node / 32-start allocation benchmark.
- Documentation: [P7-522](P7-522.md).
- Tests, race checks, vet, formatting, and benchmarks have not been executed; hosted Actions logs remain unavailable.

## P7-523 — Simultaneous multi-source lineage BFS (2026-12-04)

- Added simultaneous upstream/downstream BFS seeded by multiple roots in one queue; every graph node is discovered and expanded at most once.
- Added nearest-root source attribution and shortest depth metadata in `LineageMultiSourceResult`.
- Defined global MaxStates semantics (including seeds), nearest-seed MaxDepth semantics, deterministic tie-breaking, graph-order results, and exclusion of all valid starts.
- Added deterministic behavior tests and 12-seed randomized DAG differential tests against P7-522 independent batch unions.
- Added a 4,096-node / 32-seed allocation benchmark.
- Documentation: [P7-523](P7-523.md).
- Tests, race checks, vet, formatting, and benchmarks have not been executed; hosted Actions logs are unavailable.


## P7-524 — Multi-source lineage path witnesses (2026-12-04)

- Extended simultaneous multi-source BFS results with detached predecessor attribution for the selected shortest path.
- Added `PathTo` and cancellable/bounded `PathToWithContext`; reconstruction rejects cycles, missing predecessors, and inconsistent source/depth chains.
- Added deterministic diamond-path coverage, repeated-query stability, bounded/cancelled reconstruction, corruption checks, and randomized DAG witness-edge validation in both traversal directions.
- Implementation and tests are committed. Current-head hosted Actions runs are reporting failure, but the GitHub job endpoint returns no step details or logs; the failure cause is therefore not established. Do not treat P7-524 as validated until a usable exact-HEAD CI run completes.
- Next: isolate the Actions failure, then add dedicated benchmarks for predecessor bookkeeping and selective path reconstruction.


## P7-525 — Bounded batch path reconstruction and differential validation (2026-12-04)

- Added `LineageMultiSourceResult.PathToManyWithContext` with duplicate suppression, omission of unreached targets, cancellation, and an aggregate materialized-node budget. Errors return no partial result.
- Added tests for exact paths, duplicate/unknown target handling, independent result slices, aggregate-budget atomicity, and cancellation.
- Extended randomized DAG coverage to compare source attribution and shortest depths against independent single-source BFS references in both traversal directions.
- Added a batch path reconstruction allocation benchmark.
- GitHub Actions continues to report failed runs, but job logs are unavailable (missing log blob) and job step metadata is empty. The failure cause is unknown; no passing test or static-analysis claim is made.
- Next priority is to restore actionable CI diagnostics and validate the exact current `main` head before expanding the API further.


## P7-526 — Concurrent batch path readers and comparative benchmarks (2026-12-04)

- Added a 24-goroutine concurrent read regression test for batch path reconstruction, including mutation of caller-owned output slices to verify result isolation.
- Added paired `batch` and `repeated_single` benchmarks for the same 64-target workload.
- Corrected the benchmark's aggregate output budget to 65,536 nodes so it measures successful reconstruction rather than intentionally exhausting its budget.
- Concurrent read-only access is supported; concurrent mutation of exported result maps/slices remains unsupported.
- CI is still unverified: latest observed run 5052 failed within approximately three seconds, with no step metadata or retrievable logs. The precise failure cause remains unknown.


## P7-527 — Interpreted function parameter and return type enforcement (2026-12-04)

- Added lazy parameter type enforcement for interpreted M closures. Validation runs only when a parameter is demanded, preserving unused-argument laziness.
- Optional typed parameters accept the omitted null value through nullable invocation validation.
- Added return type validation after successful interpreted function body evaluation.
- Reused `valueMatchesType` for primitive and structured runtime type validation; cancellation and resource errors propagate.
- Added closure-level and parser-to-runtime tests covering valid/invalid parameters, unused invalid arguments, optional null, and return mismatches.
- Exact-HEAD CI remains blocked: Actions runs fail in approximately three seconds without step metadata or retrievable logs. No local test pass is claimed.


## P7-528 — Runtime function signature conformance (2026-12-04)

- Interpreted closures expose normalized function signatures with declared parameter/return types and optional metadata.
- Native functions expose known parameter names and optionality; type annotations remain unknown until declarative native type metadata is added.
- Runtime function type checks now delegate to `semantic.IsAssignable`, applying parameter contravariance, return covariance, and optional-parameter safety.
- Added conformance tests for interpreted closures and native callable shape reflection.
- CI remains unverified: Actions jobs still fail without step metadata or retrievable logs; no local test pass is claimed.


## P7-529 — Declarative native function type metadata (2026-12-04)

- Added `NativeParameter.Type` and `NativeFunction.ReturnType` semantic descriptors.
- Eager and lazy native invocation now enforce declared parameter types; lazy validation remains demand-driven.
- Native return values are checked against declared return types with a dedicated error sentinel.
- Native registry registration and lookup deep-copy parameter/return semantic metadata.
- Added tests for eager argument validation, return validation, and descriptor isolation.
- CI remains blocked without step metadata or logs; no test pass is claimed.

- Additional lazy-native regression coverage confirms declarative type validation is demand-driven: unused invalid arguments remain unforced, while demanded invalid arguments fail with `ErrNativeArgumentType`.


## P7-530 — Named function parameter compatibility and higher-order calls (2026-12-04)

- Function type assignability now requires exact parameter identifier compatibility. Named and unnamed parameters are not interchangeable because M calls can bind by name.
- Added semantic and runtime tests for matching/mismatching names and missing names.
- Added parser-to-runtime higher-order function argument tests and `Type.FunctionReturn` reflection coverage.
- CI has not supplied actionable diagnostics; no local test pass is claimed.
- Expanded function reflection tests to inspect parameter names, declared types, optional flags, and return types using the standard library reflection functions.


## P7-531 — Declarative signatures for core standard-library functions (2026-12-04)

- Added parameter and return type metadata to `Number.Abs`, `Text.Length`, `List.Count`, `List.Transform`, and `List.Select`.
- Added a shared descriptor helper that preserves existing native implementations and validators while exposing metadata through `NativeFunction.FunctionType()` and enforcing declared argument/return kinds.
- Higher-order list callbacks are declared as `function` kind only; list results are declared by kind only to preserve lazy collection behavior and avoid speculative callback contracts.
- Added metadata reflection and wrong-argument-kind tests. Local project tests could not be run because the repository checkout is not mounted in the local Go environment; recent Actions failures still have no accessible step logs.


## P7-532 — Expanded standard-library signature coverage (2026-12-04)

- Added declarative parameter and return metadata to additional Number, Logical, Text, List, and Record functions.
- Added typed callback contracts for `List.Accumulate`, `List.TransformMany`, and `List.Generate`; preserved the optional selector metadata for `List.Generate`.
- Added Record conversion and reflection coverage, using `any` for union-like or data-dependent parameters rather than narrowing valid inputs.
- Expanded tests for signature reflection, optional callback metadata, and invalid argument kinds. CI diagnosis remains blocked by failed Actions jobs with missing step metadata and unavailable logs; no test pass is claimed.


## P7-533 — Table, Error, and numeric intrinsic signatures (2026-12-04)

- Added a centralized native signature pass covering 74 functions across Table, Error, and Number integer operations; all entries were checked against their registered parameter counts with no mismatches.
- Kept overloaded, optional, and nullable/default-compatible inputs broad (`any`) where narrower primitive metadata would reject valid implementation paths. Existing registration Optional flags remain authoritative.
- Expanded signature reflection and invalid-kind tests, including optional parameter metadata for Table functions.
- Repaired malformed typed registrations in the preceding standard-library batch, including the `List.TransformMany` wrapper composition.
- No local Go test pass is claimed. Latest Actions runs still fail without accessible step details/logs; source-level signature-count checks are not a substitute for executing the Go test suite.

- Added a runtime-level consistency test that walks installed standard-library modules and checks complete typed descriptors, reflected parameter names/Optional flags, and return metadata.


## P7-534 — Text, Record, and conversion intrinsic signatures (2026-12-04)

- Added declarative outer-kind signatures for 30 Number, Text, and Record native functions, extending metadata coverage beyond the Table/Error slice.
- Kept union-shaped and nullable optional parameters as `any` so signature validation does not narrow accepted M values or alter omission/null behavior.
- Expanded the explicit signature matrix and raised the runtime-wide typed-descriptor minimum to 95; the reflection test checks names, arity, optional flags, and return metadata.
- Exact-HEAD validation remains failing: push workflow runs #5124 and #5125 failed on the code/test commits in this batch. The job-log endpoint returned no downloadable log blob, so the failure cause is unknown; no passing test result is claimed.
- Follow-up: restore actionable CI logs, run `go test ./...` on the exact HEAD, then continue signature and nullable-contract audits.


## P7-535 — Optional-parameter contract tests (2026-12-04)

- Added a dedicated signature metadata matrix for 11 Number/Text functions, verifying each parameter's Optional flag independently from its declared type.
- Added expression-level regression cases for omitted optional arguments across numeric conversion, text combination, slicing, padding, delimiter extraction, and text conversion.
- CI remains unresolved: recent workflow jobs fail and their downloadable log blobs are unavailable. No successful exact-HEAD test run is claimed.


## P7-536 — List/Record/Table optional-parameter metadata audit (2026-12-04)

- Expanded the explicit optional-parameter metadata matrix from 11 to 46 standard-library functions.
- Added coverage for Splitter and Combiner factory functions and 29 Table operations, including constructors, transformations, grouping, joins, projections and row selection.
- The matrix checks every parameter position, not only the number of optional arguments, so regressions that move an optional marker to the wrong parameter are detected.
- Runtime invocation coverage remains intentionally separate; optional metadata alone does not prove omitted-argument semantics. Exact-HEAD CI is still failing without accessible job logs, so no passing test result is claimed.


## P7-537 — Callable signature validation in shared argument binders (2026-12-04)

- Added one shared signature-validation pass used by eager-value and lazy-thunk argument binders.
- Empty parameter names and duplicate parameter names are rejected before binding, preventing ambiguous named-argument resolution and keeping eager and lazy invocation behavior aligned.
- Kept optional parameters in the middle of a signature valid; callers can omit them while supplying later required parameters by name.
- Added regression tests for duplicate/empty signatures across both binders and for null-valued versus omitted optional slots at the binding boundary.
- The tests have been committed, but exact-HEAD CI has not yet provided readable logs; no passing test result is claimed.


## P7-538 — Optional argument omission provenance (2026-12-04)

- Added a presence bitmap for eager call binding and propagated it into native argument validation.
- Lazy call binding now preserves omitted slots as nil markers; closure/native lazy invocation materializes null only after recognizing omission.
- Explicitly supplied null values are validated rather than being implicitly exempted because the parameter is optional.
- Optional closure parameter annotations no longer become nullable solely because the parameter is optional.
- Added regression tests for typed closures, native validators, and lazy thunk binding. Exact-HEAD CI validation remains pending.


## P7-539 — Lazy native optional argument conformance (2026-12-04)

- Added an end-to-end evaluator regression for a lazy native function with an optional parameter before a required named parameter.
- Verified that omission is exposed to the lazy implementation as M null without invoking the parameter validator.
- Verified that explicitly supplied null remains a supplied thunk and fails a non-nullable native validator when forced.
- Confirmed this distinction is preserved through named-argument reordering and lazy thunk forcing.
- Exact-HEAD CI is the acceptance gate; no passing result is claimed until a successful workflow is observed.


## P7-540 — Lazy native demand evaluation and memoization (2026-12-04)

- Added an end-to-end evaluator test proving an unused native argument containing a division-by-zero expression is not evaluated.
- Added a direct lazy invocation test proving a forced argument thunk and its parameter validator execute once even when the lazy implementation forces the checked thunk repeatedly.
- These tests lock in demand-driven validation: validators run on first force, not at call binding, and their result is memoized with the argument.
- Exact-HEAD CI remains the acceptance gate; tests have not been reported as passing without workflow evidence.


## P7-541 — Lazy native argument error memoization (2026-12-04)

- Added regressions proving a source-thunk error is propagated unchanged through lazy native invocation and repeated forcing does not re-run the source.
- Added regressions proving a native parameter validation error is memoized by the checked argument thunk; repeated forcing does not re-run the source or validator.
- Confirmed validators are skipped when source evaluation itself fails.
- The tests exercise the existing thunk error-cache contract without changing its transient cancellation/resource-budget retry behavior.
- Exact-HEAD CI remains the acceptance gate; no passing result is claimed without workflow evidence.


## P7-542 — Native return-type parity across invocation modes (2026-12-04)

- Added a table-driven regression matrix for eager, contextual, and lazy NativeFunction invocation.
- Each invocation mode is required to reject a text result when the declared return type is number, using ErrNativeReturnType.
- Added a lazy invocation regression confirming that an M Error value is propagated as an M error before ordinary return-type validation.
- This locks in the shared post-invocation contract without duplicating or changing the existing implementation.
- Exact-HEAD CI remains the acceptance gate; no passing result is claimed without workflow evidence.


## P7-543 — Closure and Native named-argument binding parity (2026-12-04)

- Added a cross-callable regression matrix that evaluates equivalent M closure and registered NativeFunction calls.
- Reordered named arguments must bind to the same parameter positions and produce the same result.
- Duplicate named arguments must be rejected by both callable kinds.
- The test exercises the shared evaluator binding path rather than only testing the lower-level binder in isolation.
- Runtime behavior is unchanged; this change adds integration-level conformance coverage.


## P7-544 — Shared eager and lazy argument placement (2026-12-04)

- Replaced duplicated eager-value and lazy-thunk argument-positioning logic with one shared `bindArgumentPositions` implementation.
- The shared binder now owns callable signature validation, positional/named ordering, duplicate detection, unknown-name rejection, positional-after-named rejection, and missing-required-parameter validation.
- Eager binding still materializes omitted optional arguments as null and retains the supplied bitmap; lazy binding preserves nil as the omission marker and does not collapse explicit-null thunks.
- Added a regression test that checks the common position map and verifies eager/lazy bindings agree for a positional argument followed by a named argument with an omitted optional middle parameter.
- Exact-HEAD CI remains unverified; the preceding run failed before returning job steps or retrievable logs. No test pass is claimed.


## P7-545 — Callable binder validation parity (2026-12-04)

- Fixed a remaining eager/lazy discrepancy: lazy thunk payload validation previously ran before shared AST call-shape validation.
- Lazy binding now validates the callable signature and argument structure first, then validates thunk payloads, matching eager binder error precedence.
- Added a regression test proving both paths return the same malformed-invocation error for a nil AST argument.
- Exact-HEAD CI result is pending; previous failed-run logs could not be retrieved, so no test pass is claimed.


## P7-546 — Shared native invocation result contract (2026-12-04)

- Extracted `validateNativeResult` and routed eager and lazy native-function invocation through the same result-validation path.
- Centralized invalid-value rejection, M error propagation, and declared return-type enforcement, preserving the established precedence.
- Added a regression test that checks invalid return values are rejected consistently by eager and lazy native implementations.
- Exact-HEAD CI is pending. No local test execution was available through the repository integration, so no test pass is claimed.


## P7-547 — Unambiguous native invocation mode (2026-12-04)

- Native function descriptors must now configure exactly one of `Implementation`, `Contextual`, or `Lazy`; ambiguous combinations are rejected during signature validation.
- This prevents silent dispatch precedence from masking a mistakenly configured implementation.
- Added tests for zero modes, every pair of conflicting modes, and all three modes together, checking both direct signature validation and registry registration.
- The preceding P7-546 workflow failed before runner allocation and reported no test steps; it provides no actionable test output and is not treated as a code-test failure or a passing result. P7-547 CI remains to be checked.


## P7-548 — Shared callable signature projection (2026-12-04)

- Added canonical projections from Closure AST parameters and NativeFunction descriptors into the shared `callParameter` representation.
- Routed closure construction and eager/lazy binding, plus native eager/lazy binding, through those projections.
- Unified required-parameter counting and native duplicate/empty-name validation with the common callable signature contract.
- Added tests for Closure/NativeFunction metadata parity, required-arity parity, equivalent named eager binding, and malformed/duplicate closure declarations.
- Exact-HEAD CI is pending; no local Go test execution was available through the repository integration, so no test pass is claimed.


## P7-549 — Shared lazy argument validation (2026-12-04)

- Added `validatedArgumentThunk` to centralize lazy source forcing, host validation, semantic type validation, and memoized error propagation for Closure and Lazy NativeFunction parameters.
- Added `omittedOptionalArgumentThunk` so omitted optional parameters share the same null-thunk semantics.
- Preserved callable-specific errors: `ErrFunctionTypeMismatch` for Closure annotations and `ErrNativeArgumentType` for native validators/type declarations.
- Added tests for demand-driven validation, memoization, source-error preservation, and omitted optional null values.
- Exact-HEAD CI is pending; local Go test execution is unavailable through the repository integration. The previous workflow failed before runner allocation and did not execute tests.


## P7-550 — Shared callable argument frames (2026-12-04)

- Added the internal `callableArgumentFrame` and `prepareCallableArgumentFrame` to normalize arity, parameter thunks, and supplied/omitted provenance.
- Closure and Lazy NativeFunction invocation now share argument-frame construction while preserving callable-specific type validation and errors.
- Omitted optional arguments receive the shared lazy null thunk; supplied expressions remain unevaluated during frame construction.
- Added regression tests for supplied arguments, omitted optional arguments (short arity and nil slot), missing required arguments, and excess arguments.
- Exact-HEAD workflow run 47303158701 failed on both attempts before runner allocation (`runner_id=0`, empty step list); no Go tests or static checks ran, so the result is inconclusive.


## P7-551 — Invocation preflight and cancellation-safe completion (2026-12-04)

- Centralized invocation argument-thunk construction in `Evaluator.invocationArgumentThunks`; Closure and Lazy NativeFunction paths now share it.
- Eager NativeFunction calls now validate call shape before forcing argument expressions, while preserving source-order evaluation and named-parameter mapping.
- Generic Callable named-argument rejection now precedes argument evaluation.
- Added a shared host-context guard and applied it before/after native execution and before/after Closure body execution, preventing successful results from escaping canceled calls.
- Added tests for eager arity preflight, named eager source evaluation order, and cancellation during eager/lazy native and Closure execution.
- Exact-HEAD workflow run 47303765945 failed on both attempts before runner allocation (`runner_id=0`, empty step list); no Go tests or static checks ran, so the result is inconclusive.


## P7-552 — Function signature variance and higher-order compatibility (2026-12-04)

- Added a semantic function-assignability matrix covering contravariant parameter domains, covariant results, optional parameter substitutability, named-parameter identity, and incompatible input domains.
- Added end-to-end evaluator coverage proving native functions participate in typed higher-order calls: broad `any` input satisfies a `number` contract; narrow `text` input is rejected.
- No public API or execution semantics changed; this phase locks down the existing structural contract across interpreted and native callables.
- CI outcome is recorded against the exact final HEAD; runner-allocation failures are inconclusive and are not treated as test passes.


## P7-553 — Closure AST ownership and recursive functions (2026-12-04)

- Added deep-copy helpers for function ASTs, expressions, and type expressions.
- Closures now own a deep snapshot of their function expression and return a detached copy from the inspection accessor; parser AST mutation can no longer rewrite an already-created closure's body or signature.
- Preserved shared lexical binding slots and added end-to-end tests for recursive factorial, mutually recursive even/odd functions, and returned closures capturing outer parameters.
- Added AST clone isolation tests, including nil table-row cloning.
- Exact-HEAD workflow run 47304712007 failed on both attempts before runner allocation (`runner_id=0`, empty step list); no formatting, Go tests, fuzzing, vet, or race checks ran, so the result is inconclusive.


## P7-554 — Fail-closed AST cloning (2026-12-04)

- Changed `ast.CloneExpr` and `ast.CloneTypeExpr` to panic with a type-specific invariant message for unrecognized AST nodes rather than returning the original mutable pointer.
- Preserved nil handling and nil `TableType.Row` cloning; added package-internal unknown expression/type regressions.
- This closes a forward-compatibility hole in P7-553 closure snapshots: every future AST node must be explicitly covered by clone logic.
- Exact-HEAD CI remains pending. No local Go test, formatting, fuzz, vet, or race result is claimed.


## P7-555 — Complete program and section AST snapshots (2026-12-04)

- Added `ast.CloneProgram`, `ast.CloneSection`, and `ast.CloneSectionMember` to deep-copy complete document trees, including ordinary expressions, section/member names, attributes, nested values, and function bodies.
- Nil program, section/member entries, and optional attributes remain nil; source spans and declaration flags are preserved by value-copying node bases/structs.
- Added mutation-isolation tests that mutate nested expression, section attribute, member attribute, identifier, and function-body nodes after cloning.
- This extends P7-553 closure AST ownership into a reusable document snapshot boundary. It does not clone runtime environments or promise thread safety for mutable runtime values.
- Exact-HEAD Go execution and CI remain pending; no test pass is claimed.


## P7-556 — Runtime-owned AST snapshots (2026-12-04)

- `EvaluateProgram` snapshots the full Program before creating lazy runtime values; `EvaluateSection` snapshots direct section declarations.
- This closes a deferred-evaluation ownership bug: changing parser-owned AST after evaluation returned can no longer rewrite retained section member expressions.
- Added regressions for both public section entry points and expression documents, mutating literals before forcing exported lazy fields or list items.
- Program evaluation uses an internal already-snapshotted section path to avoid redundant per-section copies.
- Runtime snapshots do not clone Environment values or host resources; concurrent mutation during snapshot creation remains unsupported.
- The initial GitHub Actions run and its retry both reported failure, but the job log endpoint returned no step details; root cause is unknown. A further expression-document regression was committed afterward and awaits CI. No pass is claimed.


## P7-557 — Typed-nil-safe AST cloning and fuzzing (2026-12-04)

- `CloneExpr` and `CloneTypeExpr` now detect interfaces containing typed nil pointers before entering concrete type-switch branches; typed nil values are preserved without dereference.
- Added regression tests for typed nil expression/type nodes.
- Added parser-driven `FuzzCloneParsedProgram` to exercise clone coverage over parser-produced AST shapes, including partial programs with diagnostics.
- Fuzzing and unit tests have not been executed locally. The preceding P7-556 CI run failed without usable step logs; fresh CI evidence is pending.


## P7-558 — Runtime typed-nil expression boundary (2026-12-04)

- Evaluator now rejects nil and typed-nil Expr interfaces as unsupported expressions instead of dereferencing a nil concrete pointer.
- Nil Evaluator receivers return an explicit error.
- Added regression tests for both API-boundary cases.
- Tests have not been run locally; fresh CI evidence is pending.


## P7-559 — AST clone coverage and slice-shape audit (2026-12-04)

- Audited every concrete Expr and TypeExpr declaration against the clone type switches; all currently declared node types have explicit branches.
- Added executable clone coverage matrices for both node families.
- Fixed nil-slice cloning so nil stays nil and non-nil empty stays non-nil empty across function, let, invocation, projection, list, record, type, program, and section nodes.
- Added regression coverage for program/section slice shape.
- Local tests remain unexecuted; CI result is pending.


## P7-560 — Reusable expression snapshot plans (2026-12-04)

- Added `Evaluator.CompileExpression` and immutable `ExecutionPlan` wrappers.
- A plan owns a deep-cloned AST snapshot and can be evaluated repeatedly against different environments and evaluation contexts.
- Added regression tests for AST mutation isolation, environment reuse, lazy let/list behavior, nil inputs, and nil receivers.
- Scope is intentionally a prepared AST snapshot, not bytecode or a compiled dispatch graph. Local tests remain unexecuted; CI is pending.

- Follow-up coverage now includes concurrent reuse with independent environments and a benchmark contrasting compile-once with repeated plan creation. Benchmark numbers are not available because Go execution has not been run here.


## P7-561 — First compiled expression nodes (2026-12-04)

- ExecutionPlan now lowers Literal, Identifier, Parenthesized, If, Unary, and Binary expressions into immutable evaluator closures.
- Binary compilation preserves short-circuit behavior for `and`, `or`, and `??`; structural equality and relational operators reuse existing runtime helpers.
- Other AST forms retain the interpreter fallback, notably let/function/lazy collection/section behavior.
- Added interpreter-versus-plan differential tests and fallback regressions. Local Go tests remain unexecuted; exact-HEAD CI is pending.


## P7-562 — Compiled lazy let scopes (2026-12-04)

- Execution plans now compile LetExpr binding expressions and the let body once.
- Each evaluation creates a fresh child scope, reserves all binding names first, then installs memoizing thunks. Forward references, mutual visibility, laziness, and cyclic-thunk detection reuse the established Environment/Thunk implementation.
- Added tests for forward references, unused bindings, cyclic bindings, and interpreter/plan parity. Function expressions and invocation remain interpreter-backed.
- Local Go tests were not executed; exact-HEAD CI remains the validation gate.


## P7-563 — Compiled function bodies and closures (2026-12-04)

- FunctionExpr now creates a closure with a precompiled body node.
- Closure invocation continues to use the existing argument-frame validation, delayed argument thunks, optional-parameter handling, parameter and return type checks, and cancellation checks.
- Recursive functions work through the existing let-scope thunk and closure-capture model. InvokeExpr itself remains interpreter-backed so argument source order and named-argument binding retain one implementation.
- Added regression tests for compiled calls, lazy unused arguments, recursive factorial, and interpreter parity. CI has not yet supplied an executable runner; no passing test claim is made.


## P7-564 — Compiled Each, Error, and Try expressions (2026-12-04)

- ExecutionPlan lowers EachExpr into a closure with a compiled body, retaining the shared closure invocation and lexical environment model.
- ErrorExpr compiles its reason expression and preserves the structured MError record boundary.
- TryExpr compiles the attempted expression, optional otherwise expression, and catch closure. Catch handlers receive the same error record and use the shared closure argument-frame implementation.
- Added differential tests for try success/failure, otherwise, catch, lazy fallback, each closure capture, and catch error-record inspection.
- InvokeExpr remains interpreter-backed to avoid duplicating source-order and named/optional argument binding. Other lazy collection and section forms remain fallback nodes.
- Exact-HEAD CI is not available for this commit; no test pass is claimed.


## P7-565 — Compiled invocation and shared callable dispatch (2026-12-04)

- Refactored invocation dispatch into `evaluateInvocationWithFunction`, shared by interpreted and compiled call sites.
- ExecutionPlan now compiles InvokeExpr's function and argument expressions. Argument expressions become source-ordered lazy thunks; closure binding still uses `bindClosureArgumentThunks` and `Closure.InvokeWithThunks`.
- This preserves named and optional argument binding, unused argument laziness, parameter/return type checks, recursion, and native callable dispatch without duplicating binder logic.
- Added differential tests for positional calls, reordered named arguments, lazy unused named arguments, optional typed parameters, recursion, and invalid call shapes.
- The P7-564 test commit's GitHub Actions run failed; job logs could not be retrieved through the available endpoint. P7-565 exact-HEAD CI is pending; no passing test claim is made.


## P7-566 — Compiled field and item access (2026-12-04)

- Added compiled FieldAccessExpr and ItemAccessExpr paths. Field selection supports explicit and implicit targets and retains optional-null/missing-field behavior.
- Item selection compiles target and index, preserves evaluation order, validates integer indices, delegates to Value.ListItem, and preserves optional out-of-range behavior.
- Added differential tests for record/list selection, nested field access, and lazy unselected list elements.
- List/record construction remains on the interpreter fallback; compiled selectors reuse existing lazy container APIs.
- Exact test commit has no visible push-triggered workflow run yet. No test/race/vet/benchmark pass is claimed.


## P7-567 — Compiled projections, section access, and type values (2026-12-04)

- Compiled ProjectionExpr for explicit/implicit targets, reusing a shared evaluateProjectionTarget helper with interpreter execution to preserve lazy field thunks, optional behavior, and validation.
- Compiled SectionAccessExpr through context-aware Value.FieldWithContext lookup.
- Compiled TypeValueExpr through semantic.TypeFromAST.
- Added tests for projection laziness, optional missing fields, section access, and type-value construction.
- Exact-HEAD CI result has not been observed; tests/race/vet/benchmarks are not claimed as passing.


## P7-568 — Compiled lazy list and record constructors (2026-12-04)

- Added compiled ListExpr, ListRangeExpr, and RecordExpr paths. Constructors create lazy list/record values backed by compiled-expression thunks.
- Single-range list syntax routes to the compiled range expression path.
- Shared evaluateListRangeBounds between interpreter and compiler, preserving integer/range validation and range size checks.
- Interpreter list literals now pass the active EvaluationContext into single-range evaluation rather than allocating a fresh context.
- Added differential tests for lists, records, nested records, ranges, laziness, and duplicate fields.
- Exact-HEAD CI execution has not been confirmed; tests/race/vet/benchmarks are not claimed as passing.


## P7-569 — M metadata expressions (2026-12-04)

- Runtime Value now carries an optional metadata record and exposes Metadata()/WithMetadata().
- MetadataExpr is implemented in interpreter and compiled execution; the metadata operand must evaluate to a record.
- Evaluation order is left/value first, metadata second; both paths share Value.WithMetadata validation and preserve the original value payload.
- Added tests for metadata attachment, invalid metadata types, metadata evaluation errors, and compiled/interpreted parity.
- Standard-library metadata accessors/replacement, serialization, merge rules, and transform propagation remain unimplemented.
- Exact-HEAD CI test execution remains unverified.


## P7-570 — Standard-library metadata functions (2026-12-04)

- Implemented Value.Metadata(value) and Value.ReplaceMetadata(value, metadata).
- Metadata returns an empty record when the value has no metadata; ReplaceMetadata replaces rather than merges the existing record.
- Both APIs use the shared record validation path. Standard-library signatures added and StandardLibraryVersion incremented to 75.
- Added tests for metadata access, empty metadata, replacement, and invalid metadata types.
- Metadata propagation through all transforms and serialization remains unverified/incomplete.
- Exact-HEAD CI test execution has not been confirmed.


## P7-571 — annotation coexistence (2026-12-04)

- Confirmed metadata records and declared-type annotations coexist without overwriting each other when Value.ReplaceMetadata and Value.ReplaceType are applied in either order.
- Added interpreter and execution-plan regression tests; underlying value kind and payload are asserted unchanged.
- No public standard-library surface change; StandardLibraryVersion remains 75.
- This does not imply metadata is preserved by all value-transforming functions or host serialization paths.
- Exact-HEAD Go test success remains unverified due to Actions runner jobs with zero executed steps.


## P7-572 — metadata propagation baseline (2026-12-04)

- Added Value.As annotation-preservation coverage: metadata, declared type, and underlying scalar value all survive the identity-preserving conformance operation.
- Documented confirmed behavior and open semantic questions for list, record, table transformations and host serialization.
- No runtime code behavior changed; StandardLibraryVersion remains 75.
- CI runner execution remains unverified (runner_id 0, no steps).


## P7-573 — metadata removal and construction boundaries (2026-12-04)

- Implemented Value.RemoveMetadata(value) and Value.WithoutMetadata(); removal clears only the metadata record and leaves the declared-type annotation and payload intact.
- StandardLibraryVersion increased from 75 to 76 for the new public intrinsic.
- Added regression coverage for List.Buffer and Record.ToList producing new values with empty metadata.
- M semantics grounded in Microsoft's metadata and operators documentation.
- Test execution remains unverified until a functioning CI runner executes the job.

## P7-574 — table metadata construction boundaries (2026-12-04)

- Added regression coverage proving Table.Buffer, Table.ToRecords, and Table.ToRows do not inherit metadata from their source table value.
- This extends the P7-573 construction-boundary subset; it does not claim universal metadata behavior for every table operator, nested row value, or host serialization path.
- No public standard-library function was added; StandardLibraryVersion remains 76.
- Exact-HEAD test execution remains unverified until a GitHub Actions runner executes the Go test steps.

## P7-575 — nested metadata scope (2026-12-04)

- Added regression tests showing outer record metadata is not inherited by a plain field.
- Verified that removing or replacing outer metadata leaves metadata attached to a nested field value intact.
- This establishes record-field value isolation only; list indexing, table row extraction, transformations, serialization, and compiled-path parity remain open.
- No runtime implementation or public standard-library surface changed; StandardLibraryVersion remains 76.
- Exact-HEAD test execution remains unverified pending a functioning Actions runner.

## P7-576 — list indexing metadata scope (2026-12-04)

- Added regression cases showing that list-level metadata does not flow into an indexed item.
- Verified that removing or replacing list-level metadata does not remove or overwrite metadata explicitly attached to the item.
- The evidence is limited to list indexing; list transforms, lazy generators, table row/column access, serialization, and compiled-path parity remain open.
- No runtime implementation or public standard-library surface changed; StandardLibraryVersion remains 76.
- Exact-HEAD test execution remains unverified pending a functioning Actions runner.

## P7-577 — metadata through list transforms (2026-12-04)

- Added regression coverage for List.Reverse, identity List.Transform, and List.Combine.
- Existing element metadata is retained when these operations return/flatten the element; source-list metadata is not propagated to emitted elements.
- Evidence is limited to the tested expressions. Other list functions, nested lazy/error paths, table operations, and host serialization remain separate conformance targets.
- No runtime implementation or public standard-library surface changed; StandardLibraryVersion remains 76.
- Exact-HEAD test execution remains unverified pending a functioning Actions runner.

## P7-578 — metadata scope across table extraction (2026-12-04)

- Added tests for Table.ToRecords, Table.ToRows, Table.Column, and Table.SelectColumns.
- Tests assert that metadata attached to a cell remains attached through extraction/projection, while metadata attached to the table container is not copied onto extracted cells.
- Evidence is limited to eager Table.FromRows and the tested operations; lazy materialization, row-level metadata, Table.Buffer, transforms, joins/grouping, and serialization remain open.
- No runtime implementation or public standard-library surface changed; StandardLibraryVersion remains 76.
- Exact-HEAD test execution remains unverified pending a completed Actions runner.

## P7-579 — table buffer and cell transformation metadata (2026-12-04)

- Added regression coverage for Table.Buffer, lazy Table.SelectRows materialization, Table.TransformColumns, and Table.AddColumn.
- Tests distinguish metadata returned by a cell/generator from metadata attached to the enclosing table. Explicitly returned Value metadata is expected to remain on that Value.
- Evidence is limited to the concrete M expressions in runtime/stdlib_test.go; other table operators and error/serialization paths remain open.
- No runtime implementation or public standard-library surface changed; StandardLibraryVersion remains 76.
- Exact-HEAD test execution remains unverified; no completed Actions runner result is available.

## P7-580 — table combination and grouping metadata (2026-12-04)

- Added M-level regression coverage for Table.Combine cell metadata retention.
- Added Table.Group cases for a key cell and an aggregation that explicitly returns a source cell.
- No row-level metadata claim is made: the standard-library surface inspected here does not register Table.FromRecords, so row-record construction is not currently exercised through this M test path.
- Evidence is limited to the listed expressions; joins, other group aggregations, custom comparers, and row-level metadata remain open.
- No runtime implementation or public standard-library surface changed; StandardLibraryVersion remains 76.
- Exact-HEAD test execution remains unverified; no completed Actions runner result is available.

## P7-581 — flat and nested join metadata (2026-12-04)

- Added M-level regression coverage for left- and right-side cell metadata retention in Table.Join.
- Added a nested-result case verifying Table.NestedJoin retains metadata on a right-side cell inside its nested table.
- These cases concern matched cell values only; container metadata, unmatched rows across all JoinKind values, comparer callbacks, and lazy failure/re-enumeration remain open.
- No runtime implementation or public standard-library surface changed; StandardLibraryVersion remains 76.
- Exact-HEAD test execution remains unverified; no completed Actions runner result is available.

## P7-582 — join kinds and unmatched rows (2026-12-04)

- Added M-level cases for LeftOuter, RightOuter, and FullOuter matched-cell metadata retention.
- Added LeftAnti and RightAnti row-retention assertions for unmatched inputs.
- Verified the intended boundary that Join output does not inherit metadata attached to the left table Value.
- Anti-join assertions cover row counts, not synthesized cells; unmatched outer-row cell metadata and nested comparer/re-enumeration behavior remain open.
- No runtime implementation or public standard-library surface changed; StandardLibraryVersion remains 76.
- Exact-HEAD test execution remains unverified; no completed Actions runner result is available.

## P7-583 — unmatched and duplicate join metadata (2026-12-04)

- Added M-level regression cases for source-cell metadata on unmatched LeftOuter and RightOuter rows.
- Verified synthesized absent-side null cells have empty metadata in LeftOuter, RightOuter, and FullOuter output.
- Added a duplicate-match case confirming each emitted row retains the metadata of its corresponding right-side payload.
- Inspected the streaming Join implementation: matched and unmatched source fields are copied as Values; absent-side fields are newly constructed Null Values. No runtime defect was found in these paths, so this batch adds regression coverage without changing implementation.
- StandardLibraryVersion remains 76.
- Exact-HEAD test execution remains unverified; no completed Actions runner result is available.


## P7-584 — nested join metadata boundaries (2026-12-04)

- Added M-level regression coverage for unmatched NestedJoin rows, duplicate nested matches, and metadata isolation at nested-table and outer-table container boundaries.
- The unmatched case asserts that the nested result is an empty table; the duplicate case checks that the second emitted nested row retains the metadata of its own right-side payload.
- These are conformance tests only; no runtime implementation or public standard-library surface changed. StandardLibraryVersion remains 76.
- Exact-HEAD test execution remains unverified. The latest Actions run has a failed job with no steps and no assigned runner, so it does not establish a Go test failure or a passing test result.


## P7-585 — NestedJoin composite-key metadata (2026-12-04)

- Added M-level regression coverage for composite-key NestedJoin matches and partial-key non-matches.
- Added duplicate composite-match coverage to verify each nested output row retains metadata from its corresponding right-side payload.
- Added a left-key-cell assertion to verify source metadata remains on the outer row while nested payload metadata remains attached to the nested cell.
- This batch adds conformance tests only; no runtime implementation or public standard-library surface changed. StandardLibraryVersion remains 76.
- Exact-HEAD execution remains unverified because the latest Actions jobs are failing before runner assignment; no Go test steps have run.


## P7-586 — NestedJoin custom comparer metadata (2026-12-04)

- Added M-level regression coverage for NestedJoin using Comparer.OrdinalIgnoreCase and per-key comparer lists on composite keys.
- Verified a comparer-based match retains metadata on the exact matched right-side payload; a comparer non-match yields an empty nested table.
- Added a composite comparer case where only the row matching both comparer-defined key components is emitted, and its payload metadata remains attached.
- This batch adds conformance tests only; no runtime implementation or public standard-library surface changed. StandardLibraryVersion remains 76.
- Exact-HEAD Go tests remain unverified: Actions jobs terminate before any step starts, with runner_id 0 and no assigned runner.


## P7-587 — NestedJoin comparer failure and cancellation (2026-12-04)

- Added direct runtime regression coverage for a native M comparer returning a Go error; NestedJoin must preserve the cause and add left/right row coordinates.
- Added a context-aware comparer that cancels the host context during invocation; NestedJoin must return context.Canceled rather than publishing a successful match.
- Both failure paths assert that invocation-local byte reservations are fully released.
- Test-only change; runtime implementation and StandardLibraryVersion remain unchanged.
- CI has not yet supplied a trustworthy test result; inspect the exact-head Actions run before treating this batch as validated.


## P7-588 — NestedJoin comparer retry and M error propagation (2026-12-04)

- Added a transient comparer failure followed by a successful retry using the same EvaluationContext; the failed invocation must release all temporary byte reservations and must not poison the next invocation.
- Added coverage for a comparer returning an M Error value, verifying that the error is propagated through the NestedJoin boundary rather than treated as a comparison result.
- Together with P7-587, the failure matrix now covers Go errors, M errors, cancellation, row-coordinate diagnostics, reservation cleanup, and same-context recovery.
- Test-only change; no runtime implementation or public standard-library surface changed. StandardLibraryVersion remains 76.
- Validation is pending actual runner execution; the current Actions jobs have repeatedly terminated with runner_id 0 and empty steps.


## P7-589 — NestedJoin null-key semantics (2026-12-04)

- Added regression coverage establishing the current scalar-key behavior: Null matches Null, while Null does not match a non-null text key.
- Added a comparer-driven null-key case, proving custom comparers receive Null values and determine the match result explicitly.
- No runtime implementation or public standard-library surface changed; StandardLibraryVersion remains 76.
- Tests are committed but remain unverified until an Actions runner executes the Go test steps.


## P7-590 — NestedJoin Error keys and expansion integration (2026-12-04)

- Added a composite-key regression where the first key component is Null on both sides but a later text component differs; the rows must not match.
- Added a custom-comparer case proving Error-valued keys are passed to the comparer as ordinary Value arguments and can be explicitly compared without being mistaken for a Go evaluation failure.
- Added NestedJoin → ExpandTableColumn integration coverage: a Null-to-Null match expands its right payload, while a left-outer row with an empty nested table contributes no expanded row.
- Test-only change; runtime implementation and StandardLibraryVersion remain unchanged.
- Validation still requires an assigned Actions runner; inspect exact-head job execution before reporting test results.


## P7-591 — FullOuter NestedJoin expansion integration (2026-12-04)

- Added an end-to-end FullOuter NestedJoin → ExpandTableColumn regression with one matched left row, one unmatched left row, duplicate matching right rows, and one unmatched right row.
- Verified duplicate matches expand to distinct output rows in right-side order.
- Verified metadata on each matched right payload remains attached to its corresponding expanded cell.
- Verified the unmatched right row expands with a synthetic Null left-side key and retains its right payload.
- Test-only change; runtime implementation and StandardLibraryVersion remain unchanged.
- CI runner provisioning remains unavailable; the committed test has not yet been executed by Actions.


## P7-592 — RightOuter NestedJoin expansion and nullable schema (2026-12-04)

- Added an all-unmatched RightOuter NestedJoin case with one left-only row and two right-only rows.
- Verified RightOuter emits both right-only rows and excludes the unmatched left-only row.
- Verified the synthetic left-side numeric column is declared nullable (number?) in the NestedJoin output schema and materializes as Null after expansion.
- Verified both right payloads survive ExpandTableColumn in source order.
- Verified expanded payload lineage points to the nested join column and nested payload field; pass-through synthetic left column retains its source-column lineage.
- Test-only change; runtime implementation and StandardLibraryVersion remain unchanged. Actions runner status must be checked before reporting execution.


## P7-593 — RightOuter boundaries and NestedJoin lineage (2026-12-04)

- Added RightOuter mixed-match coverage: one matched right row and one right-only row, while the unmatched left-only row is excluded.
- Added empty-left, empty-right, and both-empty boundary cases; verified row counts and nullable left-side schema.
- NestedJoin now records an explicit plan node with both input tables as children.
- Added explicit lineage mappings for pass-through left columns and the nested output column's right-input dependencies.
- Added an end-to-end lineage assertion: ExpandTableColumn's selected payload path now traces through the NestedJoin node to the right input column.
- Runtime plan metadata change; M standard-library surface and StandardLibraryVersion remain unchanged.
- CI execution must be confirmed on the exact latest commit; queued jobs without a runner are not test results.


## P7-594 — NestedJoin field-level lineage selectors (2026-12-04)

- NestedJoin now annotates each right-input dependency with a nested field selector in ColumnLineageSource.Path.
- This distinguishes the nested table's individual fields while retaining the complete dependency set for the nested table column itself.
- The RightOuter lineage regression test verifies selectors for both the right join key and payload field.
- The test mutates a detached Plan snapshot's nested source path and verifies a fresh snapshot remains unchanged.
- Existing TraceColumnLineageGraph consumes source Path metadata when creating dependency edges; no graph traversal semantics were changed in this step.
- Runtime metadata only; M standard-library API and StandardLibraryVersion remain unchanged.

- Added a direct TraceColumnLineageGraph assertion confirming the NestedJoin node emits separate path-qualified edges for the right join key and payload.



## P7-595 — Preserve multiple nested selectors in lineage graph nodes (2026-12-04)

- Fixed TraceColumnLineageGraph node-level SourcePath handling for outputs with multiple dependencies.
- Each dependency edge continues to retain its own exact nested selector. The legacy node-level SourcePath is populated only when all outgoing selectors are identical; it is cleared when paths differ, preventing last-edge-wins output.
- Added a regression case with two selectors (key and payload.value) targeting the same input column and asserted both edge paths remain distinct while the ambiguous node-level path stays empty.
- No M standard-library API or StandardLibraryVersion change.
- Exact-HEAD CI run is queued; formatting, Go tests, race checks, vet, and benchmarks are not yet confirmed.


## P7-596 — Consistent input-index validation across lineage graph forms (2026-12-04)

- ColumnLineageGraph.Validate now rejects edges with negative SourceInputIndex, matching the existing TableLineageGraph validation contract.
- Added direct validation and JSON-unmarshal regression coverage so malformed serialized graphs cannot bypass the same invariant.
- No M standard-library API or StandardLibraryVersion change.
- Exact-HEAD CI execution remains unverified; no Go test, race, vet, or benchmark result is claimed.


## P7-597 — Preserve alternate routes in compatibility impact reports (2026-12-04)

- Updated TraceColumnImpactReport and TraceColumnImpactReportBySource's shared implementation to enumerate path-aware results through TableLineageGraphIndex.TraceColumnImpactPaths.
- A terminal source reached through multiple branches is no longer collapsed to the first node visit; each distinct route retains its operator input path, nested source path, node path, and edge path.
- Source identity selection remains deterministic in graph node order, and duplicate source selectors are still de-duplicated.
- Added a shared-source/two-branch regression fixture for the path-aware traversal contract.
- No M standard-library API or StandardLibraryVersion change.
- Exact-HEAD Go tests and CI remain unverified; no passing result is claimed.


- P7-597 follow-up: preserved same-named terminal columns from different source plan nodes in the name-based compatibility report; added a two-input join regression proving both sources are reported and the qualified API selects exactly one.


## P7-598 — Reduce allocations in indexed impact-path traversal (2026-12-04)

- Removed per-root in-path hash tracking from TraceColumnImpactPaths. TableLineageGraphIndex construction validates the complete graph as acyclic, and its private snapshot cannot be mutated by callers; a DFS walk therefore cannot revisit an ancestor.
- Deferred node SourcePath cloning until a path is emitted, avoiding an allocation for every visited node while preserving detached public results.
- Added regression coverage that mutating returned node paths, edge paths, and dependency references cannot mutate the immutable index snapshot.
- No M standard-library API or StandardLibraryVersion change.
- Exact-HEAD Go tests, race checks, vet, and benchmarks remain unverified until CI executes the relevant steps.

## P7-599 — Cancellable and budgeted impact-path traversal (2026-12-04)

- Added TraceColumnImpactPathsWithContext; the existing TraceColumnImpactPaths remains source-compatible and delegates with context.Background.
- Extended TableColumnImpactQuery with MaxDepth and MaxStates. Cancellation is checked throughout DFS; positive budgets bound path depth and the number of entered node states across all output roots.
- Added regression coverage for normal traversal, pre-cancelled context, depth/state exhaustion, and invalid negative budgets.
- No M standard-library API or StandardLibraryVersion change.
- Exact-HEAD Go tests, race checks, vet, and benchmarks remain unverified.

## P7-600 — Detect metadata-only lineage edge changes (2026-12-04)

- Extended TableLineageGraphDiff with ChangedEdges and before/after edge snapshots.
- Edges with the same stable identity are now compared by their complete metadata. Changes to dependency references are reported as ChangedEdges rather than silently disappearing from the diff.
- Added regression coverage for a reference-only edge mutation and JSON round-trip preservation.
- No M standard-library API or StandardLibraryVersion change.
- Exact-HEAD Go tests, race checks, vet, and benchmarks remain unverified.

## P7-601 — High-fan-out impact path benchmark (2026-12-04)

- Added BenchmarkTraceColumnImpactPathsHighFanOut with 128 independent branches converging on one shared terminal source.
- The benchmark reports allocations and verifies that every branch produces a distinct impact path; it also sets explicit path and state budgets.
- Runtime measurements remain pending an environment that can execute Go benchmarks.

## P7-602 — Independent randomized impact-path oracle (2026-12-04)

- Added deterministic randomized DAG coverage across 32 seeds. Each graph contains a guaranteed chain plus randomly selected forward edges, creating multiple routes and convergence without cycles.
- An independent test-local DFS enumerates expected routes directly from the source edge list; results are compared for node sequence, input-index path, nested source path, and every edge identity.
- The test uses bounded path enumeration and fails with the seed and route index to make regressions reproducible.
- Exact-HEAD Go test execution remains unverified because the available GitHub Actions run exposes no job logs or step details.

## P7-603 — Consistent impact traversal budget validation (2026-12-04)

- Negative MaxPaths is now rejected explicitly instead of silently selecting the default path limit, matching the validation contract for MaxDepth and MaxStates.
- Added a multi-root convergence regression: both output roots reach the same terminal source, and MaxStates is verified as one query-wide budget across roots (three states fails; four succeeds).
- Verified the exact-limit case returns both root-to-source routes in stable root order.
- Exact-HEAD Go tests and CI remain unverified; no passing result is claimed.

## P7-604 — Report output dependency source metadata changes (2026-12-04)

- Extended TableLineageOutputChange with ChangedSources, carrying before/after dependency source records.
- Output diff now compares complete source records for matching stable identities, so Operation and NodeID metadata changes are no longer silently ignored.
- Added a regression test for an Operation-only change and JSON round-trip preservation.
- Exact-HEAD Go tests and CI remain unverified; no passing result is claimed.

## P7-605 — Detach lineage graph diff metadata snapshots (2026-12-04)

- Graph diff results now own detached copies of nested node source paths, edge source paths/references, and output dependency source paths across added, removed, and changed records.
- This prevents a caller mutating either input graph after `DiffTableLineageGraphs` returns from silently rewriting the reported before/after snapshots.
- Added a regression test that mutates both input graph snapshots after diff construction and verifies changed node and output-source metadata remain unchanged.
- No M standard-library API or `StandardLibraryVersion` change.
- Exact-HEAD formatting, Go tests, race checks, vet, and benchmarks remain unverified; the push workflow has not produced a run for this HEAD.

## P7-606 — Complete added/removed lineage diff snapshot ownership (2026-12-04)

- Added direct single-record clone helpers for lineage graph nodes and edges; edge snapshots detach both source paths and dependency-reference slices.
- Reused the helpers in graph diff construction, removing temporary one-element graph/slice allocations from added, removed, and changed node/edge result paths.
- Added regression coverage for added and removed node/edge records: mutating either input graph after diff construction must not mutate the returned snapshots.
- Together with P7-605, ownership coverage now includes added, removed, and changed node/edge records plus added, removed, and changed output dependency sources.
- No M standard-library API or `StandardLibraryVersion` change.
- Exact-HEAD gofmt, Go tests, race checks, vet, and benchmarks remain unverified; hosted Actions has not exposed an executable job log.

## P7-607 — Diff transition and reference snapshot coverage (2026-12-04)

- Extended added/removed edge snapshot regression coverage to dependency-reference payloads (`Column` and `AccessKind`), verifying later input mutation cannot rewrite returned diff records.
- Added root replacement coverage that verifies output summaries retain before/after root identities.
- Added unresolved-state transition coverage at both node and output-summary levels.
- Added repeated-run JSON determinism coverage for graph diffs containing added nodes and edges.
- No runtime implementation or public API changes in this increment; it strengthens regression coverage for existing semantics.
- Exact-HEAD formatting, Go tests, race checks, vet, and benchmarks remain unverified because no executable Actions job result is available.

- CI observation for P7-607 HEAD: GitHub Actions run #5573 was created and ended with `failure`; its job record contains no step list and the job-log endpoint returns `BlobNotFound`. This is an infrastructure/diagnostic gap, not evidence that the Go test suite passed or that a particular test failed.

## P7-608 — Large graph Diff indexing and benchmarks (2026-12-04)

- Reworked edge comparison to retain one before-side edge-record map plus an after-side key-membership set; the after-side no longer stores duplicate edge structs and their slice headers.
- Edge additions, changes, and removals are scanned from graph slices, avoiding nondeterministic map iteration; lexical edge sorting remains in place to preserve the established output order.
- Added a regression test that supplies edges in non-lexical input order and asserts lexical ordering in the diff.
- Added `BenchmarkDiffTableLineageGraphs` for 1K, 10K, and 100K node chain graphs with a stable subset of changed node metadata. Benchmarks report allocations.
- This is an implementation-level allocation reduction hypothesis, not a measured performance claim. Benchmark execution and exact-HEAD Go validation remain pending.

- CI observation for P7-608 HEAD: Actions run #5581 completed with `failure`, but its job record has no step list and no retrievable job log. This does not identify a failing Go step and cannot be treated as test evidence; local validation remains outstanding.

## P7-609 — Reusable indexed graph diff (2026-12-04)

- Added a cached dependency-matrix snapshot to `TableLineageGraphIndex`; the cache is derived from the index-owned detached graph and remains private/immutable.
- Added `DiffTableLineageGraphIndexes`, allowing repeated comparisons to reuse validated graph snapshots and precomputed output dependency rows instead of re-running full graph validation and dependency-matrix traversal on every comparison.
- Kept `DiffTableLineageGraphs` as the compatibility API; it still validates caller-supplied graphs and delegates to the shared comparison implementation.
- Added parity and snapshot-isolation tests, plus nil and zero-value index rejection.
- Added benchmarks for indexed diff reuse and index construction at 1K/10K/100K nodes. Benchmarks are instrumentation only; no speedup is claimed until executed.
- Exact-HEAD gofmt, Go tests, race checks, vet, and benchmark execution remain pending.

- CI observation for P7-609 HEAD: Actions run #5593 completed with `failure`; the reported `test` job has no step list or retrievable log. This is not evidence of a particular Go compile/test failure, and no test pass is claimed. Local exact-HEAD validation remains outstanding.

## P7-610 — Immutable graph change sets (2026-12-04)

- Added `TableLineageGraphChangeSet` and `(*TableLineageGraphIndex).ApplyChanges` to express node additions, node updates, node removals, edge additions/removals, and optional full root replacement.
- Patch application preserves stable ordering for retained records, appends additions in patch order, removes incident edges and roots when a node is removed, and returns a new index without mutating the base index.
- The candidate graph is validated before publication. Invalid or unreachable results are rejected atomically; the original index remains usable.
- Nested source paths, edge references, roots, and node/edge slices are detached from caller-owned patch data.
- Added tests for add/update/remove, incident-edge cleanup, root handling, immutable prior versions, patch-input isolation, invalid patches, and nil receivers.
- Added apply-vs-rebuild allocation/time benchmarks at 1K/10K/100K nodes.
- Important implementation boundary: this first version applies the graph delta but rebuilds and validates derived index structures through `NewTableLineageGraphIndex`. It establishes safe versioned patch semantics; it does not yet claim O(delta) index maintenance or a performance win.
- Exact-HEAD Go formatting, tests, race checks, vet, and benchmark execution remain unverified because the GitHub Actions diagnostic endpoint has not exposed step logs and the local environment cannot reach GitHub to clone the repository.

- CI observation for P7-610 HEAD `e3c679b99b53cb83d7f6e16d935fa4bf1eb39797`: Actions run #5603 completed with `failure`, but its `test` job exposes neither steps nor retrievable logs. The failure cannot be attributed to a Go test or compilation error from the available evidence. Local test execution was also unavailable because this environment could not resolve GitHub for a repository clone; no passing test result is claimed.

## P7-611 — Reuse connectivity indexes for metadata-only patches (2026-12-04)

- Added a metadata-only fast path to `TableLineageGraphIndex.ApplyChanges`: when a patch only updates existing node metadata and does not alter node/edge membership or roots, the candidate graph is still fully validated, but immutable forward/reverse adjacency maps, root lookup, node positions, and topological order are reused from the base index.
- Node lookup is copied and refreshed from the new detached graph; terminal positions and the output dependency matrix are recomputed because node metadata such as terminal status, source path, operation, and column can affect query results.
- Structural patches (node/edge additions or removals, or root replacement) continue to use the full index builder as a correctness-first fallback.
- Added differential coverage comparing metadata-patched graph, dependency matrix, and connectivity-derived indexes against a full rebuild, and verified the base snapshot remains unchanged.
- Existing apply-vs-rebuild benchmark now exercises the metadata-only fast path for its single-node Operation update.
- This reduces repeated connectivity-index construction for metadata-only updates, but full candidate validation, graph snapshot copying, node-map copying, and dependency-matrix computation remain. No measured speedup is claimed until benchmarks run.
- Exact-HEAD formatting, tests, race checks, vet, and benchmark execution remain unverified.

- CI observation for P7-611 HEAD `4db30ab855939794393ab9756fe9f6dcb93fc9da`: Actions run #5609 completed with `failure`; the `test` job again exposes no steps or retrievable logs. The available metadata does not identify a compile/test failure. No local Go test or benchmark result is available, so validation remains unconfirmed.

## P7-612 — Selective dependency-row recomputation (2026-12-04)

- Refactored dependency summary traversal so a selected ordered subset of output roots can be computed against prebuilt node and forward-adjacency indexes.
- The metadata-only `ApplyChanges` path now compares updated node snapshots, seeds changed node IDs, and walks the cached reverse adjacency to find all upstream ancestors. Only roots whose root node is in that ancestor set are recomputed.
- Recomputed rows use the new node lookup map and the unchanged cached forward adjacency. Unaffected output rows are copied into the new immutable index, including nested source path slices; nil-versus-empty slice shape is preserved.
- Added a differential test with two outputs sharing a changed source and a third independent output. It checks affected-row refresh, unaffected-row preservation, deterministic output order, parity with a full rebuild, and base-index isolation.
- The selected-root traversal avoids rebuilding node and adjacency lookup maps for dependency summary computation. Candidate graph validation, snapshot cloning, and node lookup map copying remain full-graph work; affected-root discovery costs the changed-node reverse-reachable region. No measured speedup is claimed until benchmarks run.
- Exact-HEAD formatting, Go tests, race checks, vet, and benchmark execution remain unverified.

- CI observation for P7-612 HEAD `728d01e82cbc3957edebfa0c51c473422e0eb032`: Actions run #5622 completed with `failure`; the `test` job provides neither step details nor retrievable logs. The available metadata cannot establish whether this is a compile error, test failure, or infrastructure issue. No local Go execution was available, so formatting, tests, race, vet, and benchmarks remain unverified.

## P7-613 — Randomized differential sequences and sparse-impact benchmarks (2026-12-04)

- Added a deterministic randomized differential test that builds a multi-root DAG with shared intermediate nodes and terminal sources, then applies 60 sequential metadata-only patches. Each resulting immutable index is compared with a fresh full rebuild for graph and dependency-matrix parity.
- The randomized mutations cover Operation, Column, Unresolved, and SourcePath changes, with multiple changed nodes per patch. The test uses a fixed seed for reproducibility.
- Added a sparse-impact benchmark for 100, 1,000, and 10,000 independent output roots. Each incremental case changes one terminal source and compares ApplyChanges with a full index rebuild; allocation reporting is enabled.
- The benchmark measures the full ApplyChanges cost, including candidate validation and snapshot copying, rather than isolating only row traversal. No performance result is claimed until it is executed.
- Structural node/edge patching remains on the full rebuild path. This iteration improves confidence and adds a workload for measuring sparse metadata updates; it does not yet introduce copy-on-write adjacency bucket maintenance.
- Exact-HEAD formatting, Go tests, race checks, vet, and benchmark execution remain unverified.

- CI observation for P7-613 HEAD `fbcd82bf707f472418e905fe48ac3b8b22c9aeb4`: Actions run #5628 completed with `failure`; the `test` job again has no step details or retrievable logs. This does not establish a source-code test failure. Go formatting, tests, race, vet, and benchmark execution remain unverified.

## P7-614 — Copy-on-write adjacency updates for edge-only patches (2026-12-04)

- Added an edge-only structural fast path to `TableLineageGraphIndex.ApplyChanges`. It applies only when node membership, node metadata, and roots are unchanged and at least one edge is added or removed.
- Forward and reverse adjacency maps are shallow-copied; only buckets touched by removed/added edges are detached and rewritten. Empty buckets are removed to preserve parity with a freshly built index. Unchanged buckets remain shared as immutable data.
- Node lookup, node positions, root lookup, and terminal positions are reused. Topological order is recalculated against the updated adjacency, and the dependency matrix is recalculated against the candidate graph. Full candidate validation still runs before publication; node additions/removals, metadata+edge combinations, and root changes retain the full rebuild fallback.
- Added a differential test for edge replacement that compares graph, dependency matrix, topological order, and both adjacency indexes with a full rebuild; it also checks old-index isolation and caller-owned edge path isolation.
- Added `BenchmarkTableLineageGraphSparseEdgePatch` at 100/1K/10K independent output roots, comparing a one-edge replacement with full index construction and reporting allocations.
- No benchmark numbers or test-pass claim are recorded. Exact-HEAD formatting, Go tests, race checks, vet, and benchmark execution remain unverified.

- CI observation for P7-614 HEAD `7122274c1cd7b1e9873b780cc4113c7324d01ab8`: Actions run #5636 completed with `failure`; its `test` job exposes no step details or retrievable logs. The failure cause cannot be determined from available metadata. No local Go execution was available; formatting, tests, race, vet, and benchmarks remain unverified.


## 2026-12-04 — P7-615 batched edge patch maintenance

- Edge-only graph patches now group removals/additions by forward source and reverse destination, scanning and allocating each changed adjacency bucket once rather than once per removed edge.
- Dependency summaries are refreshed only for roots that can reach changed edge sources, discovered through the previous reverse index; unaffected rows are detached and reused.
- Full candidate validation and topological-order recomputation remain in place. Node/root/metadata combinations still use the full rebuild fallback.
- Added multi-root/shared-branch differential coverage for multi-edge replacement, parallel paths, dependency-matrix parity, adjacency parity, and immutable snapshot/caller-input isolation.
- Added a 2,048-edge high-fan-out / 1,024-edge replacement benchmark. No benchmark result or test-pass claim is made before exact-HEAD CI executes.


## 2026-12-04 — P7-616 randomized lineage patch differential coverage

- Added a deterministic 80-revision randomized edge-patch test. Each revision removes and adds a small batch of DAG edges, then compares the incrementally updated immutable index with a fresh full rebuild.
- The differential checks graph snapshots, forward/reverse adjacency, topological order, and dependency matrix after every revision. The fixed seed makes failures reproducible.
- This is test coverage only; it does not establish a performance improvement or replace exact-HEAD CI validation.
- CI runner diagnostics for the previous P7-615 commits remain unavailable through the current GitHub Actions job wrapper; exact-HEAD test/race/vet status remains unverified.


## 2026-12-04 — P7-617 order-preserving topological index reuse

- Edge-only patches now retain the immutable prior topological order when every added edge points forward in that order. Edge removals cannot invalidate an existing order.
- A backward-pointing insertion falls back to the existing full Kahn rebuild, preserving correctness for reorder-requiring edits.
- Differential tests now assert topological validity (permutation plus every edge pointing forward), rather than requiring an identical but non-semantic tie ordering from a fresh Kahn run.
- Added explicit tests for shared-order reuse and the backward-edge fallback. Exact-HEAD CI remains pending.


### P7-617 implementation refinement

- Cached node-position-to-topological-rank data in each immutable index. Order-preserving patches now check only newly added edges (O(changes)) rather than allocating and scanning O(V) rank/seen arrays.
- Safe patches share both the topological order and its rank index; reorder-requiring insertions rebuild both together.


## 2026-12-04 — P7-618 bounded topological interval repair

- Backward-pointing edge insertions now attempt a bounded repair instead of immediately rebuilding the full topological order.
- The repair discovers the forward closure from the inserted edge target and backward closure from its source, both constrained to the affected rank interval; it then stably partitions the interval as backward, unaffected, forward.
- Multiple insertions are processed against the updated order/rank cache. If the repair detects inconsistent state or an overlap, the caller retains the full Kahn rebuild fallback.
- Added tests for a bounded backward-edge repair, rank validity, old-snapshot isolation, and atomic rejection of cycle-producing patches. Exact-HEAD CI remains unverified.


### P7-618 implementation review

- Bounded reachability resolves node IDs directly from stable node positions, avoiding repeated scans of the position map.
- Interval extraction and rank updates now touch only the affected rank window. Immutable order/rank slices are still copied on publication, so their allocation cost remains O(V).
- The focused fixture now exercises an acyclic cross-branch insertion; cycle-producing patches remain covered by atomic rejection tests.


## 2026-12-04 — P7-619 append-only node index extension

- Added a copy-on-write fast path for node-only additions with no removed/updated nodes and no edge changes.
- Existing node positions and adjacency buckets are retained; new disconnected nodes receive append-only positions and topological ranks, with terminal positions extended as needed.
- Root lookup and dependency summaries are refreshed from the validated candidate, including explicit root additions. Node additions that also add edges still use the full validated index rebuild.
- Added full-rebuild parity tests, stable-position checks, terminal-index checks, root-index checks, and base-snapshot immutability coverage. Exact-HEAD CI remains pending.


### P7-619 composition extension

- Extended the append-only node path to compose with edge-only copy-on-write adjacency updates and the bounded topological repairer. A batch may now add disconnected or connected nodes, provided it does not also update/remove nodes or remove edges.
- The composed path validates the final graph first, constructs a node-only intermediate snapshot, then applies added edges against the extended stable-position space. Unsupported mixed patches retain the full rebuild fallback.
- Added a connected two-node insertion parity test covering adjacency, topology validity, dependency rows, stable positions, and base-snapshot isolation.


## P7-620 — Safe tail-node deletion

- Added an incremental deletion path for a contiguous suffix of isolated nodes created in append-only position order. It trims only the suffix, preserving every surviving node position.
- Root lookup, node lookup, topology ranks, terminal positions, and dependency summaries are rebuilt or trimmed consistently for the new immutable snapshot.
- Deletion of nodes with incident edges, or non-suffix deletion, still uses the full validated rebuild. This is deliberate: current topology and traversal arrays use dense graph positions, so compacting an interior slot would renumber surviving nodes.
- Added parity and snapshot-isolation tests for isolated-tail deletion, plus a regression test confirming incident edges and affected roots are handled by the safe rebuild path.
- P7-621 introduced append-only stable identity slots and tombstones. P7-622 adds explicit translation between those slots and compact graph positions.


## P7-621 — Append-only stable identity slots

- Added a lineage-local stable slot registry independent from dense graph positions. Slots are assigned in append order and never reused.
- Conservative full rebuilds now inherit the prior slot registry, tombstone removed identities, and append newly introduced identities. This lets arbitrary deletion preserve identity slots even while dense traversal positions are rebuilt for correctness.
- Exposed read-only accessors for a node's slot, slot-table length, and a detached slot-ID snapshot. Empty slot entries represent tombstones.
- Added tests for interior deletion, surviving slot stability, tombstone persistence, non-reuse after append, and detached slot-table access.
- Important boundary: traversal, topology, and adjacency still use dense positions. Stable slots are an identity layer, not yet a replacement for dense positions; the next phase will add explicit slot-to-dense translation and use it in incremental deletion.


## P7-622 — Stable-slot / dense-position translation

- Added slotToDense and denseToSlot maps to each index snapshot. Tombstones map to -1; live nodes resolve in both directions.
- Added DensePositionForSlot, StableSlotForDensePosition, detached map accessors, and ValidateStableSlotMappings for invariant checking.
- Rebuilds regenerate mappings after stable-slot inheritance; append-only patches extend the maps; edge and metadata patches preserve immutable mappings.
- Added tests for interior deletion, surviving-node position compaction, append after tombstone, bidirectional lookup, invariant validation, and detached snapshots.
- Adjacency buckets and topological order still use dense positions/IDs internally. This phase establishes a checked translation layer; it does not yet claim all graph algorithms operate directly on stable slots.


## P7-623 — Stable-slot adjacency views

- Added forwardBySlot and reverseBySlot adjacency indexes keyed by durable stable slot IDs.
- Added ForwardEdgesBySlot and ReverseEdgesBySlot detached accessors.
- Added ValidateStableSlotAdjacency to cross-check slot-keyed buckets against the canonical node-ID adjacency indexes.
- New snapshots rebuild slot adjacency after identity changes; edge-only patches publish slot adjacency matching the updated copy-on-write buckets; metadata-only patches share immutable adjacency views.
- Added tests for edge replacement, incoming/outgoing slot lookups, mapping parity, and snapshot/caller isolation.
- Existing traversal algorithms still use canonical node-ID adjacency. This phase introduces a stable-slot adjacency view without yet changing all traversal internals.


## P7-624 — Stable-slot BFS traversal

- Migrated the shared breadth-first traversal kernel to use stable slot IDs as its visited-state identity and adjacency key.
- Queue state, de-duplication, dense visited generations, and state budgets now operate on stable slots; public result order and predecessor arrays continue to expose compact graph positions.
- Traversal resolves slots back to dense positions only at API/result boundaries and reports an invariant error if an adjacency points at a tombstone.
- Added forward/reverse traversal tests after interior deletion, plus append-and-edge-patch traversal tests.
- DFS/path-specific walkers and multi-source traversal still require separate migration; arbitrary interior deletion remains rebuild-based.

- `FindPath` and batched upstream/downstream queries inherit stable-slot BFS through the shared walker; tests now verify shortest-path results and disconnected paths after a tombstone.


## P7-625 — Stable-slot multi-source traversal

- Migrated simultaneous multi-source upstream/downstream traversal to stable slot IDs for seed de-duplication, visited-state tracking, queue state, and adjacency expansion.
- Dense graph positions remain the public result/indexing representation for depth, source attribution, predecessor witnesses, and output ordering; each visited stable slot is translated at the boundary.
- Batch traversal workspace sizing now uses total stable slot count (including tombstones), avoiding a mismatch between stable slot IDs and the dense visited-generation array.
- Added forward and reverse multi-source tests after an interior deletion followed by node append and edge insertion; assertions cover reached nodes, depth, and nearest-seed attribution.
- BFS-backed FindPath, UpstreamMany, and DownstreamMany also now traverse via stable-slot adjacency. The specialized multi-source walker is migrated in this phase.
- Arbitrary interior deletion still uses safe full index rebuilding; incremental deletion-local topology and dependency-matrix maintenance remain future work.


## P7-626 — Copy-on-write interior node deletion

- Generalized the pure node-removal path beyond isolated suffixes. After validating the candidate graph, deletion now removes only adjacency buckets owned by deleted nodes and copy-filters only surviving buckets that contain incident edges to/from deleted nodes; unaffected immutable buckets are shared with the previous snapshot.
- Dense positions are rebuilt for the compact public graph. The prior topological order is filtered and remapped: deleting vertices and their incident edges cannot invalidate the relative order of surviving vertices. A defensive full topological-order fallback remains if the filtered order is unexpectedly incomplete.
- Stable slots are tombstoned without reuse, and dense maps / stable-slot adjacency are rebuilt for the new snapshot.
- Terminal positions and root lookup are refreshed; the dependency matrix is recomputed from the validated candidate because deletion can change every ancestor output's source set.
- Added parity tests for single and multiple interior deletions, including topology, ranks, terminal positions, dependency rows, slot invariants, and immutable adjacency bucket sharing.
- Explicit edge changes combined with node deletion and node metadata updates combined with deletion continue to use the general full-rebuild fallback.

- Topological order is recomputed from the surviving copy-on-write adjacency after deletion to preserve the constructor's deterministic Kahn ordering exactly; stable slots and adjacency are incremental, while this derived ordering remains O(V+E).

- Added an 80-case deterministic randomized deletion differential test covering varied DAG shapes and multi-node removal sets; each result is compared with a fresh full index rebuild, including topology, ranks, terminal positions, dependency rows, stable-slot maps, and stable-slot adjacency.


## P7-627 — Selective dependency-row maintenance

- Pure node deletion now walks the previous reverse adjacency from deleted nodes to find only output roots whose dependency paths could have changed.
- Dependency rows for affected roots are rebuilt against the new adjacency; unaffected rows are carried forward as detached copies in original root order.
- A defensive fallback computes any unexpectedly missing old row rather than publishing an incomplete matrix.
- Replacing the root set in the same patch continues to use the validated full-rebuild path, keeping the incremental contract narrow and explicit.
- Added parity coverage confirming selective row recomputation matches a fresh full index and preserves unaffected output rows.


## P7-628 — Interior deletion benchmark

- Added a benchmark comparing pure interior-node deletion through ApplyChanges against construction of the equivalent candidate graph from scratch.
- The workload uses independent output roots and deletes one terminal source, isolating the benefit of copy-on-write adjacency buckets and selective dependency-row recomputation.
- Benchmark sizes cover 100, 1,000, and 10,000 roots. Runtime measurements must be collected on a machine with a working Go toolchain; CI runner allocation has not been available in the current environment.


## P7-629 — Mixed node deletion and edge patch parity

- Added a regression combining interior-node deletion, removal of an unrelated surviving edge, and insertion of a replacement edge.
- Compared graph contents, forward/reverse adjacency, deterministic topological order/ranks, terminal positions, and dependency rows with a fresh full index rebuild.
- Verified stable-slot tombstoning, slot mapping/adjacency invariants, and immutability of the base graph and adjacency.
- Added invalid mixed-patch rejection coverage to verify failed updates do not mutate the source snapshot.
- No incremental mixed-patch fast path is claimed; this combination continues to use conservative candidate validation and full index rebuilding.
- The preceding push workflow failed, and its job-log endpoint returned BlobNotFound. The failure cause is unknown; exact-HEAD validation of P7-629 remains pending.


## P7-630 — Incremental mixed deletion and edge patches

- Added a composed fast path for pure node deletions combined with explicit edge additions/removals, when node additions, node metadata updates, and root replacement are absent.
- The implementation first applies copy-on-write deletion, then composes the validated edge delta through copy-on-write adjacency buckets and the existing topological repair path.
- Dependency rows are recomputed in two stages, limited to roots affected by deleted nodes and then roots affected by changed edge sources.
- Extended the differential regression to assert that an unrelated immutable adjacency bucket is shared with the previous snapshot.
- Unsupported mixed changes retain the validated full-rebuild fallback. Exact-HEAD tests, race detection, vet, and benchmark measurements remain unverified.


## P7-631 — Randomized multi-version mixed patch parity

- Added deterministic randomized sequences over 60 DAGs, each with up to five successive immutable revisions.
- Each revision deletes a live node and opportunistically removes a separate surviving edge and adds an order-preserving edge.
- After every revision, compare graph contents, both adjacency directions, deterministic topological order/ranks, terminal positions, and dependency rows against a fresh full rebuild.
- Validate stable-slot mappings, stable-slot adjacency, and append-only slot capacity across revisions.
- Exact-HEAD Go execution, race detection, vet, and benchmark results remain unverified.


## P7-632 — Randomized backward-edge topological repair parity

- Added deterministic randomized coverage across 100 DAGs (8–32 nodes), with up to four successive valid backward-edge insertions per graph.
- Candidate insertions violate the cached topological order but are filtered to avoid introducing a cycle.
- Every revision validates the repaired order against graph edges and compares adjacency/dependency indexes with a fresh rebuild.
- Prior graph and topological snapshots are checked for immutability.
- Exact-HEAD Go execution and CI remain unverified.


## P7-633 — Batched backward-edge patch correctness

- Added deterministic randomized batches across 80 DAGs (10–32 nodes), with 2–5 valid backward-edge insertions per batch.
- Compared graph, adjacency, topological order/ranks, terminal positions, and dependency rows against a full rebuild.
- Added mixed-batch cycle rejection atomicity coverage, including verification that the original graph and indexes remain unchanged.
- The implementation still repairs edges sequentially; merged interval repair is intentionally deferred pending benchmarks and additional proof-oriented tests.
- Exact-HEAD Go execution and CI remain unverified.


## P7-634 — Reduce topology repair batch copying

- Changed backward-edge repair to clone topological order/ranks once per batch and mutate only those private working slices across edge insertions.
- Added direct coverage for overlapping backward-edge intervals, returned rank consistency, valid edge order, and input-slice immutability.
- Per-edge searches and interval allocations remain; no measured performance claim is made.
- Exact-HEAD Go execution and CI remain unverified.


## P7-635 — Reusable topology repair scratch state

- Replaced per-edge forward/backward hash sets with batch-scoped epoch-mark arrays.
- Reused BFS queues and interval reorder buffer across inserted edges.
- Detects forward/backward reachability intersection during backward traversal instead of scanning every node afterward.
- Sequential repair semantics and immutable snapshot behavior are preserved by private working copies.
- Exact-HEAD tests and CI remain unverified; the preceding run failed and its logs were unavailable.


### P7-635 benchmark coverage

Added `runtime/table_lineage_graph_patch_batch_benchmark_test.go` with topology repair cases at 128/512/2048 nodes and batch sizes 2/4/8. It calls `b.ReportAllocs()` and isolates the repair function. Execution and baseline comparison are pending because the current Actions job fails before exposing usable step/log details.


## P7-636 — Topology repair verification expansion

- Added direct cycle-detection regression for a candidate edge whose forward and reverse searches intersect.
- Added a multiple-backward-edge regression exercising successive epoch marks and rank updates.
- Added 120 deterministic randomized helper-level batch cases. Each batch is generated against an evolving acyclic probe graph, then applied to the original topology and checked for a valid order and consistent ranks; a full Kahn rebuild provides an independent validity reference.
- Allocation benchmarks remain added but unexecuted. GitHub Actions jobs continue to terminate almost immediately with failure and no accessible step/log data; root cause is unresolved.


## P7-637 — Topology metadata boundary checks

- Reject negative source/target node positions before slice indexing.
- Reject negative and out-of-range source/target ranks before calculating affected intervals.
- Added regression cases for negative source/target positions, negative source rank, and out-of-range rank.
- Latest Actions job has `runner_id: 0` and no step records; this is an infrastructure/runner allocation symptom, not evidence of a Go test failure. Exact-HEAD test execution remains pending.


## P7-638 — Table lineage root validation

- Fixed `TableLineageGraph.Validate` to iterate the graph's actual root slice rather than an initially empty lookup map.
- Root validation now executes for empty output/node IDs, duplicate output names, unknown node references, and root/output-column mismatches. Existing duplicate and mismatch tests now cover the previously skipped branches.
- Added explicit empty-root-field and unknown-root-node regressions.
- Source, tests, and task note are committed on `main`. Exact-HEAD formatting, unit tests, race tests, and vet remain unverified; no passing test result is claimed.


## P7-639 — Table lineage node-state and edge consistency

- Added shared validation rules rejecting nodes marked both terminal and unresolved, terminal/unresolved nodes with outgoing edges, and empty nested source-path segments.
- `Operation` remains optional descriptive metadata; no new requirement is imposed on legacy/manual graph snapshots.
- Added regression tests for the invalid states and edge structures. The checks apply to direct validation, JSON marshal/unmarshal, and index construction.
- The previous exact-HEAD Actions run failed; its job-log endpoint returned 404, so the failure cause is unknown. No local Go test result is claimed. Exact-HEAD CI remains required.


## P7-640 — Structural diff impact classification

- Added `TableLineageGraphDiff.AffectedOutputs`, identifying output roots whose reachable subgraphs intersect structural node/edge changes.
- The calculation examines both before and after snapshots, preserving removed-output impact and newly added output impact. Shared DAG changes fan out to all consuming roots; disconnected outputs are excluded.
- Added regressions for shared-node fan-out and unaffected independent roots.
- Complexity is currently per-root traversal; multi-source/cached reachability optimization is deferred until benchmarks justify it. Exact-HEAD Go validation remains pending.


### P7-640 implementation refinement

- Replaced per-output forward graph walks with reverse adjacency plus a multi-source traversal from changed nodes and edge endpoints. Impact classification is now O(V+E) per before/after snapshot, followed by stable root-order emission.


### P7-640 precision refinement

- Structural edge changes now seed only the output-side `From` vertex during reverse impact propagation. This prevents false positives for independent roots that share the downstream `To` node but do not traverse the changed edge.
- Added a regression for shared-target isolation.


## P7-641 — Minimal lineage subgraph extraction

- Added graph and immutable-index APIs to extract the dependency closure for selected output roots. Shared dependencies are included once; unrelated roots and branches are excluded.
- Selection validation, deterministic source-order output, detached nested slices, and extracted-graph validation are covered by regression tests. Go execution remains pending exact-HEAD CI.


## P7-642 — Before/after impact subgraph assembly

- Added a single result/API combining graph diff, structural affected-output classification, output dependency changes, and before/after dependency subgraphs.
- Added-output and removed-output roots are represented only on the snapshot side where they exist. Unrelated outputs are excluded; extraction reuses the validated, deep-copying subgraph API.
- Added regression coverage for changed routes, unrelated-root exclusion, added/removed roots, and nested-slice ownership. Go execution remains pending exact-HEAD CI.


## P7-643 — Indexed snapshot reconciliation

- Added `(*TableLineageGraphIndex).ApplyGraphSnapshot`, which validates and diffs a target graph, derives the node/edge/root change set, and applies it to an immutable index.
- Structural changes reuse `ApplyChanges` and its copy-on-write paths when supported. Same-identity edge metadata replacement uses a validated rebuild fallback and preserves lineage-local stable slots; the method verifies exact target graph equality before returning.
- Added tests for mixed node/edge/root changes, edge metadata replacement, snapshot immutability, stable-slot mappings, and deterministic randomized comparison against full rebuilds.

- Exact target slice ordering is part of the reconciliation contract; unsupported mixed patches or order mismatches use a validated rebuild with stable-slot inheritance rather than returning a reordered approximation.


## P7-644 — Stable-slot compaction

- Added explicit `CompactStableSlots`, returning a new immutable index and old-slot-to-new-slot remap. Tombstones map to `-1`; live identities are compacted in graph node order.
- Graph roots/nodes/edges remain unchanged, and stable-slot dense mappings plus forward/reverse adjacency are rebuilt and validated. The old index remains usable and unmodified.
- Added regression tests for root removal, tombstone remapping, graph preservation, adjacency validity, and invalid receiver handling.


## P7-645 — Incremental dependency-matrix refresh for root changes

- Added a root-only patch path that validates the candidate graph, preserves immutable adjacency/topology/stable-slot structures, reuses unchanged output rows, computes only added or redirected root rows, and drops removed rows.
- Added regression tests for root addition, removal, redirection, full-matrix equivalence, snapshot immutability, and stable-slot adjacency.


## P7-646 — Shared-node reverse output-reference index

- Added an immutable node-to-output reference index and `AffectedOutputsForNode` lookup. Shared DAG nodes resolve to every dependent output in root order; lookup results are detached.
- Metadata-only patches now use the precomputed reference index to identify affected output rows rather than repeating reverse-adjacency traversal. Root-only and edge-only paths refresh the references for their new topology; conservative paths retain a correctness fallback.
- Added shared intermediate/terminal node, unknown node, detached result, metadata update, root update, and full dependency-matrix equivalence tests.


## P7-647 — Batched dependency-row traversal workspace

- Dependency-row batches now reuse a call-local BFS queue and visited/deduplication maps across output roots; queue processing uses a head index rather than repeatedly dropping the first element.
- The traversal remains path-aware so alternate nested source paths are not collapsed. The workspace is local to each call and is not shared by immutable indexes.
- Added old-algorithm parity tests covering diamond paths, unresolved nodes, and repeated workspace use, plus a 16/64/256-root allocation benchmark.


## P7-648 — Batched output-reference index workspace (2026-12-05)

- Reused a call-local BFS queue and visited-node map while building the immutable node-to-output reverse reachability index across multiple roots.
- Preserved deterministic root ordering and one output-name occurrence per reachable node/root pair.
- Added old-algorithm parity coverage for shared/diamond paths and allocation benchmarks at 16, 64, and 256 roots.
- The workspace is discarded after construction and is not retained by immutable indexes, so concurrent read behavior is unchanged.
- Exact-HEAD formatting, unit tests, race tests, vet, and benchmark execution remain pending. The previous HEAD's Actions run failed without exposing job steps or downloadable logs; this is not evidence of a source-level test failure.


## P7-649 — Generation-stamped output reachability workspace (2026-12-05)

- Replaced per-root visited-map clearing with uint64 generation stamps in the local output-reference workspace.
- Added rollover handling and a direct regression test; stale stamps are cleared only on generation overflow.
- Extended allocation benchmarks to compare generation stamps, a reused-and-cleared map, and fresh per-root state.
- The workspace remains call-local and is not retained by immutable indexes.
- No Go commands or benchmarks have been run here; exact-HEAD CI and all required validation remain pending. No measured speedup is claimed.


## P7-650 — Generation-stamped dependency matrix workspace (2026-12-05)

- Converted the dependency-matrix workspace's visited, source-name, and qualified-reference sets to generation-stamped maps.
- Added rollover handling and regression coverage for all maps; path-aware traversal remains intact.
- Added a benchmark baseline for the previous reused-map-plus-clear strategy alongside generation stamps and fresh per-root workspaces.
- Exact-commit formatting, tests, race, vet, and benchmark remain unexecuted here; no speedup is asserted.


### P7-650 validation follow-up

- GitHub Actions run #5908 for commit `ac55a137` completed with conclusion `failure`.
- The run exposed one failed `test` job, but the GitHub API returned no job steps and the log artifact URL returned 404. The failure cause is therefore unknown; it must not be attributed to the P7-650 code without logs.
- A local clone/test attempt was blocked because this execution environment could not resolve `github.com`. Exact-HEAD `gofmt`, `go test ./...`, `go test -race ./...`, `go vet ./...`, and benchmarks remain unverified.


## P7-651 — Structured dependency path interning (2026-12-05)

- Visited keys now use node ID plus uint32 path ID rather than a formatted string representation of []string.
- Added parent-linked path interning; paths are materialized only when output source references are created.
- The path pool is reused across roots in a batch and logically reset between batch calls to avoid unbounded retention.
- Added path interning, reconstruction, parity tests, and nested-path benchmarks.
- Formatting, unit tests, race, vet, and benchmark remain unexecuted in this environment; no speedup is asserted.


### P7-651 validation follow-up

- GitHub Actions run #5920 for commit `8502f5a6` completed with conclusion `failure`; the `test` job failed.
- GitHub returned no job steps and the job log artifact was unavailable, so the failure cause cannot be established from the available evidence.
- This result is recorded as an unresolved CI failure, not as proof of a P7-651 regression. Exact-HEAD formatting, tests, race, vet, and benchmark measurements remain unverified.


## P7-652 — Structured lineage path differential stress coverage (2026-12-05)

- Added 40-seed deterministic randomized DAG parity tests for the structured path-ID traversal.
- Added cross-batch workspace reuse regression coverage for different graph/path inputs.
- Added deep-path benchmark comparisons at 2, 8, and 32 path segments with 64 output roots.
- Validation remains pending: gofmt, full tests, race, vet, and benchmarks have not run locally. Prior CI test logs were inaccessible, so the cause of the existing failure remains unknown.


### P7-652 validation follow-up

- GitHub Actions run #5927 for commit `3e473794` completed with conclusion `failure`; the `test` job failed.
- The GitHub API again returned no job steps and no job log URL, so the cause remains unidentifiable from available CI data.
- No local Go toolchain execution was performed. The new randomized tests and benchmarks are committed but not verified as passing.

## P7-653 — Dense node-slot dependency traversal (2026-12-05)

- Added a batch-local graph index (string lookup key to uint32 slot) and indexed adjacency arrays.
- Replaced string node IDs in BFS states and visited keys with dense integer slots while preserving interned path IDs.
- Added regression coverage for lookup keys differing from node record IDs, missing destinations, and edge ordering; randomized DAG parity coverage remains in place.
- CI now writes go test -json ./... output to /tmp/go-test.json and uploads it immediately after the test step with if: always().
- The formatter step retains the prior gofmt -w . behavior. No local Go test execution or benchmark measurement is available; CI logs remain unavailable through the current API.

### P7-653 CI follow-up

- GitHub Actions run #5937 for commit c38a5427 completed with failure in the test job.
- The jobs endpoint returned no step summaries or log URL; the run-artifacts endpoint returned an empty artifact list, and the job-log endpoint returned 404. The failure stage and cause therefore remain unknown.
- The workflow now has an always-run JSON test-report upload step, but this run did not expose an artifact through the available API. Continue treating exact-HEAD validation as pending.

## P7-654 — Dense traversal stress coverage (2026-12-05)

- Added high-fan-out/shared-DAG differential coverage with 32 roots, 48 branches per root, and two shared terminal nodes.
- Added a 512-edge deep-chain differential test and complete path-length assertion.
- Added high-fan-out benchmarks at 8, 32, and 128 branches across 16 roots.
- No local Go execution is available; exact-HEAD gofmt, tests, race, vet, and benchmark results remain unverified. CI diagnostics from the previous batch remain unavailable.

### P7-654 CI follow-up

- GitHub Actions run #5944 for commit 4c70b411 completed with failure in the test job.
- The jobs endpoint again returned no step summaries and no log URL. The workflow's test-report artifact has not yet been confirmed available; the cause of the failure remains unknown.
- The newly added stress tests are committed but cannot be represented as passing until a test report or successful run is available.

## P7-655 — Reusable immutable graph index (2026-12-05)

- Added `buildTableColumnDependencyRowsWithGraphIndex` to reuse a dense graph index across root batches without rebuilding string-key and adjacency indexes.
- The existing map-based helper now builds an index and delegates to the indexed traversal path.
- Added a two-batch differential test using one index and one workspace; verifies output parity and path-pool isolation.
- Added benchmarks for index construction only, pre-indexed traversal, and combined index-plus-traversal.
- The graph index is an immutable snapshot; callers must rebuild after graph mutation. Workspaces are mutable and not safe for concurrent sharing.
- No local Go execution is available. Tests, gofmt, race, vet, and benchmarks remain unverified; prior CI failures still lack accessible step logs.

### P7-655 CI follow-up

- GitHub Actions run #5952 for commit `24c3106f` completed as failure approximately four seconds after it was created.
- The run reports a completed `test` job, but the jobs API exposes neither step summaries nor a log URL; the run exposes no artifacts. This is insufficient to identify a Go test, formatting, fuzz, vet, or race failure.
- The unusually short run duration suggests the failure may have occurred before useful step execution, but that is not established. Treat CI validation as blocked by missing diagnostics rather than attributing the failure to the P7-655 changes.

## P7-656 — Dense source identities (2026-12-05)

- Added `sourceColumnIDs` to the batch-local dense graph index and changed `seenSources` to integer-key generation stamps.
- Replaced `seenReferences` string keys with a structured comparable key containing `PlanNodeID`, `ColumnName`, and interned `PathID`. This exactly reflects `lineageDependencyIdentity` semantics and excludes `NodeID` and `Operation` as before.
- Terminal fallback `SourcePath` is interned before identity lookup, retaining path-sensitive identity behavior.
- Added differential tests for same-plan/path deduplication, cross-plan separation, and terminal fallback paths. Added a 24-root/96-source benchmark.
- No local Go toolchain execution is available. Formatting, tests, race, vet, and benchmarks remain unverified; CI run #5952 exposed no logs, steps, or artifacts.

### P7-656 CI follow-up

- GitHub Actions run #5960 for commit `92e784d4` completed as failure roughly four seconds after creation.
- The run again exposes a completed `test` job but no step summaries, logs URL, or artifacts. The failure stage and cause remain unconfirmed; it is not valid to attribute the failure to the P7-656 code based on the available metadata.

## P7-657 — Appendable dependency result batches (2026-12-05)

- Added `appendTableColumnDependencyRowsWithGraphIndex(dst, roots, graph, workspace)` for callers that want to reuse output storage across successive root batches.
- Existing `buildTableColumnDependencyRowsWithGraphIndex` delegates to the append helper with a nil destination, preserving its existing behavior.
- The new test verifies pre-existing destination prefix preservation, same backing-array reuse, reference parity for two batches, and no path-state leakage.
- Added a 32-root/64-fan-out benchmark comparing allocating and reusable result buffers. No benchmark result is available yet.
- Local gofmt, unit tests, race, vet, and benchmark execution remain unverified; recent CI runs still expose no useful logs or artifacts.


### P7-657 CI follow-up

- GitHub Actions run #5968 for commit `14046836` failed about three seconds after creation.
- The `test` job again has no exposed step list or logs URL, and the run has no artifacts. The failure point remains unknown; no code-level cause is established.


## P7-658 — Indexed lineage subgraph extraction (2026-12-05)

- The indexed SubgraphForOutputs path now traverses stable-slot forward adjacency directly instead of rebuilding a temporary string-keyed adjacency map.
- Root selection preserves caller order and existing validation behavior; reachability uses stable slots and output slices are pre-sized.
- Result nodes and edges retain source-snapshot order and are deep-cloned so returned data does not alias the immutable index snapshot.
- Added parity, invalid-selection, shared-dependency, detached-result tests, and a map-reference versus indexed-slots benchmark on a 1,024-node chain.
- Exact-HEAD gofmt, tests, race, vet, and benchmark remain unexecuted. Recent Actions runs expose no steps, logs, or artifacts; no pass or speedup is claimed.


## P7-659 — Patched-index subgraph parity and tombstone lifecycle (2026-12-05)

- Added differential tests for indexed SubgraphForOutputs after a patch removes a node, adds a replacement node, and adds a new dependency edge.
- Verified removed nodes disappear from the stable-slot lookup while their old slots remain explicit tombstones.
- Verified indexed extraction matches the map-based reference both before and after CompactStableSlots; checked tombstone remapping to -1 and both stable-slot validators.
- Added a repeated 12-revision delete/insert test to catch stale-slot traversal and adjacency reuse errors.
- Exact-HEAD gofmt, tests, race, vet, and benchmark have not been run in this environment. CI diagnostics remain unavailable; no passing result is claimed.


## P7-660 — Indexed before/after impact subgraphs (2026-12-05)

- Added BuildTableLineageGraphIndexImpactSubgraph to calculate graph diffs and extract affected-output closures directly through initialized lineage indexes.
- The indexed path uses stable-slot adjacency for both snapshots, preserving affected-output ordering and including outputs added or removed between snapshots.
- Added differential parity coverage against the existing graph-based impact API, added/removed output coverage, nil-index validation, and snapshot-detachment assertions.
- Exact-HEAD gofmt, tests, race, vet, and benchmark remain unexecuted in this environment; no passing test result or measured speedup is claimed.


## P7-661 — Reverse-index affected-output queries (2026-12-05)

- Added `TableLineageGraphIndex.AffectedOutputsForNodes`, which walks reverse stable-slot adjacency from one or more source/intermediate node IDs and returns all dependent output names in snapshot root order.
- Duplicate query IDs are deduplicated; empty input, empty IDs, unknown/removed IDs, and uninitialized indexes return errors.
- Added tests for shared upstream dependencies, multiple roots, root self-matches, tombstones, slot compaction, and invalid inputs.
- Exact-HEAD formatting, unit tests, race tests, vet, and benchmarks have not been executed in this environment; no passing result or performance claim is made.


## P7-662 — Batched changed-node impact extraction (2026-12-05)

- Added `TableLineageGraphIndex.ImpactSubgraphForNodes` and `TableLineageNodeImpact` to combine one reverse reachability pass with one indexed multi-output subgraph extraction for a batch of changed source/intermediate nodes.
- The result includes a detached copy of the requested node IDs, affected output names in snapshot root order, and the affected output dependency closure. Nodes with no dependent output produce an empty subgraph rather than an error.
- Added tests for overlapping changes, shared dependency paths, indexed subgraph parity, caller-slice isolation, empty impact, and invalid batches.
- Formatting and Go test execution against this exact HEAD remain unavailable in this environment; CI jobs are still failing without exposed step logs. No test-pass or speedup claim is made.


## P7-663 — Snapshot reconciliation with impact result (2026-12-05)

- Added `TableLineageGraphIndex.ApplyGraphSnapshotWithImpact`, a single transition API that reconciles an immutable index to a target graph and returns the new index together with the before/after dependency subgraphs affected by that transition.
- Refactored indexed impact extraction to accept a precomputed `TableLineageGraphDiff`; the new transition path reuses the diff produced during snapshot reconciliation instead of diffing the same snapshots a second time.
- Added tests for parity with the standalone impact builder, exact target snapshot application, base snapshot immutability, no-op transitions, and nil receivers.
- Formatting and Go tests remain unverified in this environment; CI diagnostics have not yet exposed actionable step logs.


## P7-664 — Multi-revision impact aggregation (2026-12-05)

- Added `BuildTableLineageGraphRevisionImpact` to summarize two or more adjacent immutable graph indexes as one impact window.
- The aggregate output set is a deterministic first-seen union across transitions. The result retains every per-transition `TableLineageGraphDiff`, preserving intermediate output additions/removals and preventing an add-then-remove sequence from being silently collapsed into a no-op.
- The aggregate also extracts affected output closures from the first and final snapshots, filtering each side to outputs that exist in that snapshot.
- Added tests for a three-revision sequence with output addition/removal, deterministic affected-output ordering, preservation of transition diffs, and invalid input handling.
- Formatting and Go test execution remain unverified in this environment; recent GitHub Actions runs fail without exposed step logs.


## P7-665 — Multi-revision differential coverage and benchmark (2026-12-05)

- Added deterministic randomized differential coverage over 40 scenarios, each containing 2–8 indexed revisions and 1–18 outputs. The test independently recomputes every adjacent index diff, reconstructs the stable first-seen affected-output union, and checks first/final indexed subgraphs against reference extraction.
- Added `BenchmarkBuildTableLineageGraphRevisionImpact` using 12 revisions × 500 outputs and allocation reporting. Benchmark numbers are not yet available because Go execution is unavailable in this environment.
- Formatting and Go test execution remain unverified; recent GitHub Actions failures expose no step logs.


## P7-666 — Separate touched impact from net endpoint impact (2026-12-05)

- Extended `TableLineageGraphRevisionImpact` with `FinalStateDiff` and `FinalStateAffectedOutputs`. `AffectedOutputs` continues to represent the union of outputs touched at any intermediate transition; the new fields report only the net change from the first to the last snapshot.
- This distinguishes a transient add/update that is later reverted from a true endpoint change, allowing callers to choose conservative reprocessing (touched set) or endpoint reconciliation (net set) without losing transition history.
- Added tests for exact revert-to-origin (non-empty touched set, empty net diff) and a genuinely changed endpoint pair checked against `DiffTableLineageGraphIndexes`.
- Go formatting/tests and benchmark execution remain unverified; CI currently has no usable failure-step logs.


## P7-667 — Compact revision impact summaries (2026-12-05)

- Added `TableLineageGraphRevisionImpactSummary` and `CompactTableLineageGraphRevisionImpact` as an explicit lossy projection for callers that need scheduling metadata without retaining full before/after graph closures and every transition diff.
- The compact result retains transition count, touched outputs, net affected outputs, and transient-only outputs (touched during the window but absent from the endpoint net-change set).
- Returned output slices are detached from the source impact. Added tests for mixed transient/net outputs, no transient outputs, empty input, and slice ownership.
- Full Go validation remains unavailable; the current Actions workflow has not yielded actionable step logs.


## P7-668 — Per-output revision spans and lifecycle classification (2026-12-05)

- Added `TableLineageGraphRevisionSpans` to project multi-revision impact into ordered per-output spans.
- Each span reports zero-based first/last revision indexes, endpoint presence, touched transition indexes, and lifecycle classification (`added`, `removed`, `changed`, or `transient`).
- The projection preserves the impact's first-seen output order and returns detached transition-index slices.
- Added tests for endpoint classifications, repeated touches, empty impact, and slice ownership.
- Exact-HEAD gofmt, unit tests, race, vet, and benchmarks remain unverified; no passing result or performance claim is made.


## P7-690 — Per-operation physical mapping coverage (2026-12-05)

- Added `SummarizeTablePhysicalMappingsByOperation` to report exact, candidate, ambiguous, and unmapped physical iterator occurrences for each logical operation.
- The result also includes the sorted union of candidate logical plan-node IDs, allowing consumers to distinguish ambiguity local to one operation from ambiguity elsewhere in a fused iterator.
- Exact mapping remains restricted to a single logical operation mapped to one plan node; a one-candidate operation inside a fused iterator remains a candidate.
- Added tests for mixed mapping statuses, deterministic ordering, unmapped operations, empty snapshots, and detached result ownership.
- Exact-HEAD formatting, Go tests, race, vet, and benchmarks remain unverified in this environment.


## P7-691 — Bidirectional physical/logical mapping index (2026-12-05)

- Added `BuildTablePhysicalLogicalMappingIndex`, exposing both physical-to-logical and logical-to-physical lookup directions from one execution snapshot.
- Each relationship preserves the logical operation and mapping confidence. Multiple candidates are marked ambiguous; fused iterators are not upgraded to exact attribution.
- Physical-side results retain unmapped operations. Lookup methods return detached slices, and results are sorted deterministically.
- Invalid empty/duplicate physical IDs and empty operation/logical IDs fail explicitly.
- Exact-HEAD gofmt, Go tests, race, vet, and benchmarks remain unverified; no passing result is claimed.


## P7-692 — Versioned physical-plan snapshots (2026-12-05)

- Added structural physical-plan snapshots that exclude runtime counters and preserve physical iterator IDs, kinds, logical operation/node candidates, and mapping status.
- Added capture and append-only version storage with explicit parent-version lineage. Parent existence and unique version IDs are validated.
- Snapshot insertion, lookup, and enumeration deeply clone nested node data to prevent caller mutation; children are returned lexically and versions in insertion order.
- Added tests for validation, deterministic capture time, branching version history, ordering, and deep-copy isolation.
- Exact-HEAD gofmt, unit tests, race, vet, and benchmarks remain unverified; no passing result is claimed.


## P7-693 — Physical execution plan structural diff (2026-12-05)

- Added `DiffTablePhysicalPlanSnapshots` with deterministic added, removed, and changed physical-node records.
- Same-ID node comparisons detect iterator, logical-operation-set, per-operation mapping, mapping-confidence, and flattened logical-node-ID changes; ordering-only changes are ignored.
- Runtime counters and capture timestamps do not affect structural diffs.
- Added conservative identity-change hints for unique removed/added pairs with identical structural signatures. These hints do not replace the underlying added/removed records and are not proof of runtime object continuity.
- Diff payloads are detached from input snapshots. Tests cover structural changes, identity hints, no-op comparisons, ordering, timestamps, detachment, and invalid snapshots.
- Exact-HEAD gofmt, unit tests, race, vet, and benchmarks remain unverified; no passing result is claimed.


## P7-694 — Cross-version logical/physical correlation (2026-12-05)

- Added `CorrelateTablePhysicalLogicalVersions`, using logical node ID plus operation as the correlation key instead of assuming physical iterator IDs are stable.
- Reports stable, relocated, added, and removed physical realizations with deterministic physical ID lists and mapping confidence from both versions.
- Ambiguous mappings remain ambiguous; candidate mappings are never upgraded. Fused iterators are correlated per logical operation.
- Added coverage for physical identity replacement, stable realizations, added/removed logical operations, fused mappings, ambiguity preservation, and invalid snapshots.
- Exact-HEAD gofmt, unit tests, race, vet, and benchmarks remain unverified; no passing result is claimed.


## P7-695 — Physical-plan change impact analysis (2026-12-05)

- Added `AnalyzeTablePhysicalPlanImpact` to connect structural physical-plan diffs with before/after per-output column-lineage graphs.
- Maps added, removed, and changed physical iterators back to logical plan-node candidates.
- Propagates impact through output-to-input lineage edges and classifies direct root-operator impact separately from indirect dependency impact.
- Reports ambiguous/unmapped physical IDs explicitly; shared dependencies can impact multiple outputs without duplicating an output record.
- Added tests for direct/indirect/mixed impact, ambiguous and unmapped mappings, duplicate outputs, and malformed graphs.
- Exact-HEAD gofmt, unit tests, race, vet, and benchmarks remain unverified; no passing result is claimed.


## P7-696 — Column-level incremental recompute decisions (2026-12-05)

- Added `BuildTableColumnIncrementalRecomputePlan` to combine before/after column-lineage graph fingerprints with P7-695 physical-plan impact.
- Emits deterministic per-output decisions: recompute, reuse_candidate, review_required, and removed.
- New outputs and changed lineage fingerprints are recomputed; physical-plan impact forces recomputation; unchanged outputs with no attributed impact are only reuse candidates, not authorized cache hits.
- Unresolved physical mappings conservatively place all surviving outputs into review_required because attribution cannot be established safely.
- Fingerprints canonicalize node and edge storage order before SHA-256; graph IDs remain part of the fingerprint.
- Added tests for added/removed/unchanged/impacted outputs, unresolved mapping review, storage-order stability, and invalid graphs.
- Exact-HEAD gofmt, unit tests, race, vet, and benchmarks remain unverified; no passing result is claimed.


## P7-697 — Shared incremental execution DAG and staged scheduling (2026-12-05)

- Added `BuildTableIncrementalExecutionSchedule`, converting P7-696 output-column recompute decisions and after-version lineage graphs into a deterministic DAG schedule.
- Reverses output-to-input lineage edges into input-before-consumer execution dependencies and groups ready tasks into parallelizable stages.
- Deduplicates shared plan nodes across output graphs and records all dependent output names on the shared task.
- Schedules only recompute outputs; reuse candidates, review-required outputs, and removed outputs remain separately visible and are not dispatched.
- Rejects missing graphs, duplicate outputs, conflicting operation identities for a shared plan node, malformed graphs, and dependency cycles.
- Added tests for shared dependency deduplication, stage order, output partition preservation, cycle detection, identity conflicts, and missing graph errors.
- Exact-HEAD gofmt, unit tests, race, vet, and benchmarks remain unverified; no passing result is claimed.


## P7-698 — Incremental execution run lifecycle (2026-12-05)

- Added a concurrency-safe in-memory run controller for P7-697 schedules, with unique caller-supplied Run IDs.
- Added task states pending, ready, running, succeeded, failed, skipped, and cancelled; run states pending, running, succeeded, failed, and cancelled.
- `ClaimReadyTask` atomically claims one ready task, preventing duplicate claims across concurrent workers.
- `CompleteTask` releases dependents only after all dependencies succeed. Failure skips transitive pending/ready descendants while independent branches may finish.
- Added cancellation, late-completion rejection, attempt counters, timestamps, and detached serializable snapshots.
- Added tests for dependency release, concurrent unique claims, failure propagation, independent branch completion, and cancellation.
- Persistence, process-restart restore, lease recovery, distributed coordination, and durable exactly-once execution are not implemented in this phase.
- Exact-HEAD gofmt, unit tests, race, and vet remain unverified; no passing result is claimed.


## P7-699 — Execution checkpoints and recovery (2026-12-05)

- Added `TableIncrementalExecutionRunStore` with Save/Load contract and a concurrency-safe in-memory reference store.
- Added `Checkpoint` to persist a detached, consistent run snapshot under the run transition lock.
- Added SHA-256 schedule fingerprints to run snapshots and restore-time checks for schedule structure and before/after version IDs.
- Added `RestoreTableIncrementalExecutionRun` to rebuild task indexes and dependency edges from a checkpoint and the exact schedule.
- Running tasks are not automatically replayed: restore rejects them by default. Explicit `RecoverRunningTasks` moves them back to Ready while preserving attempts; this is at-least-once and requires idempotent/fenced task effects.
- Added tests for checkpoint continuation, interrupted-task recovery policy, schedule mismatch, and detached memory-store snapshots.
- The in-memory store is not process-durable. Database/log-backed persistence, leases, automatic retries, and distributed exactly-once remain future work.
- Exact-HEAD gofmt, unit tests, race, and vet remain unverified; no passing result is claimed.


## P7-700 — Validate persisted execution snapshot invariants (2026-12-05)

- Restore now validates run/task state combinations, task identity uniqueness, attempt counters, and execution timestamp invariants before rebuilding runtime indexes.
- Corrupt or internally contradictory snapshots are rejected rather than normalized into a runnable execution.
- Explicit Running-to-Ready recovery remains supported with its previous attempt and start timestamp preserved.
- Added regression coverage for contradictory run state, duplicate tasks, missing timestamps, and recovered task history.
- Exact-HEAD gofmt, unit tests, race, and vet remain unverified; no passing result is claimed.


## P7-701 — Atomic file-backed execution checkpoints (2026-12-05)

- Added a standard-library-only file implementation of `TableIncrementalExecutionRunStore`.
- Each run ID maps to a SHA-256-derived filename, avoiding path traversal and leaking no raw run IDs into paths.
- Checkpoints are JSON envelopes with an explicit format version and SHA-256 payload checksum.
- Saves validate snapshots, write a mode-0600 temporary file in the target directory, sync it, atomically rename it, and sync the directory.
- Loads enforce a 64 MiB size ceiling, verify envelope version/checksum/run ID, validate snapshot invariants, and return detached task data.
- Added round-trip, detached-load, corrupt-checksum, unsupported-version, missing-file, and invalid-snapshot tests.
- Cross-process coordination and Windows replacement semantics are not claimed. Exact-HEAD CI remains pending; no passing test result is claimed.


## P7-702 — End-to-end file checkpoint recovery and state invariants (2026-12-05)

- Extended file-store round-trip coverage to restore a run from disk and claim the next dependency-ready task.
- Tightened aggregate run-state validation: a succeeded run cannot contain skipped tasks, a pending run cannot contain only terminal tasks, and a failed run cannot also contain cancelled tasks.
- Added regression cases for contradictory terminal aggregate states.
- GitHub Actions runs are failing immediately and the available job-log endpoint is not returning decoded logs; exact-HEAD compilation and test results remain unknown.


## P7-703 — Revisioned checkpoint compare-and-swap (2026-12-05)

- Added version-2 checkpoint envelopes with a monotonically increasing revision while retaining version-1 read compatibility.
- Added `LoadVersioned` and `SaveIfRevision` optimistic concurrency APIs.
- Existing `Save` advances the revision when replacing a checkpoint.
- Added stale-write rejection and concurrent same-instance writer regression tests.
- Concurrency guarantee is scoped to a single store instance; cross-process locking is not implemented.
- Exact-HEAD CI status is pending and no passing result is claimed.


## P7-704 — Cross-instance checkpoint locking (2026-12-05)

- Added per-run exclusive lock files around file-store load and save operations.
- Revision compare-and-swap now coordinates separate store instances and cooperating local processes on filesystems with atomic exclusive creation.
- Lock waits are bounded; stale locks are not automatically reclaimed and require operator inspection.
- Added concurrent independent-instance regression coverage.
- Network filesystem behavior and exact-HEAD CI remain unverified.


## P7-705 — Checkpoint history and revision restore (2026-12-05)

- File-store saves now archive immutable, checksummed revision envelopes by RunID and revision.
- Added LoadRevision, ListRevisions, and RestoreRevision; rollback publishes a new revision and never rewinds the counter.
- Archive writes are idempotent for identical retry payloads, covering a history-written/latest-publish-failed recovery window.
- Added tests for history enumeration, historical snapshot reads, rollback, monotonic revision numbering, and RunID isolation.
- History is append-only in this phase; automatic retention/pruning is deferred.
- Exact-HEAD CI remains to be confirmed; no test pass is claimed.


## P7-706 — Checkpoint integrity audit and retention (2026-12-05)

- Added Audit to validate the latest checkpoint and all retained historical snapshots, including payload invariants and latest-revision presence.
- Added explicit PruneHistory retention by revision count. It validates all history before deletion, protects the latest published revision, and syncs the history directory.
- ListRevisions now validates decoded snapshots, not only envelope checksums.
- Added tests for retention, audit after pruning, invalid retention settings, and corruption preventing deletion.
- Retention is explicit and count-based. Time-based policies, compression, full crash recovery and stale-lock tooling remain pending.
- CI remains failing without retrievable job logs; exact-HEAD test success is not claimed.


## P7-707 — Crash artifact inspection and cleanup (2026-12-05)

- Added read-only InspectRecovery to report lock markers and recognized temporary files for a run.
- Added CleanupTemporaryFiles to remove only regular checkpoint/history temp files older than a caller-supplied threshold, under the per-run lock.
- Cleanup never removes latest/history snapshots, recent temp files, or lock markers; it rejects non-positive thresholds.
- Added regression tests for artifact discovery, stale temporary cleanup, recent-file preservation, and snapshot preservation.
- Stale-lock liveness inference, partial-publication repair, time-based history retention, and filesystem fault injection remain future work.
- CI status remains unresolved: latest Actions runs fail without retrievable job logs, so no test pass is claimed.


## P8-01 — CI reliability and parser fuzzing (2026-12-05)

- Fixed the Go formatting step to recursively pass actual Go source files to gofmt instead of the repository directory.
- Enabled pipefail for the JSON unit-test pipeline so test failures cannot be masked by tee.
- Added FuzzParserDoesNotPanic with valid, malformed, invalid-UTF-8, nested, type, and section seeds; fuzz inputs are capped at 64 KiB.
- Added a one-minute parser fuzz campaign to GitHub Actions.
- The change is committed, but CI is not yet verified. Previous jobs failed without retrievable logs; the next run on the corrected workflow is required before claiming success.


## P8-02 — Record type field grammar (2026-12-05)

- Fixed record type parsing so each field requires an explicit `= type-expression`; previously `type [A]` silently produced a nil field type.
- Added diagnostics for missing equals signs and missing field types, while preserving commas and closing brackets for recovery.
- Added negative and recovery regression tests, including preservation of later valid fields.
- The shared implementation also enforces this syntax in table row record types.
- Exact-HEAD CI remains pending; no local test pass is claimed.

## P8-03 — Record type field recovery (2026-12-05)

- Fixed record-type parsing after an explicit field assignment whose type expression is missing.
- A comma, closing bracket, or EOF immediately after `=` now produces a targeted diagnostic without consuming the enclosing delimiter.
- Added record-type and table-row-type regressions proving that later valid fields remain in the AST.
- Added a closing-bracket regression proving that a missing field type does not trigger a secondary false missing-bracket diagnostic.
- Exact-HEAD CI is pending; no local test pass is claimed.

## P8-04 — Function type annotation recovery (2026-12-05)

- Added delimiter-aware recovery for missing function parameter and return type annotations.
- Missing parameter names no longer consume the following `as` keyword or parameter-list delimiters.
- Missing `as` before a parameter type is diagnosed while preserving the type token and subsequent parameters.
- Trailing parameter commas now produce a targeted diagnostic without losing the closing parenthesis or return type.
- Added regression tests for missing parameter types, missing `as`, missing return types, and trailing commas.
- Exact-HEAD CI is pending; no local test pass is claimed.

## P8-05 — Nested type delimiter recovery (2026-12-05)

- Introduced a shared delimiter-aware type parser helper for nested type annotations.
- Nullable type parsing now preserves commas and closing delimiters when its inner type is missing.
- List type parsing now preserves its closing brace when the item type is missing.
- Function type annotations use the shared helper, keeping recovery behavior consistent at the outer and nested levels.
- Added regression coverage for missing nullable inner types, nested function types, and missing list item types.
- Exact-HEAD CI is pending; no local test pass is claimed.

## P8-06 — Compound type dispatch and nesting (2026-12-05)

- Expanded `parseType` dispatch so list, record, table, nullable, and function forms enter the compound-type parser recursively instead of being consumed as primitive names.
- Added record/table fixtures containing nested function and nullable types, plus list-of-nullable composition.
- Added a parser-depth regression for deeply nested nullable types.
- Expanded parser fuzz seeds with valid and malformed nested compound type combinations.
- Exact-HEAD CI is pending; no local test pass is claimed.

## P8-07 — Type-value depth and AST span invariants (2026-12-05)

- Routed the `type` expression prefix through `parseType`, so first-class type values share the same recursion-depth guard as nested type annotations.
- Added exact and containment checks for source spans across TypeValueExpr, TableType, RecordType, record fields, and nested FunctionType parameters.
- Added a depth regression specifically for a deeply nested first-class type value, plus a matching fuzz seed.
- Existing recursive type parsing remains bounded by the shared parser depth counter; this milestone does not claim complete grammar conformance.
- Exact-HEAD CI and local Go test execution remain unverified.

## P8-08 — Shared depth-limit recovery boundaries (2026-12-05)

- Confirmed expression and type parsing share the same parser depth counter and both restore it with deferred decrement.
- Centralized the maximum-depth diagnostic and introduced a common recovery-boundary predicate.
- When the depth limit is reached, expression and type recovery now preserve commas, semicolons, closing parentheses/brackets/braces, and EOF for the enclosing production instead of consuming them.
- Added direct regression tests for both parser entry points and for depth-counter restoration after nested parses.
- Exact-HEAD CI and local Go test execution remain unverified.

## P8-09 — Missing-expression and delimiter recovery (2026-12-05)

- Expression-prefix recovery now preserves enclosing delimiters and clause terminators (in, then, else, otherwise, and catch) instead of consuming them as unexpected expressions.
- Identifier recovery uses the same boundary policy, preventing a missing field/identifier from swallowing a closing delimiter.
- Added regression cases for trailing list/invocation/record commas, a missing if branch, and a missing let value; tests assert parser progress to EOF and stable diagnostic counts.
- Added the malformed forms to parser fuzz seeds.
- Exact-HEAD CI and local Go test execution remain unverified.

## P8-10 — Explicit error-expression nodes and diagnostic stability (2026-12-05)

- Parser expression recovery now emits an explicit invalid-syntax AST node rather than disguising malformed syntax as an ordinary literal. P8-11 clarifies that this node must be distinct from the executable M `error` expression.
- Added regression assertions for recovered list elements, invocation arguments, and missing `if` branches, including source-span sanity and diagnostic presence.
- Added repeat-parse checks that diagnostic count, order, message, and span remain deterministic for malformed record input.
- Expanded fuzz seeds for consecutive separators and missing conditional branches.
- Local Go tests and exact-HEAD CI remain unverified.


## P8-11 — Separate parser recovery nodes from M error expressions (2026-12-05)

- Added `ast.InvalidExpr` as the dedicated marker for malformed source recovered by the parser; `ast.ErrorExpr` remains reserved for the valid M `error` expression.
- Updated parser recovery and regression tests to produce and assert `InvalidExpr`.
- Updated type inference to classify invalid syntax as `TypeUnknown` without manufacturing secondary type diagnostics.
- Updated the evaluator to return `ErrInvalidSyntaxExpression` when an invalid syntax node reaches execution, rather than converting it into a catchable M `MError`.
- Added cross-stage tests proving malformed conditional syntax is rejected distinctly while `error null` retains its M error semantics.
- Static inspection completed; local Go tests and exact-HEAD CI remain unverified.


## P8-12 — Syntax-aware program execution boundary (2026-12-05)

- Added `ast.Program.HasSyntaxErrors`, populated by the parser for both expression programs and section documents.
- Added `Evaluator.EvaluateProgram`, which refuses to execute a program carrying parser diagnostics, preventing callers from accidentally discarding the diagnostic slice and executing a partially recovered AST.
- Added explicit errors for syntax-damaged programs and programs without a top-level expression. Section-document evaluation remains separate.
- Added parser and runtime regression tests, including a malformed unselected conditional branch to verify rejection occurs before lazy branch evaluation.
- Static inspection completed; local Go tests and exact-HEAD CI remain unverified.

## P8-13 — Consolidate syntax-safe program evaluation (2026-12-05)

- Removed the duplicate `Evaluator.EvaluateProgram` declaration that conflicted with the pre-existing section-aware implementation.
- Kept one document-level entry point for both expression and section documents; it rejects `Program.HasSyntaxErrors` before cloning or publishing lazy runtime values.
- Standardized nil/empty document failures on `ErrProgramHasNoExpression`.
- Added expression-document and section-document regressions proving parser diagnostics cannot be discarded to execute recovered syntax.
- Exact-HEAD formatting, unit tests, race, vet, and CI remain unverified; no passing result is claimed.

## P8-14 — Section visibility and host-scope conformance (2026-12-05)

- Added source-level coverage proving cross-section reads cannot access non-shared members.
- Added host-scope fallback and local-member shadowing coverage.
- Confirmed by static code inspection that these behaviors use the existing lazy export boundary and lexical parent environment; new tests are committed but not executed locally.
- Exact-HEAD gofmt, tests, race, vet, and CI remain unverified.

## P8-15 — Section graph preflight and failure isolation (2026-12-05)

- Added explicit program-shape and section-declaration error sentinels.
- Added whole-document preflight before runtime scope construction, including duplicate names and typed-nil member expressions.
- Added regressions for mixed expression/section documents, malformed later sections, nil later sections, and unchanged host-environment local names after preflight failure.
- A previous exact-HEAD Actions run failed, but its job log artifact was unavailable; a retry was requested. P8-15 exact-HEAD CI and test results remain pending.


## P8-15 validation update (2026-12-05)

- GitHub Actions reported failure for the P8-15 document commit as well as the prior P8-14 document commit. The job log download endpoint returned a missing artifact and job-step summaries were empty, so the failing command cannot be attributed from available evidence.
- A retry was requested for the P8-15 workflow. An additional typed-nil member-expression regression was committed after that workflow run; therefore it is not covered by the retry unless a new run is triggered for the latest HEAD.
- Do not treat the workflow as passing. Run local `gofmt`, `go test ./...`, `go vet ./...`, and `go test -race ./...` or obtain a successful exact-HEAD Actions run before proceeding on test confidence.

## P8-16 — Section document conformance and CI repair (2026-12-05)

- Static inspection found and removed an unused `errors` import in `runtime/section.go`, a definite Go compile blocker that plausibly contributed to the previous CI failures; unavailable logs prevent attributing the historical failure with certainty.
- Direct `EvaluateSection` now uses the same typed-nil expression guard as whole-document preflight.
- Added empty-section export and source-order duplicate-section diagnostic regressions.
- Fresh exact-HEAD Actions results and local Go test/vet/race results remain unverified. No passing claim is made.

## P8-17 — M section visibility and global introspection (2026-12-05)

- Corrected the prior incorrect assumption that qualified `SectionName!Member` access is limited to shared members. The M specification permits qualified access to all members; `shared` enables unqualified cross-section lookup.
- Section records now expose all members for qualified access and `#sections`; shared export records remain limited to shared members.
- Added lazy program-scope bindings for unique shared names, deterministic ambiguity errors for duplicate shared names, and `#sections` / `#shared` intrinsic lookup from member expressions.
- Added regressions for qualified private-member access, unqualified shared lookup, local shadowing, lazy ambiguous shared failures, and global introspection.
- Exact-HEAD Actions continues to complete with no steps/logs/artifacts; source tests have not been executed in this environment. No pass claim is made.

## P8-18 — Host globals in #shared (2026-12-05)

- `#shared` now includes visible names from the caller-provided environment as well as section-shared members.
- Host lexical scopes are traversed nearest-first; a nearer host binding shadows an ancestor binding of the same name.
- Host values remain lazy: `#shared` record construction does not force host thunks.
- A collision between a host global and a section-shared member returns `ErrAmbiguousGlobalBinding` only when the global name is forced. Duplicate section-shared definitions retain `ErrAmbiguousSharedMember`.
- Added regressions for lazy host binding exposure and host/shared collisions.
- Exact-HEAD Actions still produces completed failed jobs with no steps/logs/artifacts; no Go test execution is confirmed.

## P8-19 — Isolated section qualifier namespace (2026-12-05)

- Section names are now stored under an internal, non-source-addressable binding key rather than sharing the ordinary global identifier namespace.
- `SectionName!Member` resolves through that dedicated namespace, so a section name can coexist with a host global or a shared member of the same spelling.
- Removed the earlier workaround that excluded host globals matching section names from the shared registry.
- Added regressions for section/host name collisions and section/shared-member name collisions, covering both qualified and unqualified access.
- Exact-HEAD Actions remains unverified because jobs report failure without steps, logs, or artifacts; local Go test execution is unavailable.

## P8-20 — Linked document runtime (2026-12-05)

- Added `LinkedDocument`, `Evaluator.EvaluateLinkedDocument`, and `LinkDocuments` APIs.
- Linked-document evaluation snapshots the caller's visible lexical binding tables and AST; section members remain lazy and linked exports contain only section-shared members.
- Linking composes export thunks without forcing them and rejects duplicate export names with `ErrAmbiguousSharedMember`.
- Added regression coverage for private-member exclusion, host thunk laziness during evaluation and linking, multi-document composition, duplicate exports, captured host scope, embedded linked-document reuse, and expression-document rejection.
- Existing `EvaluateProgram` behavior is preserved: its public result remains the legacy section view, while the shared/global and section-only export records are internal evaluation results.
- CI has no usable step summaries or logs; local Go tests, vet, race, fuzz, and gofmt have not been verified. No test-pass claim is made.

## P8-21 — Linked document lifecycle and evaluation graph (2026-12-05)

- Added cross-document lazy-cycle regression; the same EvaluationContext is forwarded through linked-record field access and the cycle must resolve to `ErrCyclicThunk`.
- Added repeated-link memoization regression, proving that multiple linked wrappers preserve the original export thunk identity.
- Added cancellation and nested host-scope shadowing regressions for linked exports.
- These tests remain unexecuted: Actions jobs fail before step summaries are available, and the local container cannot resolve `github.com` for a repository clone.

## P8-22 — Embedded linked-document values (2026-12-05)

- Added the host-side EmbeddedDocument handle and EmbedLinkedDocument validation API.
- Added EmbeddedDocument.Value to retrieve the shared export record without forcing members, plus Environment.DefineEmbeddedDocument for lexical installation.
- Added ErrInvalidEmbeddedDocument and tests for lazy access, private-member exclusion, nil handles, error propagation, and cancellation.
- This is intentionally not the M Embedded.Value standard-library intrinsic: Value still lacks a first-class embedded-document kind. P8-23 must audit Value operations before adding that language-level value.
- Tests are committed but unexecuted; Actions continues to fail without usable step logs, and local Go execution is unavailable.

## P8-23 — First-class embedded-document Value (2026-12-05)

- Added a distinct KindEmbeddedDocument tag and EmbeddedDocumentValue constructor/accessor.
- Embedded document Values delegate ordered field access, lazy field lookup, field count, and field enumeration to shared exports while preserving EvaluationContext and cancellation.
- Evaluator field selection and record projection recognize embedded-document values as opaque record-like values; structural equality compares them with ordinary records by ordered fields.
- Added tests for lazy forcing, private export isolation, identity handle access, invalid values, and cancellation.
- The M-level Embedded.Value(value, path) intrinsic is still not registered. Its host container and path grammar require an explicit contract; no guessed resolver has been added.
- Tests are committed but not executed. Compilation and exact-HEAD CI remain unverified.

### P8-23 continuation — Standard-library integration

- Embedded-document Values are now accepted by primitive/structural record type checks and Type.ForValue inference.
- Record standard-library operations use the shared-export backing record for field count, lazy field values, table conversion, reordering, transformation, and lazy field-or-default lookup.
- Added end-to-end regression coverage for Value.Is/As, Type.ForValue, and Record functions. Tests are committed but remain unexecuted pending a usable Go/Actions runner.
- ValueCodec continues to reject embedded handles as unsupported host values because their identity and lazy executable thunks are process-local; no unsafe flattening is performed.

### P8-23 continuation — Embedded metadata and handle safety

- Verified metadata and declared-type annotations coexist on KindEmbeddedDocument and survive Value.As / Value.RemoveMetadata without changing the underlying EmbeddedDocument handle.
- Added an explicit codec rejection regression for process-local embedded handles.
- Hardened all embedded record accessors against incomplete internal handles (handle exists but linked document is nil), with dedicated regression coverage.
- CI remains the validation gate; tests are committed but not claimed as passing until a runner executes them.

### P8-24 — Embedded record interoperability audit

- Extended record-like handling through Type.ForRecord, Error.Reason, Error.Message, Error.Detail, explicit error expressions, and try error-record conversion.
- Embedded error reasons now retain their shared-export field namespace rather than being wrapped or flattened.
- Added end-to-end regression coverage for embedded type descriptors, Error accessors, and try error Source.
- Corrected stale EmbeddedDocument API documentation. Validation remains blocked by Actions runs with missing step summaries/logs; tests are not claimed as passing.

## Latest continuation (2026-12-05)

- **P8-51 committed:** expanded nested lazy cancellation coverage to 24 concurrent live waiters sharing one takeover evaluation, plus three consecutive canceled owners followed by a successful retry. See `docs/P8-51.md` and `runtime/nested_lazy_concurrency_test.go`.
- Validation remains pending on an executing Go runner; no current-HEAD unit-test, race-detector, or vet pass is claimed.

## Latest continuation (2026-12-05, P8-52)

- Added `TestThunkWaitingCallerCancellationDoesNotCancelOwner`: a caller canceled while another context owns an in-flight thunk must return independently; the live owner still publishes the value with one evaluator invocation.
- Added `TestThunkPanicIsRecoveredAndMemoized`: extension evaluator panics are converted to stable errors and are not re-executed on later Force calls.
- See `docs/P8-52.md`. Tests are committed but current-HEAD execution, race detection, and vet remain unverified.

## Latest continuation (2026-12-05, P8-53)

- Added `TestThunkWaitersWithDifferentDeadlinesAreIsolated`: a short-deadline waiter exits independently while the owner and a longer-deadline waiter share the same successful computation.
- Added `TestThunkCancellationWinsOverConcurrentEvaluatorPanic`: when owner cancellation is observable before result publication, it takes precedence over a recovered evaluator panic and leaves the thunk retryable.
- Documented the Pending/Evaluating/Evaluated/Failed transitions and publication-boundary ordering in `docs/P8-53.md`.
- Tests are committed but not executed; current-HEAD unit, race, and vet results remain unverified.

## Latest continuation (2026-12-05, P8-54)

- Added `TestThunkManyCanceledWaitersStopCancellationCallbacks`: 48 independently cancelable waiters register `context.AfterFunc` wakeups against one in-flight thunk; the test observes stop attempts and waits for every callback to complete after cancellation.
- The owner remains live and publishes one shared result; the evaluator must execute exactly once. The test does not require `AfterFunc` stop to win when its callback has already started.
- See `docs/P8-54.md`. Tests are committed but remain unexecuted; current-HEAD test, race, and vet results are not verified.

## Latest continuation (2026-12-05, P8-55)

- Added `TestThunkPermanentFailureFansOutAfterMixedWaiterCancellation`: six of 24 registered waiters cancel independently while 18 remain live; the owner then publishes one permanent source error.
- All live waiters and later callers must observe the same memoized error, while the evaluator runs exactly once. The test also observes completion of canceled waiters' asynchronous wakeup callbacks.
- See `docs/P8-55.md`. Tests are committed but not executed; current-HEAD unit, race, and vet results remain unverified.

## Latest continuation (2026-12-05, P8-56)

- Added `TestSectionNestedRecordListConcurrentDemandAcrossContexts`: 24 goroutines with independent EvaluationContexts concurrently demand two list indexes nested inside a record field and a section export.
- The test verifies correct values and exactly-once evaluation of a shared host-provided dependency thunk. It explicitly preserves the EvaluationContext ownership rule: one logical evaluation context per goroutine.
- See `docs/P8-56.md`. Tests are committed but not executed; unit, race, and vet results remain unverified.

## Latest continuation (2026-12-05, P8-57)

- Added `TestListGeneratorConcurrentPrefixDemandPublishesEachIndexOnce`: 32 goroutines concurrently request overlapping indexes 0–7 while the first producer call is deliberately held in flight.
- The test synchronizes all callers at the generator wait path, verifies exact values, one producer invocation per prefix index, complete cache publication, and zero producer calls on subsequent cached reads.
- See `docs/P8-57.md`. Tests are committed but not executed; unit, race, and vet results remain unverified.

## Latest continuation (2026-12-05, P8-58)

- Added `TestListGeneratorTransientFailureFansOutAndWaitersShareRetry`: one initial producer returns a transient row-budget error while 24 independent waiters are blocked; one waiter takes over the retry and all others rejoin that in-flight attempt.
- Verifies the initial owner receives the transient error, exactly one retry produces the value, all waiters receive the same published result, and the generator remains non-terminal and unpoisoned.
- See `docs/P8-58.md`. GitHub Actions reports a failed job with no recorded steps and unavailable logs; whether tests started is unknown. Unit, race, and vet results remain unverified.

## Latest continuation (2026-12-05, P8-59)

- Added `TestListGeneratorRepeatedCanceledOwnersAllowWaiterTakeover`: the initial producer owner is canceled, a designated replacement owner takes over and is also canceled, then one of 20 live waiters takes over a third attempt.
- Holds the third producer until all non-owner waiters rejoin its wait path (the takeover owner is correctly excluded); verifies both canceled owners return `context.Canceled`, all live waiters receive the single successful publication, exactly three producer attempts occur, and the generator remains non-terminal.
- See `docs/P8-59.md`. Test committed but not executed; unit, race, and vet results remain unverified.


## Latest continuation (2026-12-05, P8-60)

- Added `TestListGeneratorCanceledWaiterDoesNotCancelOwner`: a single waiter is canceled while an independent producer remains in flight; the waiter exits with `context.Canceled`, the owner publishes once, and later reads use the cache.
- See `docs/P8-60.md`. Test and note are committed; execution, race detection, and vet remain unverified.

## Latest continuation (2026-12-05, P8-61)

- Added `TestListGeneratorManyCanceledWaitersDoNotCancelOwner`: 32 independently cancelable waiters register on one in-flight producer and are all canceled before publication.
- Verifies all waiters exit independently, the producer is neither canceled nor duplicated, one value is published, and subsequent reads hit the cache.
- See `docs/P8-61.md`. Test and note are committed; execution, race detection, and vet remain unverified.


## Latest continuation (2026-12-05, P8-62)

- Added `TestListGeneratorPublicationRacingWaiterCancellation`: 64 isolated rounds race waiter cancellation against publication by an independent producer.
- The test accepts either cancellation or a successfully observed published cache value at the waiter boundary, while requiring exactly one producer call, successful owner completion, and stable subsequent cached reads.
- See `docs/P8-62.md`. Test and note are committed; unit, race, and vet execution remain unverified.


## Latest continuation (2026-12-05, P8-63)

- Added `TestListGeneratorWaiterDeadlinesAreIndependent`: a short-deadline waiter times out while a longer-deadline waiter and the independent producer remain active.
- After the producer publishes, the owner and long-deadline waiter receive the same value; a later cache read confirms exactly-once production.
- The P8-62 Actions run was retried once. Both attempts failed before runner allocation (no runner ID/name, no steps, no logs); no Go test failure was observed, and local test/race/vet execution remains unverified.
- See `docs/P8-63.md`.


### P8-63 follow-up

- Increased the short waiter deadline to 2 seconds, the independent long deadline to 5 seconds, and bounded registration synchronization to 1 second to reduce scheduler-related flakiness under loaded CI runners.
- The P8-63 push workflow also failed before exposing any job steps or runner metadata; this remains an infrastructure-level failure with no test output available.


## Latest continuation (2026-12-05, P8-64)

- Added `TestListGeneratorEOFPublicationWakesAllWaiters`: 24 concurrent consumers wait behind a blocked EOF probe; all must wake with the exhaustion sentinel, while the published prefix remains intact and the producer callback is released.
- Added `TestListGeneratorPermanentErrorPublicationWakesAllWaiters`: 24 concurrent consumers observe one memoized permanent error; the callback is released and subsequent reads do not re-run it.
- Both tests use explicit barriers and waiter-registration observation to verify terminal publication and wake-up behavior without relying on scheduler timing.
- See `docs/P8-64.md`. Execution of unit tests, race detector, and vet remains unverified in this environment.


### P8-64 test-harness follow-up

- Kept the terminal-publication test's AfterFunc observer local to the new test file to avoid coupling to helpers declared by unrelated test files.
- Normalized Go source formatting and ensured producer barriers are released if waiter-registration setup times out, preventing leaked test goroutines on failure.


## Latest continuation (2026-12-05, P8-65)

- Added `TestListGeneratorPermanentErrorPreservesPublishedPrefix`: a generator publishes two values, then encounters a blocked permanent failure at index 2 while 16 consumers wait on that index.
- The test verifies that cached prefix reads remain available during the in-flight failing callback and after terminal error publication; failed and later indexes reuse the memoized error without another producer invocation.
- It also verifies callback release, exact prefix retention, and the distinction between permanent failure and EOF.
- See `docs/P8-65.md`. Go tests, race detector, and vet have not been executed in this environment.


## Latest continuation (2026-12-05, P8-66)

- Added `TestListGeneratorProducerPanicIsPublishedAsPermanentError`: one blocked producer panics while 20 consumers wait on the same index.
- Verifies panic recovery, identical memoized error delivery to owner and waiters, producer callback release, non-EOF terminal state, and no duplicate producer invocation on subsequent reads.
- The test uses an idempotent producer-release guard and observes waiter registration before triggering the panic.
- See `docs/P8-66.md`. Go tests, race detector, and vet remain unexecuted in this environment.


## Latest continuation (2026-12-05, P8-67)

- Added `TestListGeneratorPanicPreservesPrefixAcrossDifferentWaiterIndexes`: two values are published, then the producer panics at index 2 while 18 consumers request indexes 2, 3, and 4.
- Verifies one recovered terminal error is shared across the owner and all waiters, the published prefix remains readable, later indexes reuse the same error, and the producer closure is released without marking EOF.
- This complements P8-66's same-index panic fan-out test with prefix retention and mixed-index demand.
- See `docs/P8-67.md`. Go tests, race detector, and vet remain unexecuted in this environment.


## Latest continuation (2026-12-05, P8-68)

- Added `TestListGeneratorTransientRetryServesDifferentIndexWaiters`: an initial index-0 producer attempt returns `ErrEvaluationRowLimit` while an owner requests index 5 and 24 waiters request indexes 0 through 5.
- Verifies all mixed-index waiters join the first attempt, a single waiter takes over the retry, remaining waiters rejoin it, and each prefix index is successfully published exactly once.
- The original owner correctly receives its initial transient error; waiting consumers receive values from the shared retry. The test also checks the completed prefix and cache-hit behavior.
- See `docs/P8-68.md`. Go tests, race detector, and vet remain unexecuted in this environment.


## Latest continuation (2026-12-05, P8-69)

- Audited listGeneratorData.item against the existing thunk publication contract and found that the generator did not recheck owner cancellation after its producer callback returned.
- Fixed the publication boundary: while holding the generator mutex, recheck the owner's host context; if canceled, discard the callback result and treat the attempt as transient so the producer remains available for a live retry.
- Added TestListGeneratorCanceledOwnerCannotPublishSuccessfulCallbackResult, covering a callback that deliberately ignores cancellation and returns a successful value. It verifies no publication occurs for the canceled owner and a subsequent live evaluation can retry successfully.
- See docs/P8-69.md. Go tests, race detector, and vet remain unexecuted in this environment.


## Latest continuation (2026-12-05, P8-70)

- Added `TestListGeneratorCanceledOwnerCannotPublishTerminalState` for both EOF and permanent-error callback outcomes.
- Verifies that cancellation observed at the post-callback publication boundary prevents either terminal outcome from becoming shared state; a later live consumer can retry and produce the first item.
- This extends P8-69's successful-value case to the complete generator callback outcome matrix. The existing P8-69 guard is reused; no duplicate runtime check was introduced.
- See `docs/P8-70.md`. Go tests, race detector, and vet remain unexecuted in this environment.


## Latest continuation (2026-12-05, P8-71)

- Added `TestListGeneratorCanceledOwnerOverridesIgnoredTransientErrorAndWaiterTakesOver`.
- The producer callback deliberately ignores its canceled owner context and returns `ErrEvaluationRowLimit`; the owner must still receive `context.Canceled`, while a live waiter takes over and publishes one successful retry result.
- Verifies the canceled attempt does not memoize the transient error or terminalize the shared generator. Reuses the P8-69 publication guard without duplicating runtime logic.
- See `docs/P8-71.md`. Go tests, race detector, and vet remain unexecuted in this environment.


## Latest continuation (2026-12-05, P8-72)

- Added `TestListGeneratorCanceledSuccessfulOwnerDoesNotShiftLaterIndexTakeover` for a later-index waiter joining a producer whose callback ignores owner cancellation and returns a successful sentinel value.
- Confirms the canceled owner's value is discarded, a live waiter takes over from the first unpublished index, and requesting index 2 yields the contiguous prefix `[100, 101, 102]` with exactly one discarded attempt plus three successful producer calls.
- See `docs/P8-72.md`. Go tests, race detector, and vet remain unexecuted in this environment.


## Latest continuation (2026-12-05, P8-73)

- Added `TestListGeneratorTransientFailureAfterAllWaitersCancelRemainsRetryable`.
- Covers 16 waiters canceling while the producer remains active, followed by the owner returning `ErrEvaluationRowLimit` after all waiters have exited.
- Verifies the generator clears its in-flight state without becoming terminal or losing its producer, and a later fresh consumer successfully retries and publishes item 888.
- See `docs/P8-73.md`. Go tests, race detector, and vet remain unexecuted in this environment.


## Latest continuation (2026-12-05, P8-74)

- Added `TestListGeneratorCanceledTransientOwnerLaterIndexWaiterTakesOverPrefix`, combining owner cancellation, an ignored transient producer error, and a live waiter requesting index 3.
- Confirms `context.Canceled` overrides the callback's `ErrEvaluationRowLimit`, and the waiter takes over from index 0 to publish the contiguous prefix `900, 901, 902, 903`.
- The existing publication guard already provides the expected behavior; this milestone adds combined regression coverage without an unproven runtime change. See `docs/P8-74.md`.
- Go tests, race detector, and vet remain unexecuted in this environment.


## Latest continuation (2026-12-05, P8-75)

- Added `TestListGeneratorEOFWakesMixedFutureIndexWaitersAndPreservesPrefix`: twenty waiters request multiple future indexes while a producer is blocked on EOF at index 2.
- Confirms cached prefix reads remain available during the EOF callback; after EOF, all future-index waiters receive `ErrListIndexOutOfRange`, the prefix remains intact, and producer/pipeline references are released.
- No runtime behavior change was justified by the audit; this milestone adds mixed-index terminal fan-out coverage. See `docs/P8-75.md`.
- Go tests, race detector, and vet remain unexecuted in this environment.


## Latest continuation (2026-12-05, P8-76)

- Added `TestListGeneratorPermanentErrorMixedIndexWaitersPreservePrefix`: twenty-five consumers concurrently request cached prefix indexes and indexes at/beyond a blocked permanent-error boundary.
- Confirms prefix requests still return `960`/`961`, future requests receive the identical memoized permanent error, producer calls remain exactly three, and terminal producer/pipeline references are released.
- No runtime behavior change was justified; see `docs/P8-76.md` for the combined regression scenario.
- Go tests, race detector, and vet remain unexecuted in this environment.


## Latest continuation (2026-12-05, P8-77)

- Added `TestListGeneratorCancellationAtTerminalPublicationBoundary`, covering both EOF and permanent-error callback results.
- A gated host context pauses the fourth `Err()` check, which occurs after the producer callback returns and immediately before terminal publication. Cancellation at this exact boundary must override the terminal callback result.
- Verifies no terminal state or item is published, the producer remains available, and a live consumer can take over successfully. No runtime code change was necessary because the existing publication guard enforces the intended ordering.
- Go tests, race detector, and vet remain unexecuted in this environment.


## Latest continuation (2026-12-05, P8-78)

- Added `TestListGeneratorWaiterCancellationAfterFuncLifecycle` for 48 waiters sharing one blocked producer.
- 24 canceled waiters must each execute and finish exactly one cancellation wake callback; 24 live waiters must wake on publication and successfully stop their pending callback.
- The test checks registration, callback-start/completion, stop success, single producer invocation, and final cached prefix.
- The inspected runtime wait path already stops every `AfterFunc` registration after `cond.Wait` and serializes broadcasts through the generator mutex; no runtime change was justified by the audit.
- Go tests, race detector, and vet remain unexecuted in this environment.


## Latest continuation (2026-12-05, P8-79)

- Added `TestListGeneratorMixedIndexWaitersSurviveRepeatedTransientOwnerHandoff` with 24 waiters requesting indices 0 through 4.
- Exercises an initial transient failure, a second retry owner canceled while its callback ignores cancellation and returns another transient error, and a third live waiter taking over to publish the complete prefix.
- Captures the actual retry-owner identity through the evaluation host context, then verifies all followers rejoin the wait path after both handoffs.
- Asserts cancellation wins over the ignored callback error, all surviving waiters receive their requested values, and exactly seven producer calls occur (two transient attempts plus five successful indices).
- No production change was justified; Go tests, race detector, and vet remain unexecuted in this environment.


## Latest continuation (2026-12-05, P8-80)

- Added `TestListGeneratorCachedIndexReadsBypassBlockedLaterProducer`.
- Holds the producer inside index 1 after index 0 has been published, then runs 32 live cached-index readers and 8 canceled cached-index readers.
- Confirms cached readers bypass the active producer, cancellation remains effective on cache hits, and no duplicate producer callback or state transition occurs.
- The existing cache-before-wait ordering already satisfies the contract; no production change was justified. See `docs/P8-80.md`.
- Go tests, race detector, vet, and exact-HEAD CI remain unverified.


## Latest continuation (2026-12-05, P8-81)

- Added `TestListGeneratorCanceledOwnerPanicDoesNotPoisonRetry`.
- A producer owner is canceled while its callback is blocked; the callback then panics after a live waiter has joined.
- Verifies panic recovery is followed by the owner-cancellation publication guard, so the owner receives `context.Canceled` and the panic does not become a shared permanent error.
- The live waiter takes over at index zero and publishes exactly one successful value; the generator remains nonterminal and reusable.
- No production change was justified by the inspected state machine. See `docs/P8-81.md`.
- Go tests, race detector, vet, and exact-HEAD CI remain unverified.


## Latest continuation (2026-12-05, P8-82)

- Added `TestNestedListGeneratorCanceledInnerPanicRemainsRetryable`.
- An outer generator delegates to an inner generator with the same EvaluationContext; the owner is canceled while the inner callback is blocked and the callback then panics.
- Confirms cancellation crosses both generator publication boundaries without becoming a shared permanent error.
- A live outer waiter retries; both inner and outer generators publish exactly one value, each with exactly two producer calls.
- No production change was justified by the inspected state machine. See `docs/P8-82.md`.
- Go tests, race detector, vet, and exact-HEAD CI remain unverified.


## Latest continuation (2026-12-05, P8-83)

- Added permanent-error and transient-error regression tests across nested List Generator boundaries.
- Permanent inner errors remain discoverable with errors.Is, are memoized at both layers, and release both producer callbacks.
- Transient evaluation-budget errors leave both layers pending/retryable; a fresh EvaluationContext successfully retries the same item.
- No production change was justified by source inspection; see `docs/P8-83.md`.
- Go tests, race detector, vet, and exact-HEAD CI remain unverified.


## Latest continuation (2026-12-05, P8-84)

- Added three end-to-end tests for Thunk → List Generator → Thunk.
- Success is memoized at all layers; transient row-budget failure leaves all layers retryable; permanent root-cause identity is retained and memoized across all layers.
- No production change was justified by source inspection. See `docs/P8-84.md`.
- Go tests, race detector, vet, and exact-HEAD CI remain unverified.


## Latest continuation (2026-12-05, P8-85)

- Found and fixed a real gap: direct host-created Thunk chains could bypass EvaluationContext's depth limit because Thunk.Force did not reserve an evaluator frame.
- Thunk.Force now reserves one frame only for the execution owner. Cached reads and waiters do not consume depth. A depth-limit rejection returns the thunk to pending and retains its evaluator.
- Added tests for deep direct thunk chains, retry with a larger budget, indirect thunk cycles, and depth-frame cleanup.
- See `docs/P8-85.md`.
- Go tests, race detector, vet, and exact-HEAD CI remain unverified.


## Latest continuation (2026-12-05, P8-86)

- Found a second depth-budget gap at callable boundaries.
- Eager/contextual/lazy NativeFunction execution and Closure body execution now reserve a shared EvaluationContext frame and release it on all returns.
- Added callable-depth regression tests, including nested evaluator entry through each native implementation mode.
- See `docs/P8-86.md`.
- CI currently reports failure without job steps/logs; tests and race/vet remain unverified.


## Latest continuation (2026-12-05, P8-87)

- Found the legacy `Callable.Call([]Value) Value` fallback in Evaluator.evaluateInvocation did not reserve a shared depth frame.
- Added one depth reservation around the legacy extension call while preserving the public Callable interface. NativeFunction and Closure keep their specialized paths.
- Added `runtime/extension_callable_depth_test.go`, covering nested evaluator entry through an extension that captures the active EvaluationContext.
- See `docs/P8-87.md`.
- CI remains unavailable for diagnosis (failed job with no steps/logs); tests and race/vet are unverified.


## Latest continuation (2026-12-05, P8-88)

- Found a second legacy Callable dispatch boundary in `invokeHostFunction` (`runtime/host_dispatcher.go`), used by List.Transform, List.TransformMany, and Table.Group callbacks.
- Added shared EvaluationContext depth reservation around its generic Callable branch. NativeFunction and Closure retain specialized invocation.
- Added `runtime/host_dispatcher_callable_depth_test.go` to verify nested re-entry is limited and depth frames are released.
- See `docs/P8-88.md`.
- CI/test/race/vet status remains unverified; latest CI jobs have failed without step logs.


## Latest continuation (2026-12-05, P8-89)

- Centralized the legacy Callable depth reservation in `invokeLegacyCallableWithContext`.
- Both `Evaluator.evaluateInvocation` and `invokeHostFunction` now use the same helper; NativeFunction and Closure remain specialized.
- Added `runtime/legacy_callable_depth_test.go` for panic cleanup and nil-context handling.
- Confirmed List.Transform, List.TransformMany, List.Accumulate, Table.TransformColumns, and Table.Group callbacks use `invokeHostFunction`.
- `invokeMFunction` remains under investigation for Table.TransformRows and List.Generate; coverage is not yet claimed.
- See `docs/P8-89.md`. CI/test/race/vet status remains unverified because failed jobs expose no step logs.


## Latest continuation (2026-12-05, P8-90)

- Closed the callback-boundary audit left open in P8-89: `Table.TransformRows` and `List.Generate` both call `invokeMFunction`; that dispatcher already routes legacy extensions through `invokeLegacyCallableWithContext`, while Closure and NativeFunction use their context-aware depth-accounted invocation paths.
- Added `TestInvokeMFunctionLegacyCallbackReleasesDepthOnEveryFailurePath`, covering a legacy callback panic, an M Error result, and an invalid result. Each path must leave the shared EvaluationContext depth at zero.
- No runtime change was needed: the common helper's deferred depth release already covers callback unwinding, and M result validation runs after the helper has released its frame.
- Exact-HEAD Go tests, race detector, and vet remain unverified because the repository's Actions job has been failing before runner allocation (zero steps, runner ID 0).
- See `docs/P8-90.md`.


## Latest continuation (2026-12-05, P8-91)

- Found a publication-boundary defect in `listGeneratorData`: a producer could return `Value{}` with `ok=true` and no error, and the generator would append that invalid sentinel to its memoized item prefix.
- Hardened `produceListGeneratorItem` to reject invalid values only when the producer claims an item exists. A producer's unused value when `ok=false` remains ignored, preserving the end-of-stream contract.
- Added `runtime/list_generator_invalid_result_test.go`: verifies invalid output is rejected before publication, the permanent error is memoized by identity, the producer is invoked once, and terminal state releases producer/pipeline references; also verifies the unused value on end-of-stream is not validated.
- See `docs/P8-91.md`.
- Source-level validation only. Go tests, race detector, and vet remain unexecuted; recent Actions jobs have failed before runner allocation (runner ID 0, no steps).

- P8-91 follow-up: added a prefix-preservation regression proving a permanent invalid-result failure at index 1 does not discard the already published index-0 item, while all reads at/after the failure boundary reuse the same terminal error.


## Latest continuation (2026-12-05, P8-92)

- Found a resource-accounting gap in the eager paths of `List.RemoveNulls`, `List.Select`, and `List.Distinct`: output Value slices were appended without charging the caller's byte budget, unlike the lazy generator publication path.
- Added pre-append byte reservations for each actual output item. Excluded nulls, rejected Select items, and duplicate Distinct items are not charged as output slots.
- The eager paths now build an exclusively owned result slice and return it directly, avoiding an additional defensive-copy allocation from `ListValue`. Reservations use a conservative two-slot estimate per published Value to account for slice growth.
- Added `runtime/stdlib_list_output_budget_test.go` covering byte-limit enforcement and proving excluded elements do not consume output-slot budget.
- Source-level review completed; Go tests, race detector, and vet have not been run in this environment. CI history still needs inspection for the precise failure cause.
- See `docs/P8-92.md`.


## Latest continuation (2026-12-05, P8-93)

- Extended byte-budget accounting from result slices to retained list-set indexes. Scalar map entries reserve a conservative 64-byte bookkeeping estimate plus key bytes; structural List/Record fallback entries reserve a 24-byte Value slot.
- Added `listValueSet.addWithContext`, which reserves before mutating the set. A rejected reservation leaves the index unchanged and can be retried with another evaluation context.
- Applied retained-index accounting to eager/lazy `List.Distinct`, `List.Union`, and the membership indexes used by `List.Intersect` / `List.Difference`.
- Membership indexes are charged as they are built, and lazy seen-index insertion is charged before publishing the retained entry.
- Updated eager Distinct budget expectations and added unit tests for scalar/composite index reservation and no-mutation-on-budget-failure.
- Source-level review only; Go tests, race detector, and vet have not been run in this environment.
- See `docs/P8-93.md`.

- Follow-up hardening: lazy Distinct, Union, Intersect, and Difference retain a successfully created candidate snapshot when index reservation fails, preventing a retry under a new budget context from repeating snapshot work or charging its nested snapshot twice.


## Latest continuation (2026-12-05, P8-94)

- Corrected retained-index accounting so `listValueSet.addWithContext` is idempotent: it checks membership before reserving memory and does not charge duplicate scalar or structurally equal composite entries.
- This specifically prevents Intersect/Difference membership inputs containing duplicates from inflating the byte counter for entries the index does not retain.
- Duplicate checks use the same resumable structural comparison path as lookup. If a nested comparison fails transiently, insertion returns without mutating the index or charging the new entry.
- Added scalar numeric-equivalence and structural-list duplicate regression tests, asserting unchanged retained-entry counts and byte totals.
- Source review only; Go tests, race detector, and vet remain unexecuted in this environment.
- See `docs/P8-94.md`.


## Latest continuation (2026-12-05, P8-95)

- Audited the eager (non-generator) branch of `listSetOperation` and found it still used the pre-P8-93 unbudgeted `listValueSet.add` path. This meant ordinary eager List.Union/Intersect/Difference calls bypassed the retained-index accounting added for streaming paths.
- Migrated eager Intersect/Difference membership construction to `addWithContext`, and routed all eager result insertion through a shared uniqueness path that reserves output-slice and retained-index bytes before publication.
- Eager Union no longer builds membership indexes for later inputs, because its stable accumulation only needs the output index. This removes unnecessary memory retention and budget consumption.
- Added exact-budget tests for eager Union, Intersect, and Difference, including duplicate input values, plus a pre-mutation byte-limit rejection test.
- Source-level review only; Go tests, race detector, and vet remain unexecuted in this environment.
- See `docs/P8-95.md`.


## Latest continuation (2026-12-05, P8-96)

- Reworked `snapshotDistinctValue` to traverse lists incrementally with `ListIterator`, reserving conservative bytes for the temporary builder slot and immutable List backing slot before appending each item. This avoids materializing a second unbudgeted list slice through `ListWithContext` during snapshot creation.
- Record snapshots now force lazy fields one at a time and reserve field storage plus retained field-name/index bookkeeping before appending. This avoids the extra unbudgeted copy previously created by `FieldsWithContext`.
- Added an explicit maximum snapshot nesting depth (256) to stop adversarially deep nested List/Record values from exhausting the Go stack.
- Added regression tests for flat/nested List snapshots, Record field/name/index accounting, rejection before append when the byte budget is insufficient, and excessive nesting.
- Source-level review only; Go tests, race detector, and vet remain unexecuted in this environment.
- See `docs/P8-96.md`.


## Latest continuation (2026-12-05, P8-97)

- Extracted recursive snapshot traversal into `distinctSnapshotState`, a resumable single-consumer state machine.
- List snapshots now retain the iterator, fetched-but-not-yet-reserved item, completed prefix, and nested child state. A byte-limit or cancellation error no longer causes already completed list elements to be re-read and charged again when the same snapshot state is retried with a new EvaluationContext.
- Record snapshots retain the current field, reservation state, completed prefix, and nested child snapshot. Lazy record fields are forced incrementally; successful fields are not forced or copied again after a later field fails.
- Updated streaming List.Distinct, List.Union, List.Intersect and List.Difference paths to keep the pending snapshot state across generator retries.
- Added tests for retrying after an item-slot budget failure and resuming a nested snapshot without recharging the completed prefix.
- Source-level review only; Go tests, race detector, and vet remain unexecuted in this environment.
- See `docs/P8-97.md`.

## Latest continuation (2026-12-05, P8-98)

- Removed a redundant defensive-copy layer from `List.InsertRange`, `List.RemoveRange`, and `List.ReplaceRange` by transferring ownership of their newly allocated result slices through a runtime-private `Value` constructor path.
- Reduced the output byte reservation from two Value slots per result item to one; public `ListValue` defensive-copy semantics are unchanged.
- Added exact-budget regression coverage for all three operations.
- Source-level changes are committed; Go formatting, unit tests, race detector, vet, and exact-HEAD CI remain unverified.
- See `docs/P8-98.md`.

## Latest continuation (2026-12-05, P8-99)

- Removed redundant defensive-copy layers in `List.Split`: page buffers are copied once into owned slices, and both page Values and the outer page list transfer those buffers through runtime-private Value construction.
- Reduced the budget from two outer page slots per page to one while retaining one reservation per page element.
- Added an exact-budget regression for splitting five elements into three pages (192 bytes: five page slots plus three outer references).
- Source changes and tests are committed; formatting, unit tests, race detector, vet, and exact-HEAD CI remain unverified.
- See `docs/P8-99.md`.

## Latest continuation (2026-12-05, P8-100)

- Found `List.Repeat` allocated its output slice and then passed it through `ListValue`, causing a second full backing-slice copy despite reserving only one output buffer.
- Changed the internal return to transfer the freshly allocated slice directly into `Value`; public `ListValue` defensive-copy behavior is unchanged.
- Kept the existing item-count limit and pre-allocation item/byte reservation.
- Added `TestListRepeatTransfersItsOwnedBufferWithinExactBudget`, which checks a three-item result under an exact 72-byte budget.
- Source and regression test are committed; `gofmt`, Go tests, race detector, vet, and exact-HEAD CI remain unverified.
- See `docs/P8-100.md`.

## Latest continuation (2026-12-05, P8-101)

- Fixed a retained-memory accounting gap in `List.IsDistinct`: it used the legacy unbudgeted `listValueSet.add` method after snapshotting each unique item.
- Switched to `addWithContext`, so scalar/composite index storage is reserved before insertion and duplicate detection remains idempotent.
- Added `TestListIsDistinctChargesRetainedIndexBeforeInsertion`: exact 65-byte scalar index budget succeeds; a 64-byte budget fails without mutating the index or consuming bytes.
- Changes are committed; formatting, Go tests, race detector, vet, and exact-HEAD CI remain unverified.
- See `docs/P8-101.md`.

## Latest continuation (2026-12-05, P8-102)

- Removed a redundant final defensive copy in `distinctSnapshotState`: completed list snapshots now transfer their exclusively owned `listItems` buffer directly into the internal `Value`.
- Kept the conservative two-slot-per-item reservation because the incremental append builder may grow its backing capacity; the optimization removes the final full copy without weakening allocation accounting.
- Existing budget/resume regression tests retain their prior byte expectations and cover nested lists, rejected appends, and cross-context resumption.
- Changes are committed; formatting, Go tests, race detector, vet, and exact-HEAD CI remain unverified.
- See `docs/P8-102.md`.

## Latest continuation (2026-12-05, P8-103)

- Added private `recordValueOwned` to build the field-name index while taking ownership of an exclusively owned field slice; public `RecordValue` still copies caller input before delegating.
- Switched both eager and lazy record snapshot finalizers to transfer their accumulated `recordItems` slice instead of copying it again.
- Preserved duplicate-field checks, declaration order, and conservative field/index budget reservations.
- Extended the record defensive-copy regression and corrected snapshot list budget assertions for the P8-102 single-slot reservation model.
- CI investigation: latest prior job metadata showed `runner_id: 0`, no steps, and a two-second lifetime; logs were unavailable (`BlobNotFound`). This indicates failure before a runner executed workflow steps, not a demonstrated Go test failure. Current commits still lack a successful CI result.
- See `docs/P8-103.md`.

## Latest continuation (2026-12-05, P8-104)

- `Record.FromTable` now reserves retained field storage atomically before appending each field. The reservation covers conservative slice growth, record field/index overhead, and field-name bytes.
- Finalization now transfers the locally owned field slice through `recordValueOwned`, avoiding a second complete field-slice copy while keeping public `RecordValue` defensive.
- Added exact-budget and one-byte-short regressions: a one-character field requires 113 bytes; rejection consumes zero bytes. Iterator closure is checked on both paths.
- Duplicate-name validation, streaming row consumption, and row-specific error context remain intact.
- Exact-HEAD CI and local Go tests remain unconfirmed. Recent GitHub Actions jobs failed before runner startup (`runner_id` 0 and no steps), which is not evidence of a Go test failure.
- See `docs/P8-104.md`.

## Latest continuation (2026-12-05, P8-105)

- `Table.RowsWithContext` now allocates an exact-length row slice with `make` + `copy`, matching its slot-based byte reservation instead of relying on append growth capacity.
- `cloneTableColumns` now uses an exact-length schema slice while retaining deep copies of semantic column types.
- Added `TestTableSnapshotsUseExactBackingCapacity`; existing tests still cover budget thresholds and detached-snapshot semantics.
- Snapshot budget values and public defensive-copy behavior are unchanged.
- Local Go tests have not been executed in this editing environment. Earlier GitHub Actions failures occurred before runner startup (`runner_id` 0, empty steps); exact-HEAD CI remains unconfirmed.
- See `docs/P8-105.md`.

## Latest continuation (2026-12-05, P8-106)

- Record thunk snapshot/creation now receives the evaluation context, checks cancellation, and reserves retained storage before allocation.
- Lazy field copies reserve 32 bytes per field; eager field wrappers reserve 96 bytes per field; `Record.FieldValues` reserves another 8 bytes per output slot.
- Added exact-budget and one-byte-short tests for lazy/eager thunk construction and FieldValues output allocation.
- These values are conservative accounting estimates; public immutability and lazy forcing behavior remain unchanged.
- Local Go tests have not been executed. GitHub Actions has continued to fail before runner startup (runner ID 0, no steps), so test execution is unconfirmed.
- See `docs/P8-106.md`.


## Latest continuation (2026-12-05, P8-107)

- `Record.ReorderFields` now reserves its field index, duplicate set, ordering arrays, and output buffer as one checked budget operation before allocation.
- `Record.TransformFields` now reserves parsed operation/index structures and a conservative output thunk/closure allowance before creating maps, slices, or closures.
- Added overflow-safe `reserveRecordOperationStorage`; reorder output now uses explicit make/copy rather than append growth.
- Added exact-budget and one-byte-short regression tests for both operations.
- Byte estimates are conservative accounting values; semantic behavior and lazy field evaluation remain unchanged.
- Local Go tests have not run. GitHub Actions still fails before runner startup (runner ID 0, empty steps), so test execution remains unconfirmed.
- See `docs/P8-107.md`.


- Follow-up optimization: `Record.TransformFields` now processes its two-element shorthand directly, avoiding an unbudgeted temporary slice and wrapper ListValue. (P8-107)

## Latest continuation (2026-12-05, P8-108)

- `Record.HasFields` now reserves its field-membership map and requested-name workspace before allocation.
- `Record.FromList` now budgets record-type field-name copies, duplicate-name tracking, and retained lazy field/thunk wrappers before allocation.
- Added exact-budget and one-byte-short regression tests for both operations.
- Duplicate-name validation, value-count checks, and lazy list-item evaluation remain unchanged.
- Local Go tests remain unexecuted. GitHub Actions has failed before runner startup (runner ID 0, no steps), so CI test results remain unconfirmed.
- See `docs/P8-108.md`.


- P8-108 follow-up: moved the `Record.HasFields` and list-based `Record.FromList` name-buffer reservations ahead of `textList` materialization, closing the temporary name-copy accounting gap. Updated the FromList exact-budget test accordingly.

- P8-108 finalization: `Record.FromList` now validates counts before allocation and reserves the name copy, duplicate index, and lazy field/thunk storage in a single atomic budget operation.

## Additional continuation (2026-12-05, P8-109)

- `Record.ToTable` now reserves each two-field row record and its field-name index before allocation.
- Row materialization transfers an owned field buffer through `recordValueOwned`, avoiding the extra public-constructor defensive copy.
- Iterator position advances only after successful row creation; a budget failure can be retried without advancing or re-evaluating an already cached source field.
- Added `TestRecordToTableChargesRowRecordBeforeAllocation` for one-byte-short rejection, retry, exact-budget success, and lazy evaluation.
- Local Go tests remain unexecuted; GitHub Actions still fails before runner startup (runner ID 0, no steps).
- See `docs/P8-109.md`.



## Additional continuation (2026-12-05, P8-110)

- `Table.FromRecords` now reserves the complete output row and record storage atomically: row wrapper, field slots, record field/index structures, and copied field-name bytes.
- Output rows use an exact-length field slice and transfer ownership through `recordValueOwned`, avoiding the second defensive copy while preserving the public `RecordValue` contract.
- Added exact-budget and one-byte-short coverage. A 201-byte budget rejects without consumption or source-field forcing; 202 bytes succeeds.
- Source review completed. Local formatting, unit tests, race detector, vet, and exact-HEAD CI remain unverified.
- See `docs/P8-110.md`.


## Additional continuation (2026-12-05, P8-111)

- `Table.ToList` now resolves schema columns directly with `Record.FieldWithContext`, eliminating the intermediate `FieldsWithContext` slice and unbudgeted name-to-value map for each row.
- The default text combiner's per-row `[]string` scratch is now reserved before allocation.
- Updated the retained-result budget regression to cover the new scratch reservation and ensure the output-list slot is still rejected before append.
- Local formatting, unit tests, race detector, and vet remain unexecuted. Exact-HEAD CI status is pending.
- See `docs/P8-111.md`.


## Additional continuation (2026-12-05, P8-112)

- `Table.ToColumns` detects plain materialized tables with an exact row count and no deferred operator source.
- It atomically reserves the outer column slices plus all cell slots, then allocates each inner slice with exact row capacity rather than relying on geometric `append` growth.
- Lazy/operator-backed tables retain incremental per-row reservation because their output count is not known in advance.
- Added exact-budget success coverage at 224 bytes and verified a one-byte-short combined reservation consumes no budget.
- Local Go formatting/tests/race/vet remain unexecuted; exact-HEAD CI still requires runner startup.
- See `docs/P8-112.md`.


## Additional continuation (2026-12-05, P8-113/P8-114)

- `Record.FromTable` now detects plain materialized inputs, reserves the known field storage before allocating exact-capacity field and duplicate-name containers, and charges data-dependent field-name bytes as they are resolved. Lazy/operator-backed tables retain incremental field reservations.
- Added exact-budget regression coverage for materialized `Record.FromTable`; existing lazy iterator/close tests remain in place.
- `Table.FromList` now reserves default CSV splitter scratch (temporary string slice, Value slots, text bytes and fixed overhead) before invoking the splitter. The comma-count bound safely overestimates quoted commas.
- Added under-budget/exact-scratch regression coverage and updated incremental budget expectations.
- See `docs/P8-113.md` and `docs/P8-114.md`.
- Local Go validation remains unexecuted; CI runner startup remains unavailable.


## Additional continuation (2026-12-05, P8-115)

- `Table.FromRows` and `Table.FromColumns` now reserve all known retained output row slots before row materialization and allocate exact-capacity outer row slices.
- Added overflow-safe shared row-slot reservation; per-row record/value storage remains incrementally reserved.
- Added exact-budget success tests for both constructors and updated early-rejection budget expectations.
- `Table.FromList` remains incremental because splitters and inferred width make its row materialization path data-dependent.
- See `docs/P8-115.md`.
- Local Go formatting/tests/race/vet remain unexecuted; CI runner startup remains unavailable.


## Additional continuation (2026-12-05, P8-116)

- `Record.FromTable` now reserves retained field/name storage immediately after key validation and duplicate detection, before forcing the row's lazy `Value` cell.
- Added a regression proving an under-budget conversion does not execute the lazy value thunk, while the exact 113-byte reservation succeeds and evaluates it once.
- Existing eager/lazy conversion order, field order, and iterator close behavior are preserved.
- See `docs/P8-116.md`.
- Local Go formatting/tests/race/vet remain unexecuted; CI runner startup remains unavailable.


## Additional continuation (2026-12-05, P8-117)

- `Record.ToTable` now reserves the complete retained `[Name, Value]` row before forcing the source record field.
- The iterator index still advances only after row construction. A failed budget reservation can be retried with a larger-budget context without re-running or skipping the lazy field.
- Added `TestRecordToTableReservesRowBeforeForcingLazyField` for atomic 175-byte rejection and exact 176-byte retry.
- See `docs/P8-117.md`.
- Local Go formatting/tests/race/vet remain unexecuted; Actions runner startup is unavailable.


## Additional continuation (2026-12-05, P8-118)

- `Table.FromRecords` now releases the reserved bytes for an output row if field evaluation or row construction fails before publication.
- This closes a retry-accounting leak: a transient failure in a later selected field no longer leaves an abandoned row's reservation charged against a subsequent retry.
- Successful field thunks remain memoized; retry evaluates only the field whose transient evaluation did not complete.
- Added transient- and permanent-failure regression tests; see `docs/P8-118.md`.
- Local Go validation remains unexecuted; Actions runner startup is unavailable.


## Additional continuation (2026-12-05, P8-119)

- `Record.FromTable` now treats output storage reservations as a conversion transaction.
- If a later row is malformed, a field name is duplicated, a lazy `Value` fails, or evaluation is canceled before record publication, all reservations for the unpublished record are released.
- Materialized-table exact-capacity accounting and lazy/operator-backed per-field accounting remain intact.
- Added regression coverage for missing values, duplicate names, and lazy value failures; see `docs/P8-119.md`.
- Local Go validation remains unexecuted; recent Actions jobs have no assigned runner.


## Additional continuation (2026-12-05, P8-120)

- Fixed a cleanup-order edge case in `Record.FromTable`: a source iterator Close failure now prevents publication and rolls back the conversion's output reservation.
- Added a Close-failure regression test and round-trip tests for stable field order, null values, case-distinct names, and empty records.
- Details: `docs/P8-120.md`.
- Local Go validation remains unexecuted; current Actions jobs have no assigned runner.


## Additional continuation (2026-12-05, P8-121)

- Added deterministic property-style Record.ToTable / Record.FromTable round-trip coverage over 128 generated records.
- The corpus includes empty records, varied field counts, null, logical, integer, and text values; a fixed seed keeps cases reproducible without external dependencies.
- Details: `docs/P8-121.md`.
- Validation remains pending: the container cannot resolve github.com, and current Actions jobs have no runner assignment.

## P8-122 deterministic Unicode Record/Table round-trip corpus (2026-12-05)

Added a fixed-seed generated regression corpus of 96 records to extend Record.ToTable / Record.FromTable coverage beyond the primitive corpus. It exercises multilingual and combining-character field names, case-distinct names, punctuation, embedded whitespace, emoji, and mixed null/logical/integer/text values. Assertions verify value representation, field count, field order, and exact field names. This is conformance-test depth, not a new language feature or a claim of full Unicode/M text compatibility.

The test and task record are committed. Formatting, unit tests, race tests, and vet remain unexecuted locally. GitHub Actions run #6999 for exact HEAD completed with failure, but the job exposed no step details and its log artifact was unavailable; no source-level failure cause can be established. Exact-HEAD validation remains unresolved.

## P8-123 nested composite Record/Table conversion coverage (2026-12-05)

Added nested conversion regression tests for records containing records, lists, tables, and null values. The round-trip test checks nested kinds and data access, including iterating a nested table after the outer Record.ToTable / Record.FromTable conversion. A second test proves that an embedded generated list remains lazy through outer table construction, row retrieval, and nested value retrieval, and is evaluated only when its item is requested.

No production API or semantics changed. See `docs/P8-123.md`. Local gofmt/tests/race/vet remain unexecuted; exact-HEAD CI is the acceptance gate.

P8-123 validation update: GitHub Actions run #7001 for the latest exact HEAD completed with failure. The workflow API returned no step details or downloadable job log, so the failing stage and source-level cause cannot be determined from available evidence. Local formatting and test execution remain unperformed; validation is unresolved.

## P8-124 nested lazy Table retry and replay lifecycle (2026-12-05)

Added a regression test for a lazy Table nested inside a Record across Record.ToTable / Record.FromTable. It verifies that outer conversion does not open the nested source, a canceled read does not poison the same iterator, a live-context retry succeeds, and a second traversal obtains an independent iterator and replays the row. No production runtime API or semantics changed. See `docs/P8-124.md`.

Validation remains unresolved: local gofmt/tests/race/vet were not run. Exact-HEAD Actions runs fail without exposing step details or logs; available evidence cannot identify a failing stage or establish a source-level cause.

## P8-125 nested lazy List retry through Table round trip (2026-12-05)

Added a regression test composing a generated List inside a row of a lazy Table, then embedding that Table in a Record across Record.ToTable / Record.FromTable. The test verifies that outer conversion and field access remain lazy, a transient cancellation during nested list demand can be retried, the successful list prefix remains memoized across a second Table traversal, and the Table factory is independently reopened for replay. No production behavior or public API changed. See `docs/P8-125.md`.

Validation remains unresolved: local gofmt/tests/race/vet were not run. Recent GitHub Actions failures expose no step details or logs, so the failing stage cannot be identified from available evidence.

## P8-126 concurrent nested lazy Table traversals (2026-12-05)

Added a concurrency regression test for a lazy Table embedded in a Record and passed through Record.ToTable / Record.FromTable. Twenty-four independent table traversals concurrently demand the same nested generated List item. The test checks that the table factory opens independently for each traversal while the nested List generator publishes and computes the shared prefix exactly once. Atomic counters and a synchronized start gate make the lifecycle assertions deterministic. No production code or public API changed. See `docs/P8-126.md`.

Validation remains unresolved: local gofmt/tests/race/vet were not run. GitHub Actions failures still provide no step details or downloadable logs through the available API.

## P8-127 explicit ListIterator resource release (2026-12-05)

Added an idempotent `ListIterator.Close() error` API. Closing a cursor clears its retained source Value and construction EvaluationContext, marks it exhausted, and makes Remaining return zero. Cleanup is cursor-local: it does not invalidate a shared lazy-list generator or independent iterators. Added regression tests for reference release, repeated Close, post-close EOF, and shared-generator isolation. This is an additive API change with no third-party dependencies. See `docs/P8-127.md`.

Validation remains unresolved: local gofmt/tests/race/vet were not run. GitHub Actions failures expose no step details or logs, so the failing stage and cause remain unknown.

## P8-128 Table iterator Close contract (2026-12-05)

Added a table-driven lifecycle suite in `runtime/table_iterator_close_lifecycle_test.go`. It covers validating, filter, fused-filter, projection/filter fusion, transform, Distinct, project-Distinct, and TransformColumns iterators. Every wrapper is closed twice; assertions require exactly one upstream Close call and verify that pending row graphs, callback/configuration references, Distinct comparison state, and upstream iterator references are released. No production behavior or public API changed. See `docs/P8-128.md`.

Validation remains unresolved: local gofmt/tests/race/vet were not run. Recent GitHub Actions failures still expose no step details or logs through the available API.

## P8-129 Table iterator diagnostic-reference cleanup (2026-12-05)

The P8-128 audit found that several optimized Table iterator wrappers still retained execution diagnostics after closure. Updated `runtime/table_iterator.go` to clear `TableExecutionStats` pointers and node-ID maps/identifiers from fused filter, projection/filter, row-transform, Distinct, and project-Distinct iterators. Extended `runtime/table_iterator_close_lifecycle_test.go` to assert these references are released in addition to upstream iterators, pending values, callbacks, and Distinct state. The separately returned stats collector remains usable; only the closed iterator's redundant reference is removed. See `docs/P8-129.md`.

Validation: local gofmt/tests/race/vet were not run. GitHub Actions job summaries remain unavailable, and the log download returned BlobNotFound; CI failure cause remains unknown.

P8-129 follow-up: preserved elapsed-time accounting for the final EOF-triggered `Next` call by capturing the independent stats collector in the call-scoped deferred measurement before Close clears iterator-owned diagnostic references. Added EOF regressions for fused Filter and SelectColumns transform.

## P8-130 Table iterator Close error propagation (2026-12-05)

Added cross-wrapper regression coverage in `runtime/table_iterator_close_lifecycle_test.go`: all nine major wrapper families must preserve the upstream Close error cause, return the cached error on repeated Close, and invoke upstream Close exactly once. Added public-consumer regressions proving `Table.CountRows` and `Table.Materialize` surface source cleanup failures at EOF. The audit found existing close-once/error-joining behavior sufficient, so this batch adds contract tests without changing production behavior. See `docs/P8-130.md`.

Validation remains pending: local gofmt, unit tests, race tests, and vet were not run. GitHub Actions continues to report failure without step details or readable logs.

## P8-131 Join and Group iterator reference cleanup (2026-12-05)

Closed Join iterators now release their source-table, key, output-schema, cursor, and diagnostic references along with build/index reservations. Blocking and local-streaming Group iterators now also release diagnostic collector/node references. Join and Group Next methods capture diagnostic collectors before work so final elapsed metrics remain recorded when terminal cleanup clears iterator fields. Regression tests cover retained-reference release, local Group EOF metrics, and Join terminal source/cleanup error composition with final timing. See `docs/P8-131.md`.

The P8-130 lifecycle test import was corrected to include `errors` for its `errors.Is` assertions. Local gofmt, unit tests, race tests, and vet were not run; CI status remains to be checked.


## P8-142 — ExpandListColumn iterator cleanup lifecycle (2026-12-05)

- Fixed explicit Close error replay for `expandListColumnIterator` and detached its owned upstream iterator after one close attempt.
- Added EOF cleanup and surfaced close failures instead of silently returning clean exhaustion.
- Permanent upstream read failures now trigger cleanup and preserve both causes with `errors.Join`; transient context-scoped failures remain retryable.
- Added direct regression tests for explicit Close, EOF close failure, read-plus-close aggregation, exactly-once cleanup, and transient retry boundaries.
- Validation: local `gofmt`, `go test ./...`, `go test -race ./...`, and `go vet ./...` were not run in this session. Do not infer a pass from commits; exact-HEAD CI remains required.


P8-142 follow-up: permanent failures from list-field evaluation, list iteration, row expansion, and working-set admission now pass through the same failure boundary: transient context errors remain retryable, while permanent failures close the owned source and retain cleanup causes. This closes the non-outer-Next failure paths in the adapter.

## P8-143 — ExpandTableColumn terminal lifecycle (2026-12-05)

- Added terminal cleanup for permanent nested and outer source read failures; read and close causes are preserved.
- Normal outer EOF now closes the outer source and replays a close failure on subsequent Next calls.
- Nested EOF closes the nested source; nested cleanup failure terminates and closes the outer source too.
- Permanent row conversion, field evaluation, and working-set failures pass through the terminal failure boundary; transient errors remain retryable.
- Explicit Close detaches the outer iterator and clears retained schema metadata.
- Added outer EOF-close and outer read-plus-close regression tests. Existing P8-143 lifecycle tests cover nested cleanup, close replay, and transient retry.
- Validation remains pending: no local Go toolchain was available; GitHub Actions runner allocation currently fails before any job step (`runner_id=0`, `steps=0`).


## P8-144 — Combine / TransformColumns terminal lifecycle (2026-12-05)

- `Table.Combine` now routes permanent working-set failures through terminal cleanup while preserving transient budget retry.
- Combine EOF and explicit Close use one idempotent cleanup path; source-close failures are surfaced/replayed, and retained table/schema references are cleared.
- Read and cleanup failures remain discoverable together; upstream Close is attempted once.
- `Table.TransformColumns` now routes non-transient working-set failures through its terminal cleanup boundary without breaking byte-budget/cancellation retries.
- Added `runtime/table_combine_lifecycle_test.go` for EOF close replay, read-plus-close aggregation, explicit Close replay, and exactly-once cleanup.
- Existing TransformColumns retry/budget regression tests remain applicable.
- Validation is pending: no local Go toolchain execution; exact-HEAD CI required.


## P8-145 — TransformRows terminal-state contract (2026-12-05)

- Permanent source-open failures are cached and replayed without repeated factory calls.
- Permanent source read and callback failures cache terminal causes and aggregate cleanup errors.
- EOF close failures are terminal; successful EOF is separately marked so later demand cannot reopen the source.
- Owned iterator reference is detached before Close; cleanup is attempted once.
- Transient cancellation and evaluation-budget failures remain retryable.
- Added `runtime/table_transform_rows_terminal_followup_test.go` for open failure replay, read/close aggregation, and repeated EOF demand.
- Local Go validation has not been run; exact-HEAD CI remains required.


## P8-146 — Shared transform iterator lifecycle (2026-12-05)

- `transformTableIterator` now routes per-row working-set reservation failures through its permanent/transient failure classifier.
- Permanent failures close the source exactly once and cache the original plus cleanup errors.
- Transient callback failures remain retryable with the pending row retained.
- EOF close errors are surfaced and replayed.
- Added `runtime/table_transform_iterator_lifecycle_followup_test.go` for callback/close aggregation, EOF close replay, and transient retry.
- This shared adapter is used by `Table.ExpandRecordColumn`, so the fix benefits that operator without duplicating lifecycle code.
- Local Go validation remains pending; exact-HEAD CI required.


## P8-147 — Multi-source iterator lifecycle matrix (2026-12-05)

- Added tests for explicit `ExpandTableColumn` close with both nested and outer cursors, nested read plus both cleanup failures, and `Combine` active-input cleanup/reference release.
- Tests assert exactly-once close and replay of terminal causes.
- Local Go validation remains pending; do not treat runner-allocation failures as test results.


## P8-148 — Join and Group terminal lifecycle (2026-12-05)

- Streaming Join caches every permanent Next failure after closing the probe source, preserving primary and cleanup causes on subsequent calls.
- Streaming Join closes its probe source at final EOF and replays EOF close failures.
- GroupLazy replays explicit output-iterator close failures through subsequent Next calls.
- Added focused regression tests for Join terminal replay/EOF and GroupLazy close replay/reference release.
- Local formatting and Go tests remain unexecuted; CI must be assessed on exact HEAD.


## P8-149 — GroupIncremental cleanup matrix (2026-12-05)

- Audited accumulator ownership and deferred cleanup order in GroupIncremental.
- Added combined source plus multiple accumulator Close failure coverage; every cleanup cause must remain discoverable and partial results are rejected.
- Added coverage that one accumulator Close failure does not stop cleanup of remaining accumulators.
- Tests committed; local Go formatting/tests/race/vet remain unexecuted.


## P8-150 — Accumulator ownership and factory panic safety (2026-12-05)

- Factory panic is converted into an error and existing deferred cleanup remains active.
- Typed-nil pointer accumulators are rejected.
- Reused pointer-backed accumulator instances are rejected across groups/aggregations, preventing state aliasing and duplicate Close.
- Public lifecycle comments and regression tests updated.
- Local formatting and Go test/race/vet validation remain pending.


## P8-151 — Cleanup panic isolation and reservation release (2026-12-05)

- Accumulator Close panics are converted to cleanup errors; remaining accumulators are still closed.
- Regression tests verify reservation release after Close error, factory panic, and Close panic.
- Tests verify exactly-once cleanup for all registered accumulator instances.
- Local formatting and Go test/race/vet validation remain pending.


## P8-161 — Filter → Project rejected-decision cancellation boundary (2026-12-05)

- Added a regression for the reverse fused order, Filter → Project, where a predicate successfully rejects a row and cancels the caller context before the decision is delivered.
- The iterator retains the completed rejection decision; retry skips that row, evaluates the next row once, and projects only the surviving row.
- The test asserts predicate invocation count, upstream cursor position, output shape, and exactly-once source cleanup.
- This complements P8-160's Project → Filter coverage; both fused orders now have explicit post-callback cancellation regressions.
- Local gofmt, unit tests, race detector, and vet remain unexecuted. The latest exact-HEAD Actions run failed before exposing job steps; validation must not be reported as passing.


## P8-162 — Distinct reservation context transfer (2026-12-05)

- Added a regression proving that rebinding a Distinct iterator to a new EvaluationContext transfers the complete retained-byte balance, even when the incremental reservation is zero.
- Verified old-reservation release, same-context idempotence, and idempotent state cleanup.
- Local formatting, unit tests, race detector, and vet remain unexecuted; CI confirmation is pending.


## P8-163 — Distinct reservation transfer rollback (2026-12-05)

- Added failure-path coverage for cross-EvaluationContext Distinct reservation migration.
- A destination context whose byte limit is below the retained balance rejects the transfer; the original reservation remains attached to the iterator and retains its full balance.
- Added retry coverage proving a later transfer to an adequately provisioned context succeeds and releases the original reservation.
- Added Close-after-failed-transfer and repeated-Close assertions to prove the original owner is released exactly once.
- Local gofmt, unit tests, race detector, and vet remain unexecuted; CI confirmation is pending.


## P8-164 — Distinct iterator live-index transfer failure (2026-12-05)

- Added an iterator-level regression using a real Distinct operator state and two source rows.
- After the first unique row creates a retained hash-index entry, a second EvaluationContext with insufficient byte budget cannot take ownership; the original reservation, hash index, and upstream cursor remain unchanged.
- A later adequately provisioned context successfully takes over the complete live reservation and continues producing the next unique row.
- Close clears the index and releases the transferred reservation, while closing the upstream source exactly once.
- Local gofmt, unit tests, race detector, and vet remain unexecuted; CI confirmation is pending.


## P8-165 — Distinct fallback index context transfer (2026-12-05)

- Added a real Distinct iterator regression that forces the comparer-backed fallback index with three rows (1, 2, 1).
- After retaining the first fallback value, an undersized destination context fails before source advancement or comparer invocation; the old reservation and fallback value remain intact.
- A later context successfully takes over the reservation, accepts the second value, and then correctly rejects the third as a duplicate using the preserved fallback index.
- EOF releases fallback values and the reservation and closes the source exactly once.
- Local gofmt, unit tests, race detector, and vet remain unexecuted; CI confirmation is pending.


## P8-166 — Pending fallback decision across context switch (2026-12-05)

- Added a comparer-backed Distinct regression where the comparer confirms a duplicate and cancels the active context before the decision is committed.
- The iterator retains the completed duplicate decision and fallback cursor; a retry under a fresh EvaluationContext transfers the retained reservation and commits the decision without invoking the comparer again.
- The following distinct row is still emitted, proving source progress and fallback state remain consistent after recovery.
- Close releases fallback values and the transferred reservation and closes the source exactly once.
- Local gofmt, unit tests, race detector, and vet remain unexecuted; CI confirmation is pending.


## P8-167 — Fused Project → Distinct cancellation recovery (2026-12-05)

- Added a regression against the actual `projectDistinctTableIterator` wrapper with selected and unselected source columns.
- A comparer confirms a projected duplicate and cancels the active context before commit. The fused iterator retains both the pending source/projection state and the completed Distinct decision.
- Retrying under a fresh EvaluationContext transfers the Distinct reservation, commits the duplicate decision without repeating the comparer callback, and emits the next projected distinct row.
- Assertions cover projection shape, source cursor, fallback index, reservation ownership, and exactly-once upstream Close.
- Local gofmt, unit tests, race detector, and vet remain unexecuted; CI confirmation is pending.


## P8-168 — Filter → Project → Distinct recovery pipeline (2026-12-05)

- Added an end-to-end iterator composition: `filterProjectTableIterator` feeds `projectDistinctTableIterator`, exercising Filter → Project → Distinct across real iterator boundaries.
- Input includes a rejected row, a first unique row, a duplicate, and a final unique row. The filter callback and comparer callback are counted independently.
- Cancellation occurs after the comparer confirms the duplicate. The test verifies that the fused Project/Distinct wrapper retains the projected row and completed duplicate decision while the upstream Filter/Project stage has advanced exactly once.
- Retry under a new EvaluationContext transfers the retained Distinct reservation, avoids repeating the comparer or filter callback, and emits the next unique projected row.
- EOF and Close assertions cover retained fallback release and exactly-once source cleanup.
- Local gofmt, unit tests, race detector, and vet remain unexecuted; CI confirmation is pending.


## P8-169 — Failed context-transfer atomicity and pipeline accounting (2026-12-05)

- Added `TestFilterProjectDistinctTransferFailurePreservesPipelineAndStats` to the composed Filter → Project → Distinct iterator path.
- After a comparer completes a duplicate decision and cancellation interrupts the pipeline, the test retries with a destination EvaluationContext whose byte budget is deliberately smaller than the retained Distinct reservation.
- It verifies failed migration leaves the original reservation owner/balance, fallback cursor/index, projected pending row, duplicate decision, upstream cursor, and callback counts unchanged.
- Operator counter snapshots for Filter, Project, and Distinct are compared before/after the rejected transfer (elapsed time excluded); a later successful migration must resume without replaying callbacks.
- Final assertions cover Filter/Project row accounting, EOF resource release, and exactly-once source Close.
- Local gofmt, unit tests, race detector, and vet remain unexecuted; CI confirmation is pending.


## P8-170 — Partial projection recovery in Project → Distinct (2026-12-05)

- Added `TestProjectDistinctResumesPartialProjectionAcrossContextSwitch` using lazy record fields that deterministically fail once during the second projected field.
- The test verifies the first field remains committed, the projection cursor and pending row survive the transient error, and retry under a different EvaluationContext resumes at the failed field rather than re-evaluating the first field or re-reading the source.
- It also checks retained reservation ownership migration, exact lazy-field evaluation counts, source cursor stability, and cleanup.
- Local gofmt, unit tests, race detector, and vet remain unexecuted; CI confirmation is pending.


## P8-171 — Repeated cancellation across Filter → Project → Distinct (2026-12-05)

- Added `TestFilterProjectDistinctRecoversAcrossRepeatedCancellationAndTransfers`.
- The test cancels once after Filter commits its keep decision, retries under a new context, then cancels again after Distinct computes a comparer decision.
- It verifies the pending Filter decision and Distinct decision are not replayed, an undersized context cannot steal or release the retained reservation, a later context successfully takes ownership, the remaining row is returned, EOF releases resources, and the source closes exactly once.
- Local Go formatting/tests/race/vet have not been run in this session; CI result is pending.


## P8-172 — Composed partial projection recovery (2026-12-05)

- Added a Filter → Project → Distinct regression that cancels during evaluation of the second projected field.
- Verifies the upstream row and Filter decision are retained, the completed first field is not replayed, and retry resumes the interrupted field.
- Corrected the expected TextValue representation to use a Go raw string literal.
- Validation remains pending: recent Actions jobs expose no step summaries or downloadable logs; no local Go toolchain was run.

## P8-173 — Comparer decision survives cancellation (2026-12-05)

- Added a comparer-backed Distinct regression where user comparison code returns a duplicate decision and cancels the consumer before commit.
- Verifies retry commits the retained decision without replaying the comparer, then emits the next unique row and reaches EOF.
- Validation remains pending; Actions reports failed jobs without step details or logs.

## P8-174 — Repeated cancellation during composed projection (2026-12-05)

- Added a Filter → Project → Distinct regression that cancels from the lazy projected-field thunk on two consecutive consumer contexts.
- Verifies source consumption, Filter predicate, and the completed first projected field are not replayed; the interrupted field is retried and eventually completes.
- Verifies the completed row is emitted and EOF is clean.
- Validation remains pending; Actions reports failed jobs without step details or logs.


## P8-175 — Group → Filter → Project recovery (2026-12-05)

- Added an end-to-end lazy Group → Filter → Project regression using duplicate source keys and two resulting groups.
- The Filter callback cancels its host context after returning a keep decision; retry must preserve that decision and emit the projected row without replaying the callback.
- Asserts physical plan shape, both projected groups, callback counts, and clean EOF.
- GitHub Actions continues to report failed jobs without step details/logs; local Go formatting, tests, race, and vet remain unverified.


## P8-176 — Distinct → Group aggregation recovery (2026-12-05)

- Added a Distinct → local streaming Group regression over duplicate source keys.
- The first Group aggregation callback returns a value and cancels the active context; retry must reuse the completed aggregation result rather than replaying user code.
- Verifies the following distinct group, aggregation callback counts, and clean EOF.
- CI logs remain unavailable; local Go formatting, unit, race, and vet checks remain unverified.


## P8-177 — Join → Distinct → Group recovery (2026-12-05)

- Added a composed Join → Distinct → local streaming Group cancellation regression.
- Duplicate joined rows are removed before aggregation; group counts prove the distinct boundary is effective.
- Cancels after the first aggregation callback has returned. Retry must publish the pending group without replaying that callback.
- Verifies physical plan shape, subsequent group, clean EOF, and exactly-once source cleanup.
- CI logs remain unavailable; local gofmt, unit, race, and vet checks remain unverified.


## P8-178 — Composed retained-budget transfer (2026-12-05)

- Added a Join → Distinct → local streaming Group budget-ownership regression across multiple EvaluationContexts.
- An undersized retry context must fail atomically, preserve the original owner's exact reservation, and leave the pending next group available.
- A sufficiently sized context resumes successfully; closing the iterator refunds all retained charges and closes both sources exactly once.
- CI jobs are failing immediately without step details, logs, or artifacts; local formatting and test results remain unverified.


## P8-179–P8-182 — Lifecycle and M-source execution (2026-12-05)

- Audited existing GroupIncremental cleanup coverage: source and multiple accumulator Close errors are aggregated; cleanup continues after failures; factory/callback/Close panics are recovered; temporary working-set budgets are released.
- Audited Join build-key cancellation: partial indexes are not published, completed snapshots survive retry, and build keys are not re-evaluated.
- Audited Group EOF cancellation: EOF is checkpointed, aggregation waits for a live retry, and the source closes exactly once.
- Added `runtime/m_source_table_pipeline_integration_test.go`: parse and evaluate an M query composing Table.FromRows, Table.Join, Table.Distinct, Table.Group, and Table.RowCount; materialize and assert schema, stable group order, and aggregate values.
- Exact-HEAD validation remains pending. Recent Actions jobs fail without accessible logs or artifacts; no local Go test run is claimed.


## P8-183 — M-source lazy Filter cancellation retry (2026-12-05)

- Added `runtime/m_source_lazy_filter_cancel_retry_test.go`.
- Parses and evaluates `Table.SelectRows(source, each Gate([id]))` with a contextual native function that cancels the first host context after returning its predicate decision.
- Verifies the pending row survives, the healthy retry does not replay the predicate or source pull, the next row and EOF are correct, and source Close runs once.
- Exact-HEAD CI and local Go validation remain unverified; current Actions failures expose no step logs or artifacts.


## P8-184–P8-185 — M-source Group and error boundary coverage (2026-12-05)

- Added `runtime/m_source_group_aggregation_cancel_retry_test.go`: parses and executes Table.Group with a contextual M aggregation callback that cancels after returning its first value; checks retained aggregation, no replay, subsequent groups, EOF, and exactly-once source cleanup.
- Added `runtime/m_source_try_lazy_table_error_test.go`: raises a structured Error.Record from a deferred Table.AddColumn generator, forces it via Table.ToRecords under M try, and verifies HasError, Message, Detail, and cleanup.
- Local Go validation was not run. GitHub Actions failures still expose no useful step logs or artifacts.


## P8-186–P8-187 — M try cancellation and Join integration (2026-12-05)

- Fixed `runtime/evaluator.go`: M `try` now propagates host `context.Canceled` and `context.DeadlineExceeded` instead of converting execution-control signals into ordinary M error records.
- Added `runtime/evaluator_try_cancellation_test.go` for cancellation/deadline propagation and a regression assertion that structured M errors remain catchable.
- Added `runtime/m_source_join_try_cancellation_test.go`: parses `try Table.Join(...)`, cancels during lazy left-key evaluation, and checks cancellation propagation, no key replay, and exactly-once source cleanup.
- `Table.Join` retains its existing materializing contract; `JoinLazy` remains the incremental API.
- No local Go toolchain validation was run. Actions failures still provide no actionable job logs or test artifacts.


## P8-188 — M-source Table.Join kind conformance (2026-12-05)

- Added `runtime/m_source_table_join_kinds_test.go`: evaluates all six JoinKind constants through parsed M source and verifies row counts and output schemas for Inner, LeftOuter, RightOuter, FullOuter, LeftAnti, and RightAnti.
- This covers the standard-library enum dispatch and output-shape contract in addition to the cancellation path added in P8-187.
- Validation remains unverified: no local Go test run; Actions jobs still return no step summaries, logs, or artifacts.


## P8-189–P8-190 — M-source NestedJoin and composed query coverage (2026-12-05)

- Added `runtime/m_source_nested_join_expand_test.go`: checks M `Table.NestedJoin` and `Table.ExpandTableColumn` with matched/unmatched rows, an empty but schema-preserving right table, nested row counts, and repeated enumeration.
- Added `runtime/m_source_nested_join_pipeline_test.go`: exercises `NestedJoin → ExpandTableColumn → SelectRows → Group → ToRows` and validates grouped results after filtering.
- Corrected the earlier cancellation fix to alias the imported standard context package as `stdcontext`, avoiding collision with the evaluator's `context *EvaluationContext` parameter.
- Local Go tests were not run. Actions still expose failures without step logs, summaries, or artifacts, so exact-HEAD validation remains pending.


## P8-191 — M-source NestedJoin expansion cancellation recovery (2026-12-05)

- Added `runtime/m_source_nested_join_expand_cancel_retry_test.go`.
- Exercises the M-source `Table.NestedJoin → Table.ExpandTableColumn` path with a lazy nested payload that returns `context.Canceled` once and succeeds on retry.
- Verifies the expansion iterator retains its pending nested row, publishes the value after a healthy retry, and does not replay the successful payload during EOF handling.
- This is committed coverage, not a claimed passing test: no local Go execution was available and Actions diagnostics remain unavailable.

## P8-192 — Nested expansion pending-row ownership (2026-12-05)

- Added `runtime/table_expand_table_column_pending_close_test.go`.
- Forces a transient cancellation after the nested iterator has yielded a row but before expansion can publish it.
- Verifies the iterator retains the pending outer/nested rows for retry, while explicit Close clears both retained values and ownership flags.
- Verifies nested and outer iterators are both closed exactly once, including repeated Close.
- This is committed regression coverage; no local Go test execution is claimed. GitHub Actions diagnostics remain the outstanding exact-HEAD validation issue.

### P8-192 validation note

- The push workflow for HEAD `32abae6` completed as failed, but GitHub reports `runner_id=0`, an empty step list, and no job logs. This is an infrastructure/dispatch diagnostic gap, not evidence that the Go test suite failed or passed.
- The new test and the full repository suite have not been executed locally in this environment; validation remains explicitly pending.

## P8-193 — ExpandTableColumn lifecycle test declaration audit (2026-12-05)

- Found that `runtime/table_expand_table_column_lifecycle_followup_test.go` begins with a byte-for-byte copy of the entire `runtime/table_expand_table_column_lifecycle_test.go`, duplicating package-level helper types and test function declarations.
- Deleted the redundant original file and retained the follow-up file, which contains the full original coverage plus three additional EOF/read/close error aggregation tests.
- This resolves the statically confirmed duplicate-declaration compile blocker. It is not a passing-test claim: exact-HEAD Go execution remains pending because prior Actions runs did not allocate a runner and no local toolchain run has been performed.

## P8-193 — M-source JoinKind value conformance (2026-12-05)

- Extended `runtime/m_source_table_join_kinds_test.go` beyond row counts and output schemas.
- All six JoinKind variants now assert the actual left/right key values in output order, including synthesized nulls for outer joins and side-only schemas for anti joins.
- This closes a semantic blind spot where a join could return the expected cardinality/schema while emitting incorrect or misordered rows.
- Source-level review only; exact-HEAD tests remain unexecuted because the Actions runner diagnostics are still unavailable.

## P8-194 — M-source NestedJoin JoinKind conformance (2026-12-05)

- Added a parsed-M acceptance matrix for all six `Table.NestedJoin` JoinKind values.
- Assertions cover left-side matches, unmatched-left retention, right-only synthetic rows, nested match counts, and output row ordering.
- The cases make the implementation's right/full outer representation explicit: unmatched right rows are represented by a synthetic row with null left fields and a one-row nested table.
- Source-level review only. The latest Actions runs still fail without useful step details; no local Go test execution is claimed.

## P8-195 — NestedJoin comparer argument boundary (2026-12-05)

- Audited the public `Table.NestedJoin` variadic comparer parameter.
- Found that multiple comparer-list arguments were silently accepted while only the first list was used.
- Changed the API to reject more than one comparer list explicitly.
- Added a regression test using two empty comparer lists; this previously fell through as a successful default-comparer join.
- Existing M-source tests already cover comparer function type, arity, comparator return domain, and composite keys. This change closes the lower-level variadic API ambiguity.
- Static review only; Actions still has no actionable step logs, and no local Go test execution is claimed.

## P8-196 — Join NULL-key conformance regression (2026-12-05)

- Added an M-source regression covering both `Table.Join` and `Table.NestedJoin` with NULL join keys.
- The test asserts that NULL matches NULL, while a separate non-NULL key does not create an accidental match; both flat and nested/expanded paths must produce the same result.
- This locks down the scalar hash-key path's NULL behavior against the semantic equality fallback.
- Static review only. CI run diagnostics still do not expose actionable step logs; no local Go test execution is claimed.

## P8-197 — Composite Join NULL components (2026-12-05)

- Added a parsed-M regression for composite keys where one component is NULL and the other is a regular scalar.
- Runs both `Table.Join` and `Table.NestedJoin` followed by `Table.ExpandTableColumn`.
- Verifies that the row matches only when every component matches, including NULL-to-NULL, and that a different second component does not produce a false match.
- Static source review only; no local Go test execution is claimed. Latest CI diagnostics must be checked against the exact branch head.

## P8-198 — NestedJoin expansion schema conformance (2026-12-05)

- Added a runtime regression that builds a right-side table whose schema declares both a required nullable field and an optional field, while the physical row omits the optional field.
- Verified that NestedJoin retains the nested row schema and ExpandTableColumn propagates each field's declared type and Optional flag.
- Verified that a required nullable field remains required-but-nullable, while a missing optional field materializes as NULL and remains Optional in the expanded schema.
- Strengthened the duplicate comparer-list API regression to pass two valid comparer lists, ensuring rejection is specifically caused by the duplicate list arguments rather than invalid comparer values.
- Static source review only; no local Go test execution is claimed. CI status must be checked against the exact HEAD.

## P8-199 — Nullable nested-table expansion (2026-12-05)

- Added coverage for expanding a nullable table-valued column containing both a NULL table value and an empty table.
- Both inputs contribute no output rows, while the declared nested row schema remains available to determine expanded output columns and types.
- Kept required-nullable and optional nested fields distinct in the companion schema test: the required nullable field is physically present with NULL; the optional field is absent and synthesized as NULL.
- CI runs are terminating almost immediately with a failed job that reports no steps and runner_id=0; this is consistent with runner provisioning/infrastructure failure, not evidence of a Go test failure. No local Go test execution is claimed.

## P8-200 — Required-field failure cleanup and schema pipeline (2026-12-05)

- Added a regression where a nested row physically omits a field declared Required by its nested table row schema.
- Verifies ExpandTableColumn reports the missing required field and closes both the nested and outer iterators exactly once, including a subsequent explicit Close.
- Added an M-source pipeline regression for ExpandTableColumn → SelectColumns → TransformColumns.
- Verifies the expanded field's declared type remains visible through projection and is replaced by the explicit transform output type, while row values remain correct.
- These are committed regression tests; no local Go test execution is claimed. GitHub Actions continues to fail before exposing any runner steps (runner_id=0).


## P7-712 — Multi-output schedule consistency and determinism

- Added focused coverage for multiple output roots sharing a recomputed dependency and a reusable cached dependency.
- Asserted exact stage grouping, per-output node membership, and reused-node reporting.
- Added a storage-order invariance regression that reverses graph node and edge slices and requires an identical schedule.
- This is scheduler conformance coverage; it does not increase the overall M compatibility estimate. Exact-HEAD Go test, race, and vet results remain unconfirmed.


## P7-713 — Generated multi-output DAG schedule conformance

- Added deterministic generated DAG fixtures with 24 shared dependency nodes and four output roots across five fixed seeds.
- Checked unique scheduling, dependency-before-consumer stage order, independent per-root reachability traversal, and identical output under reversed node/edge storage order.
- Added sparse and dense multi-output schedule benchmarks with allocation reporting.
- These additions strengthen scheduler property coverage only. No M language compatibility percentage increase is claimed; exact-HEAD Go test, race, vet, and benchmark results remain unconfirmed.


## P7-714 — Single-pass multi-output schedule materialization

- Removed the post-scheduling output-by-stage cross product. As each topological node is emitted, append it directly to the schedules of outputs that reach it.
- Output membership is still derived by the existing root reachability traversal; this changes only result materialization, not dependency discovery or cache semantics.
- Preserved graph-root output order and stage order within each output. Existing fixed/generated tests cover exact output membership and deterministic storage-order behavior.
- Added a complexity note: final materialization changes from O(outputs × recompute nodes) membership probes to O(total node/output memberships) appends.
- Exact-HEAD tests, race, vet, and benchmark remain unverified; the observed GitHub Actions job had no steps.


## P7-715 — Added and removed output path lifecycle

- Fixed revision path mapping to enumerate added-output routes and removed-output routes instead of skipping outputs absent from one endpoint snapshot.
- Added regression tests for path mapping and end-to-end incremental impact: new output nodes are recomputed, retired output nodes are reported removed, and output ordering is preserved.
- Existing global shared-node invalidation behavior is unchanged. Exact-HEAD Go tests, race, and vet remain unverified.


## P7-716 — Incremental route retention and affected-output normalization

- Added a multi-terminal partial-change regression: unchanged sibling routes remain reusable, replaced routes produce added/removed impacts, shared ancestors on new routes are invalidated, and only absent final node IDs are retired.
- Deduplicated explicit affected-output names in first-seen order before path enumeration, preventing duplicate route counts and repeated work.
- Added duplicate-output regression coverage. Tests, race, and vet are not yet verified on exact HEAD.


## P7-717 — Explicit invalidation overrides cache reuse

- Added `BuildTableLineageGraphRevisionExecutionPlanWithInvalidation`; the existing plan builder remains source-compatible and delegates with an empty invalidation set.
- Explicitly invalidated final nodes are recomputed even when semantic matching finds a cache hit. Cache keys are retained for diagnostics; stale invalidation IDs are rejected.
- Added tests proving an invalidated root is scheduled while an unaffected cached dependency remains reusable, plus stale-ID rejection and plan-partition validation.
- Exact-HEAD tests, race, and vet remain unverified.


## P7-718 — Revision impact to execution-plan adapter

- Added `BuildTableLineageGraphRevisionExecutionPlanFromImpact` to derive incremental invalidation and cache-aware execution planning from one revision-impact value.
- The adapter uses the impact's own endpoint subgraphs and forwards global recompute IDs to the invalidation overlay, avoiding manual ID transfer by callers.
- Added integration coverage for shared-root invalidation, unchanged sibling cache reuse, complete plan validation, and topological scheduling.
- Exact-HEAD tests and CI remain unverified.


## P7-719 — Revision cache cleanup by semantic reachability

- Added `InvalidateRemovedTableLineageGraphRevisionNodes` to purge cache entries whose semantic fingerprints are absent from the final graph.
- Retains cache entries for regenerated concrete IDs and any semantic dependency still reachable in the final snapshot; purges obsolete fingerprints for changed nodes even when their concrete IDs remain stable.
- Uses batch deletion where available and a compatible per-key fallback otherwise. Snapshot/context validation completes before mutation.
- Added cleanup tests for changed/removed nodes, retained shared semantics, regenerated IDs, and invalid inputs. Test status remains unverified.


## P7-720 — Publish-before-cleanup revision lifecycle

- Added `ExecuteTableLineageGraphRevisionWithCacheCleanup`: validate snapshots, execute and publish the final revision, then purge obsolete semantic cache entries.
- Evaluation failure/cancellation does not publish partial results or delete old-snapshot entries. Successful publication is the gate for cleanup.
- Added tests for success ordering, failure preservation, and validation before evaluator/cache mutation. Tests are committed but not yet executed.


## P7-721 — Batch publication failure and cancellation safety

- Added lifecycle tests proving batch publication errors and pre-cancelled contexts do not trigger old-cache cleanup.
- Defined `TableLineageResultCacheBatchWriter.SetMany` as an all-or-nothing contract: errors must leave both new and pre-existing values unchanged.
- Clarified that per-batch atomicity does not imply whole-lifecycle serialization for competing revisions; same-context callers must currently coordinate externally.
- Tests are committed but not executed in this environment.


## P7-733 — Lineage revision generation exhaustion (2026-12-05)

- Added a regression for the maximum `uint64` generation boundary in `MemoryTableLineageResultCache`.
- Verified that `BeginRevision` rejects a further allocation without wrapping, returning a generation, or changing the current token.
- Verified that the existing maximum-generation token remains valid for its guarded publication operation.
- This is a defensive concurrency-boundary regression; it does not increase M language compatibility. No local Go test, race, vet, or formatting command was run in this session. Exact-HEAD CI remains unverified.


## P7-734 — Generation-fenced obsolete cache cleanup regression (2026-12-05)

- Added coverage proving that an older revision cannot delete cache entries after a newer generation has started in the same execution context.
- Asserted stale cleanup returns `ErrTableLineageRevisionSuperseded`, reports zero removals, and leaves overlapping newer values plus unrelated entries unchanged.
- Verified current-generation cleanup still deduplicates requested keys, reports accurate removal counts, and preserves unrequested entries.
- No M language compatibility behavior changed. Formatting, Go tests, race detection, vet, and exact-HEAD CI remain unverified in this session.


## P7-735 — Revision begin/cleanup linearizability regression (2026-12-05)

- Added a 128-iteration concurrent regression racing `BeginRevision` against `DeleteManyForRevision` for the prior generation.
- The test accepts only the two legal serialized outcomes: cleanup completes before the new generation is allocated, or cleanup is fenced with zero removals.
- After the race, the new generation publishes a value and the test verifies it remains visible.
- This validates the intended mutex-protected linearization boundary; it does not change M language compatibility. Formatting, unit tests, race detector, vet, and exact-HEAD CI have not been run in this session.


## P7-736 — Cancellation-aware lineage revision coordinator (2026-12-05)

- Added a coordinator that allocates cache generations and cancels the prior revision for the same execution context.
- Added revision capabilities exposing a derived context, generation identity, cancellation-aware atomic publication, and generation-fenced cleanup.
- Explicit cancellation and parent cancellation prevent subsequent publication/cleanup; separate execution contexts remain independent.
- Typed-nil cache inputs are rejected. Uses only the Go standard library; this is an additive runtime API and does not claim broader M compatibility.
- Tests cover supersession, explicit and parent cancellation, context isolation, and typed-nil construction. Exact-HEAD CI validation remains to be checked.


## P7-737 — Explicit revision completion and active-slot release (2026-12-05)

- Added idempotent `TableLineageRevision.Finish()` and `ErrTableLineageRevisionClosed`.
- Finish serializes with revision starts and cache operations, closes the capability, cancels its derived context, and releases its coordinator slot only if it is still the active revision.
- Publish and Cleanup reject completed revisions. Tests cover idempotence, slot reuse, closed-operation rejection, and finishing a superseded revision without affecting the newer one.
- Exact-HEAD formatting, unit, race, vet, and Actions validation remains pending.


## P7-738 — Cancellation and coordinator slot release (2026-12-05)

- Revision-level cancellation now routes through the coordinator and releases its active slot.
- Added coordinator-level cancellation by execution-context key, returning whether an active revision was cancelled.
- Active-map removal is identity-checked so stale cancellation cannot unregister or cancel a newer revision.
- Tests cover slot reuse, post-cancellation publication rejection, stale cancellation isolation, and idempotent coordinator cancellation. Exact-HEAD CI validation pending.


## P7-739 — Atomic revision commit barrier (2026-12-05)

- Added optional `TableLineageResultCacheRevisionCommitter` and atomic `MemoryTableLineageResultCache.CommitRevision`.
- Added `TableLineageRevision.Commit`: publishes result entries and invalidates obsolete keys under one generation fence, then closes/releases the revision only on success.
- Invalid batches and stale generations leave cache state unchanged. Existing cache implementations remain compatible but must implement the optional capability to use the transactional barrier.
- Tests cover successful commit, closed-state enforcement, failed-batch rollback, superseded generation, and multiple coordinators sharing one cache. Exact-HEAD CI validation pending.


## Lifecycle cancellation semantics correction (2026-12-05)

Parent-context cancellation is externally controlled and is observed at operation boundaries. It is not claimed to serialize with an operation that has already passed its cancellation check; cache transactions remain atomic and generation-fenced. Explicit revision cancellation, supersession, Finish, and Commit use coordinator/revision lock ordering.

- Additional P7-739 hardening: a cache key cannot be simultaneously published and invalidated by the same transaction; conflict rejection is tested to leave both cache and revision state unchanged.


## P7-740 — Revision-bound checkpoints (2026-12-05)

- Added revision checkpoint identity/state model and a checkpoint-store interface with an in-memory implementation.
- Added deterministic listing, generation-scoped deletion, and defensive metadata copying.
- Added revision-bound snapshot and save APIs; terminal checkpoint state is checked against the actual revision lifecycle.
- Documented that checkpoint persistence and cache commit are not one cross-resource atomic transaction; durable adapters must provide coordination or idempotent recovery.
- Added tests for identity binding, validation, copy isolation, ordering, deletion, and terminal-state consistency. Validation pending.

- P7-740 hardening: checkpoint store now enforces monotonic state transitions (`running` → `prepared` → `committed` (or direct `running` → `committed`), or cancellation before commit); terminal states cannot be reopened. Added transition regression tests.

- P7-740 concurrency hardening: checkpoint persistence is serialized with explicit revision lifecycle transitions; custom stores must not re-enter the same revision from their Save implementation.

- Direct completion without an explicit prepared phase is supported and tested (`running` → `committed`).


## P7-741 — Checkpoint recovery (2026-12-05)

- Added cache generation-reader capability and in-memory implementation.
- Added coordinator `Resume` and store-backed `ResumeCheckpoint`; resume adopts rather than increments the checkpoint generation.
- Running/prepared checkpoints can resume; committed/cancelled checkpoints are rejected. Stale generation and unsupported cache capability fail explicitly.
- Recovery restores revision ownership/fencing only; evaluator stack and opaque metadata interpretation remain host responsibilities. Durable adapters must persist generation fences across process restarts.
- Added tests for valid resume, stale rejection, terminal rejection, store lookup, and missing checkpoints. CI validation pending.

- P7-741 recovery hardening: resume rejects cancelled parent contexts, safely replaces a same-generation slot whose parent was cancelled, and remains idempotent for an already-live matching revision.


## P7-742 — Revision concurrency stress tests (2026-12-05)

- Added 96-way concurrent Begin coverage and verified only the highest generation publishes.
- Added 64 independent coordinators sharing one cache and verified cache-level generation fencing admits only the newest generation.
- Added 128 save/cancel races checking complete checkpoint persistence or clean cancellation.
- Added 128 resume/begin races across coordinators checking that stale generations cannot publish regardless of linearization order.
- Cross-coordinator cancellation remains intentionally local; the shared cache generation is the authoritative fence. CI validation pending.


## P7-743 — Incremental execution and Revision integration (2026-12-05)

- Added run-level Revision binding and persisted execution-context/generation identity.
- Added CancelWithRevision, AbortRevision, and CommitRevision; failed runs abort their revision, while cache commit is blocked until all DAG tasks succeed.
- Added combined run + revision checkpoint contract, in-memory atomic reference store, and store-backed recovery.
- Recovery validates schedule fingerprint and exact generation; stale generations are rejected rather than recreated. The legacy restore API refuses revision-bound snapshots so callers cannot accidentally bypass generation adoption.
- Cross-store atomicity is not claimed: durable adapters must implement the combined store transaction or an idempotent recovery protocol. CI verification pending.


## P7-744 — Combined checkpoint identity and terminal-state fencing (2026-12-05)

- Hardened the in-memory combined run/revision checkpoint store: one RunID cannot be rebound to a different schedule fingerprint, version pair, execution context, or revision generation.
- Enforced forward-only revision checkpoint transitions and prevented terminal run checkpoints from reopening into another state.
- Added the exported `ErrTableIncrementalExecutionCheckpointConflict` sentinel and regression coverage for identity rebinding and terminal reopening.
- Rejected writes preserve the previously accepted checkpoint. Durable adapters must implement the same checks transactionally; this does not claim cross-process atomicity.
- Changes are committed to main. Exact-HEAD CI, local Go tests, race, vet, and gofmt remain unverified.


## P7-745 — Versioned compare-and-swap for combined checkpoints (2026-12-05)

- Added store-assigned monotonic versions to combined run/revision checkpoints.
- Added optional `TableIncrementalExecutionCheckpointCASStore` without breaking the base store interface.
- Added atomic `CompareAndSwapCheckpoint`: version 0 creates; stale expected versions fail with `ErrTableIncrementalExecutionCheckpointConflict`.
- CAS comparison, identity/lifecycle validation, and replacement are serialized under the in-memory store lock.
- Added a 24-writer regression proving exactly one writer wins for a shared expected version.
- Durable adapters must enforce CAS in their own storage transaction. The memory store remains process-local.
- Changes are committed; Go tests, race, vet, formatting, and CI remain unverified.


- P7-745 validation follow-up: GitHub Actions workflow 7774 was triggered for the feature commit and failed. The job endpoint returned no step summaries and the log artifact was unavailable, so the failure cause could not be established. Do not treat tests, race, vet, or formatting as passed until a diagnostic run completes.


## P7-746 — Durable combined execution checkpoints (2026-12-05)

- Added a checksummed, atomic-file implementation of the combined run + lineage revision checkpoint store.
- Added per-RunID cross-instance/process lock-file coordination and atomic CAS version updates.
- Added integrated `CheckpointWithRevisionCAS` for live revision-bound runs.
- Added tests for round-trip/reopen, create and increment, stale CAS, integrated checkpointing, checksum corruption, and fail-closed overwrite behavior.
- Documented filesystem and side-effect limits: lock behavior depends on filesystem semantics; persisted metadata does not make external task side effects exactly-once.
- Exact-HEAD CI, tests, race, vet, and formatting remain to be verified.


- P7-746 CI follow-up: GitHub Actions run 7782 and subsequent runs fail immediately with `runner_id=0`, no executed steps, and unavailable job logs. This indicates the job did not reach a runner; it is not a test pass or a diagnosable source-level test failure. Go tests, race, vet, and formatting remain unverified.


## P7-747 — Recovery-aware checkpoint version fencing (2026-12-05)

- Added a per-run checkpoint-version cursor, initialized to zero and advanced only after successful CAS persistence.
- Restored combined checkpoints now transfer their persisted version into the reconstructed execution run.
- Added `CheckpointVersion` and local expected-version validation to prevent a run instance from accidentally checkpointing against a caller-supplied version that it has not adopted.
- Added an end-to-end file-store recovery test that resumes at the persisted version and proves a pre-recovery run instance cannot overwrite the new checkpoint.
- The store CAS remains authoritative across independent instances; the local cursor is an additional guard, not a distributed lease. External side effects still require idempotency/fencing.
- GitHub Actions continues to fail before runner assignment (`runner_id=0`, no executed steps, no logs). Unit tests, race, vet, and formatting remain unverified.


## P7-748 — Task leases and worker fencing (2026-12-05)

- Added optional leased task claiming with worker identity, expiry, and monotonically increasing attempt fencing token.
- Added lease renewal and lease-aware completion. Expired and superseded workers cannot transition scheduler state.
- Expired leases are prioritized for reclaim; ownership transfer increments the token.
- Legacy completion cannot bypass an active lease.
- Snapshot validation now checks lease metadata consistency; recovery resets interrupted leased tasks to Ready and clears the old owner's credentials.
- Added tests for renew/expire/reclaim, stale-worker fencing, legacy bypass rejection, argument validation, and recovery.
- Fencing is enforced by the scheduler only. External side-effect sinks must independently validate tokens or idempotency keys; multi-process claims require a shared transactional/CAS coordinator.
- CI and local Go test/race/vet/gofmt results remain unverified until the commit executes on a runner.


## P7-749 — Shared task lease persistence and idempotency identity (2026-12-05)

- Added the shared `TableIncrementalTaskLeaseStore` contract, memory reference implementation, and durable checksummed file implementation.
- File lease records preserve a per-task fencing-token high-water mark across expiry and process/store recreation. Cross-instance claims use the existing per-run lock-file protocol, restrictive permissions, atomic replacement, and fsync.
- Added scheduler APIs to claim, renew, and validate leases through a shared store.
- Added stable `TableIncrementalTaskIdempotencyKey` derivation from RunID, task ID, and operation identity; attempts and worker identity are excluded so retries reuse the same key.
- Added tests for competing file-store instances, token advancement, stale lease rejection, corrupt record fail-closed behavior, shared-store scheduler competition, renewal, and idempotency-key stability.
- Deployment limits: file locking is for cooperating processes and supported local filesystem semantics, not distributed consensus or arbitrary network filesystems. Downstream side-effect sinks must atomically enforce fencing/idempotency; exactly-once external effects are not claimed.
- GitHub Actions and local Go test/race/vet/gofmt validation remain unverified because recent CI jobs fail before runner steps execute.


## P7-750 — Durable task result journal and crash-window recovery (2026-12-05)

- Added `TableIncrementalTaskResultStore` with in-memory and checksummed atomic-file implementations.
- Added execution-result states and fencing-aware Begin/Commit/MarkRetryable transitions. Committed records are immutable; stale tokens, different owners at the same token, expired leases, and idempotency-key rebinding are rejected.
- File journal records use per-idempotency-key lock serialization, restrictive permissions, atomic replacement, fsync, and corruption/size validation.
- Added run helpers to derive the stable operation key and begin/commit opaque result payloads.
- Added `ApplyCommittedTaskExecutionResult` to repair the crash window between durable result commit and scheduler success checkpoint. Reconciliation verifies run/task/operation identity and is idempotent.
- Running-task checkpoint recovery now clears prior lease owner/token/expiry when returning tasks to Ready.
- Tests cover commit/replay, duplicate commit, retryable takeover, stale fencing, expired leases, file persistence/reopen, concurrent begin, corruption, key rebinding, and crash-window reconciliation.
- The result journal cannot make arbitrary external side effects atomic. Downstream sinks must enforce the same idempotency key or fencing token transactionally. File locking is for cooperating processes and supported local filesystem semantics, not distributed consensus.
- Exact-HEAD Go tests, race, vet, and gofmt remain unverified because recent GitHub Actions jobs failed before runner steps executed.


## P7-751 — Fenced transactional output sinks (2026-12-05)

- Added `TableIncrementalTransactionalSink` and in-memory/file-backed reference implementations.
- Sink writes are keyed by stable idempotency key and guarded by a monotonically increasing fencing token.
- Identical key/payload retries return duplicate receipts; stale tokens and same-key/different-payload writes are rejected. A higher token may advance the high-water mark without reapplying the payload.
- File sink uses per-key cooperative locking, checksummed records, size bounds, restrictive permissions, atomic replacement, fsync, and corruption fail-closed behavior.
- Added a bridge that forwards only Committed task result journal entries to a sink, preserving the idempotency key and fencing token.
- Added tests for replay, fencing, payload conflicts, concurrent file writes, persistence, corruption, input bounds, and journal-to-sink integration.
- External sinks still need to enforce idempotency/fencing within their own transaction; the local file sink is not distributed consensus or a universal exactly-once guarantee.
- CI/test status is reported separately; no test pass is claimed without execution.


## P7-752 — Atomic sink batches and committed-result coordination (2026-12-05)

- Added in-memory and file-backed `TableIncrementalTransactionalBatchSink` implementations.
- Batch writes are committed as one immutable logical write set, keyed by stable batch key and guarded by a fencing token. Reordered identical retries are deduplicated; stale tokens and changed write sets are rejected.
- Added bounded batch validation: non-empty, unique item keys, at most 10,000 items, 4 KiB batch/item keys, and 16 MiB aggregate payload.
- Added committed-result batch bridge. It refuses uncommitted records, duplicate result keys, and mixed/stale fencing tokens before invoking the batch sink.
- Tests cover batch replay, concurrency, persistence, corruption, bounds, committed-result publishing, and failure rejection.
- Atomicity is guaranteed only for the sink's own record/transaction. External database and broker adapters must atomically persist the idempotency ledger with their business writes using the target system's transaction facilities.
- CI still has no executed test steps in recent failed runs; no test pass is claimed.


## P7-753 — Coordinated committed-output recovery (2026-12-05)

- Added `TableIncrementalExecutionRecoveryCoordinator` to coordinate committed result journal entries, transactional sink application, scheduler success repair, and checkpoint persistence.
- Recovery ordering is sink first, then scheduler state, then checkpoint. Repeated recovery uses the same idempotency key and relies on a duplicate sink receipt to avoid repeating the logical output.
- Sink receipt identity, payload hash, and fencing token are checked before scheduler success is applied.
- Added tests for end-to-end recovery, duplicate replay, checkpoint failure/retry, and rejection of uncommitted results before sink access.
- The coordinator reconciles a specified task operation; it does not yet enumerate all committed entries because the result-store interface has no safe List/Scan contract.
- Cross-store atomicity still depends on each durable backend's own idempotency/fencing transaction. CI has not yet demonstrated executed Go test steps; no passing test claim is made.


## P7-754 — Run-wide committed task recovery (2026-12-05)

- Added optional `TableIncrementalTaskResultLister` capability and deterministic `ListByRun` implementations for memory and file-backed journals without changing the base result-store interface.
- File enumeration validates record size, envelope version/checksum, record identity, hashed filename, and regular-file type; corrupt journal records fail closed.
- Added `ReconcileCommittedRun`: committed records are applied to the idempotent sink, scheduler tasks are repaired in dependency-ready order, and one run checkpoint is saved after the recovery pass.
- Non-committed records are not promoted. The scan is not a distributed snapshot; callers must fence/quiesce writers before treating it as exhaustive.
- Added tests for run filtering, deterministic ordering, defensive copies, corrupt-record rejection, dependency-order recovery, checkpointing, and duplicate-safe replay.
- Exact-HEAD tests, race, vet, gofmt, and Actions remain unverified until the current commit reaches an executing runner.


## P7-754 validation note

The earlier P7-754 code snapshot's Go workflow run #7854 failed before exposing any executed steps or logs. The failure cause is unknown; this is neither a passing test result nor evidence of a source-level test failure. A later regression adjustment deliberately places the join key before the source key to verify dependency-aware recovery. Exact-HEAD Go tests, race, vet, formatting, and CI remain unverified.


- P7-754 latest CI check: workflow run #7865 failed with no executed steps or logs. This does not identify a source-level failure and does not validate the code. Exact-HEAD tests, race, vet, and formatting remain unverified.


## P7-755 — Cursor pagination for task result journals (2026-12-05)

- Added optional `TableIncrementalTaskResultPager` and `ListByRunPage` implementations for memory and file-backed journals.
- Pages are deterministic by idempotency key, bounded to 1–1,000 records, and return a versioned cursor bound to RunID and a content-derived scan generation.
- A journal mutation between pages invalidates the cursor with `ErrTableIncrementalTaskResultScanChanged`; malformed, cross-run, and invalid-position cursors are rejected.
- Page records are detached copies. The current file implementation still scans/sorts the full run journal on each page (O(N) per page); this is a bounded page API, not yet an indexed scan.
- Snapshot hashes detect between-page changes but do not provide distributed snapshot isolation. Fence/quiesce writers for exhaustive scans.
- Tests cover memory/file paging, ordering, page boundaries, cursor validation, bounds, and mutation detection. Exact-HEAD tests/race/vet/gofmt/CI remain unverified.


- P7-755 CI observation: workflow runs #7870–#7872 concluded as failed, but GitHub exposed no job steps/log URL and the job-log endpoint returned BlobNotFound. Cause unknown; exact-HEAD test/race/vet/gofmt status remains unverified.


## P7-756 — Bounded, cancellable task-result scans (2026-12-05)

- Added callback-driven `ScanTableIncrementalTaskResults` over the optional pager, yielding detached records without accumulating the complete run journal.
- Pins and validates the first page's SnapshotID, verifies RunID and strict key ordering, and rejects oversized pages, empty snapshot IDs, and repeated cursors.
- Supports context cancellation before each page and visitor call, plus immediate visitor-error propagation.
- Returns a scan summary with snapshot ID, page count, and record count. This bounds consumer memory but does not create a transactional/distributed snapshot; writers should be fenced for exhaustive scans.
- Added streaming, ordering, cancellation, early-stop, and argument-validation tests. Exact-HEAD tests/race/vet/gofmt/CI remain unverified.


- P7-756 CI observation: Go workflow run #7880 failed without exposed job steps; fetching the job log returned BlobNotFound. Root cause unknown. Exact-HEAD Go tests, race, vet, and formatting remain unverified.


## P7-757 — Resumable task-result scans (2026-12-05)

- Added `ResumeScanTableIncrementalTaskResults` and kept the original scan API as a compatible start-from-zero wrapper.
- Scan summaries expose `NextCursor`; callers persist it with `SnapshotID` at fully consumed page boundaries and resume without rescanning earlier pages.
- Resume validates the snapshot/cursor pair and relies on the pager to reject stale or cross-run cursors.
- Cancellation/visitor errors return the last completed page boundary. Delivery is at-least-once: a partially consumed page may be replayed, so visitors must be idempotent.
- Added resume-boundary, continuation, partial-page error, and invalid-identity tests. Exact-HEAD test/race/vet/gofmt/CI status remains unverified.


## P7-758 — Concurrent DAG recovery (2026-12-05)

- Added `ReconcileCommittedRunConcurrent(ctx, now, maxConcurrency)` to recover committed task outputs in bounded DAG waves.
- Independent nodes in one ready wave apply sink writes through a fixed-size worker pool, bounding goroutines and active writes; a later wave starts only after all receipts in the current wave validate and scheduler state advances.
- Added context cancellation, worker-limit validation, receipt validation, and one final checkpoint after reconciliation.
- Custom sinks must be concurrency-safe for this opt-in API; built-in memory/file sinks serialize their internal state. Serial recovery remains available.
- Added a multi-stage DAG concurrency test and invalid-worker-limit test. Exact-HEAD test/race/vet/gofmt/CI remains unverified.


- P7-758 CI observation: Go workflow run #7898 failed without exposed job steps or a retrievable job log URL. Root cause unknown. A follow-up fix changed per-task goroutine fan-out to a fixed-size worker pool; exact-HEAD tests/race/vet/gofmt remain unverified.


## P7-759 — Durable progress checkpoints (2026-12-05)

- Added opt-in `ReconcileCommittedRunConcurrentWithOptions` with `CheckpointEachWave` while preserving the existing concurrent recovery API and its single-final-checkpoint default.
- Each fully validated DAG wave now transitions scheduler state and persists a checkpoint before dependent waves start. A partial wave is never checkpointed.
- Crash window remains explicitly at-least-once: sink writes before a wave checkpoint may replay, so idempotent sink deduplication is required.
- Added checkpoint-count/final-state tests and zero-worker validation. Exact-HEAD Go tests/race/vet/gofmt/CI remain unverified.


## CI observation

- Go workflow run #7908 for the P7-759 regression-test commit concluded as failed. The job endpoint exposed no steps and no job-log URL, so the failure cause is unknown. No passing test result is claimed.


## P7-760 — Concurrent recovery fault injection (2026-12-05)

- Added a deterministic sink wrapper that applies a committed payload, then loses the acknowledgement once.
- Verified that the failed wave does not advance scheduler state, while retry deduplicates the already-applied sink write and completes the task.
- This covers ambiguous sink acknowledgement and idempotent replay, not OS process termination or power-loss durability.
- Exact-HEAD Go tests/race/vet/gofmt/CI remain to be verified.


## CI observation

- Go workflow run #7916 for the P7-760 regression-test commit concluded as failed. The job endpoint exposed no steps and no job-log URL; the failure cause remains unknown. No passing test result is claimed.


## P7-761 — Persistent per-run task-result index (2026-12-05)

- Added a versioned, checksummed sidecar index per RunID and index-first publication for new task-result keys.
- File-store run enumeration now reads only indexed records; missing/corrupt indexes rebuild from the authoritative journal. Corrupt journal entries still fail closed. Added explicit `RebuildRunIndex(runID)`; a valid dangling index fails closed until an operator-directed rebuild.
- Index is derived metadata. Rebuild is O(total journal files); steady-state enumeration scales with records for the requested run. A crash between index and record publication leaves a detectable dangling key, not a silent omission.
- Exact-HEAD Go tests/race/vet/gofmt/CI remain to be verified.


## CI observation

- Go workflow run #7934 for the result-index regression tests concluded as failed. The job endpoint returned no steps and no job-log URL, so the failure cause cannot be diagnosed from the available CI metadata. No passing test result is claimed.


## P7-762 — Task-result index consistency audit (2026-12-05)

- Added `AuditRunIndex(runID)` for a locked, read-only comparison of persisted index keys against authoritative journal records, reporting missing and stale keys.
- Added concurrent-writer regression coverage and discrepancy tests. Explicit `RebuildRunIndex(runID)` remains the separate repair operation.
- Audit is intentionally O(total journal records); steady-state listing remains index-based.
- CI run #7943 failed; job steps were empty and log retrieval returned a missing-blob response. Cause remains unknown; no passing result is claimed.


## P7-763 — Operation-level recovery (2026-12-05)

- Added immutable task completion manifests to seal the exact committed operation-key set for multi-operation tasks.
- Sequential and concurrent recovery now apply every operation and validate every sink receipt before scheduler success. Multi-operation tasks without an exact manifest fail closed; single-operation legacy behavior remains compatible.
- Added regression tests for sequential, concurrent, and unsealed operation groups.
- Durable file-backed manifests and producer-side publication protocol remain follow-up work. Exact-HEAD CI/test validation is pending.


CI observation: Go workflow #7953 for the multi-operation regression tests concluded as failed. The job metadata exposed no steps and no job log URL; a log retrieval attempt returned BlobNotFound. The failure cause is therefore unknown, and no passing test result is claimed.


## P7-764 — Durable task completion manifest store (2026-12-05)

- Added a file-backed implementation of the P7-763 immutable completion-manifest contract.
- Persisted manifests use a versioned envelope, SHA-256 integrity check, bounded reads/writes, atomic temporary-file replacement, file and directory sync, and the existing cooperating-process lock protocol.
- Identical publication is idempotent; conflicting operation-key sets are rejected. Loads fail closed for invalid identity, duplicate/empty keys, unsupported versions, oversized content, and checksum corruption.
- Added round-trip, defensive-copy, immutable-publication, independent-instance concurrency, corruption, and invalid-input tests.
- The producer must still commit all operation journal entries before publishing the manifest; journal-plus-manifest publication is not one cross-file transaction.
- Exact-HEAD gofmt, unit tests, race detector, vet, and CI remain unverified. No test pass is claimed.




## P7-765 — Producer-side multi-operation commit protocol (2026-12-05)

- Added `CommitTaskExecutionOperations`: operation records are begun/committed in order and the immutable completion manifest is published only after all operation commits succeed.
- Retry detects already-committed operations and preserves their original result bytes instead of overwriting them with recomputed values.
- Added a write-capability interface separate from the read-only recovery manifest interface, preserving compatibility for existing recovery adapters.
- Added regression coverage for manifest publication failure/retry, committed-value preservation, exact manifest keys, and invalid/duplicate operation inputs.
- This is a recoverable ordered protocol, not a cross-file transaction. A crash before manifest publication leaves an unsealed task that recovery rejects.
- Exact-HEAD gofmt, unit tests, race detector, vet, and CI remain unverified; no passing result is claimed.

- Extended regression coverage to reopen file-backed result/manifest stores and to prove unsealed multi-operation recovery fails closed until the producer retries and publishes the manifest.


## P7-766 — Strict committed-run recovery consistency audit (2026-12-05)

- Added `AuditCommittedRun`, a read-only audit over run-scoped task-result journals and completion manifests.
- Validates run/task identity, valid result states, positive fencing tokens, non-empty unique idempotency keys, manifest identity, exact operation count, and exact sorted key equality.
- Strict audit requires a completion manifest even for single-operation tasks; normal recovery retains its legacy single-operation compatibility behavior.
- Returns deterministic per-task operation counts and sorted keys. Does not call the sink, mutate scheduler state, or checkpoint.
- Added regression tests for valid reports, no side effects, missing single-operation manifests, and missing/extra manifest keys.
- Audit is a point-in-time observation and does not acquire a run-wide producer freeze; callers should use it on quiescent runs.
- Exact-HEAD gofmt, unit tests, race detector, vet, and CI remain unverified; no passing result is claimed.



## P7-767 — Run-scoped producer/audit barrier (2026-12-05)

- Added a per-run in-memory operation-commit RW gate.
- Producer batches hold the shared gate for the complete journal-commit and completion-manifest publication sequence.
- Strict committed-run audits hold the exclusive gate, waiting for active producer batches and preventing new batches from starting until the audit completes.
- Added a synchronization regression test proving the audit waits for an active shared-gate holder and resumes after release.
- Guarantee applies only when producer and auditor use the same in-memory run object and producers publish through `CommitTaskExecutionOperations`. It is not a cross-process lock and does not cover direct result-store writes or separate run instances.
- Exact-HEAD gofmt, unit tests, race detector, vet, and CI remain unverified; no passing result is claimed.



## P7-768 — Cross-process file-backed run barrier (2026-12-05)

- Added a shared run-scoped lock-file protocol for producer batches and strict audits when both task-result and completion-manifest stores are file-backed.
- Producer and audit acquire the same lock derived from run ID, before taking their existing per-operation/per-manifest locks.
- Independent store instances/processes using the same durable root therefore serialize operation-log plus manifest publication against audit enumeration and verification.
- Rejects mismatched file-store roots; avoids silently claiming cross-process consistency when stores cannot share one lock namespace.
- Reuses existing O_EXCL lock acquisition, bounded wait, and fail-closed stale-lock timeout behavior. A crashed process may leave a stale lock requiring operator inspection; no automatic stale-lock stealing is attempted.
- Added tests for independent instance contention/release and different-root rejection.
- Exact-HEAD gofmt, unit tests, race detector, vet, and CI remain unverified; no passing result is claimed.



## P7-769 — Lock ownership metadata and versioned audit snapshots (2026-12-05)

- Lock files now contain versioned JSON metadata with a cryptographically random 128-bit LockID, PID, hostname, and UTC creation time.
- Added read-only `InspectRunLock` for structured lock diagnostics.
- Lock release rereads metadata and removes the lock only when the LockID still matches the releasing acquisition.
- Added version-1 SHA-256 snapshot identity to strict audit reports. The digest covers normalized task/operation details and the complete sorted journal records, including opaque result bytes.
- Added regression tests for structured lock inspection, replacement-lock preservation, and stable audit digests.
- No automatic stale-lock stealing or PID/age-based liveness inference is implemented. Operators must independently verify process state before manual stale-lock removal.
- Exact-HEAD gofmt, unit tests, race detector, vet, and CI remain unverified; no passing result is claimed.



## P7-770 — Durable immutable audit snapshot history (2026-12-05)

- Added `SaveAuditSnapshot`, `LoadAuditSnapshot`, and `ListAuditSnapshots` to the file-backed execution store.
- Audit reports are stored as versioned JSON envelopes under a path derived from hashed RunID and validated report digest; caller-controlled identifiers are not used as raw path components.
- Writes are serialized by the existing run lock and use a private temporary file, file sync, atomic rename, and directory sync.
- Repeated identical saves are idempotent; a digest collision with different serialized report content is rejected.
- Loads validate envelope version/checksum, report identity, sorted unique task IDs and operation keys, and total operation count. Returned reports are detached copies.
- The envelope checksum verifies persisted report bytes; semantic SnapshotDigest still identifies the journal/report input from the original audit and cannot be independently recomputed from the report alone because journal records are not embedded.
- Added round-trip, idempotence, list, detached-copy, malformed identity, and corruption tests.
- Exact-HEAD gofmt, unit tests, race detector, vet, and CI remain unverified; no passing result is claimed.



## P7-771 — Journal identity and historical audit comparison (2026-12-05)

- Strict audit reports now include JournalRecordCount and JournalDigest, where the digest covers the complete deterministically ordered journal record set, including non-committed states.
- SnapshotDigest continues to bind the normalized task/operation report to the complete journal records, including opaque result bytes and metadata.
- Added CompareAuditSnapshot to load/verify a persisted immutable report and compare it against a freshly computed audit; a valid mismatch is returned as Matches=false, not treated as a storage error.
- Validation now requires a valid journal digest and consistent journal/committed-operation counts.
- Added matching-history and journal-metadata drift tests.
- Exact-HEAD Go formatting, unit tests, race detector, vet, and CI remain unverified.



## P7-772 — Read-only cross-store recovery preflight (2026-12-05)

- Added PreflightRecovery to assess the scheduler snapshot, durable checkpoint, full task result journal, and strict completion manifest audit before recovery side effects.
- Validates checkpoint invariants and run/schedule/version identity; compares checkpoint task identities with the current run.
- Reports journal state counts, unresolved operation keys, committed task count, recoverable committed tasks, already reconciled tasks, and blockers.
- Includes strict audit and journal digests; compares a journal fingerprint taken before the audit with the audit digest to detect journal changes during the preflight interval, including same-count changes.
- The method is read-only: it does not call the sink, mutate scheduler state, or write checkpoints.
- Added tests for valid preflight, missing checkpoint, unresolved executing operation, and side-effect absence.
- Exact-HEAD gofmt, unit tests, race detector, vet, and CI remain unverified.



## P7-773 — Deterministic recovery plan and durable publication (2026-12-05)

- Added BuildRecoveryPlan: successful read-only preflight plus a second strict audit, with digest/count comparison to reject journal drift.
- Emits one sorted apply_committed_output action per committed operation for tasks not already marked successful; it does not execute actions or mutate runtime state.
- Plan identity is a SHA-256 content ID over run/checkpoint/audit/journal identity and the sorted action set. CreatedAt derives from the durable checkpoint timestamp (or run snapshot fallback), making repeated builds stable for unchanged state.
- Added immutable checksummed file storage with hashed run paths, bounded reads/writes, private temporary files, fsync, atomic rename, directory sync, idempotent publication, and strict load validation.
- Added deterministic generation, blocked-preflight, round-trip, idempotence, detached-load, corruption, content-mutation, and path-safety tests.
- Recovery action execution and durable per-action progress are intentionally not implemented in this phase; execution must revalidate plan digests immediately before side effects.
- Exact-HEAD gofmt, unit tests, race detector, vet, and CI remain unverified.



## P7-795 — Variance-aware generic conflict paths (2026-12-05)

- Extended structural generic mismatch-path reporting through function return types, including nested record fields.
- Function parameter domains are intentionally excluded from callback-result evidence paths because they are contravariant; this avoids attributing a result-inference conflict to a callback input annotation.
- Added regression tests for nested covariant return paths and parameter-domain exclusion.
- Verification: implementation and tests committed; exact-HEAD gofmt, unit tests, race detector, vet, and CI have not yet been verified. No passing test claim is made.


## P7-796 — Nested callback variance regression coverage (2026-12-05)

- Added regression coverage for mismatch paths propagated through multiple callback return layers, including a nested record field path such as `return.Next.return.Value`.
- Added coverage ensuring nested callback parameter-domain differences do not produce covariant result-evidence paths.
- Added coverage for a function return-presence mismatch, reported at the `return` path.
- The current implementation already recursively follows function return positions while excluding parameter domains; this phase locks that behavior down at deeper nesting levels.
- Exact-HEAD gofmt, semantic package tests, full test suite, race detector, vet, and CI remain unverified. No passing test claim is made.

- CI follow-up: the push workflow for the earlier P7-796 commit created a failed job but exposed no job steps; downloading its log returned 404 (missing log blob). This is an infrastructure/runner-level failure signal, not evidence that the Go tests passed or failed. A new workflow should be checked for the formatted test commit.

- CI follow-up for formatted regression-test commit `eec0584`: GitHub Actions run #8213 completed with a failed `test` job, but the job response contains no steps or log URL. The failure cannot be attributed to source compilation or test assertions from the available evidence; local/exact-HEAD Go verification remains outstanding.


## P7-797 — Variance-aware nested generic unification (2026-12-05)

- Fixed generic unification for function types nested inside records, lists, and other argument shapes: callback parameter domains are no longer unified as covariant evidence.
- Nested function return positions continue to contribute generic evidence through the covariant unifier.
- Preserved structural checks for callback arity, optionality, and return-presence.
- Added regressions proving a nested callback parameter does not bind a generic variable, while a nested callback return does.
- Verification: implementation and regression tests committed. Exact-HEAD gofmt, go test ./semantic, full suite, race detector, vet, and CI remain unverified; previous workflow runs exposed failed jobs without diagnostic logs.

- CI follow-up for P7-797 code commit `8fb1fb4`: GitHub Actions run #8217 completed with a failed `test` job; the job payload exposes no steps or log URL. The available CI metadata is insufficient to attribute the failure to compilation, assertions, or runner setup. Exact-HEAD local Go verification remains outstanding.

- P7-797 follow-up correction: separated root generic function-signature unification from nested callback unification. Root signature parameters still contribute ordinary data-argument evidence (including list<T>); function types nested within those parameter types use callback variance and do not infer from callback parameter domains. Existing root-signature regression coverage is retained. This correction supersedes the overly broad interpretation in the initial implementation note.

- CI follow-up for root-signature preservation correction `e310ac9`: workflow run #8222 completed with a failed `test` job, but the job response again contains no steps or log URL. The failure remains unattributable from available CI metadata; no test-pass claim is made.


## P7-798 — Generic lower/upper bounds and subtype propagation (2026-12-05)

- Added a standalone generic constraint set with lower bounds (`L <: T`), upper bounds (`T <: U`), and variable subtype relations (`T <: U`).
- The solver propagates lower bounds from subtype to supertype and upper bounds in the reverse direction until reaching a deduplicated fixed point, including cyclic relation graphs.
- Lower evidence is merged with the existing structural generic evidence merger; incompatible lower evidence and lower/upper contradictions are reported as errors.
- Variables with upper bounds only remain unresolved rather than being incorrectly inferred as the upper bound.
- Solve returns detached substitutions and does not mutate stored evidence. Added tests for success, conflicting lower/upper bounds, relation propagation, unresolved variables, invalid names, and detached results.
- Verification: implementation and tests committed; exact-HEAD gofmt, semantic package tests, full suite, race detector, vet, and CI are pending.

- CI retry for P7-798 source/test commit `808b038`: re-ran failed job in workflow #8228. The retry also completed as failed and again returned no steps or log URL. This repeated metadata-only failure still does not identify a source-level test failure; exact-HEAD local verification remains necessary.


## P7-799 — Bound solver integration into generic unification (2026-12-05)

- Integrated the P7-798 bound solver into the transactional `unifyTypeVariables` publication path. Candidate substitutions are checked/normalized through a detached constraint set before they are committed to the caller's map.
- Existing alias chains are resolved against the candidate substitution before collecting concrete lower-bound evidence; unresolved/cyclic aliases are not forced into arbitrary concrete types.
- Added a regression proving that evidence for U resolves an earlier T=U alias, plus a cyclic subtype-relation convergence test.
- Verification: implementation and tests committed; exact-HEAD gofmt, `go test ./semantic`, full suite, race detector, vet, and CI are pending. Previous CI metadata-only failures are not treated as test results.


## P7-800 — Variance-aware lower/upper evidence collection (2026-12-05)

- Generic function-signature matching now collects bounds while traversing the original pattern/actual type pair, before publishing substitutions.
- Root declared function parameters continue to contribute lower-bound evidence from actual argument types. Nested function parameter domains reverse polarity and contribute upper bounds; nested function returns preserve the current polarity.
- Structural propagation covers List, Table, Nullable, Record fields, and nested Function types. Variable-to-variable evidence is represented as subtype relations.
- The collected upper bounds are solved together with concrete candidate substitutions, so callback parameter constraints can reject an otherwise plausible inference without leaking partial bindings.
- Added regressions for a callback parameter upper-bound conflict and a compatible permissive upper bound. Exact-HEAD formatting, semantic/full tests, race detector, vet, and CI remain pending.

- CI for P7-800 HEAD `09a8afc`: workflow #8243 failed; its `test` job exposed neither step summaries nor a log URL. Retrying the failed job also failed with no step/log metadata. A local clone/test attempt could not start because the execution environment could not resolve github.com; no test-pass claim is made.


## P7-801 — Structural provenance for generic bound diagnostics (2026-12-05)

- Added `AddLowerBoundAt` and `AddUpperBoundAt` while preserving the existing bound APIs.
- Generic lower/upper bounds now retain structural origins. Solver conflict messages identify both the lower- and upper-bound paths.
- Variance traversal now labels root parameters, nested list/table items, record fields, callback parameters, and callback returns.
- Added an end-to-end collector regression proving a lower/upper conflict reports `parameter.values.item` and `parameter.mapper.callback.item`.
- Exact-HEAD formatting, unit tests, race detector, vet, and CI remain unverified. The preceding workflow run #8243 and its retry failed without retrievable job logs.


## P7-802 — Typed generic constraint conflicts (2026-12-05)

- Added `GenericConstraintError`, exposing the generic variable, both conflicting types, both structural source paths, and the violated constraint category.
- `GenericConstraintSet.Solve` now returns this typed error for incompatible lower bounds and lower/upper-bound violations; callers can inspect it with `errors.As`.
- Extended the collector-level regression to assert the concrete error type, type evidence, and both paths.
- CI for the provenance code commit failed as workflow #8247; retry also failed. GitHub returned no job steps, log URL, or artifacts. No local Go test result is available.

- CI for typed-diagnostic code commit `c6f2382`: workflow #8252 failed; the job again returned no step summaries, logs URL, or downloadable artifacts. The failed-job retry was requested; result not yet observable. Exact-HEAD tests remain unverified.


## P7-803 — Detailed generic unification diagnostics (2026-12-05)

- Added `unifyTypeVariablesDetailed`, returning an inspectable error while preserving the existing bool-returning `unifyTypeVariables` compatibility wrapper.
- Added `GenericUnificationError` for constraint-collection and structural-unification failures, with `Unwrap` support.
- Changed the internal candidate constraint-solving path to return errors rather than collapsing every solver failure to `false`; `GenericConstraintError` now reaches detailed callers unchanged.
- Added tests for typed constraint-error propagation, atomic rollback, structural failure classification, and deterministic first-conflict selection by sorted generic variable name.
- Exact-HEAD Go formatting/tests/race/vet and CI remain unverified; recent Actions jobs have failed without accessible step logs.


### P7-803 follow-up — Structural mismatch paths

- `GenericUnificationError.Path` now identifies the first mismatch in root function parameters/returns, nested callback shape/returns, list items, table rows, nullable items, and record fields (including optionality).
- Nested callback parameter domains remain shape-only and are not recursively treated as generic evidence, preserving the established callback inference contract.
- Regression coverage asserts a nested list-item mismatch path (`type.item`).
- Workflow #8259 for the detailed-unification code commit failed with no retrievable job steps/logs/artifacts. No local Go test execution has been established.

- CI for structural-path code commit `947001b`: workflow #8264 failed; its only `test` job exposes no steps, no log URL, and no retrievable logs. A failed-job retry was requested; no successful verification is recorded.


## P7-804 — Semantic analyzer diagnostic propagation (2026-12-05)

- Migrated ordinary invocation argument inference in `semantic/infer.go` from the bool generic-unification API to `unifyTypeVariablesDetailed`.
- Analyzer diagnostics now include the first structural mismatch path, or typed generic constraint variable/category and both recorded structural origins when available.
- Added `unifyCallbackTypeVariablesDetailed`, retaining callback-specific variance and transactional candidate updates; callback shape/optionality/result failures now carry paths.
- Migrated callback invocation inference to the detailed callback API.
- Added regressions for callback result and optionality paths, callback rollback, and an end-to-end invocation diagnostic showing `type.item`.
- Verification is pending: exact-HEAD formatting, semantic/full tests, race detector, vet, and CI. Prior Actions jobs have returned failures without steps/logs; no test pass is claimed.

- CI for analyzer-integration code commit `721c1cd`: workflow #8273 failed; job `test` again exposed no step summaries and no log URL. A failed-job retry was requested; outcome remains unverified. Exact-HEAD Go tests, formatting, race detector, and vet have not been confirmed.

- Follow-up: analyzer-facing mismatch paths are now qualified with the declared parameter name (for example `parameter.values.type.item`), and the end-to-end test asserts the fully qualified path.

- CI for the parameter-qualified-path code commit `d08681e`: workflow #8279 failed; job `test` has no retrievable steps or log URL. The same metadata-only failure pattern persists. No local Go execution is available in this session.

## P7-805 — Callback generic constraint diagnostics (2026-12-05)

- Callback invocation inference now preserves typed `GenericConstraintError` details instead of reducing every callback conflict to a generic “does not satisfy” message.
- Diagnostics include the generic variable, violated constraint category, and both structural evidence paths when available, qualified by the callback parameter name in the surrounding message.
- Existing `GenericUnificationError` structural mismatch paths remain unchanged.
- Source commit: `c3f51d0`.
- Verification remains pending: exact-HEAD gofmt, semantic/full tests, race detector, and vet have not been run in this session. The latest Actions run #8282 failed with a metadata-only job response (no steps or logs), so it does not establish a source-level failure or a passing test result.

## P7-806 — End-to-end callback conflict path regression (2026-12-05)

- Added an analyzer-level regression where an ordinary argument binds a generic variable and a callback return supplies incompatible evidence for that same variable.
- The test asserts that the diagnostic identifies the callback parameter and return position as `parameter.mapper.callback.return`, rather than exposing only a low-level unqualified path.
- Test commit: `680bc1f`.
- Verification remains pending: this session has not executed Go locally. GitHub Actions results must be checked for the exact commit before treating the regression as passing.

## P7-807 — Nested callback optionality validation (2026-12-05)

- Generic bound collection now validates nested callback parameter optionality before traversing callback parameter/return types.
- An incompatible callback shape is rejected before it can contribute partial generic bounds to a caller-reused constraint set.
- Added a regression asserting that a required/optional callback parameter mismatch is rejected and leaves the generic substitution set without evidence for the callback's type variable.
- Implementation commit: `e97aa60`; regression commit: `e67d380`.
- Verification remains pending: no local Go toolchain execution was available in this session. Check the exact implementation/test commits in GitHub Actions before treating this change as passing.

## P7-808 — Transactional generic constraint collection (2026-12-05)

- Generic function-signature evidence is now collected into a detached staging constraint set.
- Bounds, provenance paths, and subtype relations are committed to the caller's set only after the entire signature traversal succeeds.
- Added a regression with an early ordinary argument and an earlier nested callback parameter that both contribute evidence before a later nested callback shape failure. The test asserts the failed collection preserves pre-existing constraints and leaks neither new generic binding.
- Implementation commit: `0e8bea1`; regression commit: `7056d3d`.
- Verification remains pending: this session cannot run Go locally. GitHub Actions must be checked for the exact commits; prior failures have exposed no actionable step logs.

## P7-809 — Nested function variance regression coverage (2026-12-05)

- Added coverage for generic variables in callback parameter positions (contravariant upper bounds), callback return positions (covariant lower bounds), and nested callback parameters (double polarity reversal).
- The upper-bound case checks that an existing numeric lower bound conflicts with a text upper bound and that both evidence paths are preserved.
- This is regression coverage of the existing polarity traversal; no claim is made that all M function variance rules are now fully implemented.
- Test commits: `fac0bf2`, `0821935`, `0995657`.
- Verification remains pending: no local Go execution is available in this session.

## P7-810 — Record field shape and nested container constraints (2026-12-05)

- Generic constraint collection now rejects a missing required record field and rejects an optional actual field when the pattern requires that field.
- Optional pattern fields may remain absent without contributing generic evidence.
- Added regression coverage for all three record-field cases, including checks that rejected collection does not leak substitutions.
- Added nested `Nullable<List<T>>` propagation coverage to verify structural traversal reaches the inner generic variable.
- Implementation commit: `4c94102`; regression commits: `ec86e4e`, `ff25faf`.
- Verification remains pending: no local Go execution is available in this session; CI results must be checked for the exact commits.

## P7-811 — Table row and nested Record constraint traversal (2026-12-05)

- Added regression coverage for generic collection through `Table<Row>` where the row is a Record.
- A nested required-field mismatch after an earlier generic-bearing field must reject collection without leaking the earlier inferred variable.
- Added a positive case for `Table<Record<payload: Nullable<T>, tag?: text>>` against a row without the optional tag; the nested variable must infer as number.
- This batch adds regression coverage to the existing recursive Table/Record/Nullable traversal; it does not claim full table type compatibility.
- Test commit: `b2f7706`.
- Verification remains pending until the exact commit is tested; no local Go execution is available.

## P7-812 — Canonical Record shape rules and mismatch paths (2026-12-05)

- Generic constraint collection now delegates Record shape validation to the same `recordUnificationShapeCompatible` helper used by structural unification, avoiding drift in required/optional, open/closed, and extra-field behavior.
- Structural mismatch diagnostics now identify open-record incompatibility and extra actual fields, in addition to missing required fields and optionality mismatches.
- Generic function unification preserves the structural mismatch path even when the constraint-collection stage rejects the shape.
- Added table-driven regression coverage ensuring collection and final unification agree for closed records with extra fields, open patterns, and open actual records; failure cases also assert that caller substitutions remain unchanged.
- Implementation commits: `0e45d1c`, `cd2557b`, `04380a6`; regression commit: `3a8a30c`.
- Verification remains pending: no local Go toolchain execution is available. CI must be checked for the exact test commit.

## P7-813 — Recursive mismatch paths through nested callbacks (2026-12-05)

- Replaced the one-level nested-callback special case in function mismatch reporting with recursive traversal in `genericUnificationTypeMismatchPath`.
- Recursive paths now descend through callback parameters and returns as well as List, Nullable, Table rows, and Record fields; callback parameter optionality is reported at its exact nested position.
- Added regressions for a primitive mismatch inside two callback layers and a Table/Record path, plus optionality mismatch two callback layers deep.
- Implementation commit: `32eda6c`; regression commit: `57dab8a`.
- Verification is pending. No local Go execution is available, and the repository Actions job has so far returned no readable logs.

## P7-814 — Preserve generic constraint provenance across relation graphs (2026-12-05)

- `GenericConstraintSet.Solve` now propagates lower- and upper-bound source paths together with their types across every `Sub <: Super` edge.
- Provenance is copied into detached working maps, so solving does not mutate the caller's constraint set.
- Added regressions for a multi-edge relation chain, a cyclic relation graph, and repeated solving to verify both original diagnostic paths and source-map immutability.
- Implementation commit: `6d64b6f`; regression commit: `925b995`.
- Verification remains pending: the repository's Actions jobs have not exposed readable logs, and no local Go execution is available in this session.
- Additional fixed-point regression: a compatible two-variable cycle with a propagated upper bound resolves both variables consistently (`28e3522`).

## P7-815 — Compact consumed generic-constraint worklist

- Added amortized worklist prefix compaction to the generic subtype-bound solver; long propagation runs no longer retain every processed queue entry until solving completes.
- Preserved pending-arc order and the in-queue de-duplication invariant. Compaction copies only entries after the currently consumed arc and resets the cursor so the first pending entry is processed next.
- Added a self-contained 2,048-variable chain regression covering forward lower-bound and reverse upper-bound propagation across the compaction boundary.
- Verification remains pending: exact-HEAD gofmt, `go test ./...`, race, vet, and benchmarks have not been confirmed. The latest observed Actions run failed with no job steps/logs, and no local Go execution has been performed.

- Added amortized worklist prefix compaction to the generic subtype-bound solver. Long propagation runs no longer retain every processed queue entry until the solve completes.
- Preserved pending-arc order and the existing in-queue de-duplication invariant.
- Added a 2,048-variable chain regression covering forward lower-bound and reverse upper-bound propagation through the compaction boundary.
- Exact-HEAD formatting, unit tests, race, vet, and CI remain to be confirmed; no test pass is claimed.

- Added amortized worklist prefix compaction to the generic subtype-bound solver. Long propagation runs no longer retain every processed queue entry until the solve completes.
- Preserved pending-arc order and the existing in-queue de-duplication invariant.
- Added a 2,048-variable chain regression covering forward lower-bound and reverse upper-bound propagation through the compaction boundary.
- Exact-HEAD formatting, unit tests, race, vet, and CI remain to be confirmed; no test pass is claimed.


## P7-816 — Public detached cloning for generic constraints

- Exposed `GenericConstraintSet.Clone()` for speculative/incremental inference branches.
- Deep-copies lower/upper bounds, subtype relations, and structural provenance; nil receiver returns an empty set.
- Added branch-isolation, source/clone mutation, failed speculative solve, and nil-receiver regressions.
- Exact-HEAD formatting, unit tests, race, vet, and benchmarks remain unverified; no passing result is claimed.


## P7-817 — Atomic merge for generic constraint sets

- Added `GenericConstraintSet.Merge` for combining independently collected lower/upper bounds, subtype relations, and provenance.
- Merge stages changes in a detached clone and publishes only after all constraints validate; invalid input cannot partially mutate the receiver.
- Added coverage for provenance preservation, source/receiver isolation, invalid-relation rollback, and nil contracts.
- Exact-HEAD gofmt, tests, race, vet, and CI remain unverified; no passing result is claimed.


## P7-818 — Deterministic generic constraint fingerprints

- Added SHA-256 fingerprints over generic lower/upper bounds, provenance, and subtype relations for safe memoization keys.
- Relation order is normalized; bound evidence order is retained because it can affect diagnostic ordering. Length-prefixed encoding avoids ambiguous field concatenation.
- Nil and empty sets share an identity; fingerprinting is read-only and standard-library-only.
- Added regressions for order stability, state/provenance invalidation, and nil/read-only behavior.
- Exact-HEAD gofmt, tests, race, vet, and CI remain unverified; no passing result is claimed.


## P7-819 — Concurrent generic inference result cache

- Added a standard-library-only, concurrency-safe cache keyed by complete generic constraint fingerprints.
- Substitution maps are detached on Store and Get; callers control which successful results are cached.
- Added Get/Store/Delete/Clear/Len, nil-receiver behavior, provenance-sensitive keys, and concurrent-access regressions.
- Exact-HEAD gofmt, tests, race, vet, and CI remain unverified; no passing result is claimed.


## P7-820 — Bounded generic inference cache

- Added configurable FIFO capacity (default 256), deterministic oldest-entry eviction, and hit/miss/eviction statistics.
- Preserved copy isolation and concurrency safety; Delete and Clear maintain queue/index consistency, with Clear retaining cumulative counters.
- Added regressions for eviction order, statistics, lifecycle operations, and default capacity.
- Exact-HEAD formatting, tests, race, vet, and CI remain unverified; no passing result is claimed.


## P7-821 — Cached generic constraint solving

- Added GenericConstraintSet.SolveCached to connect the bounded inference cache to the solver.
- Successful substitutions are cached and defensively copied; cache hits skip recomputation. Failed solves are not cached, preserving current diagnostics.
- Added regressions for miss/hit behavior, mutation isolation, repeated failures, and nil-cache fallback.
- Exact-HEAD formatting, tests, race, vet, and CI remain unverified; no passing result is claimed.


## P7-822 — Recursive generic type substitution

- Added SubstituteType for recursive TypeVariable replacement across Nullable, List, Record, Table, and Function types.
- Added InstantiateGenericType as a signature-level entry point; substitutions are simultaneous and deep-copied to isolate source and replacement trees.
- Added regressions for nested structures, metadata preservation, unmapped variables, simultaneous substitution, and alias isolation.
- Exact-HEAD formatting, tests, race, vet, and CI remain unverified; no passing result is claimed.


## P7-823 — Generic instantiation cache

- Added a bounded FIFO cache for instantiated semantic types, keyed by SHA-256 of a versioned structural signature encoding plus sorted generic substitutions.
- Added defensive copy boundaries, Delete/Clear, hit/miss/eviction statistics, and InstantiateGenericTypeCached integration.
- Added tests for signature/substitution separation, deterministic map ordering, cache reuse, mutation isolation, FIFO lifecycle, and concurrent access.
- Exact-HEAD formatting, tests, race, vet, and CI remain unverified; no passing result is claimed.


## P7-824 — Recursive type graph validation

- Added cycle detection for semantic type pointer graphs while allowing shared acyclic subtrees.
- Added checked substitution and instantiation APIs that reject cycles in signatures and replacement types with structural error paths.
- Added regression tests for source/replacement cycles, nested paths, shared DAGs, and valid instantiation equivalence.
- Exact-HEAD formatting, tests, race, vet, and CI remain unverified.

## MError diagnostic-boundary regression follow-up (2026-12-05)

- Added regression coverage for nil `*MError` receivers: both `Error()` and `GoString()` must return the stable `M error` diagnostic instead of panicking.
- Added coverage that a structured M error remains discoverable through ordinary Go error wrapping via `errors.As`, preserving the host-boundary interoperability contract.
- These tests complement the existing lazy-record formatting checks across `%v`, `%s`, `%q`, `%+v`, and `%#v`; formatting must not force lazy M error fields or expose their internal thunk representation.
- Commit: `21d03bb801d25c2f408c21671f2dce20ded71a64`.
- Exact-HEAD CI has not yet been observed for this commit. The tests are added but are not reported as passing until the matching workflow completes.

## P3 generic type instantiation cache acceptance follow-up (2026-12-05)

- Added positive-path coverage for `InstantiateGenericTypeCachedChecked`: the first valid call populates the cache, a repeated call is a hit, and callers receive detached result trees so mutating one returned type cannot corrupt the cached value.
- Added a cyclic-signature rejection test proving validation happens before cache lookup/accounting or insertion; invalid graphs leave entries, hits, and misses unchanged.
- These tests complement the existing cyclic replacement rejection and shared-subtree acceptance cases. They validate the checked API boundary, not full M generic type compatibility.
- Commit: `e77b9565e157cdc3b8c4baa705faf651c64f21c3`.
- Exact-HEAD CI has not yet been observed; no test pass is claimed.

## P3 deterministic generic validation diagnostics (2026-12-05)

- Consolidated acyclic-graph validation for generic signatures and substitutions into one shared validation path used by both checked substitution and checked cached instantiation.
- Checked cached instantiation now validates replacement names in sorted order, matching the deterministic diagnostic behavior of `SubstituteTypeChecked`; map iteration order can no longer select a different first invalid replacement.
- Added a repeated regression test with two cyclic replacements to assert that the lexicographically first invalid binding (`A`) is always reported.
- Commits: `a3ed35cda5370726875e84b5d5dfe9b4ea76ee24`, `8b95e8ac86dba2548230c03e9e7ca43cca8b4c4b`, `bdbe9b4807984b3957e640efcc5e120821b542f7`.
- The preceding exact-HEAD workflow run #8431 failed; its job log was unavailable through the connector. The deterministic-validation commits are newer and require their own CI result. No test pass is claimed.

## P2 semantic AST type-conversion hardening (2026-12-05)

- Hardened `TypeFromAST` against typed-nil pointers for primitive, nullable, list, record, function, and table type nodes. Go interfaces containing typed nil pointers are non-nil, so the previous type switch could dereference nil and panic during recovery or host-built AST conversion.
- Each typed-nil node now normalizes to `UnknownType`, matching the existing nil-interface and unsupported-expression fallback policy.
- Added table-driven regression coverage for all six concrete pointer node kinds.
- Commits: `a56455397df62d2d4c2d105f397af105139bad76`, `d921dda0ac9ada3517cc8290d53aad1f893945b2`.
- No local Go test execution is available in this workflow. CI result for the latest HEAD is checked separately; no test pass is claimed without a completed successful run.

## P3 semantic expression-inference nil-safety (2026-12-05)

- Hardened `typeInferencer.infer` against typed-nil AST expression pointers stored in the `ast.Expr` interface. These values are not equal to a nil interface and previously could pass the nil guard and panic during type-switch dereferences.
- Added a single pointer-nil guard before expression cache/map access and recursive inference. Nil/typed-nil expressions conservatively produce `UnknownType`, preserving the inference pass's existing recovery policy.
- Added regression coverage for 22 concrete AST expression node pointer types, including literal, binding, control-flow, operator, invocation, collection, function, error/try, metadata and section-access nodes.
- Commits: `0709913d865cb5f02697deb17e1bb423693da02b`, `0f8f8d90dafb27c2f141098797a28ee46d6a4ea2`.
- No local Go test execution is available in this workflow. Exact-HEAD CI is checked separately; no test pass is claimed without a completed successful run.

## P3 semantic visitor nil-safety (2026-12-05)

- Hardened semantic AST traversal in `visitExpr`, `visitBareIdentifiers`, and `visitType` against typed-nil interface values. This closes the same Go interface edge case across model analysis and name/reference diagnostics, not only type inference.
- Added a shared nil-node predicate and regression coverage for expression, section-access, TypeFromExpression, nullable, list, record, function and table AST node pointers.
- Commits: `6c0f4dae59f8782e0018eb4b3b162917003aa597`, `76fe6f56de9884b1ac1b971723387d99e8261cbe`.
- No local Go test execution is available in this workflow. Exact-HEAD CI is checked separately; no test pass is claimed without a completed successful run.

## P3 unified semantic analysis entry point (2026-12-05)

- Added `semantic.AnalyzeProgram(program, registry)` and `AnalysisResult`, combining declaration indexing, explicit-registry name resolution, conservative type inference, and one deduplicated diagnostic stream.
- The pipeline preserves the pass dependency order: build/resolve names first, then infer expression types against those bindings. Builtin signatures remain caller-controlled; a nil registry does not silently inject a guessed standard library.
- Added integration coverage for model/resolution identity, an inference diagnostic flowing into the unified result, and nil-program behavior.
- Commits: `25567e52cf39cb2ad11c576cafaee2e125937a92`, `c75a005fd26c511d1369cf7fb824e9e9556c5221`.
- Validation: no local test execution; exact-HEAD CI result recorded below when available.

## P3 positive type-test flow refinement (2026-12-05)

- Added conservative flow-sensitive refinement for the then-branch of `if value is T then ...`. Direct identifiers (including parenthesized forms) bound to lexical declarations can be refined from `any`/`unknown` to `T`, nullable values to their compatible non-null inner type, or retain an already narrower compatible type.
- Refinement is scoped to the then-branch and restored afterward; unrelated concrete types are not rewritten. The implementation intentionally does not invent union types or claim full control-flow analysis.
- Added tests asserting the then-branch expression receives the refined type while incompatible branch joins remain `unknown` under the existing conservative common-type policy.
- Commits: `07a29993f136552c2d81e6b43c8556556d0e4ea5`, `d475665b0f1fff814e49e59c69ae9454b7487df6`, `4dee93a3d99ccee6dcf939556f87ca8cf38537fb`.
- No local Go test execution; exact-HEAD CI is checked separately.

## P3 nullable negative type-test refinement (2026-12-05)

- Extended `if` branch inference to use a precisely representable negative fact: when a value has type `nullable T`, the test `value is T` succeeds with `T` in the then-branch and leaves exactly `null` in the else-branch, provided the inner type is assignable to the tested type.
- The refinement is scoped and restored around the else-branch. No broad complement approximation is attempted for `any` or unrelated concrete types because the current type algebra has no union/intersection representation.
- Added a regression test verifying then=`text`, else=`null`, and the joined function result remains nullable text.
- Commits: `d2d3e3397ae320ab31d269c6c8c14812ba89f402`, `4281f15eed5bb40a408fa980c81c955d12144658`.
- No local Go test execution; exact-HEAD CI is checked separately.

## P3 negated type-test flow facts (2026-12-05)

- Unified direct `is` branch refinement into `inferBranchWithTypeTest`, shared by then/else inference.
- Parenthesized `not (value is T)` now reverses branch polarity: for `nullable T`, the true branch narrows to `null` and the false branch narrows to `T`.
- For `any` and other domains without an exactly representable complement, negative narrowing is intentionally skipped; the positive branch still narrows normally.
- Added regression tests for both branches of a negated nullable type test and conservative handling of negated `any`.
- Commits: `0dab823c867e8633677a5adbc9e00c7833848632`, `5172bafe05f0f16484191cd89ea2ede37ebec16f`.
- No local Go test execution; CI is checked against the final documentation commit.

## P7-825 — Nullability-preserving conditional type joins (2026-12-05)

- Conditional branch joins now treat `any` as the top type before permissive assignability checks, preventing an `any` branch from being incorrectly narrowed to `null`.
- A `null` branch joined with a concrete type now produces the corresponding nullable type; an existing nullable type is preserved, and two null branches remain null.
- Added parser-to-inference regression coverage for both branch orders, nullable-plus-null, any-plus-null in both orders, and null-plus-null.
- Commits: `29ceee8742d81b1427615095f93f6e542a097789`, `d3bdbaa9ef90335ea64a3f5219be1912c9b1cf12`, documentation `P7-825`.
- Exact-HEAD gofmt, focused tests, full tests, race, vet, and CI are not yet confirmed. No test pass is claimed.

## P7-826 — Structural conditional branch joins (2026-12-05)

- Added recursive joins for list element, table row, and same-shape record field types in conditional expressions.
- Record joins require identical field order/names, optionality, and open/closed status; no implicit shape widening is performed.
- Nested null/nullable/any/unknown evidence is handled recursively.
- Added parser-to-inference coverage for records, nested records, list items, and table rows, plus conservative shape rejection tests.
- Commit references: `e47bb788e2425158a65788219a7602dc6249083e`, `06d9f538c62858b2bec7b693532cdf6587bebcd3`, documentation `P7-826`.
- Exact-HEAD formatting, Go tests, race, vet, and CI remain unverified.

## P7-827 — Nullable structural branch joins (2026-12-05)

- Structural branch joining now unwraps and recursively merges nullable payloads, then restores nullability.
- Nullable-with-unknown-payload can be refined by a known compatible structural payload while retaining nullability.
- Added direct regression coverage for nullable records, nested nullable fields, nullable/non-null records, nullable-unknown payloads, and nullable records nested in lists.
- Commit references: `5db603a05ba05bbdc215f276f138e2c22a8443f3`, `417838e6983bcbdddf0db665fce9ffd454521ac1`, `9707243362479ac8e0b59ed6fdf0554a3e2a0458`.
- Exact-HEAD formatting, Go tests, race, vet, and CI remain unverified.

## P7-828 — Record shape and optional-field joins (2026-12-05)

- Record branch joins now preserve shared fields, recursively merge their types, and mark a shared field optional if either branch declares it optional.
- Fields present in only one branch are included as optional; different known field sets widen the result to an open record so both closed inputs remain assignable.
- Result field order is deterministic: left-branch order followed by right-only fields.
- Conflicting types for a shared field still reject the join rather than degrading to `any`.
- Added parser and direct semantic tests for disjoint fields, required/optional fields, open/closed records, and source-to-result assignability.
- Commits: `dde7c554285e61d9218fcc9dbf74fafe5efbdea7`, `cccb48be06baf8ea169683f2927b593416296107`, `4cb65779f528860ed3454ccebb5f30951e8c2a66`.
- GitHub Actions reports failure with no runner/step details; exact-HEAD Go validation remains unconfirmed.

## P7-830 — Function branch joins with variance (2026-12-05)

- Conditional structural joins now support function types with equal arity and matching named-parameter identifiers.
- Parameter domains use a conservative contravariant meet: choose the narrower assignable domain; reject unrelated domains instead of inventing an intersection.
- A joined parameter remains optional only when both branch functions accept omission.
- Return types use recursive covariant branch joining, including nullable and structural returns.
- Added tests for variance, nullable return joins, optionality, incompatible domains, named parameter mismatch, and nested function joins.
- Commits: `23f2f7000e54b4470cb1379d720ebbb6051251b7`, `8988a6bd314d8e8cbff64730ec6372c44995aa12`.
- Exact-HEAD Go validation remains unconfirmed due to Actions runner failures without step/log output.

## P7-831 — Type-join invariant matrix (2026-12-05)

- Added a table-driven semantic join matrix spanning primitive, nullable, list, record, and function cases.
- Compatible joins must succeed in both operand orders, accept both source types, and produce mutually assignable results.
- Incompatible primitive pairs must reject symmetrically.
- Test commit: `b7221e2f4bf366f191af4dbbd9000a658af82f5a`; documentation commit: `b348a152f90f1493eed4c8c3bf77db3a79b6484b`.
- Actions job remains failed without exposed runner steps/logs; exact-HEAD test execution is unconfirmed.

## P7-829 — Optional field access after record joins (2026-12-05)

- Added parser-to-inference coverage proving one-sided fields in widened conditional records remain optional.
- Direct field access returns the nullable underlying field type; record projection preserves the field's optional marker and underlying type.
- Added tests for both access and projection after a conditional Record join.
- Test commit: `01f057969040dd2d45696425613f57ae9aaa4bd8`; documentation commit: `0a81f20ae5d75a5267fbec44b29a528c3b779d5a`.
- Exact-HEAD Go test execution remains unconfirmed due to Actions test jobs failing without runner step/log details.

## P7-832 — Generic variable identity in branch joins (2026-12-05)

- Branch joins now explicitly preserve identical generic type variables and reject distinct variables or variable/concrete pairs unless an explicit substitution has already occurred.
- Nullable recursion preserves generic identity: `T?` joined with `T` remains `T?`.
- The existing Any top-type rule remains unchanged.
- Corrected stale structural-join documentation comments.
- Commits: `8c2f769c32d33c379ce60051c5816f6168a00e2e`, `f087f599b2937093d1e037000d5b2de75f3f27a1`.
- Exact-HEAD validation remains unconfirmed.

## P7-833 — Function parameter-domain intersection with Any (2026-12-05)

- Corrected the function parameter-domain meet: `any ∩ T = T`, independent of operand order, because Any accepts every argument.
- Preserved `any ∩ any = any`; generic variables retain their identity when intersected with Any.
- Added table-driven tests for concrete, generic-variable, and Any domains in both operand orders.
- Commits: `94afa06efe5754fd61987afd09ef64c26fa9398c`, `dca4dbf70e3263e458832045b023de6b5e1ce186`.
- The previous Actions run failed without exposed steps/logs. Exact-HEAD validation remains pending.

## P7-834 — Nullable joins for generic type variables (2026-12-05)

- Fixed recursive branch joining so a generic variable paired with `null` becomes nullable rather than being rejected as an unresolved variable/concrete pair.
- Operand order is symmetric: `T + null` and `null + T` both yield `T?`.
- Added nested List, Record, Table, and Function-return regressions, including source-to-result assignability assertions.
- Commits: `83ed164dafa94837cd9a386a3561480f131e45b6`, `5af3ba39c2fa001259bfb4a531f275d6c529f74c`.
- Exact-HEAD validation remains unconfirmed; recent Actions jobs expose no runner steps/logs.

## P7-835 — Nested structural paths in generic constraint conflicts (2026-12-05)

- Added `GenericConstraintError.MismatchPath` to expose the first nested structural divergence between incompatible lower-bound evidence.
- Solver errors retain both evidence-origin paths and variable-propagation routes; mismatch path is reported separately.
- Added regression coverage for conflicting nested Record fields inside Lists and for primitive conflicts without a structural path.
- Commits: `7c4ddef7e6f6c4dc771bbfe5efa69ec4f3477dfc`, `d1652ecfaa715013621eca26197a9dfa4e89d415`.
- Exact-HEAD Go validation remains unconfirmed because Actions does not expose runner steps/logs.

## P7-836 — Nested upper-bound mismatch diagnostics (2026-12-05)

- Upper-bound validation failures now populate `GenericConstraintError.MismatchPath` when a nested structural divergence can be identified.
- Lower/lower and lower/upper generic conflicts now share consistent structural diagnostics.
- Added a nested List/Record regression test verifying `Meta.Count` and both evidence-origin paths.
- Commits: `d65c30755e5dc18ec321059f259d335442fc6108`, `c546c6ece3b75363f41bd4558aba23c2e6d82d1f`.
- Exact-HEAD test execution remains unverified because the Actions job exposes no runner steps or logs.

## P7-837 — Nested generic variable identity (2026-12-05)

- Recursive generic evidence compatibility now compares nested type-variable names rather than accepting any two values with the same `TypeKind`.
- Mismatch paths now include List `item` and Table `row` segments and compose with Record field paths.
- Added regression tests for `list<T>` versus `list<U>`, repeated `list<T>`, and Table → Record → List paths.
- Commits: `ef50ab356c1157ee2c93b544b6d1df76ea47bd22`, `c4269790b06857a35ef318df376691f1a5b9dfc4`.
- Exact-HEAD Go validation remains unconfirmed.

## P7-838 — Preserve unresolved variables during nested substitution (2026-12-05)

- Added identity-preserving substitution for generic unification and constraint solving, resolving known aliases without replacing unbound nested variables with unknown.
- Generic unification now retains T = list<U> until evidence for U is available; later evidence can resolve it to list<number>.
- Added regression tests for transitive nested aliases, unresolved alias preservation, and recursive substitution through Table/Record/List/Function structures.
- Commits: 5b654b4cf62f8a6a453879318aad8160ae7b8679, 640fda2ed60077158c0265f80dedcf66a80a7cea, b561fcf0c3980aaa63116bb8c1c4729cf7fbc20e.
- Exact-HEAD validation remains unconfirmed.


## P9-03 — Function parameter conformance and optional nullability (2026-12-05)

- Removed obsolete semantic tests that treated formal parameter names as part of function-type compatibility. M function-type conformance ignores formal parameter names; positional parameter order, arity, optionality, parameter types, and return type remain relevant.
- Updated `TypeFromAST` so an optional function parameter is represented with an implicitly nullable parameter type. Existing nullable annotations are flattened through `NullableType`.
- Updated function assignability to compare effective parameter domains, applying implicit nullability for optional source and target parameters. Optionality compatibility remains independently enforced.
- Added regressions for differing/missing parameter names, AST optional-parameter normalization, and optional parameter domain compatibility.
- Corrected the historical P7-830 design note to distinguish conformance metadata from invocation syntax.
- Commits: `b9e72c2`, `66fb162`, `1c75778`, `86f808e`, plus documentation commits.
- Exact-HEAD tests, gofmt, vet, and race checks remain unverified because the GitHub Actions runner is not being allocated (runner ID 0, no steps).


## P9-04 — Callback and function optionality consistency (2026-12-05)

- Unified callback assignability with canonical function assignability; both now share variance, return compatibility, optionality, and implicit nullable parameter-domain rules.
- Generic function signatures, callback result inference (including nested covariant callbacks), nested callback constraint collection, and mismatch-path reporting now use directional optionality instead of requiring exact optional-flag equality.
- The compatibility direction is explicit: an optional implementation parameter can satisfy a required contract, but a required implementation parameter cannot satisfy an optional contract.
- Added regressions for callback assignment, root generic inference, nested callback constraint collection, and atomic rejection of the incompatible direction.
- Commits: `1d8fd8c`, `0aab1c7`, `a2dfe34`, `658b519`, `0420b04`, `36dea97`, `552a894`, `1d7257c`, plus documentation updates.
- Exact-HEAD Go tests, gofmt, vet, and race checks remain unverified while Actions jobs fail before runner allocation.


## P9-05 — Canonical effective domains for optional function parameters (2026-12-05)

- Introduced `effectiveFunctionParameterType` and reused it across assignability, type rendering, type fingerprints, function joins, generic bound collection, generic unification, and mismatch diagnostics.
- Optional `T` and optional `T?` now share the same effective domain and canonical function type identity, while the optionality bit remains distinct from a required nullable parameter.
- Function joins intersect effective parameter domains; an optional `T` joined with a required `T?` becomes required `T?`.
- Added tests for canonical fingerprints/rendering, nullable joins, and nullable generic evidence from optional function parameters.
- Commits: `6da87dd`, `8623753`, `ade347f`, `0fcd3c0`, `218b574`, `da7b47e`, `a01f07a`, `f9960e7`, `aa3189f`, plus documentation commits.
- Exact-HEAD tests, gofmt, vet, and race checks remain unverified while Actions jobs fail before runner allocation.


## P9-06 — Type merge algebraic properties (2026-12-05)

- Added a semantic-equivalence helper in regression coverage, defined as mutual assignability rather than presentation-string equality.
- Added idempotence checks for primitive, nullable, null, Any, Unknown, list, record, open-record, table, and function types.
- Added pairwise commutativity checks across the same structural families, including record field-order permutations and optional function parameters with implicit nullable domains.
- Existing merge tests continue to verify that both input types are assignable to each merged result.
- No implementation behavior was changed in this step; it establishes executable laws before altering merge semantics.
- Commits: `35b4a14`, plus documentation commits.
- Exact-HEAD tests, gofmt, vet, and race checks remain unverified until Actions allocates a runner.


## P9-07 — Associativity of type merging (2026-12-05)

- Added a three-input associativity matrix for `MergeTypes`, comparing left- and right-associated merges by mutual assignability.
- The corpus covers primitive, nullable, null, Any, Unknown, list, record, open-record, table and function types.
- Function cases exercise contravariant parameter-domain intersection, Optional parameters and covariant return merging.
- Record cases include overlapping and absent fields, optional fields, open records and differing field order.
- The matrix deliberately treats mutual assignability as semantic equivalence instead of comparing diagnostic strings.
- No merge implementation behavior was changed; this step makes associativity regressions observable before algorithm changes.
- Commit: `f84c50c`, plus documentation commits.
- Exact-HEAD Go tests, gofmt, vet and race checks remain unverified until Actions allocates a runner.


## P9-08 — Canonical generic-bound fingerprints (2026-12-05)

- Fixed generic constraint fingerprints to canonicalize lower and upper bound collections by structural type encoding rather than counting duplicate diagnostic spellings separately.
- Structurally identical bounds are represented once in the cache key; provenance paths are merged, deduplicated and sorted, preserving diagnostic-sensitive cache identity.
- Added a regression where function bounds differ only in formal parameter names and insertion order; equivalent constraint sets now share a fingerprint.
- Added a cache regression proving the equivalent set hits the stored inference result, while a change in provenance remains distinguishable.
- Commit: `a4920bb` (implementation), `9c5b63e` (tests), plus documentation commits.
- Exact-HEAD Go tests, gofmt, vet and race checks remain unverified because Actions jobs have not allocated a runner.


## P9-09 — Generic constraint merge and cached-solve equivalence (2026-12-05)

- Added commutativity, associativity and idempotence regression tests for `GenericConstraintSet.Merge`, including provenance, lower/upper bounds and subtype relations.
- Compared `Solve()` results and diagnostics for both associative merge groupings.
- Added differential coverage for `SolveCached()` versus `Solve()` across relational propagation, upper-only unresolved variables and incompatible lower evidence.
- Verified successful cached results are reused and failed solves are not cached.
- Existing deep-copy coverage for recursive substitution graphs, concurrent coalescing, invalidation, FIFO behavior and panic cleanup remains in place.
- Commit: `be3be57` (merge algebra tests), `1322706` (cached/uncached differential tests), plus documentation commits.
- Exact-HEAD Go tests, gofmt, vet and race checks remain unverified because Actions jobs have not allocated a runner.


## P9-10 — Structural ordering for generic constraint solving (2026-12-05)

- Replaced Type.String()-only lower/upper evidence ordering in `Solve()` with canonical structural fingerprint ordering.
- Kept diagnostic string formatting solely as a deterministic tie-breaker for distinct representations with identical semantic encodings, such as function parameter-name variants.
- Added comparator coverage for primitive, list, record and function types.
- Added an insertion-order regression that preserves bound-to-provenance association and checks stable conflict diagnostics.
- Commit: `a5e02b0` (structural comparator), `2c65ce2` (ordering tests), `3e00a05` (provenance-correct test fixture), plus documentation commits.
- Exact-HEAD Go tests, gofmt, vet and race checks remain unverified because Actions jobs have not allocated a runner.


## P9-11 — Structural identity for generic bounds (2026-12-05)

- Lower and upper bound sets now deduplicate using canonical structural fingerprints rather than diagnostic strings.
- Structurally equivalent function types with different formal parameter names retain one deterministic display representative. Provenance migration also covers untracked AddLowerBound/AddUpperBound calls that change the representative.
- Provenance paths are migrated and merged when a representative changes; subtype propagation applies the same canonical keys to source/target evidence and route metadata.
- Added tests for lower/upper deduplication, insertion-order-independent representatives, merged provenance, and provenance surviving propagation into a downstream conflict.
- Commit: `8cc6e86` (structural deduplication), `08e7cf8` (canonical provenance lookup), `7a07445` (representative and propagation handling), plus regression and documentation commits.
- Exact-HEAD Go tests, gofmt, vet and race checks remain unverified because Actions jobs have not allocated a runner.

## P9-12 — Structural generic-bound provenance across set merges (2026-12-05)

- Added a merge-specific regression for structurally equivalent function bounds whose formal parameter names differ.
- The test merges independently collected evidence in both operand orders and asserts one deterministic representative, preservation and stable ordering of both provenance paths, and identical constraint fingerprints.
- This closes a coverage gap between P9-09's general merge algebra tests and P9-11's representative/provenance migration tests: the canonicalization path is now exercised through the public Merge operation itself.
- Test commits: 9cf59dd (regression) and 489ec3b (assert canonical provenance formatting).
- Exact-HEAD Go tests, formatting, race, vet, and CI remain unverified. The latest observed Actions run (#8724) failed before exposing job steps or logs; do not interpret it as a source-level test failure or as a passing validation.

## P9-13 — Upper-bound provenance under structural merges (2026-12-05)

- Extended the structural-equivalence merge regression to upper-bound evidence, not only lower-bound evidence.
- Independently collected function bounds with different formal parameter names are merged in both operand orders.
- The regression checks deterministic representative selection, preservation and stable ordering of both source paths, and merge-order-independent fingerprints.
- This covers both provenance indexes through the public Merge API; no solver or cache behavior is changed in this step.
- Commit: 11271eb0ce8924c54b5366b6ef29fdd749674a5a.
- Exact-HEAD Go tests, gofmt, vet, race checks and CI remain unverified; repository Actions results must be inspected before claiming validation.

## P9-14 — Bidirectional subtype-chain propagation regression (2026-12-05)

- Added a chain-level regression with A <: B <: C, a lower bound seeded at A, and an upper bound seeded at C.
- The test verifies lower evidence travels A -> B -> C while upper evidence travels C -> B -> A, preserving each original source path.
- It constructs the same relation graph in forward and reverse insertion order and requires identical conflict diagnostics, covering propagation polarity and relation-order determinism together.
- Commit: 69c60b8623846ac62653e536a197c91df11ec927.
- Exact-HEAD Go tests, gofmt, vet, race checks and CI remain unverified until a runner result is available.

## P9-15 — Cyclic bidirectional propagation and shortest-route stability (2026-12-05)

- Added a cyclic subtype graph with a shortcut edge, lower evidence at A, and upper evidence at C.
- The regression forces both polarities to circulate through a strongly connected component before meeting at A, and checks that propagation terminates without allowing a longer cyclic route to replace the shortest explanation.
- Reversing relation insertion order must preserve the conflict variable, shortest propagation routes, and original provenance paths.
- Commit: 1a994e243fd6d7498f6f4281e55c39c8b598df9f.
- Exact-HEAD Go tests, gofmt, vet, race checks and CI remain unverified until a runner result is available.

## P9-16 — Differential checks for generated cyclic graphs (2026-12-05)

- Added an independent reference fixed-point implementation that repeatedly scans all subtype edges for lower and upper reachability, without sharing the production worklist or adjacency structure.
- Added 60 deterministic generated graph cases with guaranteed strongly connected components plus randomized cross-component edges.
- Each case seeds one lower bound and one upper bound, computes their reference reachability intersection, and compares the solver's first conflict variable (or success when no intersection exists).
- The regression also checks that both original provenance paths survive propagation through generated cycles.
- Commit: 736046dcf4a5441107d2abb61e67eb165c10876b.
- Exact-HEAD Go tests, gofmt, vet, race checks and CI remain unverified until a runner result is available.

## P9-17 — Generated shortest-route diagnostics against an independent BFS oracle (2026-12-05)

- Added a standalone breadth-first-search oracle for shortest subtype paths, with sorted adjacency for deterministic tie-breaking.
- Added 40 deterministic generated strongly connected graphs with random shortcut edges and distinct lower/upper seeds.
- For each graph, the test independently computes the earliest conflicting variable and both expected shortest routes, then checks the solver's variable, lower/upper routes, and original provenance.
- Every generated case is solved twice, with relation insertion order reversed, to detect order-sensitive diagnostics as well as route-selection regressions.
- Initial test commit: 2381a42a27cbdc16d557be14a0f0453cb84d2b38; import corrections and formatting follow-ups: be34717, d1c77eb, 51a9cde, 81e9cd0.
- Exact-HEAD Go tests, gofmt, vet, race checks and CI remain unverified until a runner result is available.

## P9-18 — High-fan-out propagation benchmarks (2026-12-05)

- Reviewed the existing solver benchmark suite before adding coverage; it already includes long chains, layered graphs, cycles, recursive type fingerprinting, and whole-constraint fingerprinting.
- Added deterministic high-fan-out cyclic graph fixtures with four outgoing subtype edges per variable, at 256 and 2,048 variables.
- Registered both graph sizes in the existing BenchmarkGenericConstraintSolve suite, preserving its allocation reporting and keeping graph construction outside the timed Solve loop.
- This adds a workload aimed at adjacency expansion and worklist de-duplication without changing solver semantics.
- Commit: c7c8c3c7e2ad1fa2ce4842356d97200bba6a990f.
- Benchmark measurements and exact-HEAD Go tests, gofmt, vet and race checks remain unverified. GitHub Actions run #8744 for this HEAD reports the test job as failed, but exposes no steps and its job-log download returns 404; this is an infrastructure/runner-level unknown, not evidence of a source test failure.

## P9-19 — Solve-local structural bound fingerprint index (2026-12-05)

- Identified repeated structural fingerprint encoding and linear bound scans in the propagation loop's genericBoundKey lookups.
- Added a solve-local genericBoundIndex keyed by the canonical structural fingerprint bytes. Each variable gets separate lower/upper indexes, built once from its detached working bounds and updated when propagation adds a bound.
- Routed propagation source/target key lookups and initial diagnostic-route seeding through the indexes. The index is scoped to one Solve call, so later mutations to a constraint set cannot leave stale cached fingerprints.
- Added tests for initial entries, unseen entries, additions, and structurally equivalent clones; added linear-versus-indexed lookup benchmarks at 8, 64, and 256 bounds.
- This is an optimization of lookup work only; it does not alter the structural fingerprint encoding or exported API.
- Commits: implementation 232ab03, cleanup 7d87254, regression test 71cdf1d, lookup benchmark 0569341; test constructor correction 1802f63.
- Exact-HEAD Go tests, gofmt, vet, race checks and benchmark measurements remain unverified. Actions run #8751 reports a failed test job but exposes no steps or job logs, so the failure cause cannot be attributed to source code.

## P9-20 — Indexed bound de-duplication during propagation (2026-12-05)

- Extended the solve-local generic bound index with positions into each detached lower/upper bound slice.
- Replaced propagation-time linear appendUniqueGenericType scans with appendUniqueGenericTypeIndexed. Existing structural matches resolve directly to their slice position; unseen bounds append once and register their position. Deterministic display-representative replacement is preserved.
- Added differential regression coverage against the original linear helper for append, duplicate, and structurally equivalent function signatures whose parameter names differ semantically; the test also checks index positions after each operation.
- Extended BenchmarkGenericBoundLookup with linear-versus-indexed de-duplication cases at 8, 64, and 256 bounds.
- This removes the remaining per-propagated-bound linear scan in the insertion/deduplication path; no runtime measurements are claimed until benchmarks are executed.
- Commits: indexed positions and propagation 5e288b4, differential tests 1551d0d and d475600, benchmark dcfd8bf.
- Exact-HEAD Go tests, gofmt, vet, race checks and benchmark measurements remain unverified. Actions run #8757 reports a failed test job but provides neither steps nor downloadable job logs, so the failure cause remains unknown.

## P9-21 — Provenance source merge fast paths (2026-12-05)

- Profile-guided inspection of the propagation code found that combineGenericBoundSources always allocated a map, split both source strings, sorted the deduplicated paths, and joined them—even when both inputs were the same single path or one side was unspecified.
- Added allocation-free fast paths for identical canonical single paths, empty/unspecified values, and the deterministic two-single-path case. Compound paths, whitespace-normalization cases, and other inputs continue through the original general-purpose normalization algorithm.
- Added differential tests against a test-only copy of the previous implementation, covering duplicates, ordering, empty components, whitespace, and compound provenance. Added allocation-reporting benchmarks for same-single, two-single, and compound cases against the reference implementation.
- No provenance format or public API changes. Benchmark measurements and exact-HEAD test execution remain unverified. Actions run #8762 and the documentation-only follow-up run #8763 report failed test jobs but expose no steps or downloadable job logs, so the failure cause is unknown.
- Commits: implementation 662c252, differential tests 8dc387a, benchmarks 0f99f16.


## P9-22 — Linear merge for canonical provenance lists (2026-12-05)

- Extended the provenance merge fast paths to already-canonical sorted source lists. The merge now walks both lists in order, emits each path once, and avoids the temporary map, split slices, and sort used by the normalization fallback.
- Kept the general normalization path for non-canonical inputs, including unsorted paths, duplicate paths, whitespace variants, empty components, and malformed separators.
- Added regression coverage for overlapping/disjoint lists, single-path/list combinations, unspecified inputs, malformed canonical forms, and deterministic set output.
- No provenance format or exported API change. This is a targeted optimization; runtime benefit is not claimed until benchmarks execute.
- Commits: implementation c655f1a, malformed-token validation ff7c246, regression tests 7327c08.
- Exact-HEAD gofmt, Go tests, race, vet, and benchmark measurements remain unverified. The latest Actions run is queued; prior runs failed before allocating a runner (runner_id=0, no job steps), so they do not establish a source-level test failure.

- Follow-up hardening: the canonical-list iterator now distinguishes normal exhaustion from malformed later entries and rejects the entire fast path if a trailing token is invalid; this prevents partial-list results from being accepted. Commit: c3d19a5.


## P9-23 — Differential fuzzing for provenance merge (2026-12-05)

- Added a deliberately simple reference normalizer and a Go fuzz target that compares `combineGenericBoundSources` against it for arbitrary input strings.
- Seed corpus covers empty and unspecified sources, canonical overlaps, disjoint sets, unsorted paths, duplicates, whitespace variants, empty components, and malformed separators. This checks both optimized fast paths and fallback normalization against the prior set/sort semantics.
- Expanded provenance merge benchmarks with canonical sorted-list inputs at 16, 64, and 256 entries per side, alongside existing single-path and compound cases; each case compares optimized and reference implementations and reports allocations.
- Commits: fuzz regression `029b048`, helper isolation `05c2426`, benchmark expansion `b8a16a4`.
- Validation remains blocked by GitHub Actions infrastructure: latest run `47514221226` failed before runner allocation (`runner_id=0`, no steps). No test pass or benchmark numbers are claimed.


## P9-24 — Evidence-seeded generic constraint worklist (2026-12-05)

- Changed `GenericConstraintSet.Solve` to seed its propagation queue only with arcs whose source currently has evidence for that polarity. Empty variables no longer cause both directions of every disconnected relation to be dequeued at startup; when an incoming arc adds evidence, the existing changed-target scheduling still activates the appropriate outgoing arcs.
- Preserved deterministic arc ordering, in-queue deduplication, queue compaction, and the same fixed-point propagation semantics. Existing reachability, reverse-chain, cycle, and long-worklist tests cover propagation into initially empty targets and disconnected components.
- Added a sparse benchmark with a 64-node active chain plus 4,096 disconnected relation edges to measure the workload where most arcs have no initial evidence.
- Corrected the provenance benchmark to call the reference normalizer helper name used by the fuzz-test file; this removes a stale helper reference introduced during helper isolation.
- Commits: worklist seeding `cfdcbf1`, benchmark helper correction `22121f4`, sparse graph benchmark `6e37309`.
- Validation remains unavailable: Actions jobs continue to fail before runner allocation (`runner_id=0`, no steps). No test pass or performance numbers are claimed.


## P9-25 — Single-lock inference cache miss path (2026-12-05)

- Refactored `GenericConstraintSet.SolveCached` to compute the constraint fingerprint once and enter the cache's coalesced lookup directly. The cache now checks for a stored entry, counts a miss, and joins/creates the in-flight solve under one mutex acquisition.
- Removed the previous separate `getFingerprint` miss lookup from this call path, eliminating an extra lock/unlock pair and the lookup-to-flight race recheck for normal `SolveCached` calls. The coalesced path still rechecks entries atomically, which also supports direct internal callers and explicit stores.
- Miss accounting now increments for each caller that observes an absent entry, including callers that join an existing flight. Extended the concurrent coalescing regression to assert all 24 callers are counted as misses while only one solver callback runs.
- Commits: cache path `5413316`, accounting regression `89d25be`.
- Tests and benchmarks have not been executed locally. GitHub Actions continues to fail before runner allocation; no runtime or performance claim is made.


## P9-26 — Clone cached substitutions outside the cache mutex (2026-12-05)

- Updated both the public cache-hit lookup and the `SolveCached` coalesced hit path to capture the immutable published substitution under lock, release the mutex, and then deep-clone the captured value. Cache entries are replaced rather than mutated in place, so the captured map remains stable while cloning.
- This narrows the critical section for cache hits, especially when substitutions contain large nested record/function/list type graphs. Caller isolation is preserved: every returned substitution remains detached from the stored entry.
- Added `BenchmarkGenericInferenceCacheParallelHotKeyLargeType`, which exercises concurrent cache hits while cloning a 256-field record substitution; existing cache mutation-isolation and concurrent-access tests cover correctness.
- Commits: implementation `1bf5f1f`, large-type benchmark `05d9210`.
- Tests and benchmark measurements have not been executed in this environment. Actions failures still occur before runner allocation, so no passing-test or measured-speedup claim is made.


## P9-27 — Generic constraint fingerprint invariants (2026-12-05)

- Added a canonicalization regression proving that insertion order of independent lower-bound evidence and subtype relations does not change the fingerprint.
- Added identity-dimension regressions proving that lower/upper evidence, variable names, subtype relations, and lower/upper provenance changes all produce distinct fingerprints. This guards against cache reuse across semantically different constraints or diagnostically distinct source paths.
- Kept provenance in the fingerprint: cached substitutions contain no diagnostics, but the fingerprint is also the cache identity for a complete constraint state and preserving source-sensitive separation avoids future stale diagnostic coupling.
- Commit: fingerprint invariant tests `bdd754c`.
- Tests have not been executed locally or in Actions because the current Actions jobs fail before runner allocation; no test pass is claimed.


## P9-28 — Avoid redundant relation sorting during fingerprinting (2026-12-05)

- GenericConstraintSet.Fingerprint now checks whether subtype relations are already in canonical (Sub, Super) order. If so, it hashes the existing slice directly without allocating a copy or invoking sort; otherwise it sorts a detached copy exactly as before.
- Added a regression ensuring fingerprint generation never mutates the constraint set's insertion order. Existing insertion-order canonicalization coverage continues to verify equivalent fingerprints for differently ordered relation sets.
- Added sorted/reverse relation fingerprint benchmarks at 64, 256, and 1024 relations to quantify the fast path and fallback separately.
- Commits: implementation 77fa46a, regression 4a79752, benchmarks 85924e0.
- Tests and benchmark timings have not been executed; GitHub Actions is still failing before runner allocation.


## P9-29 — Avoid provenance formatting when no sources exist (2026-12-05)

- canonicalGenericFingerprintBounds now returns immediately for an empty bound set and only calls Type.String() when a non-empty provenance source map exists. Structural type encoding and provenance-sensitive fingerprint identity remain unchanged.
- Expanded BenchmarkGenericConstraintFingerprint with paired with-provenance and without-provenance cases at 8, 64, and 256 variables, using the same nested record shape.
- Commits: implementation 6504228; benchmark  cb1bacf.
- Test and benchmark execution remains pending because hosted Actions jobs fail before runner allocation.


## P9-30 — Reduce canonical fingerprint key allocations (2026-12-05)

- Replaced per-bound stringified structural encodings as map keys with fixed-size SHA-256 digest keys. Full encoded bytes remain in collision buckets and are compared with bytes.Equal, so digest collisions cannot merge distinct structural types.
- Provenance aggregation remains attached to the exact structural encoding; equivalent function types with different parameter names still canonicalize to one bound while retaining both diagnostic source paths.
- Added a regression for equivalent function signatures and provenance merging. Existing provenance/no-provenance and relation-order benchmarks continue to cover surrounding paths.
- Commits: implementation b2868c5; regression 9beb961.
- Test/benchmark execution remains pending: hosted Actions jobs fail before runner allocation.


## P9-31 — Use StringWriter for structural type encoding (2026-12-05)

- writeFingerprintString now detects io.StringWriter and writes strings directly when supported (notably bytes.Buffer used by encodeTypeFingerprint), avoiding an intermediate []byte conversion. Writers that only implement io.Writer retain the original byte-write fallback; the encoded byte stream is unchanged.
- Added a regression comparing bytes.Buffer/StringWriter output with a writer that only implements Write. Existing BenchmarkTypeFingerprint measures nested type encoding at depths 4, 16, and 64.
- Commits: implementation 017e84d; regression fa17b2f.
- Tests and benchmark measurements remain pending because hosted Actions jobs fail before runner allocation.

## P20 — Canonical record schema merges

- Implemented deterministic alphabetical field ordering in `MergeTypes` for record common supertypes.
- Canonicalization applies recursively to nested records and table row schemas.
- Added `semantic/type_merge_canonical_test.go` covering operand reversal, nested records, and table rows.
- Exact-HEAD CI remains unverified: the latest GitHub Actions job failed before runner allocation (`runner_id=0`, no executed steps).

## P21 — Function type intersection name compatibility

- Fixed callable function-type intersection to ignore formal parameter names, matching `IsAssignable` and the canonical type fingerprint contract.
- Matching names are retained; differing names normalize to an empty structural parameter name.
- Added regression tests for differing and matching formal names, including assignability of the resulting intersection.
- Exact-HEAD CI remains unverified pending a runner that actually executes the Go test job.

## P22 — Canonical generic instantiation cache identity

- Unified generic-instantiation cache type keys with the semantic structural fingerprint encoder.
- Record field declaration order and function formal parameter names no longer cause redundant cache entries when the underlying semantic type is equivalent.
- Added a regression test proving equivalent nested Record/function signatures share one cache entry.
- Exact-HEAD Go test execution remains unverified because Actions jobs continue failing before runner allocation.

## P23 — Deterministic generic substitution diagnostics

- Generic substitution constraints now resolve candidate bindings in sorted variable-name order, eliminating map-iteration-dependent first errors.
- Added a repeated regression test for multiple invalid aliases (`A` and `Z`).
- Bumped the generic-instantiation cache namespace to `v2` to explicitly identify the canonical semantic type-key format introduced in P22.
- Exact-HEAD Go test execution remains unverified because GitHub Actions jobs fail before runner allocation.

## P24 — Cyclic generic alias solving

- Added regression coverage for concrete evidence propagation through mutually recursive generic aliases.
- Added conflict coverage proving failed SCC solves do not publish partial candidate substitutions.
- Alias-only cycles remain unresolved unless concrete evidence enters the component; no arbitrary representative type is selected.
- Exact-HEAD Go test execution remains unverified because GitHub Actions jobs fail before runner allocation.

## P25 — Long-chain generic constraint convergence

- Added a 1,536-edge subtype-chain regression that crosses the worklist compaction threshold.
- Verifies lower-bound forward propagation and upper-bound reverse propagation across the long chain.
- Checks values immediately before, at, and after the compaction boundary and at the terminal variable.
- Exact-HEAD Go test execution remains unverified because GitHub Actions jobs fail before runner allocation.

## P26 — Deeply nested generic constraint evidence

- Added nested Record → Table Row → Record → List Item inference coverage.
- Verified concrete generic substitution and exact structural provenance path.
- Added conflicting nested evidence coverage for mismatch-path reporting and preservation of both source paths.
- Tests are committed; execution remains unverified while Actions jobs fail before runner allocation.

## P27 — Type merge algebraic properties

- Added finite property-style coverage for commutativity, idempotence, and associativity of `MergeTypes`.
- Covered Never, Null, primitive, nullable, List, Record, Table, and Function shapes.
- Excluded Any/Unknown because the current merge contract intentionally widens either to Any.
- Test execution remains unverified due to Actions runner allocation failure.

## P28 — Concurrent generic instantiation cache lifecycle

- Moved deep cloning of cache-hit values outside the global mutex while preserving snapshot ownership and replacement semantics.
- Added a 24-worker stress test covering Store, Get, Delete, Clear, and Stats interleavings.
- Verified in the regression that caller mutation of returned type graphs cannot alter the cached snapshot.
- CI execution remains unverified; do not interpret runner-allocation failures as passing tests.


## P39 — Recursive type fingerprint back-reference identity (2026-12-05)

- Replaced the fingerprint encoder's boolean active-pointer set with deterministic traversal IDs.
- Recursive back-edges now encode the exact active ancestor they target, rather than a generic cycle marker.
- Preserved canonical record-field ordering, allocation-independent output, and structural expansion of shared but inactive subgraphs.
- Added `TestTypeFingerprintDistinguishesRecursiveBackReferenceTargets` alongside the existing recursive stability, field-order, and recursive/acyclic regressions.
- The generic constraint store continues to reject cyclic concrete bounds; recursive bound solving is not claimed.
- Implementation commit: `f5d919f`; regression commit: `7d3fad3`; documentation commit: `1a4e3eb`.
- Exact-HEAD CI for `1a4e3eb` failed before runner allocation (`runner_id=0`, no executed steps). No Go test, race, vet, or fuzz pass is claimed.


## P40 — Subtype-cycle propagation invariants (2026-12-05)

- Added cycle-specific regression coverage for lower-bound propagation (Sub -> Super) and upper-bound propagation (Super -> Sub) across a three-variable strongly connected relation graph.
- Added a mixed lower/upper conflict case verifying original source provenance, finite shortest propagation routes, and deterministic conflict selection.
- Added relation-insertion-order equivalence coverage for cyclic solves and diagnostics.
- Concrete cyclic bound graphs remain rejected; this milestone does not claim coinductive generic-bound solving.
- Tests and design documentation are committed; exact-HEAD execution remains pending.


## P41 — SCC decomposition reference verification (2026-12-05)

- Added deterministic randomized SCC tests checked against an independent transitive-closure reachability oracle.
- Verified condensation-DAG edges, duplicate-edge elimination, topological ordering, and insertion-order stability.
- The solver continues to use its existing provenance-aware arc worklist; SCC-based scheduling is not yet enabled.
- Exact-HEAD Go test execution remains pending due to GitHub Actions runner-allocation failures.


## P42 — SCC-topological propagation scheduling (2026-12-05)

- The solver now schedules lower-bound arcs in SCC condensation topological order and upper-bound arcs in reverse topological order.
- Existing local worklist processing remains responsible for reaching a fixed point inside cyclic components and retaining provenance-route updates.
- Added a regression test covering forward lower-bound and backward upper-bound propagation across a chain of cyclic SCCs.
- Runtime and test execution remain unverified until GitHub Actions can allocate a runner.


## P43 — SCC adjacency construction (2026-12-05)

- Replaced repeated linear adjacency membership scans with per-vertex forward/reverse membership sets.
- Deterministic ordering is retained by sorting adjacency lists after construction.
- Added chain/star/cycle SCC graph benchmarks at 64, 256, and 1024 vertices, plus a 512-edge high-fanout regression test.
- Benchmark results and executable test status are pending a functioning Go runner.


## P44 — Versioned SCC condensation cache (2026-12-05)

- Added relation-version tracking and lazy caching for the SCC condensation graph.
- New subtype relations invalidate the cache; duplicate/self-relations and bound-only changes do not.
- Solve reuses the internal graph snapshot. Public graph inspection returns a deep copy.
- Clone starts with an independent lazy cache; Merge inherits invalidation through its staged clone.
- Added lifecycle tests and cached-versus-rebuild graph benchmarks.
- The mutable constraint set remains explicitly not safe for concurrent mutation/cache population. CI runner allocation remains unavailable; execution is pending.


## P45 — SCC-priority propagation worklist (2026-12-05)

- Replaced FIFO propagation scheduling with a min-heap ordered by the deterministic arc ranking established from SCC condensation topology.
- Lower-bound arcs follow forward topological order; upper-bound arcs follow reverse order.
- Newly enabled arcs re-enter the same priority queue; cycle convergence and provenance/route improvement continue to use the existing fixed-point rules.
- Added a 32-SCC chain regression test with reverse relation insertion and heap-order coverage.
- Test and benchmark execution remains pending a functioning Go runner.


## P46 — SCC DAG differential validation (2026-12-05)

- Extended the independent reference-solver suite with a multi-component cyclic diamond graph.
- The regression compares conflict selection, shortest propagation routes, source provenance, and relation-insertion-order independence.
- Added an SCC-diamond benchmark at 8, 32, 128, and 512 components.
- The production solver still uses a global priority heap; component-local fixed-point scheduling remains the next architectural change.
- Tests and benchmarks have not run because the hosted runner is still failing before runner allocation.


## P47 — SCC-local fixed-point solver (2026-12-05)

- Replaced the global propagation heap with per-SCC local work queues.
- Lower evidence visits components in topological order; upper evidence visits them in reverse order.
- Incoming cross-SCC and internal arcs are indexed by component, avoiding a full edge scan per component; each cross-SCC arc is consumed once per polarity.
- Internal SCC arcs iterate to a local fixed point, including provenance and preferred-route improvements.
- The transfer logic is shared between local and cross-component propagation to preserve bound identity and diagnostics.
- Go tests and benchmarks have not yet executed in this environment; do not infer performance gains until measured.


## P48 — Generated condensation-DAG differential tests (2026-12-05)

- Added 60 deterministic graph cases, each with nine guaranteed three-variable SCCs and forward-only cross-component edges.
- Compared lower/upper reachability, conflict selection, shortest lexical routes, provenance, and no-conflict behavior against an independent repeated-edge-scan reference.
- Reversed relation insertion order in every case to verify deterministic results.
- Test execution remains pending; no pass claim is made.

- Follow-up hot-path optimization: index only internal outgoing arcs and skip local queue/map allocation for SCCs with no internal edges.

## P49 — Dependency occurrence and invalidation-index contracts (2026-12-05)

- Added regression coverage proving that the graph preserves every reference occurrence in DependencyNode.Edges while deduplicating Dependencies for graph traversal.
- Verified ordinary identifier edges retain their source nodes and are distinguished from explicit Section!Member edges.
- Added direct reverse-dependency index coverage, including defensive-copy behavior from DependentsOf.
- Added deterministic transitive invalidation-closure coverage across a dependency chain, including duplicate and nil change inputs.
- These tests strengthen the semantic contract used by incremental section-member cache retention; they do not claim that runtime evaluation is fully incremental.
- Implementation code was already present; this milestone adds executable regression specifications. Exact-HEAD test execution remains pending a functioning GitHub Actions runner.

## P50 — Dependency-first SCC scheduling order (2026-12-05)

- Added DependencyGraph.DependencyOrder, which condenses mutually reachable members into SCC groups and topologically orders groups dependency-first.
- Cyclic components remain intact as scheduling units; the API does not misclassify lazy dependency cycles as eager evaluation errors.
- Simultaneously ready components are selected in deterministic source order through a min-heap, avoiding repeated full ready-queue sorting; returned component slices are detached from the graph.
- Added coverage for a mutual cycle, downstream consumers, an isolated member, and repeat-call determinism.
- This provides a scheduling primitive for future incremental evaluation; the runtime does not yet execute all section members through this order.
- Exact-HEAD test execution remains pending GitHub Actions runner availability.

## P51 — Dependency scheduling invariants and benchmark coverage (2026-12-05)

- Added an invariant test that checks every graph member appears exactly once in the SCC dependency order and every dependency component is scheduled no later than its consumer.
- Covered a mutual cycle, a self-cycle, a downstream consumer, and an isolated member in the same graph.
- Verified returned component slices are detached: mutating a caller-owned result does not corrupt subsequent scheduling.
- Added dependency-order benchmarks for 64, 256, and 1,024 members. The benchmark builds the graph outside the timed loop and measures only ordering.
- Benchmark numbers and test execution are pending a functioning GitHub Actions runner; no performance improvement is claimed without measurements.

## P52 — Session-owned dependency execution plans (2026-12-05)

- EvaluationSession now builds and retains a dependency graph from its private program snapshot, keeping the graph's AST pointers aligned with the exact syntax tree executed by that session.
- Added DependencyComponents, a detached identity-only view of the SCC dependency-first schedule for runtime hosts and execution planners.
- Incremental session creation reuses the graph built for the next program snapshot instead of rebuilding it during session construction.
- Added runtime tests for SCC grouping, dependency-before-consumer ordering, detached results, and expression-only sessions.
- The evaluator remains demand-driven: this schedule is exposed as a planning/introspection contract and does not eagerly force members or alter lazy semantics.
- CI execution remains unverified until the Go workflow returns usable job steps and logs.

## P53 — Evaluation-session observability (2026-12-05)

- Added EvaluationSession.Stats with a detached point-in-time view of source revision, total members, SCC count, seeded reusable scalar members, successfully completed scalar members, session evaluation calls, and failed calls.
- Completed-member accounting is non-forcing: pending member thunks are inspected but never evaluated by Stats.
- Added atomic call/failure counters so concurrent callers can be observed without serializing the evaluation path.
- Added an end-to-end test that forces a dependency chain, verifies completion counts, creates an incremental session, and verifies one unchanged scalar member is reused.
- These counters describe session-level reuse and completion; they do not yet claim per-member recomputation timing or parallel scheduling.

## P54 — Member thunk lifecycle observability (2026-12-05)

- Exposed ThunkStatus and Thunk.Status() to inspect pending, evaluating, completed, and failed lifecycle states without forcing a computation.
- Added EvaluationSession.MemberStatuses(), returning detached member identity/status/reuse snapshots in dependency-first SCC order.
- Cached scalar values from a compatible prior session are reported as completed and Reused=true; changed members remain pending until demanded.
- Added tests for non-forcing pending snapshots, successful dependency evaluation, permanent member failure, and incremental reuse versus recomputation.
- This is an observation API over the existing lazy member thunks; it does not change evaluation order, cycle semantics, or introduce eager scheduling.

## P55 — Affected SCC recomputation plans (2026-12-05)

- Added EvaluationSession.AffectedDependencyComponents(changed...), resolving stable member identities through the session-owned graph and selecting their transitive reverse-dependency closure.
- The returned plan preserves dependency-first order and includes an entire SCC whenever any member is affected; duplicate and unknown identities are harmless.
- Returned component/member slices are detached. An empty or unknown-only change set produces no plan.
- Added tests covering a changed member in a cyclic A/B SCC, its downstream consumer C, duplicate/unknown identities, independent D→E closure, ordering, and detached results.
- This API is planning-only: it reports the precise affected SCC set but does not eagerly execute it or alter the existing demand-driven evaluator.

## P56 — Direct member dependency snapshots (2026-12-05)

- Added EvaluationSession.MemberDependencies(), a detached view of each concrete member declaration and its direct section-member inputs.
- Snapshots follow dependency-first SCC order; each member's direct inputs preserve dependency discovery order and do not include transitive dependencies.
- Duplicate declaration identities remain separate snapshot entries because the API describes concrete declarations, not a name-keyed map.
- Added coverage for explicit cross-section references, mixed direct inputs, dependency-free members, and caller mutation isolation.
- The API is non-forcing and provides stable input metadata for host-side dependency versioning; it does not itself hash values or change cache validity rules.


## P7-904 — Predicate interruption and at-most-once execution

- Added `ErrTablePredicateInterrupted` for the ambiguous case where a host/native table predicate begins execution but cancellation prevents its result from being observed.
- Such an interruption is terminal and cached; the upstream iterator is closed so a retry cannot replay a predicate that may already have produced side effects.
- Cancellation before predicate invocation remains resumable and retains the pending source row.
- When a callable returns a concrete result before cancellation is observed, the iterator retains that result and resumes without replaying the callback; an unknown native invocation outcome remains terminal.
- Added a regression test proving a contextual native predicate that cancels during execution is invoked once and is never replayed.
- Acceptance remains pending exact-HEAD CI and full test execution. See `docs/P7-904.md`.

## P7-905 — Window output cancellation recovery

- Added a pending-row checkpoint to the lazy Window iterator so a host iterator that returns a row and cancels in the same call cannot cause that row to be lost.
- A retry with a live context emits the retained row without rereading upstream; explicit close clears pending state.
- Skip progress is committed immediately after each successful upstream read, preserving exactly-once offset accounting across cancellation.
- Added a regression test for cancellation during output reads; existing tests cover cancellation during the skip phase.
- Acceptance remains pending exact-HEAD CI and full test execution. See `docs/P7-905.md`.

## P7-906 — Condition boundaries and lazy pipeline composition

- Added table-driven regression coverage for TakeWhile and SkipWhile on empty inputs, first-row boundaries, all-true inputs, and interior boundaries.
- Tests assert both output rows and exact predicate invocation counts, including the rule that SkipWhile stops invoking its predicate after the first false result.
- Added a lazy SkipWhile + Window composition test verifying deferred source opening, correct boundary-row retention, downstream offset/limit behavior, and predicate short-circuiting.
- Acceptance remains pending exact-HEAD CI and full test execution. See `docs/P7-906.md`.

## P7-907 — Repeated cancellation recovery

- Added a multi-boundary cancellation source and a regression test proving that the Window iterator can resume across two independent cancellations.
- Repeated calls with an already canceled context do not advance the source; each successfully consumed but unpublished row is emitted exactly once after a live-context retry.
- The test verifies stable row order, continued iteration after the second recovery, EOF handling, and exactly-once upstream close.
- Acceptance remains pending exact-HEAD CI and full test execution. See `docs/P7-907.md`.

## P7-908 — Composed pipeline cancellation recovery

- Added a repeated-cancellation regression test for the full lazy `Window → Filter → Project` path.
- Cancellation is injected after two distinct upstream reads. The test verifies that each row remains checkpointed across interruption, predicate evaluation is not duplicated, output order is stable, and source open/close counts remain exactly one.
- Acceptance remains pending exact-HEAD CI and local test execution. See `docs/P7-908.md`.

## P7-909 — Window → Filter → Project statistics

- Added a regression for the composed Window → Filter → Project plan where the filter reads a source field that the final projection removes.
- Verified exact Window, Filter, and Project row counters, including skipped/rejected rows and predicate evaluations, as well as the public delivered-row count and iterator closure.
- This protects both logical field visibility and observability when the runtime fuses filter/project execution.
- Acceptance remains pending exact-HEAD CI and local test execution. See `docs/P7-909.md`.

## P7-910 — Composed pipeline early-close lifecycle

- Added a regression for closing a Window → Filter → Project iterator after the source returns a row and cancels the active context.
- The test verifies that the predicate is not invoked, pending state is abandoned safely, repeated Close is idempotent, and the upstream source closes exactly once.
- Acceptance remains pending exact-HEAD CI and local test execution. See `docs/P7-910.md`.

## P7-911 — Composed pipeline error causality

- Added a permanent source-read failure with a simultaneous upstream Close failure to the Window → Filter → Project acceptance suite.
- Verified that both causes remain discoverable, terminal Next results are cached, source reads and Close are not replayed, and traversal statistics retain both failure diagnostics.
- Acceptance remains pending exact-HEAD CI and local test execution. See `docs/P7-911.md`.

## P7-912 — Statistics checkpoints across cancellation

- Added a cancellation/retry regression using IterateWithStats over Window → Filter → Project.
- Verified public NextCalls/NextErrors/RowsReturned at cancellation, successful retry, and EOF boundaries.
- Verified operator counters do not advance before the pending source row is committed, and each operator and predicate counts the resumed row exactly once.
- Acceptance remains pending exact-HEAD CI and local test execution. See `docs/P7-912.md`.

## P7-913 — Deterministic randomized fusion differential

- Added 48 fixed-seed generated cases comparing fused Filter → Project → Distinct execution with an explicit composed iterator reference.
- Independently checked stable first-seen output and predicate invocation cardinality.
- Acceptance remains pending exact-HEAD CI and local test execution. See `docs/P7-913-914.md`.

## P7-914 — Lazy materialization versus eager reference

- Added 40 fixed-seed cases comparing the public lazy Window → Filter → Project → Distinct → Materialize path against an independent eager reference algorithm.
- Cases vary input cardinality, duplicate keys, predicate outcomes, window offsets, and limits.
- Complete output records are compared, not only counts.
- Acceptance remains pending exact-HEAD CI and local test execution. See `docs/P7-913-914.md`.

## P7-915 — Repeated cancellation in fused distinct pipelines

- Added a public-API Window → Filter → Project → Distinct regression with two independent source-side cancellations and live-context recovery.
- Verified retained rows, fused stage state, predicate exactly-once behavior, stable distinct output, filtering, and exactly-once source cleanup.
- Expected output across five generated rows is the stable unique sequence `1, 2, 4`.
- Acceptance remains pending local execution and exact-HEAD CI. See `docs/P7-915.md`.

## P7-916 — Duplicate-key join multiplicity and ordering

- Added inner and left-outer join regressions with duplicate keys on both sides.
- Asserted the complete Cartesian match set, deterministic left-major/right-match ordering, and NULL padding for unmatched left rows.
- Acceptance remains pending exact-HEAD CI and local execution. See `docs/P7-916.md`.

## P7-917 — NestedJoin duplicate-match ordering and expansion

- Added a left-outer NestedJoin regression with duplicate keys on both sides.
- Expanded the nested match table and asserted full Cartesian multiplicity, stable ordering, and NULL preservation for an unmatched left row.
- Acceptance remains pending exact-HEAD CI and local execution. See `docs/P7-917.md`.

## P7-918 — Duplicate-key JOIN semantics across all JoinKind values

- Added a six-way duplicate-key regression for Inner, LeftOuter, RightOuter, FullOuter, LeftAnti, and RightAnti.
- Compared complete row output to cover many-to-many cardinality, deterministic ordering, NULL padding, and anti-join projection.
- Acceptance remains pending exact-HEAD execution and CI. See `docs/P7-918.md`.

## P7-919 — Join → Distinct → Group cardinality

- Added a composition regression proving that Distinct collapses duplicate joined rows before Group computes per-key counts.
- Checks plan shape, deferred source acquisition, exact aggregate values/order, and source lifecycle.
- Acceptance remains pending exact-HEAD execution and CI. See `docs/P7-919.md`.

## P7-920 — Repeated traversal of a composed lazy pipeline

- Added a regression that traverses the same Join → Distinct → Group → Filter query twice.
- Verifies identical ordered output, deferred source acquisition, fresh source iterators per traversal, and exactly-once cleanup for each acquired iterator.
- Acceptance remains pending exact-HEAD execution and CI. See `docs/P7-920.md`.

## P7-921 — Composite JOIN key ordering and multiplicity

- Added M-level composite-key regressions with differently named/right-side-positioned key columns, duplicate-key Cartesian multiplicity, and stable row ordering.
- Added a positional tuple-order check: reversing only one side's key component sequence must not match.
- Acceptance remains pending exact-HEAD execution and CI. See `docs/P7-921.md`.

## P7-922 — Deterministic composite JOIN oracle

- Added a fixed-seed, 80-case randomized full-outer JOIN regression for two-component keys containing NULLs and duplicates.
- Compared production JOIN rows against an independent nested-loop oracle, including stable match order and unmatched right rows.
- Inputs intentionally remain non-empty because the current record-based constructor infers schema from rows; empty-input schema behavior remains a separate test target.
- Runtime execution and CI validation are pending. See `docs/P7-922.md`.

## P7-923 — Differential oracle across all JOIN kinds

- Extended the fixed-seed randomized composite-key oracle to cover Inner, LeftOuter, RightOuter, FullOuter, LeftAnti, and RightAnti.
- Compared row counts and source-row identities against an independent nested-loop reference, including stable match ordering and unmatched-side ordering.
- Kept zero-row schema conformance as a separate existing test area; randomized generated inputs remain schema-bearing.
- Runtime execution and CI validation are pending. See `docs/P7-923.md`.

## P7-924 — One-sided empty JOIN inputs

- Added all-six-kind coverage for an empty left input and an empty right input.
- Verified row cardinality, output schema width including anti joins, and NULL synthesis for unmatched outer-join sides.
- Existing two-empty-input coverage remains responsible for detailed structural type, Nullable, Optional, and materialization schema assertions.
- Runtime execution and CI validation are pending. See `docs/P7-924.md`.

## P8-204 — Terminal close-error propagation through a table pipeline

- Added `runtime/table_group_filter_project_distinct_close_error_test.go` for a composed GroupLocalStreaming → Filter → Project → Distinct plan.
- Verifies a source Close failure at EOF propagates through the operator chain, remains observable on repeated Next and explicit Close, and does not cause duplicate upstream reads or cleanup.
- Uses a one-row source and asserts exactly two source Next calls and one Close call. Runtime execution and exact-HEAD CI validation remain pending; no local test pass is claimed. See `docs/P8-204.md`.

## P8-203 — Local streaming Group EOF close-error stability

- Added `runtime/table_group_local_streaming_close_error_test.go` for the contiguous streaming Group iterator.
- Verifies the first group is emitted, the subsequent EOF surfaces an upstream Close failure, and later Next/explicit Close preserve the terminal cause without retrying upstream cleanup.
- Asserts exactly two source Next calls (one row plus EOF) and exactly one Close call. Runtime execution and exact-HEAD CI validation remain pending; no local test pass is claimed. See `docs/P8-203.md`.

## P8-202 — Distinct terminal cleanup and retained-budget release

- Added `runtime/table_distinct_terminal_close_budget_test.go` for both standalone Distinct and fused Project → Distinct iterators.
- Injects an upstream Close error at EOF and verifies the first Next reports it, subsequent Next/Close replay it, and upstream Close is invoked exactly once.
- Verifies the retained Distinct byte reservation is released on terminal EOF cleanup for both iterator shapes. Runtime execution and exact-HEAD CI validation are pending; no local test pass is claimed. See `docs/P8-202.md`.

## P8-201 — Repeated cancellation in Join → Filter → Project → Distinct

- Strengthened the P8-200 composition test to cancel twice through two fresh host contexts while resuming the same iterator.
- Verifies Join key evaluation, Filter predicate execution, and source advancement are not replayed across either interruption; successful retry emits the first row and Distinct suppresses the following duplicate.
- Confirms clean EOF and exactly-once source closure. Runtime execution and exact-HEAD CI validation are pending; no local test pass is claimed. See `docs/P8-201.md`.

## P8-200 — Resume Join → Filter → Project → Distinct across cancellation

- Added `runtime/table_join_filter_project_distinct_retry_test.go`.
- Exercises a four-operator lazy pipeline and injects cancellation during the first projected payload evaluation.
- Verifies completed join-key and filter work is retained, the same source cursor resumes, and a later duplicate is suppressed by Distinct before clean EOF.
- Confirms source iterator closure exactly once. Runtime execution and exact-HEAD CI validation are pending; no local test pass is claimed. See `docs/P8-200.md`.
- Recent CI runs failed immediately across jobs with runner ID 0 and empty step lists; the available job-log endpoint returned no log blob. The failure cause is therefore unresolved and must not be attributed to the source changes.

## P8-199 — Resume Join → Filter → Project after cancellation

- Added `runtime/table_join_filter_project_retry_test.go`.
- Injects cancellation while a downstream projected lazy payload is evaluated after Join has matched a row and Filter has accepted it.
- Verifies retry does not pull the left source again, re-evaluate the completed join key, or rerun the filter predicate; the projected result is completed and the source closes exactly once.
- Runtime execution and exact-HEAD CI validation are pending; no local test pass is claimed. See `docs/P8-199.md`.

## P8-198 — Retry lazy Group after transient source failure

- Added `runtime/table_group_lazy_source_retry_test.go`.
- Verifies that `GroupLazy` does not cache a context-scoped source-read cancellation as a permanent initialization error.
- Confirms the failed source iterator is closed, a fresh repeatable source iterator is opened on retry, the grouped key is produced, and both source iterators are closed exactly once.
- Runtime execution and exact-HEAD CI validation are pending; no local test pass is claimed. See `docs/P8-198.md`.

## P8-197 — Resume outer cursor after transient row-read failure

- Added `runtime/table_expand_table_column_outer_next_retry_test.go`.
- Verifies that a transient error from the outer source preserves the same outer iterator; the next call obtains and expands the row without reopening the source.
- Confirms nested traversal starts only after the outer row is successfully acquired, and both iterators close exactly once at exhaustion.
- Runtime execution and exact-HEAD CI validation are pending; no local test pass is claimed. See `docs/P8-197.md`.

## P8-196 — Resume nested cursor after transient row-read failure

- Added `runtime/table_expand_table_column_nested_next_retry_test.go`.
- Verifies that a transient error from an already-open nested iterator preserves both that cursor and its owning outer row; the next call resumes the same nested iterator without reopening either source or advancing the outer iterator.
- Verifies normal exhaustion closes both iterators exactly once.
- Runtime execution and exact-HEAD CI validation are pending; no local test pass is claimed. See `docs/P8-196.md`.

## P8-195 — Multiple transient nested iterator-open retries

- Added `runtime/table_expand_table_column_multiple_open_retries_test.go`.
- Verifies that two consecutive transient nested iterator-open failures retain the same outer row and the third attempt emits the nested payload without advancing the outer source again.
- Verifies exactly-once cleanup after successful recovery, and that explicit Close after a transient open failure releases the outer iterator without retrying the nested factory.
- Runtime execution and exact-HEAD CI validation are pending; no local test pass is claimed. See `docs/P8-195.md`.

## P8-194 — Retry transient nested iterator-open failures

- Added `runtime/table_expand_table_column_nested_open_retry_test.go`.
- Exercises a nested lazy-table iterator factory that returns a transient cancellation on its first open and succeeds on retry.
- Verifies ExpandTableColumn retains the already-read outer row, does not advance the outer source again, and successfully emits the nested payload after retry.
- Asserts nested and outer iterators are each closed exactly once.
- CI validation pending; no local test pass is claimed.

## P8-193 — Repeatable lazy ExpandTableColumn traversal

- Added `runtime/table_expand_table_column_repeatable_iteration_test.go`.
- Verifies lazy planning opens no sources; two independent traversals each open and close fresh outer and nested cursors.
- Each traversal deliberately closes early after producing its first row, then the next traversal still returns the expected nested payload.
- CI validation is pending; no test pass is claimed.

## P7-933 — Missing optional fields in NestedJoin keys

- Added M-source coverage for Table.FromRecords normalizing an omitted join-key field with MissingField.UseNull.
- Verifies normalized missing and explicitly NULL keys participate in the same nullable-key NestedJoin match, while non-NULL keys remain isolated.
- Checks nested match counts against expanded output.
- Runtime execution and exact-HEAD CI validation are pending; no test pass is claimed. See `runtime/m_source_nested_join_missing_optional_key_fields_test.go`.

## P7-932 — Nullable composite keys in multi-level NestedJoin

- Added M-source coverage for composite keys with NULL components in distinct key positions.
- Added a two-level NestedJoin pipeline with composite nullable keys, subsequent metadata association, and expansion of both nested tables.
- Asserts ordered final rows and verifies positional distinction of NULL key components.
- Runtime execution and exact-HEAD CI validation are pending; no test pass is claimed. See `runtime/m_source_nested_join_nullable_composite_keys_test.go`.

## P7-931 — Multi-level NestedJoin schema propagation

- Added a direct Runtime API test that constructs two independent NestedJoin columns, expands the first, verifies the second nested table's declared row schema remains intact, then expands the second.
- Verifies nullable types, Optional flags, TypeName synchronization, and final row cardinality across base and nested schemas.
- Runtime execution and exact-HEAD CI validation are pending; no test pass is claimed. See `runtime/table_nested_join_multi_level_schema_test.go`.

## P7-930 — Multi-level NestedJoin and complete table pipeline

- Added M-source coverage with two independent NestedJoin operations followed by two successive ExpandTableColumn operations.
- Verified that expanding one nested column preserves the other nested column for later expansion.
- Added a complete NestedJoin → NestedJoin → Expand → Expand → SelectColumns → SelectRows → Group pipeline with an asserted aggregate result.
- Added a many-to-many cross-product case across two independently nested tables and asserted complete row multiplicity and deterministic left-major ordering.
- Runtime execution and exact-HEAD CI validation are pending; no test pass is claimed. See `runtime/m_source_nested_join_multi_expand_select_group_test.go`.

## P7-929 — NestedJoin-to-Expand schema propagation

- Added a structural-schema regression composing NestedJoin and ExpandTableColumn for all six join kinds.
- Inputs carry already-Nullable structural column types and Optional fields on both sides.
- Verified expanded right-side payload metadata retains its Nullable type and Optional annotation.
- Verified right/full outer and right anti joins make synthesized left-side fields Required without stripping their Nullable types.
- Checked output column order and expansion row counts, including empty expansion of unmatched left-side nested tables.
- Runtime execution and exact-HEAD CI validation are pending; no test pass is claimed. See `runtime/table_nested_join_expand_nullable_schema_test.go`.

## P7-928 — NestedJoin and ExpandTableColumn relational conformance

- Added M-source integration coverage composing NestedJoin with ExpandTableColumn for all six JoinKind values.
- Verified expansion drops unmatched left rows whose nested match tables are empty, while right-only rows from right/full outer joins expand with a synthesized null left key.
- Verified right anti rows expand as right-only rows and left anti rows disappear under expansion because their nested match tables are empty.
- Added duplicate-match coverage to verify one-to-many expansion retains every matching right row and preserves left-row and right-match order.
- Runtime execution and exact-HEAD CI validation are pending; no test pass is claimed. See `runtime/m_source_nested_join_expand_all_kinds_test.go`.

## P7-927 — NestedJoin nullable input schema conformance

- Added six-kind NestedJoin coverage with both inputs carrying already-Nullable structural types and Optional fields.
- Checked that synthesized NULLs on the left side of right outer, full outer, and right anti joins retain Nullable types while becoming Required.
- Checked that the nested table row schema preserves the right input's field order, Nullable types, and Optional metadata.
- Checked that legacy TypeName metadata matches structural types and that source schemas are not mutated.
- Runtime execution and exact-HEAD CI validation remain pending; no test pass is claimed. See `runtime/table_nested_join_nullable_schema_test.go`.

## P7-926 — Idempotent nullable JOIN schema metadata

- Added a six-kind JOIN regression using inputs whose structural column types are already Nullable and whose fields are Optional.
- Verified outer joins do not wrap Nullable types repeatedly, and that columns on a synthesized-NULL side become Required while retaining the Nullable type.
- Verified Inner and anti joins preserve the source Optional metadata and all six join kinds retain exact output column ordering and TypeName metadata.
- Verified constructing JOIN plans does not mutate either source table's Optional metadata.
- Runtime execution and exact-HEAD CI validation are pending; no test pass is claimed. See `docs/P7-926.md`.

## P7-925 — One-sided empty JOIN schema metadata

- Extended all-six-kind tests for empty-left and empty-right joins with structural type, Nullable, Optional, output-width, and retained-payload assertions.
- Reviewed existing JOIN budget coverage: exact output charge boundaries, build-side budget preflight, estimate/runtime accounting reconciliation, cancellation, retry, and reservation release are already represented by dedicated tests.
- Local runtime execution remains pending. P7-924's GitHub Actions run failed across four jobs; log retrieval returned BlobNotFound, so root cause is unresolved. See `docs/P7-925.md`.

## P8-205 — Explicit-close error propagation through a composed table pipeline

- Added `runtime/table_group_filter_project_distinct_explicit_close_error_test.go`.
- Exercises explicit early Close after the first output row in a streaming Group → Filter → Project → Distinct pipeline.
- Verifies the upstream Close failure propagates, repeated Close preserves the original cause, the source is not advanced to EOF, and cleanup occurs exactly once.
- Runtime execution and exact-HEAD CI validation remain pending; no local test pass is claimed. See `docs/P8-205.md`.

## P8-206 — Preserve read and cleanup failures through a table pipeline

- Added `runtime/table_filter_project_distinct_dual_failure_test.go`.
- Injects distinct non-transient source-read and source-Close failures beneath Filter → Project → Distinct.
- Asserts both causes remain discoverable with errors.Is, repeated Next preserves both terminal causes, and upstream cleanup occurs exactly once.
- Runtime execution and exact-HEAD CI validation remain pending; no local test pass is claimed. See `docs/P8-206.md`.

### P8-206 CI observation

- GitHub Actions Go workflow run #9611 for exact HEAD `3cfdd47a416707c10726e18b2cabc63ba7bdaeb1` completed with failure across four jobs.
- All four jobs expose zero runner steps; fetching job logs returns BlobNotFound. The failure stage and any Go test result cannot be determined from the available evidence.
- Record this as a diagnostics-blocked validation attempt, not as a confirmed Go test assertion failure and not as a passing run. Exact-HEAD validation remains unverified.

## P8-207 — Preserve dual failures in local streaming Group

- Added `runtime/table_group_local_streaming_dual_failure_test.go`.
- Injects distinct upstream Next and Close failures directly into GroupLocalStreaming.
- Asserts both causes remain discoverable with errors.Is, terminal failures remain stable across repeated Next, and source cleanup occurs exactly once.
- Runtime execution and exact-HEAD CI validation remain pending; no local test pass is claimed. See `docs/P8-207.md`.

### P8-207 CI observation

- GitHub Actions Go workflow run #9614 for the P8-207 test commit completed with failure across four jobs (Unicode validation, fuzz campaigns, static/race, and unit tests).
- Job metadata did not expose runner steps; no actionable job log was available in this run inspection. The available evidence does not establish whether compilation or tests executed.
- Exact-HEAD validation remains unverified; do not treat this as either a passing run or a confirmed source-level test failure.

## P8-208 — Retain nested ExpandTableColumn cleanup failures

- Fixed `expandTableColumnIterator` so a nested iterator's EOF-triggered Close failure remains cached after the nested iterator is detached.
- Aggregate the retained nested cleanup failure with the outer iterator's cleanup failure.
- Extended `runtime/table_expand_table_column_lifecycle_followup_test.go` to assert terminal Next and subsequent explicit Close both preserve both causes, with exactly-once cleanup.
- Local Go execution and exact-HEAD CI validation remain pending; no test pass is claimed. See `docs/P8-208.md`.

### P8-208 CI observation

- GitHub Actions Go workflow run #9623 for regression-test commit `302ee73b8b1a9a9f71a17aea83ae90f457cb532f` completed with failure in all four jobs.
- The job response exposes no runner steps, so it does not establish whether Go compilation or tests ran. No successful validation is claimed.
- Exact-HEAD validation remains pending; CI diagnostics remain blocked by missing step/log detail.

## P8-209 — Join build/probe cleanup error aggregation

- Added a cross-component regression in `runtime/table_join_terminal_replay_followup_test.go`.
- The test forces a build-side read failure, build-side materialization Close failure, and probe-side Close failure in one Join operation.
- Verifies all three causes survive terminal error replay and that both owned sources close exactly once.
- Existing runtime cleanup paths already aggregate these errors; this task adds coverage without introducing redundant implementation changes.
- Local Go execution and exact-HEAD CI validation remain pending. See `docs/P8-209.md`.

### P8-209 CI observation

- GitHub Actions Go workflow run #9631 for regression-test commit `7af285d8b06dc1a3b3d354b46d179b11a697163e` completed with failure.
- As in recent runs, the available job metadata does not provide runner steps or actionable logs. It is not possible to determine whether compilation or test execution occurred.
- Exact-HEAD validation remains unverified; no passing result is claimed.

## P8-210 — Join build cancellation with cleanup failure

- Added `runtime/table_join_cancel_close_retry_test.go` to exercise cancellation after the build iterator yields a row, followed by a distinct source Close failure during materialization rollback.
- Verifies both cancellation and cleanup causes remain discoverable, the Join remains retryable, the source factory is reopened for a fresh attempt, and byte reservations are released after successful retry and Close.
- Existing transient-error handling and materialization rollback are exercised end-to-end; no redundant implementation branch was added.
- Local Go execution and exact-HEAD CI validation remain pending. See `docs/P8-210.md`.

### P8-210 CI observation

- GitHub Actions Go workflow run #9639 for regression-test commit `af38fe7bef2f4de372e11be7200d2bf476b8bbd8` completed with failure in all four jobs (unit tests, pinned Unicode validation, lexer/parser fuzz campaigns, and static analysis/race detector).
- The job response exposes no step details. It is not possible to determine whether the runner reached compilation or test execution.
- Exact-HEAD validation remains unverified; no passing result is claimed.

## P8-211 — Preserve probe row across cancellation

- Extended `runtime/table_join_cancel_close_retry_test.go` with a probe-side cancellation regression.
- The probe iterator yields a row and cancels the host context in the same call. The test verifies the Join remains retryable, emits the retained row on a fresh context without refetching/reopening the source, and closes the source exactly once at EOF.
- Existing `loadLeft` commits the fetched row into iterator state before checking cancellation; this task locks the behavior without redundant production code.
- Local Go execution and exact-HEAD CI validation remain pending. See `docs/P8-211.md`.

### P8-211 CI observation

- GitHub Actions Go workflow run #9647 for regression-test commit `f30e60c0475822196e0df95a15e1f449f86c0279` completed with failure across all four jobs.
- Job metadata contains no step details, so it does not establish whether compilation or tests ran. Exact-HEAD validation remains unverified; no passing result is claimed.

## P8-212 — Repeated cancellation across Join checkpoints

- Added `TestStreamJoinRetriesAcrossProbeKeyAndPendingOutputCancellations`.
- One probe row now exercises two successive canceled contexts: cancellation during lazy key extraction, then during lazy output-field evaluation.
- The test verifies probe/candidate state retention, pending output preservation, and exactly-once key/payload evaluation and upstream row acquisition across a third healthy retry.
- Existing checkpoint logic is exercised without duplicating production state. Local Go execution and exact-HEAD CI validation remain pending. See `docs/P8-212.md`.

### P8-212 CI observation

- GitHub Actions Go workflow run #9655 for regression-test commit `fddf4234601e634219b1d809bfc6705cc0a5d632` completed with failure across all four jobs.
- Job metadata again contains no step details. It cannot establish whether compilation or test execution occurred; exact-HEAD validation remains unverified and no passing result is claimed.

## P8-213 — Outer Join unmatched-row cancellation

- Added regression coverage for cancellation while constructing a left-outer unmatched row and a right-outer unmatched tail row.
- Both cases verify the staged output survives cancellation, cursor/match state is committed only on successful publication, and lazy fields are not re-evaluated on retry.
- Existing `pendingOutput` staging and post-construction context checks already implement the required behavior; no duplicate production state was added.
- See `docs/P8-213.md`. Validation remains pending until test execution is observable.

### P8-213 CI observation

- Go workflow run #9664 for regression-test commit `b0d0d0cd12fbede4abce92a17278563cdbf127e2` completed with failure in all four jobs.
- GitHub returned no step details for these jobs. The metadata does not establish whether the test commands ran or why the jobs failed; exact-HEAD validation remains unverified.

## P8-214 — Full Outer Join match-state publication

- Added `TestStreamFullOuterJoinCommitsRightMatchOnlyAfterRetryPublishes`.
- Exercises successive cancellation during lazy probe-key preparation and matched-output construction.
- Verifies `rightMatched` and candidate cursor remain uncommitted until publication, and the matched right row is not duplicated in the unmatched tail.
- Existing staging/commit order already provides the required behavior; no duplicate production state was introduced. See `docs/P8-214.md`.
- CI execution status must be checked before treating this regression as validated.

### P8-214 CI observation

- Go workflow run #9672 for regression commit `9ec7e254ca1cbdd50cb1324bbe55d39936b6a804` completed with failure in all four jobs.
- GitHub returned no job step details. This does not establish whether compilation/tests executed or identify the cause; exact-HEAD validation remains unverified.

## P8-215 — Close probe source for non-tracking joins at EOF (2026-12-06)

- Fixed the `!trackRight` EOF branch in `streamJoinIterator.Next`: joins that do not emit a right-side tail now close the probe iterator when the left source is exhausted.
- Probe cleanup failures are returned and replayed as terminal errors; idempotent Close prevents duplicate source cleanup.
- Existing regression coverage in `runtime/table_join_terminal_replay_followup_test.go` covers successful EOF close, exactly-once cleanup, and close-error replay. See `docs/P8-215.md`.
- Formatting, unit tests, race tests, vet, and exact-HEAD CI have not been run in this session; validation remains unverified.


## P8-216 — Join EOF cleanup matrix (2026-12-06)

- Added a table-driven regression covering Inner, Left Outer, Right Outer, Full Outer, Left Anti, and Right Anti.
- Explicitly exercises both non-tracking EOF and right-tail tracking EOF paths.
- Asserts exactly one probe read and exactly one Close across repeated Next calls after EOF.
- See `docs/P8-216.md`.
- No Go formatting or tests were run locally. Latest GitHub Actions jobs reported failure without step details; exact-HEAD validation remains unverified.


## P8-217 — Semantic Join fallback cancellation retry (2026-12-06)

- Added a regression for cancellation during composite List-valued key comparison in the semantic fallback path.
- Verifies candidate cursor and left-row state remain uncommitted, then a fresh-context retry publishes the match without re-reading the source or re-running the memoized list producer.
- See `docs/P8-217.md`.
- Local Go tests and formatting were not run; exact-HEAD CI remains unresolved.


## P8-218 / P8-219 — Join cancellation retry matrix (2026-12-06)

- P8-218 adds a multi-candidate semantic fallback regression: candidate 0 is rejected, cancellation occurs while evaluating candidate 1, and a healthy retry emits candidate 1 without re-reading the probe source; List generation canceled before cache publication is retried. See `docs/P8-218.md`.
- P8-219 adds a Full Outer unmatched-right tail regression: cancellation during output construction retains left EOF and the pending row, then a healthy retry emits it exactly once. See `docs/P8-219.md`.
- Local Go validation has not been run. GitHub Actions jobs are terminating immediately with empty step lists; this points to a runner/job initialization issue rather than an observed test assertion, but the precise cause is not established.


## P8-220 — Three-stage M NestedJoin integration (2026-12-06)

- Added a source-level M regression for three sequential NestedJoin operations (customers → orders → products → suppliers), followed by expansion, filtering, grouping, and materialization.
- This extends coverage from isolated join semantics and two-stage pipelines to a deeper composed query executed through the parser, evaluator, and standard library.
- See `docs/P8-220.md`.
- Local Go validation was not run. GitHub Actions job-log retrieval returned BlobNotFound, so CI failure cause remains unresolved.


## P8-221 — Mixed Join kinds in an M pipeline (2026-12-06)

- Added a source-level M integration regression composing LeftOuter NestedJoin → Expand → Inner NestedJoin → Expand → Filter → Group.
- The scenario intentionally includes an order whose product key is missing, verifying that the later Inner join filters it after the earlier LeftOuter join has preserved the order row.
- See `docs/P8-221.md`.
- Local Go validation was not run. Latest Actions reports all four jobs failed, but the GitHub jobs response has no step detail; cause is unresolved.


## P8-222 — Join / SortBy / Distinct composition (2026-12-06)

- Added `runtime/table_join_sort_distinct_pipeline_test.go`.
- Covers Join multiplicity, multi-key sorting, Distinct de-duplication, and stable order among equal sort keys.
- Important API boundary: `Table.SortBy` exists as a Go runtime API; this pass did not confirm an M standard-library `Table.Sort` binding. The tests intentionally exercise the real Go API rather than inventing M syntax.
- See `docs/P8-222.md`. Local Go tests were not run.


## P8-223 — M standard-library Table.Sort (2026-12-06)

- Implemented and registered `Table.Sort(table, comparisonCriteria)` using M criteria pairs `{columnName, Order.Ascending|Order.Descending}`.
- Supports multi-column ascending/descending sorting and delegates to context-aware stable `Table.SortBy`.
- Added M-source integration tests and invalid-criteria checks in `runtime/stdlib_table_sort_test.go`.
- Bumped `StandardLibraryVersion` to 79.
- Custom comparer is not yet exposed through the M function. Local Go tests were not run; CI must be checked.
- Details: `docs/P8-223.md`.


## P8-224 — M-source Join / Sort / Distinct / Group (2026-12-06)

- Added `TestMSourceJoinSortDistinctGroupPipeline` to exercise `Table.NestedJoin` → `Table.ExpandTableColumn` → `Table.Sort` → `Table.Distinct` → `Table.Group` from one M source expression.
- Scenario includes a duplicate order row; expected aggregation counts it once and returns North=13, South=3.
- Clarified comparer boundary: Go `Table.SortBy` supports custom comparer functions, but M `Table.Sort` wrapper currently exposes the two-argument column/order criteria form only.
- Details: `docs/P8-224.md`. Local Go tests were not run.


## P8-225 — Table.Sort semantic regression coverage (2026-12-06)

- Added M-source tests for text sorting (mixed case) and errors when one sort column contains incomparable number/text values.
- Tests use the installed standard library path; no new public API was introduced.
- Details: `docs/P8-225.md`. Local tests remain unexecuted.


## P8-226 — Empty Table.Sort criteria (2026-12-06)

- Treats an empty comparison-criteria list as an identity operation and returns the original table value.
- Preserves the input table's lazy plan and row order; no unnecessary sorting or materialization is introduced.
- Added an M-source regression using deliberately unsorted input rows.
- See `docs/P8-226.md`.
- Formatting, focused tests, race tests, vet, and exact-HEAD CI remain unverified.

## P8-227 — Table.Sort argument arity (2026-12-06)

- Tightened the M-facing `Table.Sort` implementation to require exactly two arguments.
- Prevents silently ignoring an unsupported third argument.
- Added a direct regression test for extra-argument rejection.
- See `docs/P8-227.md`.
- Local Go validation and exact-HEAD CI remain unverified.

## P8-228 — Table.Sort regression reconciliation (2026-12-06)

- Removed a stale invalid-criteria assertion that contradicted P8-226's empty-list no-op behavior.
- Retained dedicated coverage for empty criteria preserving row order.
- Expanded argument-arity tests to cover both missing criteria and extra arguments.
- See `docs/P8-228.md`. Exact-HEAD CI is pending; no local test pass is claimed.

## P8-229 — List.Sort criteria coverage (2026-12-06)

- Added M-source tests for default/explicit order, descending order, unary key selector, binary comparer, stable ties, and invalid comparer result.
- This addresses a prior coverage gap in List.Sort's implemented criteria forms.
- CI validation is pending; no local test pass is claimed.
- See `docs/P8-229.md`.

## P8-230 — List.Sort callback cancellation (2026-12-06)

- Added immediate host-context cancellation checks after key-selector and binary-comparer callbacks.
- Added a final cancellation check before publishing the sorted list.
- Added regression tests for callbacks that cancel while returning valid values.
- CI validation pending; see `docs/P8-230.md`.

## P8-231 — Shared sort ordering (2026-12-06)

- Added a shared scalar comparator used by List.Sort and Table.Sort.
- Null sorts before non-null values; logical, exact number, and text values have deterministic same-kind ordering.
- Mixed non-null scalar kinds and unsupported compound values fail instead of receiving an invented cross-type order.
- Added List.Sort and Table.Sort regression coverage. See `docs/P8-231.md`.
- CI validation pending.

## P8-232 — Public Value.Compare (2026-12-06)

- Exposed `Value.Compare(other Value) (int, error)` as the public entry point to the shared scalar comparator.
- Added direct tests for Null, Logical, Number, Text, mixed-kind rejection, and unsupported compound values.
- See `docs/P8-232.md`; CI validation pending.

## P8-233 — Value.Compare ordering laws (2026-12-06)

- Added deterministic property-style checks for antisymmetry, equality consistency, and transitivity across comparable Null, Logical, Number, and Text values.
- The checks explicitly skip mixed non-null kinds because those comparisons are intentionally undefined.
- CI logs for the preceding comparison commits remain unavailable (BlobNotFound); no test pass is claimed. See `docs/P8-233.md`.

## P8-234 — List/Table sort conformance (2026-12-06)

- Added M-source tests that feed equivalent Number+Null, Logical, and Text datasets through List.Sort and Table.Sort.
- Both public operations are checked against the same expected scalar ordering.
- CI remains unresolved because prior job-log downloads return BlobNotFound; see `docs/P8-234.md`.

## P8-235 — Unified comparer result validation (2026-12-06)

- Found a contract mismatch: List.Sort required exact integer -1/0/1, while Table.SortBy accepted any number and used its sign.
- Added shared `comparisonResultSign`; both sort paths now reject fractions and out-of-range integers.
- Added direct and M-level boundary tests. See `docs/P8-235.md`.
- CI validation remains unresolved; do not treat the committed tests as passing.

## P8-236 — Sort comparer boundaries (2026-12-06)

- Added Table.SortBy cancellation coverage: a comparer that cancels the host context must stop after that invocation.
- Added a zero-result comparer test proving stable input order for ties.
- Existing List.Sort cancellation tests already cover key-selector and binary-comparer cancellation.
- Confirmed the current Value.Kind model has no Date/Time/DateTime/Duration kinds; scalar support expansion must follow actual value-model implementation. See `docs/P8-236.md`.
- CI remains unresolved; no passing run is claimed.


## P9-32 — Generic evidence propagation and constraint-set algebra (2026-12-06)

Added semantic conformance tests for generic evidence flowing through nullable table-row fields, nested callback parameter/return positions, and list-valued function returns. The suite also checks structural provenance, atomic rollback after nested record-shape failure, Merge associativity/commutativity/idempotence, failed-Merge atomicity, and deep Clone isolation. This batch strengthens verification of existing inference mechanisms; it does not claim complete expression-level type inference or justify increasing the whole-project estimate (approximately 38%, low confidence). Exact-HEAD formatting, tests, race, vet, and CI remain unverified.
# P9-33 — Public generic function signature inference API

Date: 2026-12-06

## Implementation

Added `semantic.CollectFunctionSignatureGenericConstraints` as a public, documented entry point for collecting generic evidence from an actual function type against a declared generic function signature. It validates both type graphs, preserves the existing atomic-collection guarantee, and reports incompatible shapes as errors.

Added `semantic.InferFunctionTypeArguments`, which performs collection followed by solving and optionally uses `GenericInferenceCache`. Successful cached substitutions are returned detached from the cache; failed collection or solving is not cached.

## Regression coverage

- Infers a shared generic parameter across a list input and nested callback parameter.
- Infers a callback result generic through both callback return and outer function return positions.
- Verifies cache reuse and mutation isolation of returned substitutions.
- Verifies incompatible nested record shape does not mutate caller-owned constraints.
- Rejects non-function inputs through the exported API.

## Scope and validation

This exposes the existing generic constraint solver as a usable semantic API; it does not yet wire generic constraint collection into every AST invocation path. Exact-HEAD formatting, package tests, full tests, race, vet, and GitHub Actions have not been confirmed. No overall completion percentage increase is claimed.

## P9-34 — Generic invocation conformance (2026-12-06)

Added source-level inference regressions for named generic arguments supplied out of declaration order, `let`-bound callback values, and registry-signature isolation across repeated inference runs. These tests exercise the existing parser → resolver → builtin registry → `InferTypes` path. Exact-HEAD formatting, package/full tests, race, vet, and CI remain unverified; no completion estimate change is justified.

## P9-35 — Generic List/Table standard-library signatures (2026-12-06)

Added `semantic.StandardLibraryRegistry`, a versioned conservative signature subset for List.Transform, List.Select, List.Accumulate, Table.SelectRows, Table.TransformRows, Table.ToRecords, and Table.FromRecords. Signatures carry generic element/state/row types through callbacks and return values. This is a semantic declaration inventory, not a complete standard library or schema-evolution model. Regression tests were added; exact-HEAD execution and CI remain unverified.

## P9-36 — Immutable Table schema transformations (2026-12-06)

Added semantic primitives for selecting, removing, renaming, and adding columns to a known `table<record<...>>` shape. Operations preserve field order/type/optionality as specified, return detached graphs, and reject invalid changes atomically. This is not yet wired to AST invocation inference or runtime table execution. Regression tests were added; exact-HEAD validation remains unverified.

## P9-37 — Source-level Table schema inference (2026-12-06)

Connected static `Table.SelectColumns`, `Table.RemoveColumns`, `Table.RenameColumns`, and `Table.AddColumn` calls to expression type inference. Added generic registry signatures with runtime optional parameters and advanced registry version to v2. Static column lists transform record row schemas; AddColumn infers callback return types and checks explicit `columnType`; dynamic names retain conservative source types. MissingField policy effects remain unsupported. Source-level regression tests were added; exact-HEAD validation is pending.

## P9-38 — Expanded Table schema inference (2026-12-06)

Extended the standard library registry to v3 with `Table.TransformColumnTypes`, `Table.ReorderColumns`, and `Table.AddIndexColumn`. Connected static calls to source-level inference. Added static `MissingField.Error`, `MissingField.Ignore`, and `MissingField.UseNull` handling for the covered schema operations. Dynamic names/policies remain conservative. Added semantic and source-level tests. Existing Go CI workflow includes formatting, unit tests, vet, race, Unicode validation, and fuzz jobs; check actual run status before claiming validation.

## P9-39 — Nested table column expansion (2026-12-06)

Added static inference for `Table.ExpandRecordColumn` and `Table.ExpandListColumn`. Record expansion replaces the nested record column at its position, preserving nested field type and optional metadata; list expansion projects its element type onto the retained column. Updated registry to v4 and completed the `Table.AddIndexColumn` optional `columnType` declaration/inference. Added source-level and direct schema tests. Tests have not yet been executed; verify the Actions run for the final commit.

P9-39 follow-up: static column type inference now recognizes common M type constants (including numeric, text, logical, date/time, binary, and any types), not only `type ...` AST expressions. This is used by `Table.TransformColumnTypes`, `Table.AddIndexColumn`, and `Table.AddColumn` declared types.

## P9-40 — Table join schema inference (2026-12-06)

Added semantic inference and registry v5 signatures for `Table.NestedJoin` and `Table.Join`. Static text/list keys are validated; NestedJoin adds a nested right-table column, while Join merges row fields and coalesces same-named corresponding keys. Other name collisions are diagnosed. Dynamic keys and runtime join behavior remain outside this inference layer. Added source-level and direct schema tests. An earlier associated Actions run failed, and its logs were unavailable; latest follow-up run is pending/not yet visible. Do not claim validation success.

## P9-41 — Table.Combine and Table.Group schema inference (2026-12-06)

Added `Table.Combine` union-schema inference and `Table.Group` grouped-row inference. Combine preserves first-seen field order, marks absent fields optional/nullable, and widens conflicting types conservatively. Group retains static keys and uses declared aggregation types or known callback return types. Registry is v7; source-level and direct schema tests added. Exact-HEAD Actions currently fails across all four jobs; job logs are unavailable, so no test success is claimed.

## P9-42 — Repair Table builtin schema-inference dispatch (2026-12-06)

The P9-41 integration left an unintended nested `switch` in `semantic/table_builtin_inference.go`. This prevented the `Table.Group` branch and the subsequent Table schema-specialization cases from sharing the intended dispatch. Removed the extra switch opener so `Table.Group`, column transforms, expansion, joins, and index/add-column inference are handled by one switch. This is a semantic dispatch repair, not a new compatibility claim. Exact-HEAD CI rerun was requested; results must be checked before treating tests as passing.


## P9-43 — Table.TransformColumns schema inference (2026-12-06)

Added immutable `TransformTableColumnSchemas` semantics and source-level specialization for statically declared `Table.TransformColumns` operations. Each operation must have a static column name and a statically inferable callback function; its return type becomes the field type, while an optional third tuple element can declare an M type. Unknown/duplicate columns fail atomically with a semantic diagnostic. Dynamic operations, `defaultTransformation`, and `missingField`-dependent schema changes remain conservative and are not claimed as implemented. Added registry v8 and source-level tests for multiple transformations, declared types, and unknown-column rejection. The latest workflow run for the preceding commit failed in fuzz/Unicode/static-analysis jobs, but GitHub's log download endpoint returned BlobNotFound; exact-HEAD validation for P9-43 is pending and no test pass is claimed.


## P9-44 — Table.TransformRows result inference (2026-12-06)

Added a dedicated semantic specialization for `Table.TransformRows`. When its transform callback is statically inferred as a function with a known return type, the builtin now returns `list<callback-return-type>` instead of the unresolved generic `list<U>` fallback. Added record-result and scalar-result parser-to-type-inference fixtures. This work does not change runtime execution and does not claim full callback parameter contextual typing. The associated CI run for the inference implementation failed across all jobs; GitHub's job-log endpoint returned `BlobNotFound`, so the failure cause cannot be established from available evidence. Exact-HEAD validation remains pending.

## P9-45 — Table.TransformColumns default transformation (2026-12-06)

- Extended static schema inference to the optional `defaultTransformation` callback.
- The callback's inferred return type is applied to every source column not explicitly named by `transformOperations`; explicit per-column operations take precedence.
- An empty static operations list is supported, allowing the default callback to transform every known field.
- Duplicate explicit operations are routed through the schema helper so they produce a schema diagnostic rather than silently falling back.
- Added parser-to-type-inference tests for mixed explicit/default transforms and default-only transforms.
- Dynamic callbacks and `missingField` behavior remain conservative. CI has not yet confirmed this exact HEAD; do not treat commits as test-pass evidence.

## P9-46 — Table.TransformColumns MissingField policies (2026-12-06)

- Added schema transformation handling for `MissingField.Error`, `MissingField.Ignore`, and `MissingField.UseNull`.
- `Ignore` skips statically requested columns absent from the source schema; `Error` reports a schema inference diagnostic; `UseNull` adds a nullable result field.
- Existing columns continue through normal callback/declared-type inference; duplicate transform names remain rejected.
- Wired the fourth `Table.TransformColumns` argument into the specialization and added end-to-end inference tests for all three policies.
- Validation is pending; no test-pass claim is made until CI or a local test run confirms the exact commit.

- Follow-up correctness guard: a non-static `missingField` expression now keeps the generic fallback instead of being misinterpreted as the default `MissingField.Error` policy.

## P9-47 — Contextual table callback inference (2026-12-06)

- `Table.TransformColumns` now infers each operation callback with the declared source column type as the implicit `_` parameter type.
- `Table.TransformRows` now binds the callback's implicit row parameter to the source table's record schema, enabling field-level diagnostics.
- Added callback-subtree type-cache invalidation before contextual re-inference; otherwise callbacks previously visited as ordinary list items could retain an uncontextualized result.
- Added regression tests for numeric-column/logical-condition mismatch and unknown row-record fields.
- Runtime execution is not involved; this change improves static semantic analysis only. CI status must be checked separately.

## P9-48 — Per-column callback context and null default handling (2026-12-06)

- Explicit `Table.TransformColumns` operations now bind `_` to the existing column type; missing columns still flow through the selected MissingField policy rather than forcing an early generic fallback.
- A supplied `null` defaultTransformation is treated as no default callback, allowing the fourth MissingField argument to be applied correctly.
- Non-null defaultTransformation callbacks are inferred separately for each untouched source column, with that column's type bound to `_`.
- Added a regression test proving the default callback is re-evaluated under each column's type context.
- Validation remains pending; GitHub Actions log download currently returns BlobNotFound, so failures cannot be attributed without usable logs.

## P9-49 — Table.Group aggregation callback context (2026-12-06)

- `Table.Group` aggregation callbacks now receive a contextual `table<record<...>>` input type derived from the source table schema.
- This enables nested callbacks such as `each Table.SelectRows(_, each [Amount] > 0)` to infer both the grouped table argument and its row fields.
- Added an end-to-end schema inference test for a grouped table-valued aggregation.
- This remains static inference; no M expression is executed.

## P9-50 — Table.AddColumn and Table.SelectRows callback context (2026-12-06)

- `Table.AddColumn` now re-infers its generator with the source row record schema bound to `_`, rather than relying on the context-free callback result gathered during generic invocation inference.
- `Table.SelectRows` now binds its condition callback to the source row schema and a logical return contract, then preserves the source table schema.
- Extracted a callback-context constructor that can express both input and return types.
- Added source-level tests for AddColumn field arithmetic, AddColumn logical-condition type errors, and SelectRows unknown-field diagnostics.
- Static semantic inference only; runtime behavior is unchanged. Exact-HEAD formatting/tests/race/vet/CI remain unverified until a usable workflow result is available.

## P9-51 — List higher-order callback contextual inference (2026-12-06)

- Added a dedicated List builtin specialization pass after generic invocation inference.
- `List.Transform` re-infers its mapper with the source list element type and uses the callback return type for `list<U>`.
- `List.Select` re-infers its predicate with the element type and a logical return contract, preserving the source list type.
- `List.Accumulate` binds the two explicit callback parameters to the seed/state type and list element type, constrains the callback result to the seed type, and diagnoses incompatible result types.
- Added source-level tests for record-field access in Transform, unknown record fields in Select, non-logical Select predicates, numeric Accumulate, and incompatible accumulator results.
- This is static inference only. `List.TransformMany`, additional List callbacks, exact-HEAD gofmt/tests/race/vet/fuzz, and GitHub Actions validation remain outstanding; do not treat commits as passing test evidence.

## P9-52 — List.TransformMany contextual inference (2026-12-06)

- Registered the generic signature for `List.TransformMany` with separate outer-element, projected-inner-element, and result types.
- Added a two-stage contextual inference path: `collectionTransform` receives the source element type and must produce a list; `resultTransform` receives both the outer and projected inner element types.
- The final result is inferred as `list<R>` from the result callback return type.
- Added tests for record-field access through the outer parameter, numeric result inference, and unknown outer-record fields.
- Static inference only. Exact-HEAD formatting, unit tests, race, vet, fuzz, and CI validation remain unverified.

## P9-53 — List collection type inference (2026-12-06)

- Registered `List.Combine`, `List.Zip`, `List.FirstN`, `List.LastN`, `List.Skip`, and `List.RemoveItems` in the conservative semantic builtin registry.
- Added specialized inference for static `List.Combine` inputs by flattening nested list item types; `List.Zip` preserves nested list shape when statically known.
- Added source-list type preservation for list slicing/removal operations and regression tests for numeric lists.
- These changes cover semantic signatures and static inference only; they do not claim runtime builtin implementations.


## P9-56 — Runtime List cardinality regression coverage (2026-12-06)

- Added M-source runtime tests for List.Count and List.IsEmpty, including empty lists, null elements, finite List.Generate cardinality, and short-circuit emptiness on an unbounded generated list.
- Test-only change; no runtime behavior change is claimed.
- Exact-HEAD formatting, package tests, full tests, race, vet, fuzz, and CI remain unverified.


## P9-57 — Runtime/semantic List API alignment (2026-12-06)

- Added runtime implementations for `List.NonNullCount` and `List.Buffer`, which were previously present in semantic signatures but absent from runtime registration.
- `List.NonNullCount` counts only non-null elements using `ListIterator.NextWithContext`, preserving cancellation and row-budget checks.
- `List.Buffer` materializes the source through `Value.ListWithContext` and returns a concrete `ListValue`; this is eager and finite materialization, not a lazy view.
- Advanced `StandardLibraryVersion` to 80 and added runtime regression cases.
- Formatting, tests, race, vet, fuzz, and exact-HEAD CI have not been run in this session.


## P9-57 validation follow-up

- The semantic registry version assertion was stale (`v8`); updated it to the current `v12` in `semantic/stdlib_registry_test.go`.
- Exact-HEAD workflow runs 10014 and 10015 reported failures across multiple jobs. The GitHub job-log endpoint returned `BlobNotFound`, so diagnostics are unavailable through the current integration. Treat tests and static analysis as failing/unverified until rerun with accessible logs and resolved.
- P9-57 runtime implementations are committed, but must not be marked validated.


## P9-58 correction (2026-12-06)

A source audit found that `List.Buffer`, `List.IsEmpty`, `List.Count`, and `List.NonNullCount` already had implementations in `runtime/stdlib_list_extra.go`. The P9-57 edit mistakenly added duplicate registrations in `runtime/stdlib.go` and unnecessarily advanced the public inventory version. Removed those duplicate registrations and restored `StandardLibraryVersion` to 79; the existing resource-aware implementations remain authoritative. Added byte-budget and cancellation tests for `List.Buffer` and cancellation tests for `List.NonNullCount`.


## CI runner availability

Inspection of the rerun (attempt 2) showed all jobs completed as failures within roughly two seconds, with `runner_id: 0`, empty `steps`, and no runner name. This indicates jobs did not reach execution on a runner; it is not evidence that Go tests themselves failed. Job-log downloads return `BlobNotFound`, so CI validation remains unavailable rather than a confirmed source-test failure.


## P9-59 — semantic/runtime builtin conformance

- Added `runtime/stdlib_registry_conformance_test.go`.
- The test builds the versioned semantic builtin registry and the runtime standard library, then verifies every semantic descriptor resolves to a runtime module member of `KindFunction`.
- This closes the gap between static semantic declarations and executable runtime exports for the registry's current List/Table surface.
- Validation remains subject to the GitHub Actions runner provisioning issue; no local Go execution is claimed.


## P9-60 — runtime signature contract checks

- Extended the semantic/runtime conformance test beyond symbol existence: each semantic descriptor must expose a signature, the runtime export must be a `*NativeFunction`, and its declared parameter count and optional-parameter flags must match the semantic signature.
- The test intentionally checks contract metadata rather than trying to infer runtime parameter types from executable validators; validators are behavioral and are not equivalent to static semantic types.
- GitHub Actions for this commit again terminated all four jobs before runner assignment (`runner_id=0`, no runner name, zero steps). Compilation and tests remain unverified.


## P9-61 — builtin parameter-name conformance

- Extended the semantic/runtime registry contract test to compare each positional parameter name as well as its arity and optional flag.
- Parameter names are part of the callable contract: they support readable diagnostics and named-argument binding, so a positional-only match is insufficient.
- Validation remains dependent on GitHub Actions runner availability; no local Go test result is claimed.


## P9-62 — concrete builtin type metadata checks

- Extended standard-library conformance coverage to compare concrete primitive/any/null/never parameter and return declarations when both semantic and runtime sides provide metadata.
- Unknown runtime types and semantic type variables are deliberately treated as unverified rather than inferred from executable validators. Composite/generic type unification remains a separate follow-up.
- GitHub Actions runner provisioning remains unavailable; no Go test result is claimed.


## P9-63 — recursive builtin type-shape comparison

- Extended runtime/semantic signature conformance to recurse through nullable, list, table, record, and nested function types.
- Record checks include field names, optionality, and open/closed shape; function checks include parameter names, optionality, nested parameter types, and return types.
- Unknown and generic-variable subtrees remain explicitly unverified; concrete sibling/descendant declarations are still compared.
- Added focused comparator tests for nested list, nullable, table-row, record-optional, nested-function, and generic-deferred cases.
- GitHub Actions runner provisioning remains blocked; no test pass is claimed.


## P9-76 — Canonical section symbol bindings (2026-12-06)

- Changed semantic resolution to build every Section scope before resolving any member expression, making forward section references independent of source order.
- Explicit `Section!Member` access now reuses the exact `*Symbol` stored in the target Section scope instead of allocating a parallel symbol object.
- The member identifier binding and section-access node binding now share that canonical symbol identity.
- Added regression tests for forward references and pointer identity across binding records and scope indexes.
- Implementation and tests are committed; GitHub Actions continues to fail before runner allocation (`runner_id=0`, no steps). No passing test or race/vet claim is made.


## P9-77 — Declaration and reverse-reference indexes (2026-12-06)

- Added a declaration-node-to-canonical-symbol index and a declaration-node-to-reference-node reverse index to semantic resolution.
- Centralized declaration/reference binding registration and added `Resolution.SymbolFor` and `Resolution.ReferencesTo`; the latter returns a defensive copy.
- Unified shared-member symbol identity between the global scope and owning Section scope, so bare shared references and explicit `Section!Member` references point to the same symbol.
- Preserved the compatibility `Bindings` map for identifier nodes.
- Added regression tests for reverse-reference coverage, shared symbol identity, defensive-copy behavior, and section/let/parameter declaration lookup.
- Exact-HEAD tests and static analysis remain unverified because Actions jobs continue to fail before runner assignment (`runner_id=0`, zero steps).


## P9-78 — Section dependency graph and invalidation queries (2026-12-06)

- Added owning-section identity to lexical scopes and ensured every first-wins section declaration is represented in the canonical declaration-symbol index.
- Added direct Section dependency and reverse-dependent indexes. Cross-section explicit accesses and unqualified shared-member references contribute edges; same-section references are excluded.
- Edges are deduplicated while preserving deterministic first-seen traversal order, and retain the AST reference sites that justify them.
- Added defensive-copy APIs `DependenciesOf` and `DependentsOf`, plus cycle-safe breadth-first `AffectedSections` for transitive invalidation.
- Added tests for direct/reverse edges, multiple references per edge, bare shared references, defensive copies, declaration indexing, transitive ordering, independent sections, and cycles.
- Tests and static analysis are not verified: GitHub Actions has repeatedly failed before runner assignment (`runner_id=0`, no steps); no successful test claim is made.


## P9-79 — Dependency-first ordering and cycle components (2026-12-06)

- Added deterministic `Resolution.DependencyOrder`, returning dependency-first topological order for Sections not blocked by dependency cycles.
- Added deterministic Tarjan strongly connected component detection; cycle members and components are ordered by source position, and only actual cyclic components are returned.
- Sections blocked by a cycle are omitted from the returned evaluation order rather than being exposed in an invalid order.
- Added regression coverage for dependency-first ordering, independent sections, cycle-blocked dependents, and multiple independent cycles.
- Implementation and tests are committed; test/race/vet status remains unverified because Actions runner provisioning fails before job steps (`runner_id=0`, zero steps).


## P9-80 — Member-level dependency indexing and invalidation (2026-12-06)

- Added forward/reverse member dependency indexes, preserving first-seen edge order and all reference sites.
- Resolver records member-to-member edges from bound identifiers, covering local members, cross-section shared members, and explicit section member access.
- Added defensive-copy APIs MemberDependenciesOf and MemberDependentsOf, plus cycle-safe transitive AffectedMembers.
- Self-reference edges are retained for future member-level cycle diagnostics.
- Added tests for same/cross-section edges, reverse references, transitive invalidation, cycles, self-references, and defensive copies.
- CI test/race/vet status remains unverified because GitHub Actions jobs fail before runner assignment (runner_id=0, zero steps).


## P9-81 — Member dependency ordering and cycle detection (2026-12-06)

- Added deterministic MemberDependencyOrder using dependency-first topological sorting over named members in source order.
- Added member-level Tarjan strongly connected component detection, including self-cycles.
- Cyclic members and members blocked by cycles are omitted from the evaluation order; independent members remain schedulable.
- Added tests for cross-section and local dependencies, transitive ordering, multiple cycle forms, blocked members, and duplicate declaration ordering.
- CI validation remains unverified because Actions runner provisioning fails before job steps.


## P9-82 — Member dependency provenance and classification (2026-12-06)

- Member dependency edges now distinguish value references from type references.
- Each edge preserves its ordered AST reference nodes and per-reference dependency kind.
- Type traversal marks references within TypeFromExpression as type dependencies; regular expression traversal remains value-based.
- A single deduplicated graph edge can expose both value and type reference sets.
- Added regression coverage for value-only, type-only, and mixed dependency cases.
- CI validation remains unverified because Actions fails during runner provisioning, before test steps execute.

- Added `AffectedMembersByKind` for minimal transitive invalidation closures filtered by value/type dependency kinds; unmatching dependent branches are excluded at every traversal hop.


## P9-83 — Declaration change classification and incremental plans (2026-12-06)

- Member modifications now identify value-expression, literal-attribute, shared/export-flag, and quoted/generalized identifier-form changes independently.
- Existing MemberModified classification remains compatible; ModificationKinds provides finer-grained change reasons.
- Added PlanIncrementalAnalysis to combine graph diff, current affected members, dependency-first SCC schedule, and affected cyclic components.
- Removed declarations remain in the diff while the worklist only contains current declarations.
- Added tests for change classification, source-movement stability, SCC scheduling, empty inputs, and detached diff slices.
- CI test execution remains unverified pending successful Actions runner provisioning.


## P9-85 — Incremental change summaries (2026-12-06)

- Added a public per-member change summary API that merges declaration-level and dependency-edge changes.
- Preserved multiple change categories and bitwise modification details instead of flattening them into a single label.
- Added direct added/removed dependency identities to each summary, with stable ordering and deduplication.
- Added regression tests for merged reasons, edge-only diffs, duplicate edges, empty diffs, and detached result slices.
- GitHub Actions push workflow was observed queued for the implementation commit; final result is pending. No passing test claim is made until the run completes.


## P9-86 — Incremental invalidation path provenance (2026-12-06)

- Added `InvalidationPath` with root, affected identity, ordered path, and previous/current snapshot marker.
- Added `DependencyGraphDiff.InvalidationPaths` to trace reverse-dependency impact through both graph snapshots.
- Traversal is cycle-safe, deterministic, uses shortest paths, and skips ambiguous identities.
- Added tests for transitive paths, branch paths, removed edges, cycles, deterministic output, detached slices, nil graphs, and ambiguous declarations.
- Corrected the test fixture to model dependency direction explicitly. CI has not yet been confirmed; no test-pass claim is made.


## P9-87 — Explainable incremental analysis plans (2026-12-06)

- Extended `IncrementalAnalysisPlan` with `InvalidationPaths` populated from both graph snapshots.
- Consumers can now inspect affected members, SCC scheduling, and the dependency path that caused invalidation from one plan object.
- Added plan-level transitive provenance, empty-plan, and defensive-copy tests.
- No Go test pass is claimed; the repository's Actions runner provisioning problem remains unresolved.


## P9-88 / P9-90 — Incremental plan consistency validation (2026-12-06)

- Added `IncrementalPlanValidation` and `ValidateIncrementalAnalysisPlan`.
- Cross-checks worklist membership, SCC schedule coverage, and previous/current invalidation path edges.
- Reports missing paths, missing schedule identities, provenance outside the worklist, duplicate scheduled identities, unverifiable identities, and malformed paths.
- Added tests for valid plans, missing provenance/schedule, forged paths, unexpected provenance, duplicate schedule entries, and nil/empty plans.
- Test fixture now distinguishes a forged edge from a valid path omitted from the worklist.
- Go formatting, compilation, unit tests, race, and vet remain unverified; no passing CI result is available.


### P9-88 / P9-90 validation hardening (2026-12-06)

- Validator now compares the complete SCC schedule against the expected dependency-first schedule, catching reordered or malformed components.
- Members without any stable identity are reported separately from ambiguous duplicate identities.
- Added regression coverage for incorrect dependency order.
- The implementation and tests remain unverified by a Go runner; the latest commit has no confirmed CI result.


## P10-01 / P10-02 — Invalidation traversal performance (2026-12-06)

- Optimized invalidation provenance generation by sorting reverse adjacency once per graph snapshot and reusing it for each changed root.
- Removed repeated `DependentsOf` slice copies and repeated sorting from the BFS inner loop.
- Preserved deterministic identity ordering and the fallback for manually assembled dependency graphs without `reverseDependencies`.
- Added `BenchmarkInvalidationPaths` for 100/250-member chains under sparse/dense changed-root distributions.
- Added a regression test for manual graphs without reverse indexes.
- Benchmark and Go test execution remain pending; no measured speedup is claimed. Full provenance output is still proportional to the number and length of returned paths.


## P10-03 / P10-04 / P10-05 — Shared invalidation closure and compact provenance (2026-12-06)

- Added `DependencyGraphDiff.InvalidationMembers(previous, current)`, a summary API returning the sorted union of invalidated identities across both snapshots without allocating per-root path records.
- The summary uses multi-source BFS, visiting each member at most once per graph snapshot.
- Detailed invalidation provenance now stores predecessor indices in the BFS queue and reconstructs each path only when emitting it, reducing queue memory from retained full paths to one predecessor record per visited member.
- Centralized deterministic reverse-adjacency preparation and retained fallback behavior for manually assembled graphs.
- Added tests comparing summary closure with detailed path closure, deterministic ordering, cycle safety, and missing reverse-index fallback.
- Added summary-closure benchmarks at 100, 250, and 1,000 members under sparse and dense change distributions.
- Benchmark and Go test execution remain pending; no measured speedup is claimed.


### CI execution note (2026-12-06)

- GitHub Actions created a push run for the current work, but every job ended before starting a step (`runner_id=0`, `steps=0`). This is runner provisioning/assignment failure, not a Go test result. No compilation, unit test, race, vet, fuzz, or benchmark command ran.


## P10-06 — Cross-snapshot invalidation propagation

- The summary closure now expands changed roots through the previous snapshot first, then uses that closure as additional roots in the current snapshot. This preserves the two-stage semantics required when a declaration disappears from the current graph but its former consumers still lead to current downstream work.
- Added a regression test for a removed declaration whose former consumer is now the root of a current downstream chain.
- The result remains a sorted identity union; duplicate roots are compacted after sorting.

- CI runner provisioning remains unavailable; the regression test has been added but has not yet executed.


## P10-07 / P10-08 — Lightweight incremental plan and shared schedule construction

- Added `IncrementalAnalysisOptions` and `PlanIncrementalAnalysisWithOptions`. Callers can omit detailed invalidation paths while retaining the same affected-member worklist, dependency-first SCC schedule, cyclic-component metadata, and detached diff.
- Kept `PlanIncrementalAnalysis` backward compatible: it explicitly requests detailed invalidation paths, preserving its prior result shape.
- Extracted `affectedComponentsForMembers` so plan construction computes the affected-member closure once instead of independently recomputing it for the SCC schedule.
- Added equivalence tests for light/full scheduling and current-worklist coverage by the invalidation summary.
- Added `BenchmarkIncrementalPlanModes` comparing light and full plans at 100 and 250 members. Benchmark execution is pending; no performance claim is made.

- GitHub Actions runner allocation has repeatedly failed before job steps begin; code compilation and tests remain unverified.


### Latest CI retry (2026-12-06)

- The push workflow for the lightweight-plan changes was retried once. All five jobs again terminated before executing any step, with `runner_id=0` and zero steps. This remains an infrastructure/runner allocation failure; no Go test, build, race, fuzz, static-analysis, or benchmark result is available.


## P10-09 — Incremental/full-analysis consistency matrix

- Added a table-driven graph-transition suite covering declaration addition/removal, value modification, dependency rewiring, cycle introduction/removal, and unchanged snapshots.
- Each transition builds independent previous/current semantic graphs, constructs full and lightweight plans, validates the full plan against the complete current graph, and checks that the compact invalidation summary covers every current worklist member.
- The unchanged case asserts that no worklist, schedule, cycle metadata, or provenance is emitted.
- This is semantic regression coverage, not a claim that a runtime evaluator has an incremental execution engine. Execution remains pending a functioning CI runner.


## P10-10 — Detached dependency graph snapshots

- Added `DependencyGraph.CloneSnapshot`, which copies graph-owned maps, node records, dependency/edge slices, reverse adjacency, identity indexes, SCC components, and cached dependency order.
- AST declarations and edge-source AST nodes intentionally remain shared read-only references; this avoids duplicating the parsed syntax tree while isolating graph-owned mutable containers.
- Added isolation tests covering node records, dependency slices, reverse-index slices, identity-index slices, components, schedules, nil graphs, and manually assembled empty graphs.
- Added `BenchmarkDependencyGraphCloneSnapshot` for 100, 1,000, and 5,000 member chain graphs. Measurements have not yet run; this API makes snapshot copying explicit and does not claim it is cheaper than rebuilding.


### P10-10 CI status (2026-12-06)

- Push workflow run `47572803624` failed before job execution. All five jobs report `runner_id=0` and `steps=0`.
- This is consistent with the prior runner provisioning/assignment failures. No Go test, race detector, static analysis, fuzz campaign, or snapshot benchmark was executed; implementation correctness remains unverified by CI.


## P10-11 — Snapshot metadata fidelity and malformed-node safety

- `DependencyGraph.CloneSnapshot` now preserves `DependencyNode.Member` exactly instead of replacing it with the containing map key. This keeps manually assembled or partially recovered graph metadata faithful across snapshots.
- `CyclicComponents` now skips nil node records in one-member components; only an explicit self-dependency establishes a self-cycle.
- Added regression tests for mismatched node metadata, detached cloned dependency slices, nil node records, and genuine self-cycle preservation.
- Exact-HEAD Go execution remains unverified. The latest known Actions run failed before any job step (`runner_id=0`, `steps=0`); no test, race, vet, fuzz, or benchmark pass is claimed.


## P10-12 — SCC traversal over incomplete dependency graphs

- Hardened Tarjan SCC traversal against nil member keys, nil node records, nil dependency targets, and dangling edges outside the graph snapshot.
- SCC construction now traverses only valid in-snapshot nodes; malformed edges are ignored rather than creating implicit vertices or panicking.
- `CyclicComponents` now rejects empty and malformed component records, including components containing nil or absent members.
- Added regression tests for incomplete graph traversal, valid cycles with dangling edges, dependency-order construction, and malformed component data.
- Exact-HEAD execution remains unverified; the repository's recent Actions jobs have failed before step execution due to runner assignment/provisioning. No Go test pass is claimed.


## P10-13 — Reverse-index integrity during invalidation

- `AffectedByChanges` now filters nil, dangling, and stale reverse-index entries before enqueueing them, preventing invalid members from entering the closure or reaching source-order sorting.
- Added regression coverage for nil, absent, and duplicate reverse-index candidates while preserving deterministic valid-member results.
- Exact-HEAD execution remains unverified because GitHub Actions jobs continue failing before steps execute; no test pass is claimed.


## P10-14 / P10-15 — Reverse-index and identity-index query integrity

- `DependentsOf` now validates cached reverse-index candidates against the current graph, removes nil/stale/duplicate entries, and returns deterministic source order.
- `MembersWithIdentity` and `IdentityCount` now operate on valid unique graph members; `AffectedByIdentities` uses the validated lookup; `IdentityOf` rejects stale member mappings.
- Added regression tests for stale reverse indexes, stale identity members, duplicate entries, and identity-based invalidation.
- Go test execution remains unverified because recent GitHub Actions runs fail before job steps start. No passing test result is claimed.


## P10-16 — Cached dependency schedule membership validation

- `DependencyOrder` now checks cached schedule membership against the current graph and recomputes when members are missing, duplicated, nil, stale, or arranged in empty components.
- `computeDependencyOrder` validates cached SCC partition membership before using it; stale partitions are rebuilt from current valid graph nodes.
- Added regression tests for stale cached schedules after node removal and malformed schedule coverage.
- Validation is still unverified because GitHub Actions has not reached job steps; no passing test result is claimed.


## P10-17 / P10-18 — Snapshot fidelity and graph validation

- Expanded snapshot tests to verify nil versus non-nil empty slices/maps remain distinguishable and graph-owned collections remain detached.
- Added `DependencyGraph.Validate()` to check node records, dependency adjacency, occurrence edges, reverse indexes, identity indexes, SCC coverage, and dependency schedule coverage/order.
- Added regression cases for valid graphs, malformed graph structures, invalid schedules, and snapshot fidelity.
- Validation status: CI has not yet demonstrated successful execution; no passing result is claimed.


## P10-19 — SCC partition validation against current topology

- `DependencyGraph.Validate` now recomputes SCCs from current dependency edges and compares their partition with stored `Components`.
- Cached dependency schedules must preserve the exact SCC partition as well as complete membership and dependency-first ordering.
- Added tests for merged independent components, split cyclic components, and order-independent partition equivalence.
- CI has not provided executed test steps; no passing result is claimed.


## P10-20 / P10-21 — Invalidation oracle and bidirectional edge integrity

- Added a full-scan test oracle and compared it with indexed multi-root invalidation across all root pairs in a graph containing chains, fan-out, and cycles.
- Compared the manual-graph fallback against the same oracle.
- DependencyGraph.Validate now rejects omitted, wrong, and extra reverse-index entries and mismatches in both directions between compact dependencies and occurrence-level edge targets.
- Added regression coverage for missing occurrence edges.
- CI execution remains unverified; no passing test result is claimed.


## P10-22 / P10-23 — Incremental rebuild equivalence and diff integrity

- Added a sequential source-edit suite that compares lightweight incremental worklists with independently derived old/current forward-scan invalidation closures.
- Covered declaration addition/removal, value modification, dependency rewiring, cycle introduction, and cycle removal across independently parsed graph snapshots.
- Added IncrementalPlanValidation.DiffMismatch; validation now recomputes the semantic graph diff from the supplied snapshots and rejects a forged or stale diff embedded in a plan.
- Diff equivalence is based on stable declaration identities and semantic classifications, not AST pointer equality.
- Added tests for forged diffs and equivalent diffs produced by independent parses.
- CI execution remains unverified; no passing test result is claimed.


## P10-24 — Topology-aware cache refresh

- DependencyOrder now verifies cached SCC partition and dependency-before-consumer order against current forward adjacency, not only node membership.
- Stale topology refreshes both Components and the cached dependency schedule.
- CyclicComponents refreshes SCC data when callers have changed exported node adjacency without changing node membership.
- Added regressions for edge removal and cycle introduction after graph construction.
- CI execution remains unverified; no passing test result is claimed.


## P10-25 — Incremental planning benchmarks

- Added BenchmarkIncrementalPlanVsFullGraphRebuild for 100/500/1,000-member graphs and 1%/10%/50% edit densities.
- Measures fresh diff comparison plus lightweight plan construction, full provenance-path plan construction, and resolver plus complete dependency graph reconstruction.
- Source parsing is outside timed sections; both paths report allocations.
- This benchmark does not measure expression evaluation or end-to-end editor latency. No performance conclusion is claimed until repeated benchmark runs are available.
- CI/benchmark execution remains unverified because the hosted jobs have not provided a usable Go runner.


## P10-27 — Dependency snapshot lifecycle

- Documented graph-owned versus AST-owned data: graph containers, node records, adjacency slices, indexes, SCCs, and schedules are copied/owned; AST declaration and edge-source pointers remain shared.
- Clarified that `CloneSnapshot` isolates graph-owned containers but is not an AST deep clone or a topology-edit workspace.
- Clarified `Validate` is diagnostic, not an index repair operation. In-place topology edits require rebuilding from the current AST/resolution before indexed queries.
- Added tests for intentional AST pointer sharing and stale derived-index detection after topology edits.
- CI execution remains unverified; no passing test result is claimed.


## P10-28 — Derived-index refresh boundaries

- Added a regression test proving `DependencyOrder` can refresh topology-derived SCC/schedule caches without repairing the independent reverse-dependency index.
- `Validate` continues to reject the stale reverse index, preventing schedule refresh from being mistaken for full snapshot repair.
- Documented the distinction and retained full graph rebuild as the supported edit boundary.
- CI execution remains unverified; no passing test result is claimed.
