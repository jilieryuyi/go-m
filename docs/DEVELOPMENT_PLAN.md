## P10-791 — Join → Project → Filter predicate cancellation recovery

Added retry coverage for cancellation observed immediately after a nested projected predicate dependency completes. Next validate the same state transitions under transient byte-budget exhaustion, with attention to completed thunk memoization and per-context budget accounting.

## P10-790 — Join → Project → Filter dependency and lazy-field semantics

Added the reverse operator-order regression: Project must retain predicate dependencies, while Filter only demands the fields used by its predicate and unrelated projected fields remain lazy. Next combine this ordering with cancellation during predicate evaluation and byte-budget exhaustion to validate resumability and budget ownership.

## P10-789 — Multi-row Join → Filter → Project lazy-field demand

Extended the lazy-field demand invariant across multiple input rows: rejected rows must not force projected payloads, while accepted rows still project normally. Next cover Project-before-Filter dependencies, then cancellation/retry and budget-transfer behavior across both operator orders.

## P10-788 — Join → Filter → Project lazy-field demand

Added demand-driven projection coverage: a Filter-rejected Join row must not force a lazy field that Project would otherwise select. Next extend across multiple rows, Project-before-Filter ordering, cancellation/retry, and retained-byte budget transfer; keep Actions validation status explicit.

## P10-787 — RightOuter multi-match Join → Filter match-state semantics

Added RightOuter multi-match Join → Filter coverage, verifying a partially rejected match set does not cause matched build-side rows to reappear in the unmatched tail. Next cover Join → Filter → Project and Distinct composition; isolate Actions runner failures and validate exact HEAD.

## P10-786 — FullOuter multi-match Join → Filter tail semantics

Added a multi-match FullOuter → Filter regression: one matched output is rejected while another is retained, and a genuinely unmatched build row remains in the tail. Next extend to RightOuter multi-match and Join → Filter → Project/Distinct composition; diagnose Actions failures before claiming validation.

## P10-785 — Semi Join → Filter selected-side semantics

Added LeftSemi/RightSemi → Filter coverage with duplicate matching keys. This closes the first Join-kind Filter matrix across Inner, all outer kinds, both anti kinds, and both semi kinds. Next focus on multi-match outer-join filtering and unmatched-tail ordering, then exact-HEAD validation.

## P10-784 — RightOuter and anti Join → Filter semantics

Added lazy RightOuter and LeftAnti/RightAnti Join → Filter regressions. This completes the first operator-boundary pass across FullOuter, Inner, LeftOuter, RightOuter, LeftAnti, and RightAnti. Next cover semi joins and multi-match outer joins, then run focused/full validation on an exact HEAD.

## P10-774 — Distinct comparer cancellation and retry state

Added coverage for custom comparer success followed by cancellation and transient comparer failure. Audited retained-byte reservation transfer and Project+Distinct nested cleanup. Next verify structural `valueEqualityState` retry cursor semantics and fused projection cleanup under cancellation and budget-transfer failure.

## P10-773 — projection/filter fusion and transform cancellation recovery

Added source-side cancellation recovery coverage for project/filter fusion in both execution orders and for the generic transform wrapper. Next audit Distinct and Project+Distinct retry state, especially custom comparer callbacks, pending equality decisions, and retained-byte reservation transfer across EvaluationContexts.

## P10-772 — fused filter cancellation and retry invariants

Added regression coverage for fused SelectRows pending-row retention across source-side cancellation and transient predicate failure. Next extend the same checks to project/filter fusion and fused transform/distinct wrappers, with emphasis on retaining partially computed projection fields and callback results.

## P10-771 — validating iterator retry and terminal error invariants

Added shared validating-wrapper coverage for retained-row retry after cancellation, exactly-once cleanup, and joined/cached terminal errors. Next audit fused filter/project/transform/distinct wrappers for the same lifecycle invariants and add targeted regressions where behavior differs.

## P10-770 — Table.View evaluation and cleanup error composition

Completed regression coverage for joined evaluation/cleanup errors, cached terminal causes, exactly-once upstream cleanup, and cleanup panics. Next audit validating and other iterator wrappers for the same invariants, especially transient cancellation retryability and permanent-failure cleanup.

## P10-769 — Table.View iterator Close lifecycle and cleanup errors

Cover explicit and implicit Close, lazy handler suppression, idempotency, and cleanup-error propagation. Next test simultaneous evaluation and cleanup failures, ensuring the primary error is preserved and Close is invoked once; then retry local and exact-HEAD validation.

## P10-768 — Table.View cancellation precedence across callback forms

Cover closure-backed panics, M Error values, and permanent panic caching when no cancellation occurs. Regression-only. Next audit iterator Close and terminal-state transitions after initialization failures, then restore local and exact-HEAD validation.

## P10-767 — Preserve cancellation across Table.View handler panics

Make cancellation take precedence when a handler panics after canceling its consumer. Added GetRows retry coverage. Next cover closure-backed callback panics and M error values under canceled contexts, then restore exact-HEAD validation.

## P10-766 — Cancellation precedence over permanent Table.View callback errors

Make consumer cancellation win over an ordinary callback error so cancellation is not swallowed by permanent-error fallback. Cover GetRows retry and prevent second-side OnJoin dispatch after cancellation. Next review panic/M-error paths under canceled contexts and rerun focused/full validation when Actions runners recover.

## P10-765 — Table.View exact callback-budget boundary and context normalization

Ensure callback contexts are non-nil and OnJoin's key-list plus five-argument tuple reservations have a precise boundary test. Next audit all Table.View handler shapes for consistent accounting and double charging; run focused and full validation once Actions runner execution is available.

## P10-764 — Table.View callback argument budget admission

Charge Table.View callback argument tuples before callback entry, and reserve OnJoin key-list slots before allocating them. Next check the Actions re-run, expand cleanup/Close error lifecycle coverage, and validate all handler argument shapes against budget accounting.

## P10-763 — Table.View OnJoin permanent and transient error classification

Preserve the error policy: permanent handler failure means folding unavailable and should use local Join; transient byte/resource limits must propagate for consumer retry. Next diagnose the common Actions startup failure, then run focused Table.View tests and full validation when runners are available.

## P10-762 — Table.View OnJoin cancellation guards around fallback preparation

Keep fallback/schema preparation cancellation-aware: reject an already-canceled consumer before doing work and recheck before handler dispatch. Next diagnose the CI runner failure and add explicit permanent-error fallback versus transient resource-error propagation coverage.

## P10-761 — Table.View OnJoin cancellation and fresh-context retry

Cover transient cancellation during OnJoin for both left and right view placement. Ensure a callback result is not published after the consumer context is canceled, and a fresh-context retry can complete. Explicitly treat OnJoin as a synchronous callback: retry may invoke it again, so do not imply exactly-once side effects. Next inspect permanent-error fallback versus transient resource-error propagation, then evaluate repeated local fallback/schema work.

## P10-760 — Table.View OnJoin incompatible-schema fallback

Verify that a successful callback returning a table with the wrong output schema is rejected and the local join is executed. Follow with cancellation/retry coverage for the callback boundary on both left and right views.

## P10-759 — Table.View right-side OnJoin key and join-kind contract

Cover the right-side callback payload independently from the left-side test: side indicator, original input tables, receiving-view key list, and a non-inner join kind. Next add incompatible handler-result schema fallback and cancellation/retry coverage. Keep the local join as fallback and avoid claiming NestedJoin interception.

# Development Plan

## Project objective

Implement the Power Query M language independently in Go, from lexical analysis through a usable language runtime. The implementation uses only the Go standard library and does not embed another language runtime, parser generator, or Microsoft's execution engine.

## Work principles

- Follow the published M language specification; document any deliberate implementation boundary.
- Separate syntax, semantic analysis, evaluation, standard library, and host/data connectors.
- Design explicit M values and types rather than mapping everything directly to Go primitives.
- Treat lazy evaluation, error propagation, and table streaming as core runtime semantics.
- Every task has an identifier, scope, acceptance criteria, tests, status, and follow-up notes.
- Development proceeds in cohesive end-to-end feature chains; each batch includes implementation, regression coverage, and documentation where applicable.
- Every completed batch updates project progress/status and reports an overall completion estimate with uncertainty plus exact-HEAD validation status. Do not claim CI checks passed until the exact HEAD has completed them.
- Do not label a subsystem complete based only on compilation or a small smoke test.

## Milestones

| ID | Scope | Acceptance criteria | Status |
|---|---|---|---|
| P0-01 | Repository baseline and architecture | Module, architecture and development records committed | Complete |
| P0-02 | Specification inventory | Core syntax/runtime domains and reference links documented | Complete |
| P1-01 | Token model and lexer | Source positions, keywords, literals, operators, comments and malformed-token tests | In progress |
| P1-02 | Lexer conformance | Full lexical production coverage and grammar-derived fixtures | In progress |
| P2-01 | AST model | Explicit expression, type, declaration and section nodes with source spans and interface tests | In progress |
| P2-02 | Parser | Pratt expressions, core forms, source diagnostics, recovery and grammar fixtures | In progress |
| P2-03 | Parser recursion safety | Bound recursive expression/type nesting and test deterministic diagnostics on adversarial inputs | Implemented; exact-HEAD validation pending |
| P3-01 | Semantic foundation | Scope, identifier resolution, section environments | Initial implementation; conformance in progress |
| P4-01 | Value and type model | M primitive/compound values, error values and type values | Initial implementation; conformance in progress |
| P4-02 | Evaluation engine | Expression evaluation, lexical environments, functions, and Error/Try propagation | Initial evaluator through Error/Try; conformance in progress |
| P4-03 | Lazy evaluation | Thunks, memoization, recursion detection, lazy lists/records and error propagation | Lazy let/list/record foundation implemented; conformance in progress |
| P5-01 | Standard library foundation | Initial Number, Logical, Text, List, Record and Table modules | Initial implementation; conformance in progress |
| P5-02 | Table runtime | First-class finite table values, schema validation and initial transformations | Initial implementation; eager execution only |
| P5-03 | Section runtime | Lazy section members, shared exports and section access | Initial implementation; conformance in progress |
| P6-01 | Compatibility suite | Specification-derived and differential regression fixtures | Planned |
| P7-01 | Host integration | Connector interfaces separated from language runtime | Planned |
| P8-01 | Performance and release hardening | Benchmarks, fuzzing, docs, API stability and release checklist | Planned |

## Current task: P1-01 / P1-02

Complete and validate the M lexical grammar before starting parser implementation. The scanner is an advanced initial slice; the remaining task is conformance, not a claim of full language support.

### Scope

- Token kinds for core keywords, identifiers, numeric/text literals, punctuation and operators.
- Unicode-aware identifier scanning, including dotted regular identifiers and reserved-word segment boundaries; preserve separator dots for parser-context generalized identifiers.
- Quoted identifiers, text escapes, doubled-quote escaping and verbatim literals.
- Intrinsic keywords, line comments, non-nesting delimited comments and specification-defined whitespace.
- Byte offsets plus 1-based line/column positions.
- Deterministic illegal tokens for malformed input.
- Unicode 3.0.0-pinned identifier, Zs whitespace and direct-text Graphic category tables, with documented provenance and a reproducible generator.

### Acceptance criteria

- Unit tests cover the complete reserved-keyword and intrinsic-keyword inventories, operator/punctuator inventory, and literal escaping.
- Position tests cover Unicode and every specified newline; byte offsets are explicitly distinguished from rune-based line/column positions across multibyte identifiers, CRLF and NEL.
- Positive number-literal fixtures cover decimal, hexadecimal, leading-dot, fractional and exponent forms. Incomplete decimal points, exponents and hexadecimal prefixes are tested as token boundaries: the scanner emits the longest valid numeric prefix and leaves remaining characters to normal lexical analysis.
- Malformed literal/exponent tests, unterminated comments and invalid UTF-8 return deterministic illegal tokens.
- Dot separators and dotted regular identifiers are covered separately because generalized identifiers are parser-context grammar. Fixtures cover digit-prefixed and dotted segments, reserved-word segments, and source gaps; the parser must use token byte spans plus the original source to distinguish U+0020 blanks from tabs, non-ASCII Zs spaces, CRLF/Unicode line separators, and line or block comments.
- Unicode identifier start/continuation category boundaries (including explicitly rejected categories), malformed text escapes, exact case-sensitive `cr`/`lf`/`tab` control escapes, rejection of whitespace within escape lists, composed escape sequences (including escaped non-graphic scalar values), line-comment termination across every specified newline class, non-nesting comment behavior and EOF normalization have regression tests.
- Identifier start/continuation classification uses generated, provenance-documented Unicode 3.0.0 category tables rather than Go's toolchain-dependent Unicode tables. Tests cover accepted 3.0 categories and representative characters assigned after 3.0.
- Whitespace (Zs) and direct-text Graphic (L/M/N/P/S/Zs) predicates use the same pinned Unicode 3.0.0 source data. Tests cover accepted categories and post-3.0 rejection cases.
- A fuzz target asserts progress and termination over arbitrary source bytes; CI runs a 60-second fuzz campaign; a longer acceptance campaign and review of discovered corpus cases are still required before P1 acceptance.
- Source document normalization handles a trailing Control-Z and the final carriage return. The final-newline matrix covers CR, LF, CRLF, LS and PS suppression; NEL remains a lexical newline but does not suppress the appended CR.
- The standard-library-only generator reproduces the committed Unicode tables from the pinned source data; CI verifies the generated output.
- gofmt, go test ./..., the bounded CI fuzz campaign, and go vet ./... pass on the exact P1 acceptance commit.
- Known grammar gaps remain explicitly documented.

## Next tasks

1. **Completed — P1-02A Unicode table reproducibility:** CI regenerates lexer/unicode_3_0.go from the pinned Unicode 3.0.0 input and verifies byte-for-byte equality. Run #178 passed after the generator was corrected to accept UnicodeData surrogate records while excluding category Cs from M lexical sets.
2. **Active — P1-02B Lexical production audit:** complete the review of [LEXER_CONFORMANCE.md](LEXER_CONFORMANCE.md), which maps specification areas to implementation and regression fixtures. Finish verifying every production and alternative, then add missing positive/negative fixtures, especially around generalized identifiers and reserved-word boundaries.
3. **Active — P1-02C Fuzz and acceptance:** the seed corpus now includes grammar-shaped documents, newline classes, malformed encodings, keywords, literals and operators; fuzzing asserts progress, monotonic offsets, bounded token spans and positive positions. CI run #188 passed the 60-second campaign and the complete formatting, unit-test, Unicode regeneration, and static-analysis workflow. Run #46330257827 passed formatting, all tests, Unicode regeneration, the 60-second fuzz campaign, and static analysis on commit 0868550. Run #46333182185 then passed the same full workflow on commit 3886753, including exact control-escape spelling fixtures. The adjacent-operator/dot longest-match fixture is the next unvalidated addition. Run a longer campaign and retain any useful regression seeds before P1 acceptance.
4. Accept P1 only when all criteria above are met; then add parser AST node definitions, parser diagnostics and verified M expression fixtures.


## Current task: P2-01 — AST foundation

### Implemented initial slice

- Added the `ast` package with common node/source-span contracts.
- Added expression nodes for identifiers, literals, parentheses, let, if, unary/binary operators, type assertions, metadata, each, functions, invocation, field/item access, lists, records, errors and try.
- Added initial type nodes for primitive, nullable, list, record, function and table types.
- Added top-level program, section and section-member declarations.
- Preserved token byte offsets and line/column positions through a shared span type.
- Added interface and source-span tests.

### Remaining acceptance criteria

- Review every node against the consolidated M grammar and add missing productions before claiming AST completeness.
- Define explicit nodes for generalized identifiers and optional field/item access where grammar context requires them.
- Add structural invariants and constructors/builders only where they improve parser correctness; avoid embedding evaluation behavior in AST nodes.
- Add parser-facing fixtures that assert exact node shape and source ranges.
- Keep syntax nodes independent of runtime values, environments and host integrations.

P2-01 is a foundational implementation, not a complete AST model. Parser work may proceed incrementally against supported productions while the grammar inventory is expanded.


## Current task: P2-02 — Initial expression parser

### Implemented initial slice

- Added a parser package that consumes the existing lexer token stream and returns a typed Program plus source-ranged diagnostics.
- Added a Pratt expression parser with explicit precedence levels for logical, equality, relational/type, concatenation, additive and multiplicative operators.
- Added prefix parsing for literals, identifiers, parenthesized expressions, let, if, each, try, error, unary operators, lists and records.
- Added postfix parsing for function invocation, item access, field access and optional field selection.
- Added function expressions with optional parameters, parameter type annotations, return type annotations and named invocation arguments.
- Added type-assertion nodes for `as` and `is`.
- Added structural tests for precedence, let/if, list/record, postfix access, function signatures, named arguments, optional selectors and source spans.

### Known limitations — do not treat as grammar-complete

- Section documents, generalized identifiers spanning multiple lexical tokens, complete type grammar, optional record-field type declarations, and full error-recovery synchronization are not implemented yet.
- The initial parser currently accepts one expression document; it does not yet parse section declarations.
- The grammar audit must confirm exact M operator precedence/associativity and remove any non-specification operators before parser acceptance.
- Parser diagnostics are deterministic initial diagnostics, not yet a stable public diagnostic API.


## Current task: P2-03 — Composite type expressions

### Implemented initial slice

- Added first-class type-value expressions to the AST.
- Added nullable type, list type, record type (optional fields and open marker), function type (named and optional parameters), and table type with a closed row record.
- Added expression-backed type nodes for parenthesized expressions used inside type context.
- Replaced the placeholder single-name type parser with a recursive type parser supporting type-prefixed custom types and primitive/nullable annotations.
- Added parser fixtures for primitive, nullable, list, record, table, function, custom as annotations, omitted record field type, nested nullable type expression and nullable function return annotations.
- Added PARSER_CONFORMANCE.md to track syntax coverage and known gaps.

### Remaining acceptance criteria

- Audit primitive-type contextual keyword handling against the lexer and specification.
- Complete generalized identifier parsing for record fields, function parameters and section members.
- Add complete type grammar negative fixtures and verify malformed nested types recover without non-termination.
- Add section-document parsing and grammar-defined synchronization.
- Confirm full CI on the latest commit; the previous long Lexer Fuzz campaign must also be checked independently.


## Current task: P2-04 — Contextual generalized identifiers

### Implemented initial slice

- Added generalized identifier parsing for record literal fields, record type fields and field selectors.
- Joins lexical segments only across source gaps containing U+0020 blanks; tabs, line breaks and comments are not treated as blanks.
- Accepts keyword tokens in generalized identifier positions, preserves digit-prefixed forms and keeps quoted identifiers distinct.
- Corrected optional field/item selection to use the M postfix `?` marker after the closing selector delimiter.
- Removed the non-M dotted field-access interpretation; dotted regular identifiers remain lexer-produced identifiers.
- Added fixtures for multiword, keyword and digit-prefixed field names, invalid gaps, and optional field/item selectors.

### Remaining acceptance criteria

- Audit all generalized-identifier-part edge cases against the consolidated grammar.
- Add implicit-target field selectors and projection forms.
- Complete item-range syntax and optional item selectors in all primary-expression positions.
- Add section documents and error recovery.


## Current task: P2-05 — Remaining core expression productions

### Implemented initial slice

- Added list range items using the M `start..end` production.
- Added the optional `otherwise` branch to try expressions.
- Added section member access using `section!member`.
- Added an AST node for the ellipsis not-implemented expression.
- Added interface and parser regression tests for each production.

### Remaining acceptance criteria

- Implement implicit-target field selection and projection expressions.
- Complete optional item/field selector forms and nested selector tests.
- Parse section documents (`section`, `shared`, member declarations).
- Audit the full consolidated expression grammar and add recovery fixtures.


## Current task: P2-06 — Field selection and projection forms

### Implemented initial slice

- Added AST representation for projection with explicit or implicit target, ordered field names and optional projection marker.
- Added implicit-target field selection (`[Field]`, `[Field]?`) without synthesizing a fake source identifier.
- Added explicit and implicit record/table projection forms (`x[[A],[B]]`, `[[A],[B]]`) including optional projection.
- Added disambiguation between record literals (`[A = value]`) and implicit field selection (`[A]`).
- Added regression tests for generalized field names, explicit/implicit projections, optional forms and record-literal disambiguation.

### Remaining acceptance criteria

- Generalized identifiers in function parameter and named argument positions.
- Complete section-document parser and section member declaration grammar.
- Production-by-production expression grammar audit, negative fixtures and robust recovery.


## Current task: P2-07 — Section document parser

### Implemented initial slice

- `ParseProgram` now dispatches between expression documents and section documents.
- Added parsing for multiple `section Name;` declarations in one document.
- Added section members with optional `shared`, identifier names, expression values and required semicolon terminators.
- Added optional literal attributes on sections and members; attribute values are validated as literals or nested list/record literals.
- Added recovery at the next section declaration after malformed member termination.
- Added AST fields to retain section/member attributes and tests for multiple sections, section access, attributes and recovery.

### Remaining acceptance criteria

- Complete literal-attribute grammar coverage, including nested and malformed attribute records.
- Improve synchronization for malformed section headers and member declarations.
- Add semantic validation for duplicate section and member names in the semantic-analysis phase.
- Add grammar fixtures for empty sections, quoted names and all section boundary cases.

## Current task: P2-08 — M operator precedence and associativity audit

### Implemented initial slice

- Moved metadata parsing into the Pratt operator loop at the metadata precedence tier.
- Corrected `not`, unary plus and unary minus to bind above metadata and binary operators.
- Aligned the operator tiers with the M specification: multiplicative, additive (including `&`), relational, equality, `as`, `is`, `and`, `or` and `??`.
- Applied grammar-directed associativity for the audited recursive productions.
- Parsed `@identifier` as an inclusive identifier reference rather than a general unary expression.
- Added regression tests for cross-tier binding, metadata, type operators, additive combination and coalesce.

### Remaining acceptance criteria

- Restrict `as` and `is` operands to primitive or nullable primitive types.
- Expand positive/negative precedence fixtures across every operator and associativity production.
- Audit control-expression boundaries and all primary-expression productions against the consolidated grammar.

### Follow-up: type-operator and associativity conformance

- Restrict `as` and `is` right operands to the M primitive-or-nullable-primitive production.
- Initial arithmetic associativity was implemented as left-associative based on the M Operators page; the subsequent consolidated-grammar audit below supersedes that decision and changes additive/multiplicative chains to right-recursive ASTs.
- Add positive and negative fixtures for primitive, nullable primitive, custom record/list/table/function and unknown type operands.


### P2-08 follow-up — consolidated grammar associativity audit

- Re-audited recursion direction against Microsoft's published Consolidated Grammar rather than inferring associativity from the operator-precedence summary.
- Updated the Pratt parser to use right recursion for additive (`+`, `-`, `&`) and multiplicative (`*`, `/`) operators, equality, relational, logical-or and coalesce; logical-and remains left-recursive. The `as` and `is` productions are also left-recursive and are parsed by their dedicated type-operator path.
- Added AST-shape regression tests for equality, relational, logical-and/or, structure combination, additive/multiplicative, and repeated `as`/`is` expressions.
- Microsoft Learn's M Operators page publishes different recursive forms for arithmetic and logical-and than its Consolidated Grammar page. The implementation currently follows the explicit consolidated syntactic productions; the conflict remains documented for later verification against the specification revision and reference implementation.
- `??` is included in the operator precedence summary but is absent from the consolidated grammar page's expression productions; its right-associative handling remains provisional.


### P2-09 — try/catch grammar

- Added the `catch` keyword to the token model and lexer keyword table.
- Extended `ast.TryExpr` with a catch handler represented by `*FunctionExpr`.
- Parser accepts both parameterized and zero-parameter catch functions: `try protected catch (e) => body` and `try protected catch () => body`.
- Added lexer and parser regression tests for the keyword and both catch forms.
- Runtime semantics are intentionally not included in this parser milestone; error capture records, lazy error propagation, and handler invocation belong to the evaluator.
- Remaining work: malformed catch recovery, complete error-handling grammar audit, and full regression/CI validation.


### P3-01 — semantic analysis foundation

- Added a standalone `semantic` package that consumes the parser AST without coupling semantic checks into parsing.
- Initial checks report duplicate section declarations and duplicate member declarations within a section.
- Name comparison is exact and case-sensitive; duplicate diagnostics point to the later declaration's identifier span.
- The initial pass deliberately does not resolve arbitrary identifiers, infer types, or evaluate expressions. Cross-section/member reference resolution is the next semantic milestone.


### P3-02 — explicit section-reference resolution

- Build a complete section index before validating references, allowing forward references between sections.
- Resolve explicit `Section!Member` expressions and diagnose unknown section names or missing members.
- Traverse nested expression forms, including let/if, functions, invocation arguments, records, lists, item access, metadata, error and try/catch expressions.
- Keep ordinary identifier binding separate: local names, parameters, let bindings, intrinsic names and environment-provided names require lexical-scope analysis and are not reported as unresolved by this pass.


### P3-03 — Shared-member ambiguity analysis

- Index shared section members across the complete section document.
- Diagnose an ambiguous unqualified reference only when the name has multiple shared definitions and the containing section does not define a local member with that name.
- Preserve M shadowing behavior for local section members, let bindings and function parameters.
- Do not reject duplicate shared definitions at declaration time: the M specification permits them and raises an error when an ambiguous shared name is accessed.
- Keep explicit Section!Member resolution independent; explicit section access may address non-shared members.
- Remaining: resolve unique shared references and ordinary section-local identifiers into binding records; add intrinsic/predefined identifier classification and full lexical-scope diagnostics.


## P3-04 — Lexical scopes and identifier bindings (2026-11-30)

- Status: Initial resolver API and focused binding tests committed; complete specification coverage remains open.
- Added public `Scope`, `Symbol`, `SymbolKind`, `ScopeKind`, and `Resolution` models.
- Added `Resolve(program, builtins...)`, returning a scope graph and bindings keyed by exact AST identifier nodes.
- Section-local members shadow shared members; a unique shared member resolves across sections; ambiguous shared names diagnose at the use site.
- let declarations are installed before their values are traversed, matching mutually visible/recursive let binding semantics.
- Function parameters and the implicit each identifier receive dedicated lexical scopes.
- The builtin registry is caller-supplied. No incomplete standard-library inventory is presented as authoritative.
- Explicit Section!Member access binds to the target declaration, including non-shared members.
- Follow-up: bind ordinary expression names in type expressions and section attributes where applicable; validate section-member self references and recursive dependency graph behavior; define duplicate-declaration recovery policy; add a complete intrinsic registry only from a versioned specification inventory.


## P3-05 — Section-member dependency graph (2026-11-30)

- Status: Initial graph construction and strongly connected component analysis implemented.
- Added `BuildDependencyGraph(program, resolution)` with member nodes and resolved member-reference edges.
- Edges include unqualified bound member identifiers, explicit Section!Member references, and references nested in let initializers, functions, conditional expressions, collections, records, try/catch and expression-backed types.
- Added Tarjan strongly connected component analysis and `CyclicComponents()` for multi-member cycles and self-reference.
- Cycles are reported as graph structure, not static errors. M's lazy evaluation means a syntactic dependency cycle alone does not establish that evaluation will enter the cycle.
- Follow-up: preserve edge-site provenance, expose deterministic graph iteration as an API, test shared-name and cross-section cases, and connect the graph to a lazy evaluator's demand/cycle detection.


## P3-06 — Semantic diagnostics and dependency provenance (2026-11-30)

- Status: Initial diagnostic metadata and dependency-edge provenance committed.
- Added stable diagnostic codes (MSEM001–MSEM005) and severity values while preserving existing human-readable messages and source spans.
- Resolver and analyzer diagnostics share the same classification function.
- Dependency nodes now retain occurrence-level edges, including the exact source AST node, target member declaration, and whether the reference used explicit Section!Member syntax.
- The deduplicated Dependencies slice remains available for graph algorithms; Edges preserves repeated references for diagnostics, explainability and future tooling.
- Follow-up: consolidate Analyze and Resolve around a single declaration index, attach structured related locations, define warning policy, and add stable public graph iteration.


## P3-07 — Unified semantic declaration model (2026-11-30)

- Status: Initial shared declaration model committed.
- Added SemanticModel and BuildSemanticModel with program-wide Section, per-Section Member and Shared Member indexes.
- Analyze now delegates through the model; Resolve exposes the same model and reuses its declaration indexes for lexical scope construction and explicit section binding.
- Forward declarations are indexed before reference resolution; duplicate declarations remain in the AST and are reported by diagnostics while indexes retain the first declaration.
- Fixed diagnostic classification recursion discovered during the continuation review.
- Follow-up: move all duplicate/explicit-reference checks onto model indexes directly, add structured related locations, and make dependency graph construction consume SemanticModel as its primary input.


## P3-08 — Node-level binding provenance and model-based dependencies

- Added `Binding` and `BindingKind`; `Resolution.NodeBindings` now records the selected symbol and lexical scope for identifier references, explicit section access expressions, let declarations, function parameter declarations and each scopes.
- Preserved `Resolution.Bindings` as the identifier-to-symbol compatibility view.
- Added `BuildDependencyGraphFromModel`; the existing `BuildDependencyGraph(program, resolution)` remains as a compatibility wrapper and reuses the resolution's semantic model when available.
- Added regression tests for declaration/reference binding provenance and model-based dependency construction.
- Remaining: structured related diagnostic locations, stable ordered model traversal/export, duplicate declaration binding policy, and a versioned caller-supplied builtin registry.
- Status: implementation committed; current-HEAD CI validation pending.

## P3-09 — Structured diagnostics and unified reporting

- Added related source locations to diagnostics for duplicate declarations, unknown section members and ambiguous shared references.
- Added structured section/member context fields while preserving diagnostic codes, messages and primary spans.
- Added `Resolution.AllDiagnostics()` to combine model and resolver findings in stable first-seen order and suppress duplicate reports emitted by both passes.
- Added regression tests for related declaration locations, contextual fields and merged diagnostic deduplication.
- Remaining: deterministic SemanticModel traversal, duplicate declaration recovery policy across every scope, and a versioned builtin registry.
- Status: implementation committed; latest CI validation pending.


## P3-10 — Deterministic semantic model and versioned builtin registry

- Preserve source declaration order alongside map-based lookup indexes for sections, section members and shared symbols.
- Expose defensive-copy traversal methods so consumers can iterate declarations without depending on Go map order; duplicate declarations remain visible in ordered member traversal while lookup indexes retain the first declaration.
- Add an immutable, host-supplied `BuiltinRegistry` with explicit version, case-sensitive names, descriptor metadata, validation and deterministic registration order.
- Add `ResolveWithRegistry`; retain `Resolve(program, builtins...)` as a compatibility API.
- Builtins do not mask names with any shared declaration, including ambiguous shared names. No built-in standard-library inventory is asserted by this package.
- Follow-up: define a normative, versioned intrinsic inventory from authoritative M documentation; expand scope/type conformance and static type analysis.


## P3-11 — Normalized type model and compatibility rules

- Introduce a runtime-independent normalized semantic `Type` model for primitive, any, null, nullable, list, record, function and table types.
- Convert represented AST type expressions into normalized types; expression-backed type expressions remain unknown until expression evaluation/type inference exists.
- Define directional assignability, including nullable/null handling, structural record fields and function parameter/return variance.
- Keep unknown types permissive at this foundation stage to avoid cascading diagnostics before inference is available.
- Follow-up: validate exact M type compatibility rules against normative specification examples; add expression inference, typed symbol declarations, and source-ranged type diagnostics before claiming static type checking.


### P3-12 — Expression type inference (initial)

- Add a conservative expression inference pass over the normalized semantic type model.
- Cover literals, list/record constructors, let references, if expressions, function signatures and calls, common operators, type assertions/tests, and selected record/list access forms.
- Preserve unknown for unresolved identifiers, unsupported forms, cycles and incomplete builtin signatures; do not infer by executing expressions.
- Emit source-spanned MSEM006 diagnostics for proven type mismatches. Expand conformance fixtures before treating any inference rule as normative.


## P4-07 — Scalar expression evaluation and conditionals

### Scope
Implement a first useful scalar evaluation slice without weakening explicit unsupported-node errors.

### Acceptance criteria
- Evaluate conditional expressions without evaluating the unselected branch.
- Evaluate unary plus/minus/not with strict runtime kind checks.
- Evaluate exact-rational arithmetic; division by zero has a stable sentinel error.
- Evaluate numeric and text relational comparisons, text concatenation, equality/inequality, logical operators, and null coalescing.
- Preserve short-circuit semantics for `and`, `or`, and `??`.
- Preserve the active lazy dependency context through closure invocation.
- Cover valid results, type errors, division by zero, skipped branches, and cycles crossing function-call boundaries.
- Unsupported AST forms must continue returning explicit errors.

### Current status
Implementation committed to `main`; CI validation is pending. This is a deliberately partial evaluator, not a claim of full M operator semantics.


## P4-08 — Lazy list values and item access

### Scope
Implement the first collection runtime slice while preserving M's deferred element evaluation.

### Acceptance criteria
- List literals construct a list without evaluating element expressions.
- Selecting an element forces only that element and preserves the caller's evaluation context.
- List length is available without forcing elements.
- List materialization forces elements in order and returns evaluation failures.
- Numeric ranges are represented compactly and expose inclusive indexed access.
- Item selectors support zero-based integral indexes and the optional out-of-range form.
- Invalid index and range inputs return stable errors; no silent coercion is performed.

### Current status
Initial implementation committed to main; CI validation is pending. Ranges currently require ascending signed 64-bit integer bounds. List slicing, concatenation, each semantics and the standard library remain future work.


## P4-09 — Lazy record values, field access and projection

### Scope
Implement record literals and field selection without eagerly evaluating unrelated fields. Preserve source declaration order and thunk identity through projections.

### Acceptance criteria
- Record literals reject duplicate field names before forcing any field expression.
- Field access forces only the selected field and shares the active evaluation context.
- Optional access on null or a missing field returns null; required missing-field access returns an explicit error.
- Record materialization preserves declaration order and propagates field evaluation errors.
- Record projection retains the selected source field thunks and does not force omitted fields.
- Optional projection handles absent requested fields as null.
- Equality must use context-aware record materialization rather than treating lazy records as empty eager records.

### Current status
Initial implementation committed to main. Implicit each-based access, record update/merge operators, complete record equality semantics and normative conformance remain future work. Current-HEAD CI validation is pending.


## P4-10 — Each closures and implicit selectors

### Scope
Implement M's each shorthand as a lexical function and resolve implicit field selectors and projections against its row parameter.

### Acceptance criteria
- Each expressions evaluate to callable one-argument closures using the implicit identifier _.
- Explicit _ references resolve to the current row argument.
- Implicit field selection supports required and optional forms.
- Implicit record projection supports multiple requested fields and optional missing fields.
- Nested each closures shadow the outer _ binding through lexical scope rather than global mutable evaluator state.
- Lazy record fields remain lazy when selected through each.
- Tests cover scalar row arguments, records, optional selectors, projection and nested each.

### Current status
Initial implementation committed to main. The each body is evaluated through the normal closure path; full specification conformance and list/table higher-order integration remain future work. Current-HEAD CI validation is pending.


## Current task: P4-11 — Error and Try runtime

### Initial implementation

- Connect the existing AST `ErrorExpr` and `TryExpr` nodes to the evaluator.
- Represent explicit M errors with a typed Go error carrier that retains the structured M error record.
- Implement the three try forms: result-record form, `otherwise` fallback, and `catch` function.
- Adapt ordinary runtime/host errors to an M error record only when crossing the try boundary; do not stringify explicit M error records or silently swallow errors elsewhere.
- Preserve the existing evaluation context when evaluating the protected expression and invoking a catch closure.

### Acceptance criteria still open

- Verify Reason, Message, Detail, HasError, Value and Error field behavior against the published M specification.
- Test nested try/catch, errors raised while forcing lazy list/record fields, errors inside function bodies, and errors in fallback/catch expressions.
- Define which host failures are catchable and ensure cancellation or fatal host conditions are not accidentally converted into ordinary M errors when context support is introduced.
- Add specification-derived fixtures and document any intentionally unsupported behavior.



## P4-11 follow-up — Native error propagation

- Keep the existing `Callable.Call([]Value) Value` interface source-compatible.
- When a native callable returns a first-class `KindError`, promote it to the evaluator's typed `MError` channel instead of allowing it to escape as an ordinary value.
- Preserve the error reason as a value and expose the optional message as a structured field.
- Verify that `try` captures the native error and that the same error propagates when no try boundary exists.
- Remaining: define an explicit native-call result API that can return both a normal value and a Go host error without encoding either as a sentinel Value; consider a versioned interface rather than breaking existing Callable implementations.



## Current task: P4-12 — Native Runtime API

### Initial implementation

- Introduce a typed native function descriptor without breaking the legacy `Callable` interface.
- Support both context-free `func([]Value) (Value, error)` and context-aware native implementations.
- Describe native parameter names, optionality, and optional runtime validators.
- Bind positional and named arguments against native signatures; reject unknown, duplicate, missing, and excess arguments.
- Add a concurrency-safe registry with registration, lookup, duplicate detection, and deterministic installation into an Environment.
- Preserve Go errors through the evaluator so M `try` can catch host failures without requiring native implementations to manufacture `KindError` sentinel values.

### Remaining acceptance criteria

- Add a declarative bridge from semantic M types to native parameter and return validation.
- Specify whether optional parameters receive null, a declared default, or a missing-argument sentinel; current implementation uses null.
- Define host cancellation, timeout, panic containment, and resource-lifecycle rules.
- Add conformance tests for registration conflicts and environment installation behavior.
- Define a stable host adapter boundary for external Python/Node engines. Those engines must remain optional adapters, not dependencies of the core M runtime.



## Current task: P4-13 — Runtime Host API

### Initial implementation

- Carry Go `context.Context` alongside the M lazy-evaluation context without replacing the thunk-cycle tracking state.
- Define a host invocation request and an executor interface independent of Python, Node.js, RPC, or process implementations.
- Register named executors and expose them as NativeFunction adapters.
- Enforce executor capability declarations at adapter construction time.
- Preserve host error causes, reject already-cancelled calls, and contain adapter panics.
- Make registry shutdown idempotent, reject new work after shutdown, wait for in-flight invocations, and close executors that implement `io.Closer`.

### Remaining acceptance criteria

- Add race-focused tests for concurrent invocation, registration, and shutdown.
- Define ownership and copying rules for compound M values crossing process boundaries; current HostCall passes immutable-by-convention runtime Values.
- Specify serialization, streaming, resource quotas, and host-side timeout policy.
- Implement optional Python/Node adapters outside the core runtime package.
- Add end-to-end tests using a separately managed host process; no external runtime is a core dependency.



## Current task: P4-14 — Versioned Host Value Codec

### Initial implementation

- Define a versioned, language-neutral HostValue envelope independent of any one host language or transport.
- Preserve exact M numbers using rational-string encoding; never serialize runtime numbers through float64.
- Support null, logical, number, text, list, record, semantic type and structured error values.
- Make lazy collection materialization an explicit boundary operation using the caller's evaluation context; preserve order and propagate evaluation errors.
- Reject function values rather than pretending Go closures can be serialized. A future host function-handle protocol must be explicit and separately versioned.
- Bound recursive depth and node count, validate envelope versions and tagged kinds, and honor cancellation during materialization.
- Keep JSON as a standard-library transport encoding, not as the semantic value model.

### Remaining acceptance criteria

- Run formatting, all unit tests, vet and race tests on the exact main commit.
- Validate malformed nested type descriptors and all recursive limit boundaries.
- Add compatibility fixtures that pin the v1 wire shape and exact numeric round trips.
- Define host function handles, large-value transfer and streaming as separate protocol milestones; do not force eager materialization of unbounded streams into this codec.
- Document ownership, mutation and cancellation behavior for values passed through HostExecutor.


## Current task: P4-15 — Host Protocol and Function Handles

### Initial implementation

- Define a transport-neutral, versioned request/response envelope with request correlation IDs and explicit invoke/release methods.
- Represent remote references to runtime functions using opaque random handles. Never serialize Go closures or executable objects.
- Provide a concurrency-safe local handle registry with explicit release and registry-wide revocation.
- Define stable wire error codes for cancellation, deadline expiry, unknown/revoked handles, closed host registries, M errors and generic host failures.
- Reuse HostValue for protocol arguments/results so exact numeric and recursive value semantics remain consistent.

### Remaining acceptance criteria

- Specify dispatch, request timeout, cancellation propagation and response correlation behavior.
- Bind capabilities to handles and validate them at dispatch time, not merely when a function is first registered.
- Define handle ownership, lease/expiry and cleanup behavior for disconnected hosts.
- Add transport-neutral dispatcher tests, then optional stdio/RPC adapters and cross-process tests.
- Add authentication/peer identity requirements before treating a network transport as safe.
- Keep streaming and large-value transfer separate from the bounded eager HostValue envelope.


## P4-16 — Host Dispatcher

1. Implement a transport-neutral dispatcher over HostProtocolRequest/Response, HostFunctionRegistry and ValueCodec.
2. Invoke NativeFunction and Closure through their context-aware runtime entry points; preserve exact value semantics and cancellation.
3. Bind capabilities to opaque handles and enforce the grant on every invocation.
4. Cover invocation, malformed payloads, capability denial, cancellation, release and error mapping.
5. Keep transport adapters and cross-process security as later, independently testable milestones.


## P4-17 — Host Protocol input and response hardening

### Scope
Bound request metadata and reject malformed protocol responses before they are accepted by a transport adapter.

### Acceptance criteria
- Reject requests with more than 1,024 positional arguments or 256 capability declarations before decoding or invoking a function.
- Validate successful response envelopes contain a complete, supported HostValue.
- Validate error response envelopes contain both a stable code and a non-empty diagnostic message.
- Add positive boundary tests and negative over-limit/malformed-envelope tests.
- Preserve the transport-neutral design and standard-library-only dependency policy.

### Remaining work
- Add an aggregate decode budget across all request arguments rather than resetting codec node limits for each argument.
- Validate nested semantic type descriptors and pin canonical protocol-v1 JSON fixtures.
- Run gofmt, go test ./..., go test -race ./..., and go vet ./... on the exact main HEAD. GitHub content API commits do not execute these checks.

- Implemented `ValueCodec.DecodeMany` with one aggregate node budget across all arguments; the dispatcher uses the batch decoder. Tests cover exact-limit success and aggregate-limit rejection.


## Current task: P4-18 — Host value and semantic type codec hardening

### Scope

- Validate recursive HostType descriptors against the semantic type shape, not merely the numeric TypeKind range.
- Reject malformed required children, incompatible descriptor members, duplicate/empty record fields, duplicate/empty function parameters, missing function returns, and non-record table row types.
- Apply the codec depth and aggregate node budgets to type descriptors as well as ordinary value nodes, sharing the same counter for a complete encoded value or DecodeMany batch.
- Preserve the standard-library-only, versioned JSON envelope and never instantiate executable functions from wire values.

### Implemented in this continuation

- Recursive HostType shape validation on decode.
- Shared MaxDepth / MaxNodes accounting for type descriptor trees during encode and decode.
- Regression tests for malformed descriptors, aggregate node exhaustion, and nested type depth exhaustion.

### Remaining acceptance criteria

- Run gofmt, go test ./..., and go vet ./... on the exact main-branch snapshot; confirm the matching CI workflow.
- Add fuzz/property coverage for arbitrary nested HostValue and HostType envelopes, including malformed JSON and depth/node boundary combinations.
- Review whether encode-side validation should reject invalid in-memory semantic.Type values before producing a wire envelope.
- Document the HostType schema and compatibility policy for protocol version changes.

Status: implementation committed; local/CI validation pending.


## P4-19 — Bounded stdio transport and registry lifecycle tests

### Scope
Provide a first process-friendly transport without coupling the M runtime to Python, Node.js, an RPC framework, or an Office implementation.

### Acceptance criteria
- Add a standard-library-only NDJSON server over the transport-neutral HostDispatcher.
- Process one request per line and emit one response per non-empty frame; preserve request correlation IDs for valid protocol requests.
- Bound request and response frame sizes; drain and reject oversized input frames without desynchronizing subsequent requests.
- Reject malformed JSON, unknown fields, and trailing JSON values; return structured transport errors for malformed and oversized frames.
- Propagate context cancellation, stop on fatal reader/writer errors, and leave stream/registry ownership with the caller.
- Add lifecycle/concurrency tests for register, resolve, release and close; define release behavior for already-resolved in-flight calls.

### Implemented
- Added `runtime/host_stdio.go` and focused tests for multiple frames, blank lines, EOF, malformed/oversized frame recovery, cancellation and writer errors.
- Added concurrent registry lifecycle and resolve/release race tests.

### Remaining
- Run gofmt, all package tests, race tests and vet on the exact main HEAD.
- Add end-to-end subprocess fixtures and document the host-side framing contract. (The initial contract is now documented in `docs/HOST_PROTOCOL.md`; subprocess fixtures remain open.)
- Consider a client-side request multiplexer separately if concurrent bidirectional host calls are required; this server intentionally dispatches input frames sequentially.



## P4-20 — Concurrent Go Host Protocol Client

### Scope
Provide a Go-side full-duplex client for the versioned NDJSON protocol without coupling the runtime to a particular process manager or RPC framework.

### Acceptance criteria
- Serialize writes to a shared connection and correlate concurrent calls using unique request IDs.
- Route responses to the matching pending invocation; discard late responses for callers that already canceled.
- Support Invoke, capability declarations and Release; decode HostValue responses with the bounded codec.
- Enforce a configurable immutable frame limit, a bounded in-flight request count, strict response decoding and response-envelope validation.
- On connection failure or Close, wake every pending call and close the owned connection.
- Test concurrent calls, remote release/error, cancellation and shutdown.

### Implemented
- Added `runtime/host_client.go` and `runtime/host_client_test.go`; the tests exercise 48 concurrent calls and cancellation/release paths.

### Remaining
- Add subprocess interoperability fixtures with a non-Go reference peer.
- Add explicit host session ownership, peer authentication and callback protocol only when a concrete host use case requires them.

## P5-01 — Initial M standard library modules

### Scope
Expose a small but useful set of standard functions through qualified module records, reusing NativeFunction and the normal evaluator.

### Implemented
- Added version 1 module inventory: Number, Logical, Text, List and Record.
- Initial functions: Number.Abs/Sign/Min/Max/FromText; Logical.Not/From/ToText; Text.Length/Upper/Lower/Trim/Contains/StartsWith/EndsWith/Combine; List.Count/IsEmpty/First/Last/Reverse/Transform/Select/Accumulate; Record.Field/HasFields/FieldNames.
- Added parser/runtime integration tests and `docs/STANDARD_LIBRARY.md`.
- Exact rational numbers are preserved. Text.Length currently counts Unicode code points. Higher-order list functions materialize inputs and produce eager lists.

### Remaining
- Verify function signatures, edge cases and culture-sensitive behavior against normative M specification fixtures.
- Add lazy list transformations, error propagation fixtures, list slicing/generation and record construction/update functions.
- Expand Number, Text, Date/Time, Binary, Type and Table modules only with specification-derived tests.

## P5-02 — Continuous integration baseline

- Extended the canonical `.github/workflows/go.yml` with a race-detector run alongside formatting, unit tests, pinned Unicode regeneration, a 5-minute lexer fuzz campaign and `go vet`.
- Verify the first run on the current main HEAD and fix any compile, formatting or race failures before marking this milestone validated.


## P5-03 — Section Runtime foundation

### Implemented
- `Evaluator.EvaluateProgram` supports expression and section documents.
- `EvaluateSection` declares all section members before installing lazy thunks, enabling forward references and shared dependency cycles.
- Only `shared` members are exposed through the section export record; private members remain visible to sibling members in the section scope.
- Multiple sections are represented in a program scope and `SectionName!Member` uses the AST section-access form to resolve exported values lazily.

### Remaining
- Verify section attributes and metadata semantics.
- Align privacy, visibility, section naming and error behavior with specification fixtures.
- Add robust multi-section dependency graph and import/loading semantics where applicable.

## P5-04 — First-class Table Value and eager operations

### Implemented
- Added ordered table schema and finite record rows, with required/optional column validation.
- Added immutable-by-convention table snapshots and a dedicated runtime `KindTable`.
- Extended HostValue codec with bounded schema and row encoding/decoding.
- Added Table.FromRecords, RowCount, ColumnNames, ToRecords, SelectRows, AddColumn, multi-key Sort, SelectColumns, RemoveColumns, RenameColumns and Distinct; exposed Order.Ascending and Order.Descending.

### Remaining
- Add semantic M table type enforcement and `#table` syntax.
- Extend lazy iteration with connector paging/back-pressure and resource lifecycle contracts; current synchronous repeatable iterators and bounded materialization are implemented.
- Implement TransformColumns, joins, grouping, null-aware/default comparison semantics, and specification-aligned missing-field/error behavior.
- Verify comparison, null and error behavior against normative M semantics.

## P5-05 — Runtime conformance and host interoperability

- Run gofmt, `go test ./...`, `go test -race ./...` and `go vet ./...` on the current main HEAD.
- Add section/table protocol fixtures and cross-language host codec fixtures.
- Keep unsupported table/function semantics explicit; do not advertise complete Power Query compatibility.


## P5-06 — Lazy Table execution foundation

### Implemented
- Repeatable iterator factories, schema-validating row iteration, cancellation-aware counting and bounded materialization.
- Lazy `Table.SelectRows`, `Table.AddColumn`, and `Table.TransformColumns` pipelines.
- HostValue encoding materializes lazy tables under the codec node budget; eager operators materialize lazy inputs rather than silently dropping rows.

### Remaining
- Add external source paging/back-pressure and resource lifecycle contracts.
- Align all optional arguments, missing-field behavior, comparer/null semantics and output type propagation with normative M semantics.
- Make more operators streaming/lazy instead of materializing.


## P5-06 — Lazy Table execution foundation

### Implemented
- Repeatable iterator factories, schema-validating row iteration, cancellation-aware counting and bounded materialization.
- Lazy `Table.SelectRows`, `Table.AddColumn`, and `Table.TransformColumns` pipelines.
- HostValue encoding materializes lazy tables under the codec node budget; eager sort, projection, rename, remove and distinct operators consume lazy inputs explicitly.

### Remaining
- Add external source paging/back-pressure and resource lifecycle contracts.
- Align optional arguments, missing-field behavior, comparer/null semantics and output type propagation with normative M semantics.
- Make more operators streaming/lazy instead of materializing.


## P5-07 — Relational Table joins

### Implemented
- Multi-key `Table.NestedJoin` with Inner, LeftOuter, RightOuter, FullOuter, LeftAnti and RightAnti modes.
- `JoinKind` enumeration module and `Table.ExpandTableColumn` for flattening nested table results.
- Tests for duplicate matches, unmatched outer rows, anti joins, and parser-to-runtime M invocation.

### Remaining
- Replace pairwise matching with a memory-budgeted hash join where key semantics permit.
- Add hash-based grouping, streaming local grouping, and broader aggregation coverage.
- Align comparer, null, missing-field, ordering and optional argument semantics with normative M behavior.
- Add streaming join strategy and spill/budget policies for large inputs.


## P5-08 — Grouping and nested aggregation

### Implemented
- `Table.Group` with multi-column keys, global and contiguous local grouping.
- `GroupKind` enumeration and subgroup-table aggregation callbacks.
- `Table.AggregateTableColumn` for reducing nested table columns into scalar or structured values.
- Runtime and parser-to-runtime tests for grouping and nested aggregation.

### Remaining
- Implement memory-budgeted hash grouping and streaming local grouping.
- Align null, comparer, key normalization, output ordering and type propagation with M specification behavior.
- Expand aggregate standard-library coverage and test error propagation/empty groups.


## Current task: P5-09 — Hash-assisted relational execution

### Implemented slice
- Canonical hash keys for null, logical, exact rational number, and text values.
- Hash-indexed Table.NestedJoin and hash-bucket global Table.Group, preserving source and first-seen ordering.
- Unsupported composite values retain semantic equality fallback rather than relying on unstable formatting.

### Next acceptance work
1. Add shared evaluation budgets for materialized rows, join output rows, groups, and nested aggregation; nested operators must consume one shared budget rather than resetting limits.
2. Add cancellation checks inside long-running join/group loops and aggregation boundaries.
3. Add Table.Join only after duplicate-column and output-schema behavior is pinned to specification fixtures; keep unsupported join algorithms explicit.
4. Add benchmarks comparing hashable and fallback keys, including skewed distributions and many-to-many joins.
5. Verify exact main-branch formatting, unit, race, and vet workflows before marking this milestone validated.


## P5-10 — Cancellation and explicit buffering

### Implemented
- Added cancellation checks inside long-running join, grouping and nested aggregation loops.
- Added `Table.Buffer` to eagerly materialize a repeatable source into an independent table snapshot, including standard-library exposure and M integration coverage.

### Next
1. Introduce shared per-evaluation limits for consumed rows, materialized rows, group count and join output cardinality.
2. Ensure nested operators consume the same budget instead of resetting local limits.
3. Define deterministic budget-exceeded errors and add tests for cancellation during candidate scans and aggregation callbacks.
4. Add Table.Join only after duplicate-column behavior and JoinKind output semantics are pinned by fixtures.


## P5-11 — Shared evaluation row budget

### Implemented
- One configurable row-traversal budget is shared by all table iterators created within an EvaluationContext.
- The default limit is 1,000,000 consumed rows; hosts can select a smaller positive limit with NewEvaluationContextWithRowLimit.
- Row consumption is charged at the schema-validation boundary so nested/lazy pipelines, repeated materializations, counting and HostValue table serialization cannot reset the budget.
- Budget exhaustion is deterministic and distinguishable from cancellation through ErrEvaluationRowLimit.

### Remaining
- Add a separate memory/byte budget for large text and binary values; row limits do not bound the size of one row.
- Consider per-operator output cardinality diagnostics and spill policies after normative Table semantics are better established.
- Run formatting, full unit tests, race tests, pinned Unicode regeneration/fuzzing and vet on the exact current main commit.

## P5-12 — Shared evaluation byte budget and HostValue payload bounds

### Implemented
- Add an evaluation-wide byte budget alongside the shared table row budget.
- Bound HostValue encode/decode payload sizes and charge successful serialized outputs to the shared evaluation budget.
- Keep transport frame-size limits separate from runtime evaluation limits.

### Remaining
- Extend byte accounting to text/binary materialization and host protocol frame processing where ownership boundaries permit.
- Add output-cardinality limits for grouping and joins, then benchmark hash and fallback execution paths.
- Validate exact main HEAD with formatting, unit tests, race tests, pinned Unicode regeneration/fuzzing and vet before acceptance.


## P5-13 — Relational output-cardinality budget

### Implemented
- Charge nested join match cardinality and emitted outer rows against the shared evaluation row budget.
- Charge newly created groups, group output rows, expanded rows and nested-column aggregate output rows.
- Keep the budget shared across source scans and generated results to prevent operators from bypassing limits by materializing intermediate tables.

### Next
1. Add explicit byte-accounting hooks for key buffers and nested join/group allocations where possible.
2. Add hash/fallback benchmarks and specification fixtures for join null/equality semantics.
3. Complete the current main CI fuzz, vet and race checks before marking P5-13 validated.


## P5-14 — Flat Table.Join

1. Expose a flat Table.Join API and M standard-library function while retaining NestedJoin as a separate operation.
2. Define deterministic output schema order and explicit duplicate-column handling; do not silently rename fields.
3. Cover all six JoinKind values, multi-key matching, many-to-many matches, unmatched outer rows and anti joins.
4. Reuse shared row/byte budgets and cancellation checks from the nested join implementation.
5. Add parser/runtime integration coverage and validate formatting, unit tests, race tests, fuzzing and vet on the exact main commit.

Implemented slice: flat left-plus-right schema, retained right key columns, duplicate-name rejection, all six join kinds and M-level integration tests. Remaining: comparer/culture semantics, streaming execution, byte-accounting of hash state, normative conformance fixtures and performance benchmarks.


## P5-15 — Direct flat hash join

### Implemented
- Execute `Table.Join` directly into the final flat schema rather than constructing nested tables and expanding them.
- Preserve left-major ordering, right-side source ordering within each match set, all six JoinKind values, scalar hash keys, and composite-key equality fallback.
- Charge shared row budget for source rows and final output cardinality only; avoid charging the removed nested-match and expansion intermediates.

### Remaining acceptance work
1. Add explicit byte-budget accounting for hash keys, bucket slices, match flags, and output row construction.
2. Add benchmarks for uniform, skewed, many-to-many, composite-key fallback, and each join kind.
3. Decide a bounded hash-state strategy when the byte budget is reached (fallback scan versus deterministic error); do not silently exceed the configured limit.
4. Validate current main HEAD with formatting, all tests, race detector, Unicode verification/fuzzing, and vet.


## P5-16 — Relational hash-state byte accounting

### Implemented
- Charge shared evaluation byte budget for retained hash index base state, canonical key payloads, bucket/slice estimates, row-index references, and right-match tracking in flat and nested joins.
- Charge global grouping hash state for its base index, retained key payloads, bucket estimates, and group-index references.
- Avoid eagerly reserving hash maps at input-row capacity; discard partial indexes when composite keys force equality-scan fallback.
- Add budget regression tests and scalar/skewed-key Join benchmarks.

### Remaining acceptance work
1. Run benchmark suite and record baseline results for uniform and skewed keys.
2. Extend benchmarks to many-to-many, composite-key fallback and each JoinKind.
3. Audit byte-budget accounting in Group's retained group row slices and final output allocations.
4. Validate exact main HEAD with gofmt, all tests, race, Unicode/fuzz, and vet. Byte estimates remain conservative accounting units, not exact heap measurements.


## P5-17 — Streaming flat Join

### Implemented
- Add repeatable `Table.JoinLazy` returning a lazy table backed by an iterator.
- Build and hash-index the right side on first consumption; stream left/probe rows one at a time.
- Preserve six JoinKind modes, composite-value equality fallback, stable ordering, cancellation, row budget, and hash-state byte accounting.
- Keep `Table.Join` as an eager compatibility wrapper that materializes the lazy plan.

### Next acceptance work
1. Add a configurable build-side choice or a size-aware strategy so the smaller input can be buffered without changing observable ordering.
2. Add memory-bound tests proving lazy planning does not consume either input and first output does not pull the full left source.
3. Design spill-to-disk or bounded fallback for build-side overflow; current implementation must stop at shared budgets.
4. Extend lazy execution to Group and common relational operators; then evaluate M Table.Join lazy exposure without breaking current API expectations.
5. Benchmark streaming first-row latency and peak allocations against eager materialization.


## P5-18 — Eager/lazy relational API convergence

- Route eager `Table.SelectRows` and `Table.AddColumn` through `SelectRowsLazy` / `AddColumnLazy`, retaining eager return semantics by materializing at the API boundary.
- Continue auditing older table operators for direct `t.rows` access that bypasses lazy sources.
- Add regression tests for eager APIs receiving lazy tables.
- Next: streaming Group design, allocation accounting for grouped rows/output, and build-side memory policy for joins.


## P5-19 — Lazy schema/projection operators

- Implement lazy SelectColumns, RemoveColumns, and RenameColumns iterator plans.
- Preserve schema metadata and stable ordering; validate names before source consumption.
- Verify composition with lazy filters and computed columns.
- Follow-up: expose these operators consistently in the M standard library where the eager counterparts are currently registered; then implement streaming Group and explicit build-side memory policies.


## Current task: P5-20 — Deferred Group operator

### Implemented initial slice

- Add a repeatable `GroupLazy` API that delays the existing Group execution until the first requested output row.
- Validate keys and aggregation declarations during plan construction; preserve key/aggregate schema metadata.
- Ensure each traversal has independent state and reopens its source.
- Reuse the existing Group cancellation and evaluation-budget behavior.

### Explicit execution boundary

- This operator is deferred but blocking: first consumption reads and groups the complete source before returning the first group.
- It is not a streaming aggregation and does not promise constant memory. Global grouping must retain group state; local grouping can be optimized separately in a later phase.
- Follow-up work: incremental built-in aggregate states, more complete group-state byte accounting, and integration with the M standard library.



## P5-21 — Allocation-free semantic Join fallback

### Implemented

- Replace the O(right rows) candidate-index allocation in the non-hashable-key path with an index-based scan over the buffered build table.
- Keep hash-bucket traversal unchanged for supported scalar keys.
- Preserve semantic equality checks, duplicate matches, stable output order, and JoinKind behavior.
- Add regression coverage proving list-valued keys use semantic fallback without candidate-slice allocation.

### Remaining acceptance work

1. Validate exact main HEAD with gofmt, unit tests, race detector, fuzz/Unicode checks, and vet.
2. Extend allocation benchmarks to compare scalar hash joins and composite/list-key fallback.
3. Continue auditing lazy relational operators for temporary allocations that bypass the shared byte budget.
4. Evaluate build-side selection and explicit memory policy without changing observable row ordering.


## P5-22 — Group retained-state byte accounting

### Implemented

- Charge deterministic estimates for retained group descriptors, key-value slices, per-group row-slice headers, and retained row values.
- Apply charges before retaining state so byte-limit failures do not silently grow the grouping state.
- Add a composite-key fallback regression that exceeds the configured byte budget through retained group rows.

### Remaining acceptance work

1. Audit allocations for final group output records and temporary aggregation subtables.
2. Validate exact main HEAD with formatting, all tests, race, Unicode/fuzz, and vet.
3. Benchmark global scalar grouping, local grouping, and composite-key fallback under realistic cardinalities.
4. Consider incremental built-in aggregate states to avoid retaining full subgroup rows when callbacks do not require them.


## P5-23 — Incremental Group accumulator API

### Implemented
- Add a separate incremental aggregation contract so simple aggregates can update state per row without retaining subgroup rows.
- Consume the source through its iterator once and retain only group keys plus accumulator state.
- Preserve global/local grouping semantics, stable first-seen ordering, semantic equality fallback for composite keys, cancellation, and shared evaluation budgets.
- Keep the existing arbitrary-function `Table.Group` path intact for aggregations that need a materialized subgroup table.
- Add tests for grouping semantics, lazy source traversal, fallback equality, invalid factories, and budget enforcement.

### Remaining acceptance work
1. Add standard-library Count/Sum/Min/Max accumulator implementations with M-compatible null/error semantics.
2. Benchmark retained memory and throughput against the row-retaining Group implementation.
3. Decide whether M `Table.Group` can safely select incremental states for recognized intrinsic aggregation functions without changing observable evaluation behavior.
4. Validate exact main HEAD with gofmt, all tests, race, Unicode/fuzz, and vet.


## P5-24 — Lazy schema transforms in the M standard library

### Implemented
- Expose the lazy projection, removal, and rename implementations through `Table.SelectColumns`, `Table.RemoveColumns`, and `Table.RenameColumns`.
- Preserve eager Go convenience methods for callers that require materialized snapshots.
- Add M parser/runtime integration tests for deferred source opening, schema order, and one-pass materialization.

### Remaining acceptance work
1. Audit the remaining Table standard-library functions for accidental eager materialization or direct access to the materialized row slice.
2. Verify all schema operations compose with SelectRows, AddColumn, TransformColumns, and Join.
3. Validate exact main HEAD with formatting, all tests, race, Unicode/fuzz, and vet.


## P5-25 — Built-in incremental numeric aggregators

### Implemented
- Provide incremental row count and numeric Sum/Min/Max accumulator implementations.
- Preserve exact rational arithmetic; ignore null inputs for numeric aggregates and return null for empty/all-null groups.
- Reject non-numeric inputs and missing columns explicitly.
- Cover fractional arithmetic, null groups, counts, and error paths with unit tests.

### Remaining acceptance work
1. Confirm null/empty semantics against the target Power Query M compatibility reference suite.
2. Add M standard-library aggregate adapters with explicit function identity/metadata rather than attempting to infer semantics from arbitrary lambdas.
3. Benchmark accumulator state retention and refine deterministic byte estimates against representative workloads.
4. Run full CI, race, fuzz, and benchmark comparisons.


## P5-26 — Lazy Table.Distinct

### Implemented
- Add a repeatable lazy distinct iterator preserving first-seen row order.
- Use canonical scalar hashing with semantic equality fallback for composite values.
- Account retained unique rows and hash keys against the evaluation byte budget.
- Expose the lazy path through M `Table.Distinct` while preserving eager Go API compatibility.

### Remaining acceptance work
1. Audit the remaining Table standard-library surface for eager operations and document intentional materialization boundaries.
2. Add composition tests for Distinct after SelectRows, AddColumn, and TransformColumns.
3. Benchmark high-duplicate and all-unique workloads, including composite-key fallback.


### P5-26 additional verification
- Composition coverage now includes filtering, computed columns, cell transformation, and distinct in one lazy pipeline.
- For the remaining Table API, `Table.Buffer` and `Table.ToRecords` are intentional materialization boundaries; `Table.Sort` requires global ordering; arbitrary-function `Table.Group` and nested aggregation paths retain compatibility semantics and may materialize. These should not be silently converted to lazy row-by-row execution without preserving their evaluation contracts.


## P5-27 — Streaming Join lifecycle hardening

- Treat iterator closure as a one-way state transition: the probe iterator is closed at most once, and repeated closure returns the original close result.
- Cache build-side initialization errors so repeated calls cannot continue from a partially initialized join state.
- Verify that consumers may safely close after early termination, cancellation, exhaustion, or an earlier error.
- Keep build-side materialization and left-major output ordering unchanged while lifecycle behavior is hardened.
- Follow-up: define and test cleanup behavior for future spill files or external connector resources before introducing adaptive build-side execution.


## P5-27 follow-up — Streaming Join semantic acceptance

### Implemented
- Add table-driven coverage for all six JoinKind values using duplicate keys on both inputs and unmatched rows.
- Assert pair multiplicity, left-major traversal order, and right-side unmatched tail order.
- Exercise composite List keys through the semantic equality fallback.

### Remaining acceptance work
1. Validate the exact current HEAD with formatting, all unit tests, Unicode generation checks, fuzz, vet, and race detector.
2. Add cancellation and byte-budget boundary cases for build-side initialization and right-match tracking.
3. Add benchmarks for scalar hash joins versus composite-key fallback, including high-duplicate and low-selectivity workloads.
4. Design a deterministic build-side memory estimator and policy API. Do not switch build/probe orientation until output ordering and all six JoinKind semantics can be preserved explicitly.


## P5-28 — Streaming Join build-memory estimation and acceptance

### Implemented
- Expose a deterministic estimate for the current right/build-side retained state, split into row-reference, match-tracking, hash-index, key-storage, and bucket-entry components.
- Reject lazy build tables rather than consuming them implicitly; callers must provide a materialized snapshot to estimate.
- Report the first composite-key row and stop hash-index estimation at the semantic-fallback boundary.
- Add build initialization byte-budget boundary tests, cancellation during build-side materialization, and scalar/composite benchmarks for unique and duplicate-heavy distributions.

### Remaining acceptance work
1. Validate the exact HEAD with gofmt, unit tests, Unicode generation checks, fuzz, vet, and race detector.
2. Compare estimator components with runtime byte charges and document any deliberate differences (materialized row references are currently estimated but are not charged by the streaming join's shared byte budget).
3. Add benchmark baselines for larger cardinalities and low-selectivity probes; keep benchmark output as evidence rather than asserting unstable timing thresholds.
4. Design any future build-side selection policy as an explicit plan choice. Preserve left-major output order and all six JoinKind semantics before enabling orientation changes.


### P5-28 follow-up — accounting reconciliation and selectivity
- Verify estimated budget-accounted build state against `BytesConsumed` from a real streaming join initialization.
- Add low-selectivity workloads at larger cardinalities for hash joins and composite semantic fallback.
- Keep materialized row-reference cost explicitly separate from the shared byte-budget accounting until a deliberate policy change is designed.


## P5-29 — Core List standard-library expansion

### Implemented
- Extend the initial List module with Contains, PositionOf, Distinct, RemoveNulls, Sum and Average.
- Preserve structural equality for composite list/record values and first-occurrence ordering for Distinct.
- Keep numeric aggregation exact using rational arithmetic and define null/empty behavior explicitly.

### Remaining acceptance work
1. Validate null/empty behavior and equality against the target M compatibility suite.
2. Add optional equation-criteria support only with explicit callable and error semantics.
3. Benchmark List.Distinct and introduce hash acceleration only for a safe canonical scalar domain, retaining structural fallback for composite values.
4. Continue standard-library coverage with focused parser-to-runtime tests and exact-HEAD CI.


## P5-30 — List range and splice operations

### Implemented
- Count-based FirstN/LastN and indexed InsertRange/RemoveRange/ReplaceRange are available in the List module.
- Indexes and counts are zero-based/non-negative integers; invalid ranges fail instead of silently truncating.

### Follow-up
1. Add predicate overloads for FirstN/LastN with callable/error semantics and short-circuit evaluation.
2. Preserve lazy-list behavior where the source supports it; avoid forcing complete materialization for prefix-only operations.
3. Add specification-derived boundary fixtures and verify against the compatibility suite.


## P5-31 — List set algebra and partitioning

### Implemented
- Union, Intersect and Difference accept a list of lists and apply stable structural distinct semantics.
- Split partitions a finite list into consecutive chunks of a positive integer size.

### Follow-up
1. Add optional equation criteria with explicit callable, key equality and error propagation semantics.
2. Introduce canonical hashing only for value kinds with a proven stable hash/equality contract; preserve structural fallback.
3. Add lazy partitioning and cancellation-aware consumption once the list iterator contract supports it.
4. Validate semantics against official M compatibility fixtures, especially null and empty-input cases.


## P5-32 — Unicode-aware Text operations

### Implemented
- Add Start, End, Insert, Remove, Replace, PadStart, PadEnd, ToList and Reverse.
- Define offsets and lengths in Unicode code points to avoid UTF-8 byte-index corruption.
- Add parser/runtime tests for multi-byte and supplementary-plane characters, optional counts, padding, and invalid ranges.

### Next
1. Verify optional-argument binding and edge semantics against M compatibility fixtures.
2. Add delimiter-based Text.Split and Text.BeforeDelimiter/AfterDelimiter with occurrence and quoting semantics.
3. Review text/binary allocation accounting and ensure padding/materialization respect evaluation resource limits.


## P5-33 — Record transformations

### Implemented
- Add AddField, RemoveFields, SelectFields, RenameFields and Combine.
- Preserve deterministic ordering and reject duplicate output field names.
- Add parser/runtime tests for empty records, missing fields, duplicate names and rename conflicts.

### Next
1. Confirm Record.Combine duplicate-field behavior and RenameFields optional missing-field policy against official M semantics.
2. Add Record.TransformFields, Record.ReorderFields and Record.ToTable/FromTable.
3. Expand Text delimiter operations and Number exact integer rounding operations.


## P5-34 — Exact Number operations

### Implemented
- Number.Round with M rounding modes and exact rational scaling.
- Number.RoundDown, Number.RoundUp, Number.Floor, Number.Ceiling and Number.Mod.
- RoundingMode constants and conformance tests.

### Next
1. Implement Number.Mod precision selector and define explicit Double-vs-Decimal semantics without silently weakening rational guarantees.
2. Expand Number standard library with Number.IntegerDivide and exact integer combinatorics.
3. Continue Text delimiter functions and Record transformation compatibility.
4. Build a shared M conformance fixture format to test language and standard-library behavior against documented examples.


## P5-35 — Exact integer and combinatoric Number operations

### Implemented
- `Number.IntegerDivide`, `Number.IsEven`, `Number.IsOdd`, `Number.Factorial`, `Number.Combinations`, and `Number.Permutations`.
- Exact integer arithmetic through `math/big.Int`; no floating-point conversion.
- Nullable argument behavior and range/error cases covered by parser/runtime tests.
- Bounded factorial/combinatoric inputs at 10,000 to prevent unbounded resource use.

### Next
1. Implement the optional precision selector for IntegerDivide and Mod after introducing explicit Precision.Double / Precision.Decimal semantics.
2. Add the remaining core Number operations (Power, Sqrt, Exp, Ln, Log, Log10) with a deliberate policy for irrational results and M's Double/Decimal behavior.
3. Continue Text delimiter operations and Record transformations.
4. Add a reusable conformance-fixture format with source, expected value/error, and compatibility notes.


## P5-36 — Text split and delimiter extraction

### Implemented
- Exact-sequence `Text.Split`, including multi-character separators and empty output segments.
- `Text.BeforeDelimiter`, `Text.AfterDelimiter`, and `Text.BetweenDelimiters`.
- Numeric zero-based occurrence selectors and `RelativePosition.FromStart/FromEnd` selectors.
- Unicode-aware parser/runtime coverage and invalid-argument tests.

### Next
1. Implement Text.SplitAny and the full delimiter quoting/indexing compatibility surface.
2. Add Record.TransformFields, ReorderFields, ToTable, and FromTable.
3. Add Number.Power, Sqrt, Exp, Ln, Log, and Log10 with explicit finite/NaN/infinity and Double-vs-Decimal behavior.
4. Add a reusable conformance fixture runner and populate it with Microsoft Learn examples and edge cases.


## P5-37 — Record transformation and table conversion

### Implemented
- `Record.ReorderFields`, including positional semantics and MissingField policies.
- `Record.TransformFields`, including M closure invocation and MissingField policies.
- `Record.ToTable` and `Record.FromTable`.
- Numeric `MissingField` constants and parser/runtime integration tests.

### Next acceptance work
1. Verify exact-HEAD CI, including race, vet, Unicode verification, and lexer fuzzing.
2. Expand Record conformance coverage for error values, lazy fields, and official edge cases.
3. Add remaining Record serialization and information functions (`Record.FieldCount`, `Record.FieldValues`, `Record.ToList`, `Record.FromList`).
4. Continue Text delimiter/index compatibility and introduce reusable standard-library conformance fixtures.
5. Start the Number transcendental batch only after documenting how the current exact-rational number model represents irrational and non-finite results.


## P5-38 — Record inspection and list conversion

### Implemented
- `Record.FieldCount`, `Record.FieldValues`, `Record.ToList`, and `Record.FromList`.
- Record.FromList supports ordered text field names and normalized record type declarations.
- Added validation and parser/runtime integration tests.

### Next acceptance work
1. Validate exact-HEAD CI for P5-37/P5-38, including fuzz, static analysis, and race detection.
2. Extend Record conformance for lazy/error fields, Record.RenameFields, Record.SelectFields, and MissingField edge cases.
3. Introduce a reusable conformance fixture runner so standard-library cases can be data-driven.
4. Continue Text delimiter compatibility, then Number transcendental functions after the numeric representation contract is specified.


## P6 execution observability follow-up

- P6-60 public traversal statistics: implemented.
- P6-61 Filter / Project / Window operator counters: implemented.
- P6-62 Join and contiguous streaming Group counters: implemented.
- Remaining: add per-operator elapsed time without introducing misleading nested-time totals; benchmark observer overhead; instrument blocking Group separately with explicit materialization/build metrics; consider plan-node identity so repeated operators of the same kind can be distinguished in future EXPLAIN ANALYZE output.


## P6 execution observability follow-up

- P6-60 public traversal statistics: implemented.
- P6-61 Filter / Project / Window operator counters: implemented.
- P6-62 Join and contiguous streaming Group counters: implemented.
- P6-63 deterministic plan-node path IDs and ExplainAnalyze report: implemented.
- Remaining: per-node counter attribution (rather than kind-level aggregation); separate inclusive/exclusive operator timing; blocking Group materialization metrics; observer-overhead benchmarks and memory accounting.


- P6-64 machine-readable ExplainAnalyze JSON report: implemented.
- Next: per-node execution counter attribution, operator timing semantics, blocking-group materialization metrics, and observer overhead benchmarks.


### P6-65 — Operator timing and diagnostic schema version

- [x] Collect inclusive `Next` wall time for instrumented Filter, Project, Window, Join, and Group operators.
- [x] Accumulate elapsed nanoseconds in per-traversal operator snapshots.
- [x] Version machine-readable ExplainAnalyze output (`schemaVersion: 1`).
- [ ] Add stable per-node attribution only after each physical iterator can be mapped unambiguously to a plan node, including fused operators.
- [ ] Add explicit memory accounting for blocking Group and benchmark observer overhead before making performance claims.


### P6-66 — Blocking Group visibility and observer benchmark

- [x] Attach per-traversal statistics to deferred blocking `GroupLazy` iterators.
- [x] Report emitted groups/output rows and inclusive first-Next build/aggregation time.
- [x] Add GroupLazy statistics regression test.
- [x] Add filtered-table benchmark comparing `Iterate()` and `IterateWithStats()` at multiple input sizes.
- [ ] Add internal source-row and deterministic retained-state accounting to materializing `Table.Group` without presenting estimates as exact heap measurements.
- [ ] Collect CI benchmark results before drawing observer-overhead conclusions.
- [ ] Implement per-plan-node attribution after iterator/plan topology mapping is explicit, including fused operators.


### P6-67 — Blocking Group retained-state diagnostics

- [x] Route deferred GroupLazy execution through the shared instrumentable blocking Group implementation.
- [x] Report source rows consumed by Group and deterministic retained group-row accounting.
- [x] Report deterministic group descriptor/key/row-slot byte estimates separately from process heap measurements.
- [x] Preserve the public Table.Group API and keep instrumentation optional.
- [ ] Add CI evidence and benchmark results before publishing performance conclusions.
- [ ] Extend per-plan-node attribution only after physical iterator topology is explicit.


### P6-68/P6-69 — Group memory-accounting breakdown

- [x] Split Group hash-index accounting from group descriptor and retained-row-slot accounting.
- [x] Report distinct encoded hash-key entries and per-group index slots through `GroupHashIndexBytes`.
- [x] Add a deterministic regression expectation for two distinct one-character text keys and three rows.
- [ ] Audit budget charging and release semantics across blocking operators before introducing shared reservation abstractions.


### P6-70 — Join build-state diagnostics

- [x] Expose hash-index, composite-key fallback-index, and right-match-tracking byte estimates in per-operator execution statistics.
- [x] Instrument the lazy streaming join at the exact points where its evaluation byte budget is charged.
- [x] Add deterministic right-outer join regression coverage for hash-index and match-tracking estimates.
- [ ] Extend the same accounting vocabulary to Distinct and incremental Group without conflating estimated state with Go heap measurements.


### P6-71 — Stable hash-assisted Table.Distinct

- [x] Replace the all-pairs scan for hashable scalar rows with an exact type-tagged hash index.
- [x] Preserve first-seen output order and semantic equality fallback for composite rows.
- [x] Charge deterministic index/fallback-state estimates to the evaluation byte budget.
- [x] Add large duplicate-heavy scalar coverage and composite-value equivalence tests.
- [ ] Add a dedicated DistinctLazy iterator so lazy inputs can deduplicate without first materializing the entire source.


### P6-72 — Streaming DistinctLazy

- [x] Add a repeatable lazy Distinct operator that emits first-seen rows without source materialization.
- [x] Retain exact scalar-key hash state and a semantic-comparison fallback for composite rows.
- [x] Charge retained index state to the shared evaluation byte budget.
- [x] Add Distinct plan visibility, per-traversal row/time/memory counters, and streaming-boundary regressions.


### P6-73 — Incremental Group retained-state diagnostics

- [x] Attribute each charged row slot in `GroupLocalStreaming` to the Group operator.
- [x] Expose retained row and deterministic byte estimates for active-group and lookahead state.
- [x] Add traversal-statistics regression coverage for grouped rows, output groups, and retained-state budget.
- [ ] Extend accounting to accumulator-based incremental grouping and audit cleanup/release semantics before adding reservation APIs.


### P6-74 — Incremental Group execution diagnostics

- [x] Preserve `GroupIncremental` API and add `GroupIncrementalWithStats` for per-execution diagnostics.
- [x] Report source rows, groups, accumulator Add/Result calls, group descriptors, global hash-index entries, and accumulator-reported retained bytes.
- [x] Attribute byte estimates at the same points where the evaluation budget is charged.
- [x] Add deterministic regression coverage for row/group/call counts and memory categories.


### P6-75 — Group iterator lifecycle correctness

- [x] Propagate source iterator close failures from `GroupIncremental` and `GroupIncrementalWithStats`.
- [x] Preserve the primary execution error while joining a secondary close error.
- [x] Add a regression for an otherwise-successful empty grouping whose source `Close` fails.
- [ ] Audit all blocking Table operators for ignored deferred close errors and cancellation cleanup.


### P6-76 — ExplainAnalyze execution report

- [x] Add `Table.ExecuteExplainAnalyze` to execute a table without retaining output rows and return the logical plan plus exact-traversal statistics.
- [x] Preserve partial statistics when execution fails or is cancelled.
- [x] Propagate iterator close failures while preserving the primary execution error.
- [x] Add success and cancellation regressions for plan, row counts, and closure state.

- [x] Extend close-error preservation to `Table.Materialize` and `Table.CountRows` when cancellation, limits, or source errors terminate traversal.
- [x] Add a regression proving an early materialization limit and source close failure are both discoverable with `errors.Is`.

- [x] Extend the existing text `ExplainAnalyze` formatter with accumulator, retained-state, hash-index, fallback, and inclusive operator timing counters.


### P6-77 — Unified Table resource accounting

- [x] Add a shared resource-charge primitive that updates the evaluation byte budget and operator diagnostics as one operation.
- [x] Migrate Group, GroupIncremental, Distinct, and Join retained-state accounting to the shared primitive.
- [x] Add regression tests for successful charges, budget failures, invalid charge kinds, and group retained-row counters.
- [ ] Extend the same accounting contract to remaining Table operators and expose per-plan-node attribution.


### P6-78 — Lazy operator composition

- [x] Fuse Filter → Project while preserving predicate input rows, projection order, and operator counters.
- [x] Fuse Project → Distinct while preserving stable first-seen semantics and incremental output.
- [x] Add semantic, streaming, plan-shape, and per-operator counter regressions.
- [ ] Extend safe fusion to additional operator chains and add comparative benchmarks.


## P5-36 — Relational pipeline fusion

- [x] Fuse Project -> Filter -> Distinct as a streaming iterator.
- [x] Preserve projected-row predicate semantics, stable distinct order, short-circuit behavior, cancellation, and repeatable source factories.
- [x] Expose fused operator counters through the existing execution statistics snapshot.
- [ ] Add semantic equivalence tests for both Filter -> Project -> Distinct and Project -> Filter -> Distinct against explicit unfused reference pipelines.
- [ ] Add safe Window boundary composition tests; do not push a limit below a filter unless the transformed semantics are equivalent.
- [ ] Add per-plan-node execution counters with stable node IDs and clearly documented inclusive timing.
- [ ] Collect benchmark baselines for both orderings, with and without windows, before asserting performance improvements.
- [ ] Run formatting, full tests, race tests, vet, Unicode verification and the configured lexer fuzz workflow on the exact final commit.


### P5-37 — Both filter/project/distinct orderings

- [x] Fuse Filter -> Project -> Distinct without changing the predicate's source-row visibility.
- [x] Keep Project -> Filter -> Distinct as a separate path because its predicate sees projected rows.
- [x] Verify stable projected distinct keys, incremental output, source consumption and operator counters.
- [ ] Compare fused and unfused reference pipelines for error order and cancellation.
- [ ] Verify Distinct -> Window and Window -> Distinct semantics and safe short-circuiting.
- [ ] Add stable plan-node statistics keyed by `TablePlanNode.ID`, preserving aggregate counters.
- [ ] Run exact-HEAD full tests, race detector, vet, Unicode verification and fuzz workflow.


### P5-38 — Window/Distinct semantic and lifecycle boundaries

- [x] Verify Distinct -> Take(n) and Take(n) -> Distinct return intentionally different results.
- [x] Verify non-zero offset composition for both operator orderings.
- [x] Verify a window above Distinct stops after the requested number of unique outputs.
- [x] Verify source errors and cancellation propagate while a window consumes skipped rows.
- [x] Verify adjacent-window offset composition rejects integer overflow.
- [ ] Add per-plan-node statistics keyed by stable plan IDs without removing operator-kind aggregates.
- [ ] Add fused/reference error-order and close-error equivalence tests.
- [x] Add allocation-reporting benchmarks for duplicate-heavy and mostly-unique data, including offset-sensitive comparisons.
- [ ] Collect and record benchmark results on a stable runner before making performance claims.


### P5-39 — Stable plan-node execution statistics

- [x] Add a node statistics map keyed by stable TablePlanNode.ID.
- [x] Preserve the aggregate-by-operation map as a compatibility view.
- [x] Attribute operator totals only when exactly one matching logical node exists.
- [x] Report repeated operation kinds as unattributed rather than guessing node ownership.
- [x] Include node totals in ExplainAnalyze text and JSON output.
- [x] Test Window, Filter, Project and Distinct node attribution plus ambiguous mapping.
- [ ] Add explicit physical-to-logical mappings for repeated same-kind operators and multi-node fusion.
- [ ] Extend node attribution to all Join and Group plan shapes.
- [ ] Run exact-HEAD full tests, race detector, vet, Unicode verification and fuzz workflow.


### P5-40 — ExplainAnalyze node metadata and JSON contract

- [x] Include stable node ID to operation-name metadata in snapshots.
- [x] Label text report node counters with ID and operation.
- [x] Verify JSON node counters and operation metadata for Distinct.
- [x] Verify repeated operation kinds remain explicitly unattributed.
- [ ] Instrument physical iterator instances with explicit logical node IDs.
- [ ] Attribute repeated same-kind nodes and multi-node fused iterators independently.


### P5-41 — Physical iterator tree and logical-plan candidates

- [x] Capture package-owned physical iterator topology for each measured traversal.
- [x] Assign deterministic per-traversal physical IDs.
- [x] Describe fused iterator kinds and the logical operation kinds they implement.
- [x] Include candidate logical node IDs and exact/ambiguous/unmapped status.
- [x] Preserve detached snapshot semantics for nested physical metadata.
- [ ] Add per-operation counter handles to fused iterators so Project, Filter and Distinct counters are attributable independently even within one physical node.
- [ ] Bind repeated same-kind physical instances to exact logical IDs at iterator construction time.
- [ ] Extend physical build-side visibility for blocking Join and Group operators.


### P5-42 — Direct logical-node handles for fused statistics

- [x] Add direct node-targeted counter and elapsed-time updates.
- [x] Attach operation-to-node handles to fused Filter/Project/Distinct iterators.
- [x] Preserve aggregate operator totals while recording node totals atomically.
- [x] Test independent Project and Filter counters inside a fused physical iterator.
- [ ] Carry exact logical node IDs at construction time for repeated same-kind operators.
- [ ] Extend the same direct-handle pattern to Join build/probe and Group aggregation internals.
- [ ] Expose the complete physical execution tree and node statistics in a versioned JSON report.


### P5-43 — Join and Group node-level observability

- [x] Bind StreamJoin counters and elapsed time to the logical Join node.
- [x] Bind blocking Group and local streaming Group counters to the logical Group node.
- [x] Assert Join build/probe/match and Group row/group totals at node level.
- [x] Repair P5-42 compile regression caused by replacing calls on non-fused iterators.
- [ ] Expose Join build-side table and probe-side iterator as explicit physical input edges.
- [ ] Split Group key extraction, aggregation calls, accumulator updates and retained state by logical node.
- [ ] Add per-instance identity for repeated same-kind operators.


## P7-08 — Lazy Record.FieldOrDefault

- [x] Add `Record.FieldOrDefault(record, field, optional defaultValue)` as an opt-in lazy native intrinsic.
- [x] Force the record and field name only when the function executes; evaluate the default expression only when the field is absent.
- [x] Preserve named-argument binding and the optional-null default through the shared thunk binder.
- [x] Add regressions for unused failing defaults, missing-field fallback, omitted defaults, named calls, and demanded argument errors.
- [ ] Run formatting, full Go tests, race tests, vet, and exact-HEAD GitHub Actions before marking validation complete.


## P7-09 — Lazy List.First and List.Last fallbacks

- [x] Add optional `defaultValue` parameters to `List.First` and `List.Last` using lazy native invocation.
- [x] Evaluate the fallback only for an empty list; preserve M null when the optional fallback is omitted.
- [x] Preserve named/positional argument binding and caller-scoped error/cancellation propagation.
- [x] Add regressions for non-empty lists with failing unused defaults, empty-list fallback, omitted defaults, named calls, and demanded errors.
- [ ] Run formatting, full Go tests, race tests, vet, and exact-HEAD GitHub Actions before marking validation complete.


## P7-10 — Lazy List.Single

- [x] Add `List.Single(list, optional defaultValue)` using lazy native invocation.
- [x] Return the sole element for a one-item list; evaluate the fallback only for an empty list.
- [x] Preserve M null when the list is empty and the optional fallback is omitted.
- [x] Reject lists with more than one item and propagate demanded argument errors.
- [x] Add tests for single/empty/multiple-item lists, named arguments, unused failing defaults, and demanded errors.
- [ ] Run formatting, full Go tests, race tests, vet, and exact-HEAD GitHub Actions before marking validation complete.


## P7-11 — Demand-driven List element access

- [x] Refactor `List.First`, `List.Last`, and `List.Single` to use `ListLength` and `ListItem` rather than materializing the entire list.
- [x] Ensure First forces only index 0, Last forces only the final index, and Single forces index 0 only when cardinality is exactly one.
- [x] Ensure Single detects multiple items from list metadata without evaluating any element.
- [x] Add regressions proving unused list elements are not evaluated and demanded elements still propagate errors.
- [ ] Run formatting, full Go tests, race tests, vet, and exact-HEAD GitHub Actions before marking validation complete.

## P7-12 — Demand-driven List metadata and higher-order iteration

- Reworked `List.Count` and `List.IsEmpty` to use list cardinality metadata rather than materializing every element.
- Reworked `List.Transform`, `List.Select`, and `List.Accumulate` to fetch and evaluate elements sequentially with `ListItem`.
- Higher-order callbacks now run immediately after each demanded element; an error or invalid predicate result at an earlier index prevents later elements from being evaluated.
- Added regressions for metadata-only operations over failing lazy elements and ordered callback/error behavior.
- Exact-HEAD formatting, Go tests, race, vet, and CI remain unverified; no validation pass is claimed.


## P7-13 — Lazy List slicing views

- Added `List.FirstN`, `List.LastN`, `List.Skip`, and `List.Range` with non-negative integer offsets/counts.
- These functions return lazy list views. Creating a slice does not evaluate source elements; only elements later demanded from the returned list are forced.
- Numeric-range inputs retain compact range representation, avoiding allocation proportional to potentially very large logical range lengths.
- Added regressions for skipped prefixes, excluded suffixes, empty/oversized slices, optional List.Range count, invalid numeric arguments, and billion-element range metadata.
- Bumped `StandardLibraryVersion` from 7 to 8 for the public intrinsic additions.
- This implementation currently covers count/offset forms; predicate-based `countOrCondition` overloads remain future compatibility work.
- Exact-HEAD formatting, Go tests, race, vet, and CI remain unverified.

- Added `List.FirstN`, `List.LastN`, `List.Skip`, and `List.Range` with non-negative integer offsets/counts.
- These functions return lazy list views. Creating a slice does not evaluate source elements; only elements later demanded from the returned list are forced.
- Numeric-range inputs retain compact range representation, avoiding allocation proportional to potentially very large logical range lengths.
- Added regressions for skipped prefixes, excluded suffixes, empty/oversized slices, optional List.Range count, and invalid numeric arguments.
- This implementation currently covers count/offset forms; predicate-based `countOrCondition` overloads remain future compatibility work.
- Exact-HEAD formatting, Go tests, race, vet, and CI remain unverified.


## P7-14 — Lazy reverse views and signed numeric ranges

- Replaced eager `List.Reverse` materialization with a lazy reverse view backed by per-index thunks.
- Extended the compact numeric-list range representation with a signed step, allowing reversed numeric ranges to remain compact.
- Updated indexed access and slicing to honor the range step, so reverse/slice composition remains correct without materializing the range.
- Added regression coverage for skipped reverse prefixes/suffixes, empty lists, billion-element reverse metadata, and reverse-plus-slice composition.
- Bumped `StandardLibraryVersion` from 8 to 9 for the public behavior addition.
- Exact-HEAD formatting, Go tests, race, vet, and CI remain unverified.


## P7-15 — Unified List iteration and indexed lazy views

- Added a public `ListIterator` that traverses values in source order, forces at most one item per `Next`, reports remaining cardinality, and observes host-context cancellation.
- Routed `Value.ListWithContext`, `List.Select`, and `List.Accumulate` through the iterator so materialization and sequential consumers share one traversal path.
- Added a constant-size indexed list-view representation. `List.Transform`, `List.Reverse`, and list slicing no longer allocate one thunk per output element; views map requested indexes back to the source and evaluate transformations only when an item is demanded.
- Kept numeric ranges compact and composable with the same index-view path. A billion-item transformed range can report its count or return its first item without allocating a billion values or thunks.
- Added iterator and demand-driven Transform regression tests. `StandardLibraryVersion` is now 10.
- Exact-HEAD Go tests, race, vet, formatting, and CI remain unverified.


## P7-16 — Lazy list concatenation and zipping

- Added `List.Combine` using a composite list representation with cumulative segment boundaries. The result stores source lists and metadata; indexed access resolves only the selected segment and element.
- Added `List.Zip` using a composite zip view. It reports the shortest input length and reads one item from each source only when the corresponding output row is requested.
- Composite list values participate in `ListLength`, `ListItem`, the common `ListIterator`/materialization path, and bounded diagnostic formatting. They compose with reverse, skip, and transform views.
- Added tests for empty segments, uneven zip lengths, unused source errors, reverse/skip composition, two-billion-item combined numeric ranges, and invalid inputs.
- Bumped `StandardLibraryVersion` from 10 to 11.
- Exact-HEAD Go tests, race, vet, formatting, and CI remain unverified.


## P7-17 — Dynamic lazy lists and streaming higher-order combinators

- Introduce a generator-backed list representation with a synchronized, append-only value cache, terminal state, and cached error. Random indexed access advances only as far as the requested index; repeated reads reuse cached values.
- Teach `ListIterator` to traverse generator-backed lists without asking for their length first. `Remaining()` reports `-1` for an unknown-length stream.
- Convert `List.Generate` from eager construction to demand-driven generation. Initial state, condition, selector, and next-state transition execute only as demanded; retain the one-million-item safety bound and cancellation checks.
- Convert `List.TransformMany` to a streaming flatten/map pipeline. The outer list, each produced collection, and the result transform are consumed incrementally.
- Extend streaming composition through `List.Transform`, `List.FirstN`, `List.Skip`, and `List.Range`. Make `List.First`, `List.Last`, and `List.Single` work correctly with unknown-length lists; `List.Count` and operations requiring the final length complete the stream.
- `List.LastN` and `List.Reverse` still require full source completion because their result depends on the tail/total length. They are not claimed to be prefix-lazy.
- Add tests for unused next-state errors, early termination, generated count/last, TransformMany flattening, dynamic slices, empty/single/multiple-item accessors, and composition with generated inputs.
- Bump `StandardLibraryVersion` from 11 to 12.
- Exact-HEAD Go tests, race, vet, formatting, and CI remain unverified.



## P7-18 — List-to-Table streaming integration

### Scope
- Connect generator-backed and indexed lazy M lists directly to the existing repeatable Table row-iterator contract.
- Make Table.FromRecords infer a stable ordered schema without materializing the complete records list or forcing the first record's field values.
- Materialize and validate one record at a time as the table is consumed.
- Preserve repeatable traversal, deferred errors, cancellation, and compatibility with existing lazy table operators.
- Keep the eager Go API TableFromRecords([]Value) available for source compatibility; add a Value-based lazy adapter for the M standard library.

### Initial implementation delivered
- Added TableFromRecordsValue and recordsTableIterator in runtime/table_from_records_lazy.go.
- Table.FromRecords now uses the lazy adapter instead of Value.ListWithContext plus eager TableFromRecords.
- Schema inference reads the first record's field names only. The first row's values remain lazy until row consumption.
- Each table traversal creates an independent positional iterator over the source list; generator-backed lists reuse their append-only cache.
- Rows are materialized and validated one at a time by the existing table iterator pipeline.
- Added direct runtime tests for deferred tail errors, lazy field values, repeatable traversal, and invalid later rows; added M source-level tests through Table.SelectRows and Table.RowCount.
- StandardLibraryVersion advanced from 12 to 13.

### Remaining acceptance criteria
- Verify row and byte budget accounting across source list production, record field forcing, and table validation.
- Audit cancellation and Close behavior on normal exhaustion, deferred source errors, field errors, and early consumer termination.
- Cover empty lists, lazy first records, heterogeneous field sets, optional/missing fields, duplicate schema names, and infinite sources.
- Test compositions with all supported Table operators, including joins, grouping, distinct, windows, projections, and materialization boundaries.
- Compare Table.FromRecords behavior with the published M specification, including optional columns and missing-field behavior before expanding the M signature.
- Run gofmt, go test ./..., go test -race ./..., and go vet ./... on the exact acceptance commit; confirm CI before marking the milestone complete.

### Delivery and progress reporting rule
- Every development batch must include a whole-project progress estimate, current workstream progress, capability-area breakdown, remaining work, exact validation state, and latest commit.
- See docs/DEVELOPMENT_RULES.md and docs/PROJECT_PROGRESS.md. Whole-project progress must be acceptance-criteria based, not inferred from commits or changed lines.

- Follow-up: dynamic list cancellation is transient and is no longer memoized as a permanent generator failure; covered by a retry regression test; verify it in the P7-18 validation gate.


## P7-20 — Table.FromRecords schema options and iterator lifecycle

### Delivered in this batch
- [x] Expose optional `columns` and `missingField` parameters on the M intrinsic while preserving the original Go API.
- [x] Support an explicit list of column names without forcing source records during schema construction.
- [x] Implement `MissingField.Error` and `MissingField.UseNull`; reject `MissingField.Ignore` for this intrinsic.
- [x] Project each consumed record to selected schema fields and avoid forcing unselected lazy fields.
- [x] Make records-table iterator close terminal and idempotent; verify independent repeat traversals.
- [x] Add direct runtime and M source-level regression tests; bump `StandardLibraryVersion` to 14.

### Remaining acceptance criteria
- [x] Accept a table type as the optional `columns` argument, preserving declared column types and optional-field metadata.
- [ ] Verify row and byte budget accounting across source generation, field forcing, and validation.
- [ ] Cover close/error/cancellation interactions at every iterator layer and all supported Table operator compositions.
- [ ] Add broader M specification-derived and differential fixtures, then pass exact-HEAD formatting, tests, race, vet, fuzz, and CI.

- Follow-up completed: typed `type table [ ... ]` schemas are accepted by the M intrinsic; declared column types are checked lazily as rows are consumed, with M-level positive and negative fixtures.


## P7-21 — Shared evaluation context through table type validation

### Delivered
- [x] Add a context-aware internal table row validator while preserving the public NewTable signature.
- [x] Pass the traversal context through lazy table row normalization and nested declared-type checks.
- [x] Use ListLengthWithContext for generated-list type validation.
- [x] Keep byte-budget exhaustion transient in the dynamic-list cache so a later evaluation with a larger budget can retry.
- [x] Add a nested-list byte-budget regression and successful retry fixture.

### Remaining acceptance criteria
- [ ] Audit every List/Record/Table source and nested materialization path for hidden fresh contexts.
- [ ] Verify row/byte budget accounting across source generation, lazy field forcing, projections, transforms, grouping, distinct and joins.
- [ ] Cover close/error/cancellation interactions through all operator compositions.
- [ ] Run exact-HEAD formatting, unit tests, race detector, vet, Unicode regeneration and fuzz campaign.


### P7-21 follow-up — dynamic list and lazy adapter context

- [x] Make ListLength side-effect-free for dynamic generators; require ListLengthWithContext for explicit dynamic length computation.
- [x] Propagate caller context through List.LastN, List.Combine, List.Zip and runtime list type inference.
- [x] Preserve the active consumer context when forcing lazy List.Transform, FirstN, Take, Skip and Range results.
- [x] Verify zero-count LastN does not force input and that budget failures can be retried on the same generator.
- [ ] Continue auditing context and budget propagation through Record accessors, Table source adapters, grouping, distinct, joins and nested materialization.
- [ ] Run the complete exact-HEAD race, vet, fuzz and CI acceptance gate.


### P7-21 follow-up — transient thunk failure recovery

- [x] Keep cancellation/deadline failures retryable instead of memoizing them permanently in Thunk.
- [x] Keep row- and byte-budget failures retryable while preserving memoization for successful values and permanent source errors.
- [x] Add retry and post-retry memoization regression tests.
- [ ] Continue the end-to-end audit through lazy Record field access, Table source adapters, grouping, distinct, joins and nested materialization.
- [ ] Complete exact-HEAD formatting, unit, Unicode, fuzz, vet and race acceptance.


### P7-21 follow-up — lazy Record.ToTable conversion

- [x] Build Record.ToTable as a repeatable lazy table rather than eagerly forcing every field.
- [x] Force only the field belonging to the requested row, using the active consumer EvaluationContext.
- [x] Verify table construction is non-forcing and row-by-row field demand is preserved.
- [ ] Audit Record.FromTable and other conversion/materialization boundaries for explicit eagerness, context propagation and budget semantics.
- [ ] Complete exact-HEAD format, unit, Unicode, fuzz, vet and race acceptance.


### P7-21 follow-up — preserve lazy Record fields across transforms

- [x] Expose record field descriptors without forcing field values.
- [x] Keep Record.ReorderFields lazy, including synthesized MissingField.UseNull fields.
- [x] Defer selected Record.TransformFields input evaluation and function invocation until the transformed field is read.
- [x] Preserve original thunks for unselected fields and add targeted lazy-evaluation regression tests.
- [ ] Audit remaining Record/List/Table conversion and operator boundaries for accidental eager forcing.
- [ ] Complete exact-HEAD format, unit, Unicode, fuzz, vet and race acceptance.


### P7-21 follow-up — Record/List lazy conversion chain

- [x] Preserve lazy fields through Record.ReorderFields and Record.TransformFields.
- [x] Return lazy lists from Record.FieldValues and Record.ToList, forcing only the requested field.
- [x] Preserve readable diagnostic String output for finite lazy records and lazy lists.
- [x] Add tests for targeted field forcing and lazy conversion behavior.
- [ ] Audit Record.FromTable validation/materialization and other remaining conversion boundaries.
- [ ] Complete exact-HEAD format, unit, Unicode, fuzz, vet and race acceptance.


### P7-22 — Record/List/Table conversion slice

- [x] Make Record.FromList preserve known-length lazy list elements and validate duplicate names before returning a Record.
- [x] Stream Record.FromTable directly from its validated iterator; avoid a separate intermediate materialized Table snapshot.
- [x] Preserve cancellation, row-budget accounting, duplicate detection, and iterator close behavior.
- [x] Add tests for lazy field access, successful streaming conversion, and duplicate-name early termination.
- [ ] Review List.FromRecords / Table.FromRecords and conversion semantics against M compatibility cases.
- [ ] Complete exact-HEAD Fuzz, Vet, and Race acceptance.


### P7-23 — Lazy Table.ToRecords conversion

- [x] Return a lazy list from `Table.ToRecords` without opening/materializing the source at construction time.
- [x] Reuse the cached list-generator prefix for repeated index access.
- [x] Recover from transient cancellation/resource-byte failures by reopening the repeatable table iterator and replaying the cached prefix.
- [x] Add tests for lazy opening, incremental access, cached reads, and cancellation recovery.
- [ ] Add full M compatibility coverage for Table.FromRecords columns/missingField/type semantics and Table.ToRecords empty/large/dynamic sources.
- [ ] Complete exact-HEAD format, unit, Unicode, fuzz, vet and race acceptance.


### P7-23 compatibility follow-up

- [x] Update callers/tests to explicitly materialize lazy Table.ToRecords lists with `ListWithContext`.
- [x] Charge row budgets to the consuming EvaluationContext, not the list-construction context.
- [ ] Confirm exact-HEAD full CI including Fuzz, Vet, and Race.


## P7-31 — Table.ToRecords iterator close-error lifecycle

### Delivered in this batch
- [x] Make the lazy Table.ToRecords adapter check and propagate iterator close failures on source errors and end-of-stream.
- [x] Treat cleanup failure as terminal even when the original evaluation error is normally retryable.
- [x] Preserve both the primary execution error and cleanup error through errors.Is/errors.As.
- [x] Add regressions for source-error-plus-close-error and EOF close-error paths, including exactly-once close and no source reopen after terminal cleanup failure.

### Acceptance still required
- [ ] Run gofmt and go test ./... on the exact resulting HEAD.
- [ ] Run Unicode table verification, lexer fuzz campaign, go vet ./..., and go test -race ./....
- [ ] Extend the same cleanup/retry contract audit to Record/List adapters and all Table operator compositions.
- [ ] Confirm exact-HEAD GitHub Actions completion before marking this milestone validated.


## P7-32 — Table.Column lazy-list retry and cleanup acceptance

### Delivered in this batch
- [x] Add lifecycle coverage for `Table.Column` list adapter cancellation followed by successful retry under a fresh consumer context.
- [x] Verify that successful cleanup preserves retryability and reopens the repeatable source exactly once.
- [x] Verify that a close failure during cancellation is joined with the cancellation error, makes the adapter terminal, and prevents source reopen.
- [x] Verify that EOF close failures are surfaced and terminal, with exactly-once source cleanup.

### Acceptance still required
- [ ] Run gofmt and `go test ./...` on the exact resulting HEAD.
- [ ] Run pinned Unicode verification, lexer fuzz, `go vet ./...`, and `go test -race ./...` on the exact resulting HEAD.
- [ ] Audit `Record.FromTable`, `Record.FieldValues`, `Record.FromList`, `ListIterator`, and `Table.FromRecords` for resource ownership and retry/memoization semantics; distinguish resource-owning adapters from pure list cursors.
- [ ] Add M-source integration coverage for conversion retry and terminal failures where the language surface exposes those paths.


## P7-33 — Resumable progress in dynamic List.Skip / List.Range

### Delivered in this batch
- [x] Reproduce a retry bug where cancellation or a byte-budget failure occurs after some dynamic-source items have already been skipped.
- [x] Replace the all-or-nothing `skipped` flag with a monotonic per-item checkpoint in both dynamic `List.Skip` and `List.Range` adapters.
- [x] Preserve the checkpoint when a transient error interrupts the skip phase, so retry resumes from the next unconsumed source item.
- [x] Add regression coverage for both operators: fail after one successful skipped item, retry with a fresh larger-budget context, and verify the output begins at item four and continues with item five.

### Acceptance still required
- [ ] Run gofmt and `go test ./...` on the exact resulting HEAD.
- [ ] Run pinned Unicode verification, lexer fuzz, `go vet ./...`, and `go test -race ./...` on the exact resulting HEAD.
- [ ] Extend interruption/retry tests to other dynamic list adapters and nested compositions; verify no adapter loses or duplicates source progress.
- [ ] Add M-source conformance cases for dynamic list slicing and document the intended retry behavior as a host-runtime guarantee, not a change to M value semantics.


## P7-34 — Nested dynamic-list cancellation recovery

### Delivered in this batch
- [x] Add M-source integration coverage for `List.Transform(List.Skip(dynamic, 3), ...)` and `List.Transform(List.Range(dynamic, 3, 3), ...)`.
- [x] Interrupt source consumption after one successful source item while the nested offset phase is still in progress.
- [x] Retry the same lazy result with a fresh host context and verify exact continuation values and ordering (`104, 105` for Skip; `40, 50` for Range+Transform).
- [x] Exercise cancellation propagation through the composed Transform → Skip/Range → dynamic List generator chain.

### Acceptance still required
- [ ] Run gofmt and `go test ./...` on the exact resulting HEAD.
- [ ] Run pinned Unicode verification, lexer fuzz, `go vet ./...`, and `go test -race ./...` on the exact resulting HEAD.
- [ ] Add concurrent-consumer tests or explicitly document/enforce single-consumer semantics for stateful iterator-backed adapters.
- [ ] Expand interruption tests to additional dynamic List operators and nested combinations.


## P7-35 — Concurrent lazy-list consumer contract

### Delivered in this batch
- [x] Audit the actual synchronization boundary for dynamic lists and mutable iterator cursors.
- [x] Define `ListIterator` as single-consumer; independent iterators may traverse the same immutable dynamic list concurrently.
- [x] Add concurrent indexed-read coverage asserting stable values, ordered cache semantics, and exactly-once source production.
- [x] Add separate-iterator coverage and document the public contract.

### Acceptance still required
- [ ] Run formatting and `go test ./...` on the exact resulting HEAD.
- [ ] Run pinned Unicode verification, lexer fuzz, `go vet ./...`, and `go test -race ./...` on the exact resulting HEAD.
- [ ] Add explicit context-isolation coverage where one consumer is canceled while another independent iterator continues.
- [ ] Audit other stateful lazy adapters (Transform, Zip, Combine, and dynamic slices) for shared mutable cursors and reentrancy.
- [ ] Confirm exact-HEAD GitHub Actions completion before marking this milestone validated.


## P7-36 — Consumer cancellation isolation

### Delivered in this batch
- [x] Correct P7-35's exact-production assertion: indexed reads through the final requested index do not imply an EOF probe.
- [x] Add a same-source, two-iterator cancellation-isolation test.
- [x] Verify the canceled consumer receives `context.Canceled`, while the healthy consumer can read cached prefix and continue generating the suffix without duplicates or missing items.

### Acceptance still required
- [ ] Run formatting and `go test ./...` on the exact resulting HEAD.
- [ ] Run pinned Unicode verification, lexer fuzz, `go vet ./...`, and `go test -race ./...` on the exact resulting HEAD.
- [ ] Add evaluation-budget isolation coverage with two independent consumers sharing one dynamic source.
- [ ] Audit shared mutable cursor ownership in dynamic Transform, Zip, Combine, and slice adapters.
- [ ] Confirm exact-HEAD GitHub Actions completion before accepting P7-36.


## P7-37 — Dynamic-list evaluation-budget isolation

- [x] Verify row-budget failure is consumer-scoped across independent iterators sharing one dynamic source.
- [x] Preserve cached prefix and allow a healthy consumer to continue from the first unconsumed source item.
- [ ] Exercise the same budget interruption through nested M-source Transform composition.
- [ ] Complete Zip/Combine and dynamic adapter budget/cancellation audit.
- [ ] Complete exact-HEAD validation and CI before acceptance.


## P7-38 — TransformMany resumable callback state

- [x] Checkpoint outer and inner values until the callback producing the next output succeeds.
- [x] Use the active consumer context for both iterator levels.
- [x] Cover result-transform row-budget failure and retry at the same output index.
- [ ] Cover collection-transform failure/retry and nested composition.
- [ ] Complete Zip/Combine semantics and lifecycle audit.
- [ ] Complete exact-HEAD validation.

### P7-38 follow-up — collection callback retry

- [x] Add an M-source test where List.TransformMany collectionTransform fails under a constrained row budget after the outer item has been consumed.
- [x] Retry with a fresh context and verify the same outer item is transformed, with no lost or duplicated inner results.
- [ ] Add nested TransformMany/Transform composition coverage and audit Transform's callback checkpoint semantics.
- [ ] Complete exact-HEAD formatting, unit, Unicode, fuzz, vet, and race validation.

## P7-39 — Nested higher-order retry semantics

- [x] Checkpoint dynamic List.Transform inputs until the transform callback succeeds.
- [x] Add an end-to-end M expression combining TransformMany and Transform; prove the second item survives a row-budget failure and retry.
- [x] Verify List.Generate selector retry does not re-run a successful next transition.
- [ ] Add failed-next and condition-failure state-transition tests, including cancellation/deadline recovery.
- [ ] Audit callback side effects and document retry/idempotency expectations for host functions.
- [ ] Complete exact-HEAD formatting, unit, Unicode, fuzz, vet, and race validation.


## P7-40 — Higher-order lazy retry acceptance

- Scope: validate resumable state transitions across nested `List.TransformMany` adapters and every `List.Generate` callback phase.
- Acceptance: M-source integration tests must interrupt after a non-zero successful prefix, retry under a fresh evaluation context, preserve exact output order, and assert that completed state transitions are not repeated.
- Status: implementation/acceptance fixtures committed; exact-HEAD CI pending.


## P7-41 — Streaming List membership search

- [x] Replace eager materialization in List.Contains and List.PositionOf with iterator-based short-circuit traversal.
- [x] Preserve context-aware value equality and error propagation.
- [x] Add M-source/runtime regression tests proving that first-match searches do not force deferred tail items.
- [x] Verify that no-match searches still surface deferred source errors.
- [ ] Run formatting and go test ./... on the exact resulting HEAD.
- [ ] Run pinned Unicode verification, lexer fuzz, go vet ./..., and go test -race ./... on the exact resulting HEAD.
- [ ] Continue the List/Record/Table iterator audit and add compatibility fixtures for optional arguments and comparer/equation-criteria behavior before broad M compatibility claims.


## P7-42 — Streaming List numeric aggregates

- [x] Implement List.Sum and List.Average as incremental iterator folds.
- [x] Preserve exact rational arithmetic, null skipping, empty-list behavior, and indexed type errors.
- [x] Add generated-list tests for fractional results and full iterator consumption.
- [ ] Run formatting and go test ./... on the exact resulting HEAD.
- [ ] Run pinned Unicode verification, lexer fuzz, go vet ./..., and go test -race ./... on the exact resulting HEAD.


## P7-43 — Demand-driven List.Combine and List.Zip

- [x] Flatten Combine through an outer iterator and a resumable current-inner iterator.
- [x] Avoid computing inner dynamic-list lengths before Combine emits values.
- [x] Zip dynamic/finite inputs by requested index and stop at the shortest input.
- [x] Add transient-error recovery and no-over-read regression tests.
- [x] Cover the empty outer list case.
- [ ] Run formatting and go test ./... on the exact resulting HEAD.
- [ ] Run pinned Unicode verification, lexer fuzz, go vet ./..., and go test -race ./... on the exact resulting HEAD.

## P7-44 — Dynamic List filter and distinct streaming

Scope:
- Convert dynamic-source List.RemoveNulls, List.Select, and List.Distinct from eager materialization to incremental generator-backed execution.
- Preserve output order and first-occurrence semantics; checkpoint source items and distinct comparison progress across transient consumer failures.
- Keep finite non-generator behavior unchanged in this batch.

Acceptance:
- [x] Dynamic list construction does not consume the source.
- [x] RemoveNulls emits non-null values on demand.
- [x] Select invokes predicates only when output is requested and retains a pending item until callback success.
- [x] Distinct emits a stable unique prefix and snapshots retained composite values.
- [x] Add tests for prefix demand, stable output, predicate type errors and transient source retry.
- [ ] Run gofmt and go test ./... on the exact final HEAD.
- [ ] Run pinned Unicode verification, lexer fuzz, go vet ./..., and go test -race ./....
- [ ] Confirm exact-HEAD GitHub Actions results before marking accepted.

## P7-45 — Generated-input List.Union

Scope:
- Add demand-driven stable union for generated outer lists and/or generated inner lists.
- Preserve first-occurrence order, structural equality, composite snapshots, and retry-safe state across transient errors.
- Keep all-finite inputs on the existing eager path; leave Intersect/Difference for a separate feature chain.

Acceptance:
- [x] Generated outer/inner sources are not consumed when the union value is constructed.
- [x] Values are emitted in stable first-occurrence order across input lists.
- [x] Pending inner reads and comparison state survive transient failures.
- [x] Tests cover generated inputs, demand boundaries and transient source retry.
- [ ] Run gofmt and go test ./... on the exact final HEAD.
- [ ] Run pinned Unicode verification, lexer fuzz, go vet ./..., and go test -race ./....
- [ ] Confirm exact-HEAD GitHub Actions results before marking accepted.


## P7-46 — Generated-first-input Intersect and Difference

Scope:
- Stream the first input list for Intersect and Difference when it is generator-backed.
- Materialize later membership lists once, since their contents determine whether each first-input candidate is included.
- Preserve stable order, structural equality, de-duplication, composite snapshots and retry-safe cursors.
- Keep all-finite inputs on the existing eager path.

Acceptance:
- [x] Construction does not consume the generated first input.
- [x] Intersect and Difference preserve their existing stable set semantics.
- [x] Transient first-input read failures can be retried without skipping a candidate.
- [x] Later membership lists are materialized once per invocation.
- [ ] Add transient equality-comparison failure coverage for both seen-set and membership scans.
- [ ] Audit dynamic outer lists and generated later membership lists; current implementation still materializes these.
- [ ] Run gofmt and go test ./... on the exact final HEAD.
- [ ] Run pinned Unicode verification, lexer fuzz, go vet ./..., and go test -race ./....
- [ ] Confirm exact-HEAD GitHub Actions results before marking accepted.


## P7-47 — Set-operation equality retry acceptance

Scope:
- Verify retry behavior when context-aware structural equality forces a nested generated list and that nested source fails transiently.
- Cover both membership scans (against later inputs) and duplicate scans (against previously emitted values).

Acceptance:
- [x] Intersect membership comparison resumes after a transient nested generated-list read failure.
- [x] Difference membership comparison resumes after a transient nested generated-list read failure.
- [x] Intersect and Difference duplicate comparisons resume without skipping candidates or emitting duplicates.
- [ ] Run gofmt and go test ./... on exact final HEAD.
- [ ] Run Unicode verification, lexer fuzz, go vet ./..., and go test -race ./....
- [ ] Confirm exact-HEAD GitHub Actions completion.

## P7-48 — Scalar indexes for list set operations

Scope:
- Introduce typed O(1) keys for equality-safe scalar kinds: invalid, null, logical, text and exact rational number.
- Keep List/Record equality on the existing context-aware structural path; preserve retry cursors across transient nested evaluation failures.
- Apply the shared set abstraction to finite and generated Distinct, Union, Intersect and Difference paths without changing stable ordering or snapshot behavior.

Acceptance:
- [x] Scalar keys preserve kind separation and exact rational equality.
- [x] List/Record values use structural equality rather than an unsafe derived hash.
- [x] Structural comparison cursor advances only after a successful comparison.
- [x] Integrate scalar indexing into finite and generated Distinct/Union/Intersect/Difference paths.
- [x] Add scalar, composite, and transient-retry regression tests.
- [x] Add a 10K scalar lookup benchmark (execution and measured results still required).
- [ ] Run gofmt and go test ./... on the exact final HEAD.
- [ ] Run pinned Unicode verification, lexer fuzz, go vet ./..., and go test -race ./....
- [ ] Confirm exact-HEAD GitHub Actions completion before acceptance.

## Follow-up — Combine length metadata and non-forcing skip

- [ ] Propagate known total length through List.Combine when the outer segments and their lengths can be established without forcing deferred segment values.
- [ ] Allow List.Skip to advance over generator-backed Combine segments without forcing values that are discarded.
- [ ] Add regression tests proving a skipped deferred error is not evaluated and large known-length Combine.Count does not enumerate every item.
- [ ] Preserve the existing streaming path for dynamic outer lists and generated inner segments; do not eagerly force later segments merely to compute metadata.

## P7-49 — Known-length concatenation metadata

Scope:
- Add an indexed concatenation representation for strict outer lists whose segments all expose known finite lengths.
- Preserve demand-driven segment element evaluation; expose total length and cumulative segment offsets without materializing elements.
- Let List.Count use metadata and List.Skip use indexed views so skipped elements are not forced.
- Retain the generator-backed fallback for lazy/dynamic outer lists and unknown-length segments.

Acceptance:
- [x] Construct indexed concatenations without forcing segment values.
- [x] Reject unknown lengths and int64 cumulative-length overflow from the fast path.
- [x] Count known-length concatenations without enumerating elements.
- [x] Skip directly over known-length concatenations without evaluating discarded items.
- [x] Preserve generator fallback for unknown-length segments.
- [x] Add regression tests for all above behaviors.
- [ ] Confirm gofmt and go test ./... on exact final HEAD.
- [ ] Confirm Unicode verification, lexer fuzz, vet, and race checks on exact final HEAD.

## P7-50 — Table iterator retry guarantees

- [x] Retain a source row when the shared row budget rejects it after the inner iterator has advanced.
- [x] Preserve the pending row across transient schema-normalization errors.
- [x] Avoid charging the same pending row twice when retrying under the same EvaluationContext.
- [x] Add a retry regression test that verifies the row is not skipped when a fresh context is supplied.
- [ ] Audit fused Filter, Project, Transform, Distinct, Group, and Join iterators for transient callback/comparison errors after source advancement.
- [ ] Add end-to-end Table.Column -> List iterator composition tests with row/byte budgets and retry.
- [ ] Run gofmt, go test ./..., Unicode verification, lexer fuzz, vet, and race detector on the final exact HEAD.


## P7-51 — Fused table filter retry safety

### Scope

Make adjacent Filter → Filter and Project → Filter lazy iterator chains resumable when an M/native predicate returns a transient cancellation, deadline, or evaluation-budget error after the source row has been consumed.

### Acceptance criteria

- [x] Retain the current input row until all predicates for that row have completed.
- [x] Record the first predicate not yet completed; a retry must not re-run earlier successful predicates.
- [x] For Project → Filter, retain the projected record so retry does not repeat projection work or expose removed source columns.
- [x] Add tests that inject a transient error, retry with a fresh evaluation context, and assert exact output order, callback counts and one source traversal.
- [ ] Extend the same checkpoint audit to Filter → Project, AddColumn/TransformColumns, Distinct, Group and Join.
- [ ] Run gofmt, go test ./..., pinned Unicode verification, configured lexer fuzz, go vet and race detection on the exact final HEAD; inspect the corresponding GitHub Actions run.

Status: implementation and regression fixtures committed; acceptance awaits exact-HEAD validation and the remaining operator audit.


### P7-51 follow-up — M-source and close-path coverage

- Added an integration regression that evaluates an M expression using Table.SelectColumns followed by Table.SelectRows with a host predicate that fails transiently once. Retrying the same iterator returns the original first row and invokes the predicate exactly twice.
- Fused Filter and Project → Filter Close methods now clear retained row/projection state before closing upstream, preventing an explicitly closed iterator from retaining pending records.
- The M-source test extends the evidence beyond direct Go adapter tests. Exact-HEAD CI remains the acceptance gate; no local test execution is claimed.

## P7-52 — Streaming Join build recovery

Scope and acceptance:

- [x] Build right-side materialization/index/match tracking into temporary state.
- [x] Publish build state only after all resource charges and key evaluation succeed.
- [x] Keep the iterator retryable after transient budget/cancellation errors during initialization.
- [x] Commit build statistics once after successful initialization.
- [x] Add a regression proving a same-iterator retry with a fresh byte budget returns the first joined row.
- [ ] Audit Join probe candidate comparison and cursor advancement for transient equality errors.
- [ ] Add retry coverage for composite-key comparison and right-side match tracking.
- [ ] Confirm formatting, full unit tests, Unicode verification, lexer fuzz, static analysis and race detection on the exact final HEAD.

Status: implementation and regression committed; acceptance awaits exact-HEAD CI.

## P7-53 — Join probe cursor recovery

- [x] Retain the successfully materialized right-side snapshot when a later index-budget charge fails.
- [x] Retry Join build using the retained snapshot without reopening the consumed right source.
- [x] Retain the current left row while its lazy key is being forced; resume key extraction after transient budget errors.
- [x] Advance the right candidate cursor only after candidate comparison completes successfully.
- [x] Preserve Join state on transient row/byte budget errors and keep terminal cleanup for cancellation/deadline/permanent errors.
- [x] Add regression coverage for build retry across lazy source lifecycles and candidate comparison retry.
- [ ] Confirm formatting, full unit tests, Unicode verification, lexer fuzz, static analysis and race detection on the exact final HEAD.
- [ ] Extend the same checkpoint model to AddColumn/TransformColumns and Group aggregate callbacks.

Status: implementation and regression tests committed; exact-HEAD CI remains the acceptance gate.

P7-54 — Lazy Group budget recovery

- [x] Distinguish retryable byte/row budget exhaustion from permanent Group initialization failures.
- [x] Reset lazy Group initialization state after a retryable budget failure.
- [x] Retry the same iterator with a fresh EvaluationContext and repeatable source traversal.
- [x] Add regression coverage for row-budget failure followed by successful complete consumption.
- [ ] Extend resumable checkpoints to local streaming Group key extraction, lookahead comparison, retained-row charging and aggregation callback progress.
- [ ] Confirm formatting, full unit tests, Unicode verification, lexer fuzz, static analysis and race detection on the exact final HEAD.

Status: implementation and regression committed; exact-HEAD CI pending.


P7-55 — Local Streaming Group checkpointing

- [x] Retain the active group and one lookahead row across retryable failures.
- [x] Resume lazy key extraction at the failed key column.
- [x] Resume key equality at the failed comparison position.
- [x] Preserve completed aggregation callback results and resume at the failed callback.
- [x] Preserve the completed output when output-row budget charging fails.
- [x] Add regression coverage for retained lookahead and non-repeated completed aggregations.
- [ ] Confirm formatting, full unit tests, Unicode verification, lexer fuzz, static analysis and race detection on the exact final HEAD.

Status: implementation and regression tests committed; exact-HEAD CI is the acceptance gate.


P7-56 — Local Streaming Group source retry and lifecycle

- [x] Preserve Group state when the wrapped source iterator returns a retryable budget error.
- [x] Verify retry emits the row and subsequent EOF without skipping source data.
- [x] Release source, schema, keys, aggregations and checkpoint references on Close.
- [x] Add regression coverage for source retry and cleanup.
- [ ] Confirm formatting, full unit tests, Unicode verification, lexer fuzz, static analysis and race detection on the exact final HEAD.

Status: implementation and regression committed; exact-HEAD CI pending.


P7-57 — Local Streaming Group retry-context resource accounting

- [x] Track the EvaluationContext associated with the retained Group checkpoint.
- [x] Re-charge active rows and charged lookahead state when resuming with a fresh context.
- [x] Keep failed re-charges atomic and avoid double-counting cumulative retained-byte statistics.
- [x] Add regression coverage for insufficient and sufficient retry contexts.
- [ ] Confirm formatting, full unit tests, Unicode verification, lexer fuzz, static analysis and race detection on the exact final HEAD.

Status: implementation and regression committed; exact-HEAD CI pending.


## P7-58 — Indexed scalar distinct counting in incremental Group accumulators

Scope:
- Replace linear scalar distinct scans with the shared exact M scalar-key encoding.
- Keep structural M equality for composite values and preserve evaluation-context error propagation.
- Maintain correct mixed-type/null semantics and retained-memory accounting.

Acceptance:
- [x] Index scalar values (including null) without changing M type separation or exact-number equality.
- [x] Keep List/Record values on context-aware semantic equality fallback.
- [x] Preserve distinct cardinality overflow checks.
- [x] Report retained scalar-index and composite-fallback estimates.
- [x] Add duplicate, mixed-type, null and composite regression tests.
- [x] Add a 10K scalar high-cardinality benchmark.
- [ ] Run gofmt and go test ./... on the exact final HEAD.
- [ ] Run go test -race ./..., go vet ./..., pinned Unicode verification and configured lexer fuzz on the exact final HEAD.
- [ ] Confirm exact-HEAD GitHub Actions completion.

Status: implementation and tests committed; validation is pending.


## P7-59 — List cardinality functions

Scope:
- Add `List.Count(list)` and `List.NonNullCount(list)` to the M standard library.
- Preserve lazy semantics: known list length must not force elements; generated lists must be traversed under the supplied EvaluationContext.
- Propagate item-evaluation and resource-budget errors with useful operation/index context.

Acceptance:
- [x] Register both functions in the List module.
- [x] Count null values in List.Count and exclude them in List.NonNullCount.
- [x] Return zero for empty/all-null inputs as appropriate.
- [x] Avoid forcing elements when List.Count can use known length.
- [x] Cover dynamically generated lists and invalid non-list arguments.
- [x] Bump StandardLibraryVersion to 16.
- [ ] Run gofmt and go test ./... on exact final HEAD.
- [ ] Run race, vet, pinned Unicode and lexer fuzz checks on exact final HEAD.
- [ ] Confirm exact-HEAD GitHub Actions completion.

Status: implementation and regression tests committed; validation pending.


## P7-60 — List predicates

Scope:
- Implement `List.IsEmpty(list)` and `List.IsDistinct(list)`.
- Preserve known-length laziness and dynamic-list streaming.
- Ensure distinctness checks short-circuit on the first duplicate and use the runtime's M structural equality semantics.

Acceptance:
- [x] Register both public List intrinsics.
- [x] Validate list arguments.
- [x] Avoid forcing known-length elements in IsEmpty.
- [x] Stop generated-list distinctness evaluation on the first duplicate.
- [x] Cover scalar, Null, List and Record equality cases.
- [x] Increment StandardLibraryVersion to 17.
- [ ] Run gofmt and go test ./... on exact final HEAD.
- [ ] Run race, vet, pinned Unicode and lexer fuzz checks on exact final HEAD.
- [ ] Confirm exact-HEAD GitHub Actions completion.

Status: implementation and regression tests committed; validation pending.


## P7-61 — List.Buffer shallow snapshot

Scope:
- Implement `List.Buffer(list)` as a shallow eager snapshot of the outer list.
- Consume lazy/generated sources under the caller's EvaluationContext, preserving cancellation, evaluation errors, and resource limits.
- Return a repeatable eager list without re-entering the source.

Acceptance:
- [x] Register List.Buffer in the List module.
- [x] Validate non-list inputs.
- [x] Force each outer item as it is buffered and preserve nested values shallowly.
- [x] Propagate indexed source failures and apply the runtime allocation ceiling.
- [x] Cover empty, mixed, lazy-thunk, generated-source, and repeat-read behavior.
- [x] Increment StandardLibraryVersion to 18.
- [ ] Run gofmt and go test ./... on exact final HEAD.
- [ ] Run race, vet, pinned Unicode and lexer fuzz checks on exact final HEAD.
- [ ] Confirm exact-HEAD GitHub Actions completion.

Status: implementation and regression tests committed; validation pending.


## P7-62 — List.FirstN / List.LastN condition overloads

Scope:
- Support the M count-or-condition argument shape for List.FirstN and List.LastN.
- Keep numeric count behavior intact.
- Make FirstN predicate mode lazy and resumable; implement LastN suffix selection by reverse scan.

Acceptance:
- [x] Preserve numeric overload behavior.
- [x] Add lazy FirstN predicate path with early termination.
- [x] Retain pending FirstN source item across transient predicate errors.
- [x] Add LastN reverse suffix scan and dynamic-length handling.
- [x] Test empty/all-true/all-false/mixed predicates, laziness, retry, type errors and thrown errors.
- [x] Increment StandardLibraryVersion from 18 to 19.
- [ ] Run gofmt and go test ./... on exact final HEAD.
- [ ] Run race, vet, Unicode and lexer fuzz checks on exact final HEAD.
- [ ] Confirm exact-HEAD GitHub Actions completion.

Status: implementation and regression tests committed; validation pending.


## P7-63 — List.MaxN / List.MinN top-N selection

Scope:
- Add greatest-N and least-N list selection with ordered results.
- Keep selection memory bounded by requested N rather than input length.
- Support an optional M comparison function with three-way integer results.

Acceptance:
- [x] Add List.MaxN and List.MinN registrations.
- [x] Preserve stable encounter order for ties.
- [x] Support default numeric/text/logical/null comparison and custom comparison criteria.
- [x] Return immediately for count zero without forcing a dynamic source.
- [x] Propagate source and comparator errors with item context.
- [x] Add top-N, edge-case, invalid-argument, custom-comparator and laziness tests.
- [x] Increment StandardLibraryVersion from 19 to 20.
- [ ] Run race, vet, Unicode and lexer fuzz checks on exact final HEAD.
- [ ] Confirm exact-HEAD GitHub Actions completion.

Status: implementation and regression tests committed; validation pending.


## P7-64 — List extrema and MaxN/MinN overload conformance

Scope:
- Add List.Max and List.Min.
- Align List.MaxN and List.MinN with M countOrCondition, comparisonCriteria and includeNulls semantics.
- Use one-argument comparison key selectors and evaluate each selector once per candidate.

Acceptance:
- [x] Register List.Max and List.Min with optional defaults and includeNulls.
- [x] Correct MaxN/MinN comparisonCriteria to unary key selectors.
- [x] Support numeric count, predicate prefix and null single-item forms.
- [x] Apply includeNulls default true and filtering behavior.
- [x] Cover extrema, selectors, predicates, null filtering and invalid inputs.
- [x] Increment StandardLibraryVersion from 20 to 21.
- [ ] Run gofmt and go test ./... on exact final HEAD.
- [ ] Run race, vet, Unicode and lexer fuzz checks on exact final HEAD.
- [ ] Confirm exact-HEAD GitHub Actions completion.

Status: implementation and regression tests committed; validation pending.


### P7-65 — List.Sort completion slice
Implement stable list ordering across default comparisons, key selectors, explicit order pairs and binary three-way comparers. Follow-up compatibility work: culture-sensitive comparison, temporal values, and comparison semantics shared with Table.Sort.


### P7-66 — Shared scalar ordering
Unify List and Table default sort/extrema comparison for supported scalar values while keeping relational operator semantics separate. Add cancellation and diagnostic context to Table.Sort and cover null/logical ordering.


### P7-67 — Value.Compare interoperability
Expose the runtime's common scalar ordering as `Value.Compare` so M programs can supply a compatible three-way comparer to sorting functions. Preserve strict separation from relational operators. Follow-up: temporal types, culture-sensitive text comparison, and full Table.Sort comparison-criteria conformance.


## P7-68 — List logical aggregation

Scope:
- Implement M List.AllTrue and List.AnyTrue as incremental, short-circuiting consumers.
- Preserve empty-list identity, item-level type validation, and active EvaluationContext propagation.

Acceptance:
- [x] Register both functions in the List module.
- [x] Return true for empty AllTrue and false for empty AnyTrue.
- [x] Stop at the first false for AllTrue and first true for AnyTrue.
- [x] Propagate generated-source errors with item context.
- [x] Reject non-logical values when demanded.
- [x] Add source-level and generated-list short-circuit regression tests.
- [x] Increment StandardLibraryVersion to 24.
- [ ] Run gofmt and go test ./... on exact final HEAD.
- [ ] Run go test -race ./..., go vet ./..., pinned Unicode verification and configured lexer fuzz.
- [ ] Confirm exact-HEAD GitHub Actions completion.

Status: implementation and regression tests committed; validation pending.


## P7-69 — Table.FromList baseline conversion

Scope:
- Add the no-splitter Table.FromList path, preserving each list item as one row value.
- Support default and explicit single-column names, null cells, empty inputs, and active evaluation-context errors/budgets.
- Reject unsupported custom splitters and multi-column schemas explicitly until the Splitter module and full splitting contract exist.

Acceptance:
- [x] Register Table.FromList with its optional argument shape.
- [x] Convert finite list items into validated one-column table rows.
- [x] Preserve nulls and support default Column1 plus explicit single-column names.
- [x] Cover empty input, wrong input type, invalid column declarations and unsupported splitter behavior.
- [x] Increment StandardLibraryVersion to 25.
- [ ] Run gofmt and go test ./... on exact final HEAD.
- [ ] Run go test -race ./..., go vet ./..., pinned Unicode verification and configured lexer fuzz.
- [ ] Confirm exact-HEAD GitHub Actions completion.

Status: implementation and regression tests committed; exact-HEAD validation pending.


## P7-70 — Splitter callback and multi-column Table.FromList

Scope:
- Add Splitter.SplitByNothing as a standard-library function returning a one-item-list splitter.
- Invoke M splitter functions for each Table.FromList source item.
- Support inferred ColumnN names and explicit multi-column name lists.
- Validate splitter output kind, row width, names, callback errors and evaluation-context propagation.

Acceptance:
- [x] Register Splitter module and Splitter.SplitByNothing.
- [x] Invoke M lambdas and standard-library splitter values from Table.FromList.
- [x] Infer ColumnN names and support explicit multi-column schemas.
- [x] Add regression coverage for invalid outputs, width mismatches, duplicate names and null values.
- [ ] Run gofmt and go test ./... on exact final HEAD.
- [ ] Run go test -race ./..., go vet ./..., pinned Unicode verification and configured lexer fuzz.
- [ ] Confirm exact-HEAD GitHub Actions completion.

Status: implementation and source-level tests committed; exact-HEAD validation pending.


## P7-71 — Delimiter splitter feature chain

Scope:
- Repair the two Runtime compile errors found in the P7-70 exact-HEAD CI run.
- Implement delimiter-based splitter factories and integrate them through the existing Table.FromList callback contract.
- Support CSV quoting, doubled quote escapes, QuoteStyle.None, multi-character delimiters and empty-field preservation.

Acceptance:
- [x] Repair invalid ListValue calls in SplitByNothing and Table.FromList.
- [x] Register Splitter.SplitByDelimiter and Splitter.SplitTextByDelimiter.
- [x] Register QuoteStyle.Csv and QuoteStyle.None.
- [x] Add M-source tests for quoted fields, escaped quotes, adjacent/trailing empty fields, multi-character delimiters, errors and Table.FromList integration.
- [ ] Run gofmt and go test ./... on exact final HEAD.
- [ ] Run go test -race ./..., go vet ./..., pinned Unicode verification and configured lexer fuzz.
- [ ] Confirm exact-HEAD GitHub Actions completion.

Status: implementation and regression fixtures committed; exact-HEAD validation pending.


## P7-72 — Table/list conversion and row-shape compatibility

Scope:
- Implement Table.ToList with optional row combiner and iterator-safe traversal.
- Add Combiner.CombineTextByDelimiter and CSV/literal quote-style behavior.
- Complete Table.FromList default splitter, column count, missing-value padding and ExtraValues handling.

Acceptance:
- [x] Register Table.ToList and preserve schema column order.
- [x] Support custom M combiner functions and default comma/CSV text combination.
- [x] Register Combiner.CombineTextByDelimiter with QuoteStyle.Csv/None.
- [x] Implement Table.FromList default comma splitter for text items.
- [x] Support integer column count, default padding and ExtraValues.List/Error/Ignore.
- [x] Add M-source regression tests for round trips, custom callbacks, defaults and error cases.
- [ ] Run go test ./... to completion on exact final HEAD.
- [ ] Run go test -race ./..., go vet ./..., pinned Unicode verification and configured lexer fuzz.
- [ ] Confirm exact-HEAD GitHub Actions completion.

Status: implementation and source-level tests committed; full validation pending.


## P7-73 — Table row/column conversion chain

Scope:
- Add the row-oriented and column-oriented table conversion functions as a complete bidirectional feature chain.
- Preserve schema order, row order, explicit schema validation, null padding, empty table behavior, and iterator/context error propagation.
- Cover round-trip behavior between nested row lists, nested column lists, and table values.

Acceptance:
- [x] Register Table.ToRows and Table.ToColumns.
- [x] Register Table.FromRows and Table.FromColumns.
- [x] Support inferred ColumnN names and optional name-list/table-type schemas.
- [x] Pad shorter FromColumns inputs with null and validate explicit schemas.
- [x] Reject invalid row shapes, inconsistent row widths, and schema-width mismatches.
- [x] Add round-trip, empty-shape, ragged-column, and invalid-input M-source tests.
- [ ] Run gofmt and go test ./... to completion on exact final HEAD.
- [ ] Run go test -race ./..., go vet ./..., pinned Unicode verification and configured lexer fuzz.
- [ ] Confirm exact-HEAD GitHub Actions completion.

Status: implementation and source-level regression tests committed; full validation pending.


## P7-74 — Typed table constructor validation and CI repair

Scope:
- Repair the exact-HEAD Table.ToColumns compilation failure detected by CI.
- Verify that FromRows and FromColumns preserve structural table types, field optionality, and declared column constraints.
- Ensure empty typed tables retain schema metadata and invalid values fail at construction.

Acceptance:
- [x] Rename the shadowing Table.ToColumns local variable.
- [x] Add typed FromRows and FromColumns source-level tests.
- [x] Cover optional fields, padded nulls, empty typed tables, and invalid typed values.
- [ ] Run gofmt and go test ./... to completion on exact final HEAD.
- [ ] Run go test -race ./..., go vet ./..., pinned Unicode verification and configured lexer fuzz.
- [ ] Confirm exact-HEAD GitHub Actions completion.

Status: source and regression tests prepared; exact-HEAD validation pending.


## P7-75 — Table schema inspection

Implement and validate schema-only metadata operations. Acceptance includes typed and untyped columns, missing names, exact type matching, empty tables, lazy source non-consumption, stable metadata shape, and runtime documentation. Provider-specific precision/length metadata remains deferred until connector metadata is represented in the table schema model.


## P7-76 — Culture-aware numeric conversion

Scope:
- Implement culture-sensitive text-to-number conversion in the existing lazy Table.TransformColumnTypes pipeline.
- Validate supported culture identifiers and grouping separators before opening source iterators.
- Preserve exact rational numeric values and row/column error context.
- Keep temporal types explicitly deferred until the runtime has proper date/time/datetime/datetimezone/duration value representations.

Acceptance:
- [x] Culture-aware decimal-dot and decimal-comma numeric parsing.
- [x] Grouping validation and unsupported-culture errors.
- [x] M-source integration test with a lazy source and de-DE.
- [x] Verify planning does not open the source and materialization opens it once.
- [ ] Full exact-HEAD CI, race, vet, fuzz and Unicode checks.


### P4 runtime safety follow-up

- [x] Shared evaluator depth budget (default 512 nested evaluator frames)
- [x] Deterministic depth-limit error and cancellation check at evaluator entry
- [x] Regression coverage for deep ASTs and depth-counter cleanup
- [ ] Validate the complete repository test suite on a functioning GitHub Actions runner


### P4 runtime execution-budget API

- [x] Public constructor for configuring shared row, byte, and depth limits
- [x] Default fallback for non-positive limits
- [x] Recursive M closure integration test proving the budget is shared across calls
- [ ] Run unit, race, vet, fuzz, and Unicode verification on a functioning CI runner


### P4 list iterator execution-budget propagation

Scope:
- Apply the shared row budget consistently to finite, lazy, and dynamically generated list traversal.
- Preserve list cursor state when the active context rejects a row so callers can retry with a fresh context.

Acceptance:
- [x] Charge one row for each successfully delivered list item.
- [x] Reject traversal at the configured shared row limit.
- [x] Keep the iterator index unchanged on budget failure and allow retry with a new context.
- [x] Add regression tests for budget exhaustion and retry behavior.
- [ ] Run `go test ./...`, race, vet, fuzz, and Unicode checks on a functioning runner.


### P4 generated-list length budget enforcement

- [x] Route dynamic `ListLengthWithContext` through the shared `ListIterator` row budget.
- [x] Avoid charging EOF probes as data rows.
- [x] Preserve generated-item memoization when a row-budget charge fails and allow retry under a fresh context.
- [x] Cover exact row accounting, exhaustion, retry, and generator call counts.
- [ ] Validate with full exact-HEAD unit, race, vet, fuzz, and Unicode CI.


### P4 repeat-constructor execution-budget enforcement

- [x] Make List.Repeat reserve logical rows and an estimated backing-slice byte cost before allocation.
- [x] Make Text.Repeat reserve its exact UTF-8 output byte count before allocation.
- [x] Preserve M intrinsic signatures and wrap shared budget errors with function context.
- [x] Add row-limit, byte-limit, exact-accounting, and zero-output regression tests.
- [ ] Validate exact HEAD with go test ./..., race, vet, fuzz, and Unicode checks on a functioning runner.


### P4 eager conversion allocation budgets

- [x] Charge List.Buffer's independent copied Value storage before appending each item.
- [x] Reserve estimated row and field storage for Table.FromRows and Table.FromColumns before output allocation.
- [x] Reserve Table.FromList output storage incrementally after splitter width is known.
- [x] Cover conversion byte-budget exhaustion and non-partial reservation behavior.
- [ ] Validate exact HEAD with `go test ./...`, race, vet, fuzz, and Unicode checks on a functioning runner.


### P4 table conversion output budget coverage

- [x] Ensure package/import structure is valid in the table conversion implementation.
- [x] Reserve Table.FromRows and Table.FromColumns output storage before record allocation.
- [x] Reserve Table.ToRows, Table.ToColumns, and Table.ToList output storage incrementally.
- [x] Add insufficient-byte-budget regression coverage for all three Table.To paths.
- [ ] Validate exact HEAD with go test ./..., race, vet, fuzz, and Unicode checks on a functioning runner.


### P4 native invocation cancellation propagation

- [x] Check host cancellation before eager native callbacks.
- [x] Check host cancellation before lazy native callbacks.
- [x] Preserve the legacy NativeImplementation signature and add canceled-context regression tests.
- [ ] Validate exact HEAD with `go test ./...` and race tests on a functioning runner.


### P4 list range/split allocation budgets

- [x] Reserve output backing storage before List.InsertRange allocation.
- [x] Reserve output backing storage before List.RemoveRange allocation.
- [x] Reserve output backing storage before List.ReplaceRange allocation.
- [x] Account for copied page elements and the outer slice in List.Split.
- [x] Add byte-budget exhaustion regression tests.
- [ ] Validate exact HEAD with go test ./..., race, vet, fuzz, and Unicode checks on a functioning runner.


### P4 list output copy accounting

- [x] Include intermediate and ListValue-copied Value slices in List range operation byte estimates.
- [x] Include page-item copies and both outer page slices in List.Split estimates.
- [x] Update byte-limit regression thresholds to detect under-accounting.
- [ ] Run exact-HEAD tests on a functioning CI runner.


### P4 List.IsEmpty iterator accounting and standard-library registration integrity

- [x] Keep a single authoritative List.Generate implementation and remove duplicate registration.
- [x] Keep StandardLibraryVersion aligned with the actual public intrinsic inventory.
- [x] Route dynamic List.IsEmpty probes through ListIterator.NextWithContext.
- [x] Add dynamic-list budget, retry, short-circuit and standard-library installation regression tests.
- [ ] Run go test ./..., go test -race ./..., go vet ./... and exact-HEAD GitHub Actions on an available runner.


### P7-96 List.Zip iterator correctness

- [x] Use independent budget-aware ListIterator cursors for each input list.
- [x] Preserve partially assembled rows across transient failures.
- [x] Stop at the shortest known finite input without over-reading dynamic peers.
- [x] Account for temporary and result row allocations.
- [x] Add source-production, retry, shortest-input and budget regression tests.
- [ ] Validate exact HEAD with unit, race, vet, fuzz and Unicode checks on an available runner.


### P7-97 Table.TransformColumnNames

- [x] Register the M intrinsic with its optional options parameter.
- [x] Apply the name-generator callback to declared schema columns and validate text, non-empty and unique names.
- [x] Preserve column type and optionality metadata.
- [x] Keep source row traversal lazy/repeatable and expose plan metadata.
- [x] Add integration tests for M callbacks, schema, laziness, repeated traversal and invalid outputs.
- [ ] Implement comparer and MaxLength option semantics.
- [ ] Validate exact HEAD with unit, race, vet, fuzz and Unicode checks on a functioning runner.


### P7-98 Table.FillDown

- [x] Register `Table.FillDown(table, columns)` in the standard library.
- [x] Validate non-empty, unique, existing selected columns.
- [x] Implement per-iterator fill state with lazy, repeatable row traversal.
- [x] Preserve table schema and expose the FillDown execution-plan node.
- [x] Add M-source, invalid-input, laziness and repeated-traversal tests.
- [ ] Validate exact HEAD with `go test ./...`, race, vet, fuzz and Unicode checks on a functioning runner.


### P7-99 Table.ExpandRecordColumn

- [x] Register `Table.ExpandRecordColumn(table, column, fieldNames, optional newColumnNames)`.
- [x] Expand selected record fields in place while preserving unaffected column order.
- [x] Support null records, custom output names and collision/missing-field validation.
- [x] Keep row production lazy and repeatable; expose execution-plan metadata.
- [x] Add M-source, invalid-input, null-value and lazy traversal regression tests.
- [ ] Validate exact HEAD with `go test ./...`, race, vet, fuzz and Unicode checks on a functioning runner.


### P7-100 Table.ExpandListColumn

- [x] Register `Table.ExpandListColumn(table, column)`.
- [x] Expand list elements into repeated rows while preserving the remaining row fields.
- [x] Define empty-list and null-cell behavior and reject other cell types.
- [x] Preserve pending source rows/list items across transient errors and budget retries.
- [x] Add M-source, invalid-input, laziness and repeated-traversal regression tests.
- [ ] Validate exact HEAD with `go test ./...`, race, vet, fuzz and Unicode checks on a functioning runner.


### P7-101 Table.FillUp

- [x] Register `Table.FillUp(table, columns)`.
- [x] Fill nulls from the next non-null value independently per selected column.
- [x] Preserve leading/trailing null semantics and original row order.
- [x] Implement lazy planning with per-traversal buffering, row/retained-byte budget charging, and retry-safe pending-row/reverse progress.
- [x] Add M-source, invalid-input, lazy and repeatability regression tests.
- [ ] Validate exact HEAD with `go test ./...`, race, vet, fuzz and Unicode checks on a functioning runner.


### P7-102 TransformColumnNames options

- [x] Support optional `MaxLength` and `Comparer` options.
- [x] Validate option record, positive length and comparer function shape.
- [x] Apply truncation before duplicate-name detection.
- [x] Add ordinal and ordinal-ignore-case comparer functions.
- [x] Add Unicode, collision and invalid-option tests.
- [x] Add a composed FillDown/FillUp/ExpandListColumn/TransformColumnNames pipeline test.
- [ ] Validate exact HEAD with Go tests, race, vet and fuzzing on an available runner.


### P7-103 Header transformations and nested record types

- [x] Implement `Table.PromoteHeaders` and `Table.DemoteHeaders`.
- [x] Support PromoteAllScalars and culture-aware numeric header formatting.
- [x] Preserve repeatability and defer header skipping to each traversal context.
- [x] Preserve nested record field types during ExpandRecordColumn.
- [x] Add regression tests for headers, culture, duplicate names, lazy traversal and type metadata.
- [ ] Validate exact HEAD with `go test ./...`, race, vet and fuzzing on a functioning runner.

- [x] Preserve pending rows across transient failures in both header adapters and execute per-traversal header skipping in the active evaluation context.
- [x] Add PromoteHeaders → TransformColumnTypes integration coverage and repeated DemoteHeaders traversal coverage.


### P7-104 Table.Combine retry safety

- [x] Retain the current input row until field extraction and output record construction succeed.
- [x] Release pending row state on successful emission and iterator close.
- [ ] Add an executable transient lazy-record failure/retry regression once a deterministic test fixture for recoverable record-field evaluation is available.
- [ ] Validate exact HEAD with Go tests, race, vet and fuzzing on a functioning runner.


### P7-105 Table.Combine explicit table-type schema

- [x] Accept either a column-name list or a semantic table type as the optional columns argument.
- [x] Preserve declared schema order and semantic field types.
- [x] Mark fields optional when any input table omits them; retain null-fill behavior.
- [x] Add tests for explicit schema projection and metadata.
- [ ] Validate exact HEAD with go test ./..., race, vet and fuzzing on a functioning runner.

## Table runtime continuation — 2026-12-03

### P7-115 — Equation criteria and comparer semantics

- [x] Distinguish unary key-selector functions from binary logical-comparer functions using declared callable arity.
- [x] Invoke unary selectors on both source and lookup records and compare returned values with M structural equality under the active evaluation context.
- [x] Preserve binary comparer invocation and require a logical result.
- [x] Reject unsupported function arities with explicit diagnostics.
- [x] Add M-source coverage for Contains, ContainsAny, ContainsAll, RemoveMatchingRows and ReplaceMatchingRows key-selector paths, plus binary Contains and invalid arities.
- [ ] Add broader compatibility cases for nulls, nested records/lists, exact-rational equivalence, missing columns, duplicate criteria, callback errors and comparer use in matching-row operators.
- [ ] Verify cancellation, deadline, row/byte budgets, iterator-close errors and source immutability across the supported function forms.
- [ ] Run gofmt, go test ./..., go test -race ./..., go vet ./..., the configured fuzz campaign and exact-HEAD CI.

The current implementation is a partial P7-115 increment, not task acceptance. Keep StandardLibraryVersion at 68 because the intrinsic inventory has not changed.


### P7-116 — Table.Pivot resource and cancellation hardening

- [x] Reserve deterministic byte budget for pivot output-name/index metadata before allocating maps and slices.
- [x] Check cancellation during pivot schema preparation and output assembly.
- [x] Charge temporary aggregation callback list containers before invoking callbacks.
- [x] Add budget and cancellation regression cases.
- [ ] Validate aggregation argument and group-state estimates against the shared table resource accounting conventions.
- [ ] Run exact-HEAD formatting, tests, race tests, vet and CI.


### P7-117 — Lazy Table operator lifecycle matrix

- [x] Add a shared lifecycle matrix for SelectRows, AddColumn, TransformColumns and Distinct.
- [x] Verify pipeline construction remains lazy and source iterators open only on consumption.
- [x] Verify early close propagates upstream and each source iterator is closed exactly once.
- [x] Verify a second traversal opens a fresh source iterator and yields the complete expected row count.
- [x] Verify source row values remain unchanged after repeated pipeline consumption.
- [x] Verify upstream close errors remain observable through a lazy operator wrapper.
- [ ] Extend the matrix to all remaining lazy adapters and grouped/partitioned pipelines.
- [ ] Run exact-HEAD gofmt, go test ./..., go test -race ./..., go vet ./..., configured fuzzing and CI; investigate why the previous runner failed without exposing logs.

 
## P7-118 — Extended lazy Table lifecycle acceptance

- Expand the lifecycle matrix beyond row-wise transforms to window/removal, reverse, streaming grouping, and deferred global grouping.
- Verify lazy construction, early Close, exactly-once upstream cleanup, independent repeat traversals, and blocking-operator source-close error propagation.
- Acceptance: exact-HEAD gofmt, go test ./..., race, vet, and CI; add cancellation and transient-budget retry cases where the adapter contract permits resumption.
- Status: implementation and regression cases added; exact-HEAD validation pending.


## P7-119 — Join probe lifecycle acceptance

- Extend JoinLazy tests to cover probe-side lazy factory semantics, early close before first output, exactly-once source cleanup, repeated traversals, and close-error propagation.
- Keep the existing retryable build-index and candidate-comparison checkpoints intact; validate that public iterator wrappers preserve those semantics.
- Acceptance: exact-HEAD formatting, go test ./..., race, vet, and CI. Status: regression coverage committed; exact-HEAD validation pending.


## P7-120 — Stable terminal error and cleanup-error replay

- Audit the shared validating iterator's terminal protocol and preserve the complete failure result after cleanup.
- Verify that a read/validation error and a simultaneous upstream Close error both remain observable on subsequent Next calls; Close must remain idempotent.
- Acceptance: targeted regression, gofmt, go test ./..., race, vet, configured fuzzing, and exact-HEAD CI.
- Status: implementation and regression test committed; hosted validation pending.


## P7-121 — Validation failure cleanup replay

- Exercise the shared validating iterator's terminal-error contract for both upstream read failures and downstream row/schema validation failures.
- Assert stable error replay and exactly-once source cleanup when validation and Close both fail.
- Acceptance: exact-HEAD gofmt, go test ./..., race, vet, configured fuzzing, and CI. Status: regression coverage added; hosted validation pending.


## P7-122 — Validating iterator protocol and error/value boundary

- Scope: enforce the TableRowIterator contract at the validating boundary and make terminal/cleanup behavior stable across repeated calls.
- Acceptance: errors never expose a row; EOF and explicit close are idempotent; cleanup failures are replayed consistently; close-before-read and repeated EOF are covered.
- Status: implementation and regression tests committed; exact-HEAD test/race/vet/CI validation pending.


## P7-123 — Join-to-relational pipeline composition

- Scope: exercise JoinLazy as an upstream source for filtering, projection and distinct operators.
- Acceptance: construction remains lazy; early close releases the probe source exactly once; repeat traversal opens a fresh source and yields the complete ordered, deduplicated result.
- Status: acceptance test added; exact-HEAD validation pending.


## P7-124 — Join/group/filter/project composition

- [x] Compose JoinLazy with GroupLocalStreaming and downstream row filtering and projection.
- [x] Verify aggregation output is visible to the filter and output ordering is stable.
- [x] Verify early consumer close releases both join inputs exactly once.
- [x] Verify a second traversal reopens both inputs and yields the complete expected result.
- [ ] Extend composed pipelines with aggregation callback failures, transient budget retry and cleanup-error replay.
- [ ] Run exact-HEAD gofmt, go test ./..., race, vet, fuzz and CI on a functioning runner.
- Status: regression coverage committed; exact-HEAD validation pending.


## P7-191 — Fused iterator source-integrity repair

Before extending the fused iterator optimization, keep `runtime/table_pipeline_fusion.go` structurally sound and preserve its two distinct operator orders. The exact-HEAD source was repaired by removing malformed splice fragments and a duplicated implementation block. Treat this as a prerequisite repair only; do not increase compatibility progress. Require exact-HEAD gofmt, full tests, pinned Unicode verification, the configured lexer fuzz campaign, vet, race tests, and Actions before accepting the repair. Once validated, resume the differential matrix against ordinary iterator composition, including permanent source errors, close-error identity, cancellation at stage boundaries, and EOF cleanup.


## P7-192 — Fused iterator EOF cleanup

Treat normal EOF as a terminal lifecycle transition for fused Table iterators: release pending projection/distinct state, close upstream exactly once, return and cache any upstream close error, and make subsequent Next/Close calls deterministic. Preserve retry behavior for transient errors. Validate both operator orders and compare lifecycle behavior with the unfused iterator composition.


## P7-193 — Fused iterator source-error contract

For both fused operator orders, test permanent source errors, combined source/Close errors, terminal error replay, and exactly-once cleanup. Separately test transient source errors: do not close the source, retain the ability to retry with a fresh evaluation context, and close exactly once when the consumer later closes the iterator. Follow with cancellation at each fused stage boundary and differential comparison to unfused operators.


## P7-194 — Cancellation between fused stages

Test cancellation after a fused stage has committed but before the next stage completes. The source row and stage cursor must remain stable, committed predicates must not be repeated, and retry with a fresh EvaluationContext must produce the same row as unfused composition. Extend coverage to both Project → Filter → Distinct and Filter → Project → Distinct, including cancellation during projection and distinct-key construction.


## P7-195 — Project-first cancellation boundary

Verify cancellation after Project and Filter have committed but while Distinct is constructing its key. The projected row must remain pending, completed predicates must not be replayed, and retry with a fresh EvaluationContext must complete exactly once. Extend the same contract to nested/lazy key values and compare the result and lifecycle against the unfused composition.

## P7-196 — Fused Distinct fallback budget retry

Cover the transient byte-budget failure path for composite Distinct keys in both fused operator orders. Preserve the current projected row and committed filter result across retry with a fresh context. Next compare the same behavior against unfused operators and inspect resource/statistics parity.

## P7-197 — Fused/composed lifecycle differential matrix

Compare both fused operator orders with their unfused Project/Filter/Distinct compositions on identical fixtures. Assert full output equality, first-occurrence ordering, predicate call counts, source read counts, and exactly-once source cleanup. Keep EOF close semantics explicit: fused operators close on EOF, while the unfused composition is explicitly closed by its owner. Do not claim transient-failure parity until each wrapper's retry contract is independently established.


## P7-198 — Fused Distinct operator-statistics semantics

Pin down operator counters for both fused execution orders. Verify Filter input/evaluation/accepted/rejected counts, Distinct input/unique/duplicate counts, and the order-sensitive Project input/output counts. Follow with hash-index and fallback-retention byte-accounting checks, especially across transient budget retries.


## P7-199 — Distinct fallback retry accounting

Verify that a failed resource-budget charge does not leak into execution statistics and that a later successful retry accounts the retained entry exactly once. Extend the same audit to hashable keys, repeated duplicates, and fallback equality comparisons; keep deterministic estimates distinct from actual heap measurements.


## P7-200 — Distinct hashable-key accounting

Verify fixed index initialization and per-unique-key entry estimates, prove duplicate keys do not allocate or charge another entry, and check accounting through budget failure/retry. Follow with fallback duplicate comparison tests and document the current limits of comparison-work instrumentation.


## P7-265 — Concurrent thunk cancellation handoff

- Verify that a context-canceled owner does not poison a memoizing thunk.
- Verify that a healthy waiter can take over the pending computation and publish the memoized value.
- Keep owner cancellation, waiter cancellation, byte/row/depth budget failures, and permanent source failures as distinct regression contracts.
- Acceptance requires exact-HEAD formatting, unit tests, race tests, vet, and configured lexer fuzz validation.


## P7-266 — Deterministic thunk waiter fixtures

- Remove fixed sleeps from concurrent thunk waiter tests.
- Use a context wrapper implementing the optional AfterFunc hook to signal that Force has registered its cancellation wake-up immediately before waiting.
- Assert cancellation and takeover only after this synchronization point; retain bounded timeouts for deadlock detection.


## P7-267 — Multi-waiter Thunk takeover

- Exercise one active owner and a dozen independent waiting callers against a transient resource-budget failure.
- Synchronize each waiter on the cancellation wake-up registration before releasing the owner; avoid fixed sleeps.
- Require exactly one takeover evaluation, identical successful outcomes for all waiters, stable memoization, and bounded deadlock detection.


## P7-268 — Concurrent Thunk panic propagation

- Start one evaluator and twelve independent waiters, synchronize all waiters on the condition-variable wait registration, then panic the owner.
- Require the recovered panic error to be memoized and shared by identity with every waiter and subsequent Force calls.
- Assert exactly one evaluator invocation, no false zero-value success, and bounded deadlock detection. Keep panic semantics separate from retryable context/resource errors.


## P7-269 — Multi-waiter cancellation isolation

- Start twelve independent callers waiting on one active Thunk owner; synchronize every caller on the wait-registration hook.
- Cancel half of the waiters before the owner returns a transient depth-budget failure. Require those callers to return `context.Canceled` without poisoning the thunk.
- Require remaining callers to coordinate exactly one takeover, receive the shared memoized result, and complete without deadlock.


## P7-270 — Thunk state-machine transition matrix

- Pin the legal transitions for success, permanent source error, recovered panic, and retryable context/resource failure.
- Assert Pending → Evaluated, Pending → Failed, and Pending → Pending → Evaluated transitions directly, including memoization identity and evaluator invocation counts.
- Keep this matrix as the acceptance baseline before adding nested lazy-value concurrency scenarios.


## P7-271 — Lazy Record concurrency and demand semantics

- Concurrent callers requesting the same lazy field must share one underlying Thunk evaluation and observe the same result.
- Looking up one field must not force unrelated fields; looking up a missing field must not force any field.
- Add bounded completion checks and exact evaluator invocation assertions. Follow with cross-field and recursive dependency tests before changing production semantics.


## P7-272 — Lazy List concurrent element access

- Concurrent requests for one lazy list index must share one element Thunk evaluation.
- Distinct indices must remain independently lazy; requesting one index must not force neighboring elements.
- Use deterministic waiter synchronization, bounded completion, and evaluator call-count assertions.


## P7-273 — Cross-Section dependency graph validation

- Verify that forward references across multiple Sections resolve after the complete program scope has been assembled.
- Verify that cross-Section mutual recursion is detected when demanded, without eagerly evaluating members during program initialization.
- Reject duplicate Section names deterministically.


## P7-274 — Cross-Section failure and transient retry semantics

- Verify permanent dependency failures propagate to the requesting exported member and are memoized across later reads.
- Verify transient host-context failures do not poison intermediate or outer Section thunks and can be retried with a fresh evaluation context.
- Preserve the shared evaluation-context propagation contract across Section exports and lexical parent bindings.


## P7-275 — Nested lazy-container dependency chains

- Validate Section → Record field → List element → another Section member evaluation.
- Ensure container construction and outer-field access do not eagerly force nested list items.
- Verify nested failures appear only when the dependent element is demanded and preserve the original runtime error identity.


## P7-276 / P7-277 — Cross-container concurrency and cycle graph

- Stress shared lazy List item evaluation when callers enter through a lazy Record field.
- Deterministically synchronize all waiters before releasing the evaluator; assert one evaluation and consistent results.
- Verify cycle detection crosses a live Thunk → lazy Record field → lazy List item → original Thunk dependency path.


## P7-278 — Nested-container cancellation and retry

- Exercise caller cancellation while waiting through a Record → List → Thunk access path.
- Ensure canceled waiters leave promptly and do not poison healthy waiters.
- Ensure a canceled owner leaves the shared nested thunk pending so one healthy waiter can retry and publish the successful value.


## P7-279 — Iterator context lifecycle

- Verify per-call consumer context forwarding for generated items and row accounting.
- Verify cancellation and budget rejection preserve the iterator cursor.
- Verify cached dynamic items can be consumed by a later context without repeating source production.


## P7-280 — Dynamic iterator transient source cancellation

- Verify a dynamic source's transient context cancellation is not memoized as a permanent generator error.
- Verify the iterator remains on the same index and a fresh consumer context can retry and receive the item.


## P7-281 / P7-282 — Nested streaming pipeline resource accounting

- Verify source and adapter stages charge their own row work when a lazy output is consumed.
- Verify an outer-stage budget rejection does not repeat successful inner source/predicate work on retry.
- Verify fresh consumer contexts can finish an output already produced and cached by an inner stage.

## P7-283 — Wrapped dynamic-list exhaustion

The dynamic `ListIterator` path must treat the wrapped `ErrListIndexOutOfRange` sentinel as normal exhaustion. Keep this rule limited to dynamic lists, preserve fixed-length access errors, and verify stable repeated EOF without extra source generation. Regression coverage is in `runtime/list_iterator_wrapped_eof_test.go`. This is runtime hardening; it does not count as a new language feature.


## P7-284 — Sticky dynamic-list iterator exhaustion

After a dynamic iterator observes wrapped or unwrapped `ErrListIndexOutOfRange`, it must remember EOF locally and avoid further `ListItem` calls. Repeated `Next` and `NextWithContext` calls must be stable EOF. Fixed-length iterators retain their existing behavior. Regression assertion: `runtime/list_iterator_wrapped_eof_test.go`. This is lifecycle hardening, not a language feature.

- `Remaining()` must transition from unknown (`-1`) to zero after sticky dynamic EOF.


## P7-285 — Terminal dynamic-list producer cleanup

Release the producer callback once a generated list reaches EOF or a non-transient error is memoized. Preserve the cached prefix and memoized error, and retain the callback after transient cancellation/resource failures so the same index can be retried. Regression coverage: `runtime/list_generator_lifecycle_test.go`.


## P7-286 — Dynamic List.Transform demand and retry behavior

Add source-level regressions for laziness at construction, retry after a transient budget failure, source-order preservation, EOF, and empty dynamic input. Follow-up work should broaden this into shared conformance fixtures for all list adapters.


## P7-287 — TransformMany memory lifecycle

Release per-outer-item state as soon as the inner collection reaches EOF. Preserve pending callback inputs across transient failures. Next: expand M-source conformance tests around mixed finite/dynamic nested collections and verify on a functioning CI runner.


## P7-288 — List/Table boundary conformance

Cover dynamic higher-order list output through `Table.FromList`, including empty input and observable row order. Follow-up: test budget/cancellation failures at this eager boundary and verify that failure does not expose partial tables.


## P7-289 — Conversion failure boundaries

Validate cancellation and shared row-budget behavior at eager List-to-Table conversion boundaries. Next: broaden the same source-level interoperability matrix to Table.FromRows and Table.FromColumns, including dynamic columns and unequal lengths.


## P7-290 — Dynamic List constructor interoperability

Expand source-level coverage for `Table.FromRows` and `Table.FromColumns` with lazy outer and inner List.Transform outputs, including cross-constructor round trips. Follow with cancellation/error-propagation tests and semantic gaps found by running the suite.


## P7-291 — Empty-input cancellation

Completed: all three eager list-to-table constructors now check host cancellation before entering loops, including empty-input cases. Continue with dynamic-source error propagation, ragged columns, and schema-preserving empty tables.


## P7-292 — Ragged optional columns

Completed: optional fields omitted by the eager `Table.FromColumns` normalized-row path now convert to null cells consistently in `Table.ToRows`, `Table.ToColumns`, and `Table.ToList` row-combiner input. Zero-row named schemas also have explicit regression coverage. Next: audit row-consuming table operators for the same optional-absence contract and test dynamic source errors/cancellation.


## P7-303 — Explicit column-lineage tracing API

Expose the planner's explicit column mappings through a read-only Table API. Follow only a uniquely identifiable plan-child path, preserve source-operation labels, and reject ambiguous multi-input paths. Do not infer predicate dependencies or invent identity mappings. Acceptance: focused tests for projection/rename chains, unmapped operators, multi-input ambiguity, invalid requests, exact-HEAD gofmt, full tests, race, vet, and CI.


## P7-304 — Schema operator column lineage

Record explicit field mappings for schema-changing operators that preserve a one-to-one source field: `Table.SelectColumns` and `Table.TransformColumnNames`. Exclude synthesized MissingField.UseNull columns from source lineage. Keep mapping order deterministic and metadata construction linear. Acceptance: plan assertions, trace API regressions, no row materialization, full Go tests, vet, race tests, and CI.


## P7-305 — Explicit multi-input column lineage

Add source-child identity to column mappings. Join output fields must identify left or right input explicitly, including outer and anti join schemas. Tracing must follow the declared child and validate the source field rather than guessing from names. Acceptance: all join-kind plan assertions, right-child rename-chain trace, ExplainAnalyze JSON serialization, full tests, vet, race, and CI.


## P7-306 — Nested expansion and grouping-key lineage

Track expanded record/table fields with explicit nested source paths, retain identity mappings for unchanged columns, and trace grouping keys. Do not infer dependencies for opaque aggregation callbacks; add an explicit aggregation dependency contract in a later phase. Acceptance: detached path snapshots, JSON serialization, expansion trace tests, Group key trace tests, full tests, vet, race, and CI.


## P7-307 — Explicit aggregation dependency metadata

Add caller-declared input-column dependencies to both callback-based and incremental aggregation descriptors. Validate declarations, record them in plan metadata, expose them through lineage tracing and ExplainAnalyzeJSON, and preserve detached snapshots. Empty declarations remain unknown; never inspect closures or invent dependencies. Acceptance: Group, GroupLazy, GroupLocalStreaming, GroupIncremental coverage; schema validation; JSON/Explain; full tests, vet, race, CI.


## P7-308 — Recursive column dependency graphs

Implement deterministic per-column dependency graphs and whole-table tracing. Fan out explicit aggregate input declarations; recursively follow mappings through Rename, Project, Join, and other recorded operators; preserve nested paths; reject ambiguous legacy source resolution. Keep `TraceColumnLineage` source-compatible and provide a graph API for branching results. Acceptance: graph fan-out, nested paths, whole-table schema order, JSON-ready structures, full tests/vet/race/CI.


## P7-309 — Lineage graph queries and interchange

Scope: expose safe graph traversal, path lookup, serialization validation, and table-scoped source impact analysis on top of P7-308. Acceptance: deterministic traversal, directionally correct paths, invalid graph rejection, and regression coverage. Status: implemented; exact-HEAD validation pending.


## P7-310 — Bounded lineage tracing and multi-source impact

Scope:
- Bound recursive lineage graph expansion by configurable depth and node limits.
- Avoid recursive cycle-validation stack growth for externally supplied graph payloads.
- Support union impact analysis for multiple source fields while preserving output schema order.
- Add resource-limit and multi-source regression tests.

Acceptance:
- Existing tracing API retains its signature and uses documented defaults.
- Explicit invalid/too-small limits fail with actionable errors.
- JSON graph validation detects cycles without recursive traversal.
- Multi-source impact deduplicates source names and outputs.

Status: implemented; exact-HEAD validation pending.


## P7-311 — Shared table lineage graph and dependency matrix

Scope: expose one table-wide de-duplicated graph, schema-ordered output roots, terminal-source dependency matrix, and Explain integration. Acceptance: shared vertices/edges are de-duplicated, unresolved dependencies remain explicit, and matrix output is deterministic. Implementation note: current construction merges per-output traces; a fused one-pass traversal remains a performance follow-up. Status: implemented; exact-HEAD validation pending.


## P7-312 — Single-pass table lineage and impact paths

Scope: build one shared table graph using a common traversal state; apply limits to the shared graph; expose concrete output-to-source paths for impact analysis. Acceptance: shared plan-node/column vertices expand once, roots remain schema ordered, paths are deterministic, and Join/Group/Project composition is covered. Status: implemented; exact-HEAD validation pending.


## P7-450 — Fused Distinct ordering and rejected-duplicate semantics

Cover the interaction between filtering and Distinct retention for both fused operator orders. Verify that a rejected first occurrence does not reserve a key, later accepted occurrences emit exactly once, and output order follows the first accepted occurrence. Compare full fused/composed Values, predicate invocation counts, and source cleanup. Next: broaden differential coverage to null and composite keys, including hashable versus structural-fallback equality paths; preserve the rule that exact-HEAD formatting, tests, race, vet, and CI must be reported separately.


## P7-451 — Distinct null and composite-key equality

Cover scalar null keys and composite List/Record keys in lazy Distinct. Verify hashable scalar behavior, structural fallback equality, first-occurrence retention, stable order, and that unequal composite values remain separate. Follow up with nested Record/List combinations and context cancellation during structural comparison. Require exact-HEAD formatting, unit, race, vet, and CI validation before closing the milestone.


## P7-452 — Nested composite-key conformance

Exercise nested Record/List keys through public `Table.Distinct`, not only the internal iterator. Cover separately allocated structural equals, differences at nested Record fields and List positions, first-seen retention, stable order, and mixed scalar/composite input. Next, add cancellation and byte-budget retry during deep structural comparison, then broaden language-level `Table.Distinct` fixtures. Require exact-HEAD gofmt, compilation, unit/race tests, vet, and CI before marking complete.


## P7-453 — Table.Distinct equation criteria

Implement M-level `Table.Distinct(table, optional equationCriteria)` for a list of key column names. Pass selected keys through every lazy/fused iterator shape, validate schema references and duplicates before consuming rows, and compare structural fallback keys without including unrelated columns. Preserve first-row retention and lazy source consumption. Add parser-to-runtime tests for scalar and nested Record/List keys, invalid criteria, and fused projection/filter plans. The custom comparer-function form remains explicitly unsupported. Require exact-HEAD gofmt, compilation, unit/race tests, vet, and CI before marking complete.


## P7-454 — Table.Distinct comparer functions

Support the M comparer-function form of `Table.Distinct`. Invoke the comparer with candidate and retained row records in the active evaluation context, require a logical result, propagate errors/cancellation, preserve first-row retention, and release captured comparer state on iterator close. Keep arbitrary comparer execution on a linear equality path unless a future comparer contract provides a compatible hash. Verify behavior through ordinary and fused projection/filter plans, then run exact-HEAD gofmt, compilation, unit/race tests, vet and CI.


## P7-455 — Table.Group comparer support

Verify M comparer behavior for scalar and composite keys, preserve `groupKind` optional argument positioning, propagate comparator errors and cancellation, and ensure custom comparers bypass hash indexing. Follow with differential tests against default equality, budget/cancellation/retry coverage, and exact-HEAD Go formatting, compilation, unit/race tests, vet and CI.


## P7-456 — NestedJoin comparer compatibility

Continue checking the internal-use-only `keyEqualityComparers` contract against representative Power Query behavior. Validate multi-key comparer ordering, all JoinKind variants, cancellation, memory-budget accounting for the linear candidate scan, and failure/retry behavior. Then verify the NestedJoin → ExpandTableColumn pipeline and run exact-HEAD gofmt, compilation, unit/race tests, vet and CI.


## P7-457 follow-up

Verify optional nested-table source-field behavior against Power Query reference examples, exercise transient cancellation during optional-field lookup, and continue the full NestedJoin/Expand/Select/Transform pipeline tests. FuzzyNestedJoin remains out of scope until its documented fuzzy matching options and algorithmic compatibility boundaries are specified.


## P7-458 follow-up

- Verify the JoinKind matrix at the M standard-library boundary, including numeric enum values and `Table.NestedJoin` argument omission.
- Add cancellation and memory-budget failure tests specifically for comparer scans and confirm index reservations are released on every path.
- Compare documented `Table.NestedJoin` behavior for right/full/anti nested output shape; do not treat internal-use-only comparer behavior as guaranteed public compatibility.


## P7-459 follow-up

- Continue auditing enum module values against Microsoft M documentation, especially `QuoteStyle`, `ExtraValues`, `MissingField`, `Order`, and enum aliases.
- Add tests for the semantic consumers of enum values, not only member lookup (e.g. `Table.Group` GroupKind.Local and missing-field options).
- Verify comparer-driven NestedJoin cancellation and memory budget cleanup with exact-host error propagation.


## P7-480 — Lineage propagation through column removal

Add explicit output-to-input identity mappings for all fields retained by `Table.RemoveColumns`. Preserve lazy execution and MissingField behavior. Ensure removed columns disappear from output roots while dependencies captured by upstream generated expressions remain traceable. Acceptance: M-source `AddColumn -> RemoveColumns` graph path, expression-reference preservation, whole-table graph validation, output-schema assertion, exact-HEAD gofmt, full tests, race, vet, and CI.


## P7-481 — Lineage propagation through column reordering

Record explicit identity mappings for retained fields in `Table.ReorderColumns`, preserving generated-column lineage across schema reordering. Do not assign a source mapping to fields synthesized by `MissingField.UseNull`. Acceptance: M-source `AddColumn -> ReorderColumns` trace, deterministic output-order mappings, synthetic-field exclusion, exact-HEAD gofmt, full tests, race, vet, and CI.


## P7-482 — Lineage through value and stateful column transforms

Preserve field-level lineage through `Table.ReplaceValue`, `Table.FillDown`, `Table.FillUp`, and `Table.SplitColumn`. Split outputs map to the original source field; untouched fields retain identity mappings. Document that FillDown/FillUp row-level temporal dependencies and arbitrary splitter internals are outside field-level lineage. Acceptance: deterministic plan mappings, valid lineage graphs, dependency-matrix tests, exact-HEAD gofmt, full tests, race, vet, and CI.


## P7-483 — Pivot and Unpivot lineage propagation

Record retained-column identity and many-to-one source dependencies for `Table.Unpivot` and `Table.UnpivotOtherColumns`. For `Table.Pivot`, record key identity plus both attribute and value dependencies for every generated pivot field. Validate plan mappings, graph structure, dependency matrices, empty/mixed-schema cases, and `UnpivotOtherColumns`. Keep row-level provenance and arbitrary aggregation internals explicitly out of scope. Require exact-HEAD gofmt, `go test ./...`, race, vet, and CI.

- Boundary: if no source columns are selected for Unpivot, generated attribute/value outputs remain unresolved rather than receiving an invalid empty-source mapping.


## P7-484 — ExpandListColumn lineage propagation

Record identity mappings for the expanded list column and all pass-through columns. Add plan, trace, graph, and dependency-matrix tests. Explicitly distinguish field origin from row-level one-to-many provenance. Require exact-HEAD gofmt, full tests, race, vet, and CI.


## P7-485 — Nested expansion lineage verification

Verify that `ExpandRecordColumn` and `ExpandTableColumn` preserve parent source columns and nested `SourcePath` values for renamed output fields. Cover typed nested record/table schemas, pass-through identity mappings, graph path propagation, and graph validation. Distinguish field-level lineage from row-level one-to-many provenance. Require exact-HEAD gofmt, full tests, race, vet, and CI.


## P7-486 — Group aggregate lineage graph verification

Validate aggregate dependencies end-to-end through plan metadata, whole-table lineage graph edges, and `DependencyMatrix` for all declared input columns. Cover lazy, materialized, local-streaming, and incremental grouping. Treat `InputColumns` as the explicit contract for arbitrary aggregation callbacks. Require exact-HEAD gofmt, full tests, race, vet, and CI.


## P7-487 — Multi-input column lineage model

Introduce an additive, backwards-compatible source descriptor for output fields that depend on multiple child inputs. Upgrade `Table.Combine` and `Join` to emit canonical source descriptors; update tracing, graph edges, and deep cloning; test partial schema overlap, exact input indexes, nested source paths, and detached plan snapshots. Keep aggregation `SourceColumns` semantics distinct from multi-table source descriptors. Require exact-HEAD gofmt, full tests, race, vet, and CI.


## P7-488 — Qualified dependency matrix identities

Add a qualified source-reference view to the table dependency matrix so same-named fields from different input tables remain distinct. Preserve the legacy name-only list. Include graph node and plan node identity, operation, field name, and optional path; expose qualified identities in impact reports and human-readable explanations. Test Combine duplicate names and Join + Group paths. Require exact-HEAD gofmt, full tests, race, vet, and CI.


## P7-489 — Exact-source lineage impact queries

Provide source-qualified reverse impact queries using terminal plan-node identity plus column name. Preserve the existing name-only API. Test duplicate field names contributed by different Combine inputs and ensure each source independently resolves the affected outputs. Validate stable identity through multi-input lineage paths.


## P7-490 — Multi-route lineage impact and graph integrity

Enumerate distinct routes to an exact source identity; support input-branch and nested-path filters with bounded path counts. Ensure table-level graph construction uses canonical multi-source lineage metadata and retains parallel input edges. Validate graph JSON serialization and round trips. Add regression coverage for shared vertices and nested source paths.


## P7-491 — Reusable lineage graph indexes and structural diffs

Provide immutable reusable indexes for repeated graph queries and structural graph diff reports. Next, extend diffs to output-level impact summaries and add property/fuzz tests for graph validation, snapshot isolation, and deterministic query results.


## P7-492 — Lineage graph property and fuzz invariants

Add bounded fuzz/property coverage for generated acyclic lineage graphs. Cross-check reusable-index reachability against the reference graph traversal, verify deterministic graph diffs, and preserve snapshot isolation on invalid inputs. Require exact-HEAD formatting, full tests, race, vet, bounded fuzzing, and CI.


## P7-493 — Output-level lineage impact summaries

Extend graph structural diffs with schema-ordered output summaries. Report added/removed outputs and changed dependency sets using qualified source identity (plan node, column, nested path), root changes, and unresolved transitions. Keep existing diff fields additive/source-compatible. Require deterministic repeated-call tests, duplicate-name and nested-path coverage, exact-HEAD gofmt, full tests, race, vet, and CI.


## P7-494 — Path-aware dependency matrix

Make the dependency matrix consume edge-level nested source paths and accumulate them across graph routes. Preserve distinct qualified source paths through shared nodes, deduplicate equivalent references, and keep legacy name-only columns stable. Add regression coverage proving output-level diffs detect edge-only nested-path changes. Require exact-HEAD gofmt, full tests, race, vet, and CI.


## P7-495 — Batched exact-source impact queries

Add a batch query to the reusable lineage graph index so many exact terminal source selectors can be resolved in one pass per output root. Preserve source qualification by plan-node ID and column name, selector order, output schema order, and the existing single-source API. Test duplicate names across inputs, shared outputs, missing selectors, duplicate selectors, and invalid inputs. Require exact-HEAD formatting, full tests, race, vet, and CI.


## P7-496 — Reusable indexed impact-path queries

Move bounded exact-source impact-path traversal onto the immutable reusable lineage index. Preserve the table convenience API, support input-route and accumulated nested-path filters, enumerate distinct simple paths under a maximum-path bound, and return detached results. Verify shared-terminal multi-route graphs, filters, limit/error cases, and snapshot isolation. Require exact-HEAD formatting, full tests, race, vet, and CI.


## P7-497 — Iterative deep-graph impact traversal

Replace recursive DFS in indexed impact-path enumeration with an explicit stack to handle deep externally supplied lineage graphs without recursive call-stack growth. Preserve deterministic route order, cycle protection, exact-source filters, nested path accumulation, and MaxPaths semantics. Add a deep-chain regression and an allocation benchmark for repeated queries against a reusable index. Require exact-HEAD gofmt, full tests, race, vet, benchmark, and CI.


## P7-498 — Position-indexed BFS and reusable batch traversal buffers

Add stable node positions to the immutable graph index. Use integer queues and slice-backed visitation/predecessor state for indexed reachability and shortest-path queries. Reuse a batch queue across output roots and generation-stamp visitation to avoid per-root map allocation. Preserve deterministic ordering and compare index APIs with reference graph APIs. Add allocation-reporting benchmarks for upstream, downstream, shortest path, and batch impact. Require exact-HEAD gofmt, full tests, race, vet, benchmark execution, and CI.


## P7-499 — Shared-root lineage impact propagation

Cache a deterministic topological order in the immutable index and propagate output-root membership once through shared DAGs for batched exact-source impact queries. Use uint64 bitsets with a bounded temporary-memory budget and retain per-root BFS as the large-graph fallback. Preserve selector and output order, exact source identity, and prior duplicate-terminal behavior. Add multi-root tests across a 64-bit boundary and a shared-subgraph allocation benchmark. Require exact-HEAD gofmt, full tests, race, vet, benchmark execution, and CI.


## P7-500 — Reverse output-to-source lineage queries

Add a reusable-index API to retrieve exact terminal source descriptors for selected output roots. Preserve plan-node identity, operation, column, nested paths, deterministic output/source ordering, duplicate-selector behavior, and detached results. Reuse BFS queue and generation-stamped visitation storage across requested outputs. Test shared subgraphs, distinct nested paths, duplicate and unknown selectors, empty outputs, and snapshot isolation. Require exact-HEAD gofmt, full tests, race, vet, and CI.


## P7-501 — Randomized lineage query conformance and sparse-terminal indexing

Add deterministic randomized DAG differential tests comparing forward batch impact and reverse output-to-source queries against independent BFS reference implementations. Cache terminal node positions in the immutable index and use them in both query directions to avoid repeated full-node scans for sparse-terminal graphs. Add a shared-root reverse-query allocation benchmark. Require exact-HEAD gofmt, full tests, race, vet, benchmark execution, and CI.


## P7-502 — Path-consistent reverse lineage traversal

Ensure reverse output-to-source queries accumulate edge-level nested source paths exactly like DependencyMatrix, preserve distinct routes to shared terminals, and use collision-free path identity keys. Preserve graph-node ordering and traversal through terminal nodes. Add cross-API regression tests and path-aware shared-root benchmarks. Require exact-HEAD formatting, full tests, race, vet, benchmark execution, and a diagnosable green CI run.

## P7-502 — Path-consistent reverse lineage traversal

Ensure reverse output-to-source queries accumulate edge-level nested source paths exactly like DependencyMatrix, preserve distinct routes to shared terminals, and use collision-free path identity keys. Preserve graph-node ordering and test traversal through terminal nodes. Add direct cross-API regression tests and path-aware shared-root benchmarks. Require exact-HEAD formatting, full tests, race, vet, benchmark execution, and a diagnosable green CI run.

## P7-503 — Bounded reverse lineage source expansion

Bound reverse output-to-source path expansion with explicit per-query limits for distinct (node, accumulated source path) states and emitted terminal source descriptors. Preserve the existing API as a wrapper using conservative defaults; expose an options-based API for callers that need explicit budgets. Preserve edge-path accumulation, terminal fallback/continuation, collision-free path identity, graph-node ordering, and detached results. Add invalid-limit, state-explosion, path-explosion, and ordering tests. Require exact-HEAD formatting, full tests, race, vet, and benchmark/CI validation.

## P7-504 — Interned path-prefix storage

Replace per-edge accumulated path slice copying and repeated encoded-key construction with query-local immutable path-prefix interning. Add an explicit MaxPathSegments budget alongside MaxStates and MaxPaths to bound intern-table growth caused by very long edge paths. Identify each prefix by (parent path ID, segment), carry compact integer IDs in traversal states, and materialize slices only for terminal output. Preserve empty segments, exact path distinctions, ordering, P7-503 budgets, and detached results. Add empty-segment and deep/shared-path regression coverage. Require exact-HEAD gofmt, full tests, race, vet, benchmarks, and CI.

## P7-505 — Reusable reverse-lineage query workspace

Reuse query-local BFS queue, visited-state map, path arena/interner, terminal path maps, and source de-duplication storage across output roots in one multi-output reverse-lineage request. Reset all per-output state and budgets correctly. Keep concurrent invocations isolated and materialized result snapshots detached. Add shared-prefix and multi-output isolation tests; verify exact-HEAD formatting, tests, race, vet, and allocation benchmarks.

## P7-506 — Cancellable reverse-lineage queries

Add context-aware APIs for long-running graph traversal while preserving existing source-compatible methods. Check cancellation at bounded intervals in outer selection loops, BFS state expansion, and terminal result materialization. Return context errors without partial results. Cover pre-cancelled, mid-traversal, nil-context, and successful execution cases.

## P7-507 — Shared lineage graph BFS engine

Introduce a shared deterministic BFS kernel for indexed lineage graph traversal. Centralize queue, visited positions, predecessor links, forward/reverse adjacency selection, and early termination. Migrate reachability and shortest-path queries while preserving result ordering and detached results. Follow with context-aware and budgeted traversal variants, then evaluate allocations with benchmarks.

## P7-508 — Context-aware and budgeted indexed traversal

Extend the shared BFS engine with Context cancellation, explicit depth/state budgets, and opt-in predecessor tracking. Preserve existing unlimited APIs while adding context-aware bounded methods. Return errors when a budget would otherwise truncate results. Next, migrate specialized lineage walks onto the same traversal contract and add allocation benchmarks.

## P7-509 — Batch lineage fallback migration

Reuse the shared BFS engine in the large-graph fallback for batch source-impact queries. Preserve per-root path-independent reachability and terminal matching order. Standardize limit validation at public API boundaries. Keep path-aware reverse traversal specialized until the shared engine supports payload-aware state identity without collapsing distinct paths.

## P7-510 — Payload-aware shared lineage traversal

Add a reusable BFS kernel with caller-defined state identity and migrate reverse output-to-source traversal using (node position, interned path ID). Preserve path interning and output semantics. Follow with shared workspace reuse, explicit cancellation/budget tests, and benchmark coverage for path-heavy graphs.

## P7-511 — Path-heavy reverse lineage benchmarks

Add path-heavy and many-root benchmarks plus workspace-isolation regression coverage. Once a functioning Go runner is available, collect allocation/time baselines before changing hot-path callback, key, or queue representations. Avoid performance claims until measured.

## P7-512 — BFS enqueue hot-path optimization

Remove per-state callback closure creation and queue/map copy-back overhead while preserving cancellation, state identity, FIFO order, and budgets. Next, obtain executable benchmark baselines and compare allocations before pursuing further hot-path changes.


## Current continuation — P7-554 follow-up

- P7-554 closes the unknown-node aliasing hole in AST clone helpers. Keep this as a required invariant for every new AST node.
- Next cohesive work: audit the entire AST surface for clone coverage and ownership boundaries, including Program/Section/member structures where snapshots may be needed, and add a table-driven mutation-isolation matrix for every expression/type node. Then resume parser/semantic conformance work; do not infer M compatibility from clone coverage.
- Exact-HEAD validation remains mandatory before accepting the batch.


## P7-555 follow-up

- Program/Section snapshots are now covered. Next audit should enumerate every concrete AST type and ensure its mutable descendants are cloned; retain fail-closed behavior for unknown interface implementations.
- Add fuzz/property tests for clone invariants (nil preservation, source-span preservation, and mutation isolation), then verify closure construction and section execution do not expose internal AST pointers.
- After the ownership audit, return to specification-derived grammar and evaluator conformance. Do not count infrastructure hardening as broad language compatibility.


## P7-556 follow-up

- Runtime now owns detached AST snapshots for deferred Program/Section evaluation. Next, audit other APIs that retain AST beyond the call (lazy List/Record values, closures, query plans, and host callbacks).
- Add a retention-boundary checklist and mutation-after-return regressions for each public API that retains AST.
- Then prioritize spec-derived M language conformance gaps and executable compatibility fixtures over further infrastructure-only work.


## P7-557 follow-up

- Typed-nil handling is now explicit at the AST clone boundary, and parser-driven fuzz coverage has been added.
- Next audit should enumerate every concrete Expr and TypeExpr node against clone coverage, including nested pointer/slice fields, then add table-driven mutation-isolation tests.
- After clone hardening, return focus to M conformance: standard library coverage, type semantics, error behavior, and query evaluation fixtures.


## P7-558 follow-up

- Runtime evaluation now has the same typed-nil defensive boundary as AST cloning.
- Next, complete the AST node/clone coverage inventory and add systematic nested-mutation tests. Then prioritize missing M language semantics and standard-library coverage before introducing a broad execution-plan layer.


## P7-559 follow-up

- Keep the Expr/TypeExpr clone coverage matrices synchronized whenever AST nodes are added.
- Next audit nested child mutation coverage and the clone contract for every auxiliary AST container (parameters, arguments, fields, sections).
- Then move back toward runtime feature completeness; do not introduce a broad execution-plan cache until cache ownership and lazy evaluation behavior are specified and tested.


## P7-560 next steps

- Validate reusable plan semantics under concurrent evaluation with independent environments and contexts.
- Add plan coverage for closures, recursive bindings, and section-backed expressions.
- Benchmark repeated interpreter evaluation against compile-once/reuse to quantify the actual benefit (AST snapshot amortization only).
- Only then consider compiling common expression nodes into immutable evaluator closures; retain the interpreter as the semantic reference and fallback.


## P7-561 follow-up

- Run exact-HEAD formatting, unit tests, fuzz, vet, and race validation for the compiled-node path.
- Expand differential fixtures to error values, type expressions, nested lazy structures, and context budget/cancellation behavior.
- Measure the compile-once benchmark before claiming a speedup; compare allocations as well as latency.
- Extend compiled coverage only where evaluation-context propagation and lazy semantics can be preserved mechanically.


## P7-562 follow-up

- Design a compiled callable adapter that reuses existing argument-frame validation, optional/named argument handling, delayed argument thunks, and return-type checks.
- Keep closure lexical capture and mutually recursive let binding behavior unchanged.
- Add differential tests for recursive functions, optional parameters, named arguments, and typed parameters before enabling compiled function bodies.
- Continue to use the interpreter as fallback for constructs without parity coverage.


## P7-563 follow-up

- Add compiled invocation only after reusing the established argument-thunk and named-argument binder without changing source-order semantics.
- Extend differential tests to optional/named arguments, parameter and return annotations, cancellation, and recursive closures.
- Add a local reproducible test run and benchmark comparison before claiming a performance improvement.


## P7-564 follow-up

- Extend differential coverage to error-record field preservation, nested try/catch, cancellation and evaluation-depth budgets.
- Audit whether compiled nodes preserve identical error wrapping and context accounting at nested boundaries.
- Keep InvokeExpr on the shared interpreter binder until argument thunks and named/optional argument ordering can be reused without a second implementation.
- After this execution-plan slice, prioritize specification-derived grammar/runtime fixtures and compatibility validation rather than expanding compiled coverage without measured benefit.


## P7-565 follow-up

- Inspect exact-HEAD CI output and fix any compile/test regressions before expanding the compiled subset.
- Add parity fixtures for native eager and lazy calls, native named/optional parameters, and type-annotated closure return values.
- Verify cancellation, evaluation-depth, row/byte budget, and thunk memoization behavior across compiled nested calls.
- Benchmark compiled invocation against interpreter dispatch with identical AST/environment workloads; do not claim speedup until measured.
- After this call-path milestone, prioritize spec-derived M grammar/runtime compatibility fixtures and missing standard-library behavior.


## P7-566 follow-up

- Inspect exact-HEAD CI as soon as a workflow run is available; fix parser fixture or semantic differences before extending the compiler.
- Add parity coverage for optional field/item selectors, missing fields, non-record/non-list targets, negative and non-integral indices, and cancellation.
- Next evaluate ProjectionExpr and SectionAccessExpr. Keep record/list construction interpreter-backed until lazy container construction can be shared without semantic drift.
- Establish benchmark baselines for compiled selectors versus interpreter dispatch; do not infer performance from reduced AST dispatch alone.


## P7-567 follow-up

- Recheck GitHub Actions on the exact HEAD and diagnose runner provisioning if no job starts.
- Add parity cases for implicit projections, duplicate projected selectors, non-record projection targets, missing section members, and cancellation during lazy field forcing.
- Continue with metadata expressions and list ranges, then assess compilation of lazy record/list constructors without duplicating their interpreter semantics.
- Add benchmark comparisons for field/item/projection access and report allocations as well as elapsed time.


## P7-568 follow-up

- Confirm CI runner provisioning and obtain an actual Go test run for the exact main HEAD.
- Expand parity tests to include range-bound evaluation errors, context cancellation/budget exhaustion, duplicate and malformed record fields, and nested lazy failures.
- Add standard-library metadata accessors/replacement functions and define replacement/merge semantics from the M specification.
- Audit metadata preservation across value transformations, serialization, equality, and host boundaries; add specification-backed conformance tests.
- Add compiler benchmarks for list/record construction, first access, repeated access, and range indexing, with allocations reported.
- Audit compiled closure/thunk depth accounting to ensure forcing deferred expressions remains bounded consistently with interpreter execution.


## P7-569 follow-up

- Confirm GitHub Actions runner provisioning and obtain a real test run for exact main HEAD.
- Implement standard-library metadata retrieval and replacement functions with M-compatible signatures and error behavior.
- Define metadata replacement/merge semantics from the language specification; test nested `meta` expressions.
- Audit metadata retention across value transformations, table/list operations, serialization, and host interop.
- Add differential tests for cancellation, evaluation budgets, and lazy metadata records.
- Add execution-plan benchmarks for compiled vs interpreted list/record/metadata workloads.


## P7-570 follow-up

- Audit metadata preservation/loss behavior for every value-transforming standard-library function; document and test intentional propagation rules.
- Add metadata-aware host conversion and serialization contracts without leaking metadata into ordinary record fields.
- Add tests for metadata on functions, lists, records, tables, and error values, including lazy forcing and cancellation.
- Compare Value.Metadata/ReplaceMetadata behavior against Microsoft M conformance cases, including null and error values.
- Obtain an actual Go test/race/vet run on the exact main HEAD; diagnose runner provisioning separately from code failures.
- Add compiled/interpreted benchmarks for metadata access and replacement.


## P7-571 follow-up

- Build an explicit propagation matrix for Value-producing operations (identity, scalar conversion, list/record/table construction, projection, filtering, sorting, aggregation, and error construction).
- For each operation, determine whether M semantics require metadata/type annotations to be retained, replaced, or discarded; do not apply blanket propagation without conformance evidence.
- Add host-boundary serialization/deserialization tests for both annotations.
- Add differential fixtures for metadata and declared-type behavior using authoritative M reference cases.
- Diagnose Actions runner provisioning and execute go test ./..., go test -race ./..., go vet ./... on an exact main commit.


## P7-572 follow-up

- Resolve metadata and declared-type propagation for each list transformation using authoritative M semantics before implementation.
- Extend the matrix to record field projection/reordering/merge and table conversion/filter/sort/group operations.
- Add executable fixtures for each confirmed propagation rule, including lazy records and cancellation.
- Define a stable host serialization contract for annotations without flattening them into ordinary fields.
- Restore a functioning CI runner and obtain exact-HEAD go test, race, and vet results.


## P7-573 follow-up

- Add metadata construction-boundary fixtures for List.Sort, List.Transform, List.Select, Record.SelectFields, Record.ReorderFields, table conversions and table transforms.
- Verify metadata behavior of errors, try/otherwise, function invocation and lazy field/list evaluation.
- Distinguish M metadata from declared-type annotations in all host adapters and serialization contracts.
- Add Value.RemoveMetadata differential cases and verify exact StandardLibraryVersion 76 registration.
- Repair/replace CI runner provisioning and obtain exact-HEAD test, race, and vet results.



## P7-584 follow-up

- Extend the metadata propagation matrix to NestedJoin comparer callbacks, repeated enumeration, and lazy nested-table materialization.
- Verify unmatched nested outputs and duplicate matches under composite keys, including source-cell metadata on every emitted nested row.
- Audit metadata isolation for nested table values returned through record/list extraction and host conversion; distinguish container metadata from cell metadata.
- Keep the implementation unchanged unless a failing M-conformance fixture demonstrates a defect.
- Restore a functioning Actions runner and obtain exact-HEAD `go test ./...`, `go test -race ./...`, and `go vet ./...` results before claiming validation.


## P7-585 follow-up

- Extend composite-key NestedJoin metadata cases to lazy key fields and key-evaluation cancellation, asserting retry does not duplicate or cross-attach metadata.
- Verify full nested row payloads (multiple annotated fields) across duplicate matches, not only one selected field.
- Add differential coverage for nested Join result enumeration and materialization in independent evaluation contexts.
- Inspect the Actions workflow and repository runner configuration; distinguish runner provisioning failures from test failures and restore exact-HEAD validation.
- Keep StandardLibraryVersion unchanged unless a public M behavior or registration changes.


## P7-586 follow-up

- Exercise comparer-based NestedJoin with lazy key values, comparer exceptions, and cancellation during comparer invocation; assert retry and metadata ownership remain deterministic.
- Verify comparer callbacks are evaluated with the documented argument order and that composite comparer lists preserve per-column correspondence.
- Add cross-checks for null and error-valued keys under custom comparers before changing runtime semantics.
- Diagnose Actions runner provisioning independently of test correctness; restore an assigned runner and capture actual go test, race, and vet output.


## P7-587 follow-up

- Add a same-context retry case after comparer cancellation where the first invocation is canceled and the next invocation uses a fresh live context; verify no stale match bitmap or index state survives.
- Cover comparer-returned M error values as well as Go errors, and assert error identity/context at the NestedJoin boundary.
- Exercise null and error-valued join keys with and without custom comparers; document observed M equality semantics before changing behavior.
- Obtain exact-HEAD Go test, race, and vet results once Actions runner provisioning is restored.


## P7-589 follow-up

- Verify Error-valued keys through the ordinary equality fallback and custom comparer path; preserve the distinction between an Error value and an evaluation failure.
- Add NestedJoin → ExpandTableColumn integration coverage for null-key matches and unmatched rows, including output schema and metadata preservation.
- Add composite-key cases where an early component is Null and a later component differs, ensuring no false positive.
- Once CI runner assignment is restored, run go test ./..., go test -race ./..., and go vet ./... against the exact main commit.


## P7-590 follow-up

- Add ordinary-comparer Error-key characterization for both equal and unequal Error values, and verify the precise error/equality contract against M semantics.
- Exercise NestedJoin → ExpandTableColumn with duplicate right-side matches and metadata-bearing payload fields, checking multiplicity and metadata ownership.
- Cover right/full outer expansion and unmatched-right synthetic rows, including nullable left-side schema.
- Re-run the complete test, race, and vet workflow after an Actions runner is available; runner provisioning failures are not test failures.


## P7-591 follow-up

- Characterize ordinary equality for Error-valued keys using the runtime's actual equality contract; add matching and non-matching cases only after confirming expected M semantics.
- Add RightOuter-only NestedJoin → ExpandTableColumn coverage alongside FullOuter, including the all-unmatched and empty-input boundaries.
- Verify expanded output schema nullability and lineage for right-only synthetic rows, not only row values.
- Run go test ./..., go test -race ./..., and go vet ./... when a real Actions runner is assigned; record exact-head results.


## P7-592 follow-up

- Add RightOuter empty-left and empty-right input cases to pin down schema retention and row cardinality.
- Add RightOuter with a mixture of matched and unmatched right rows, checking matched left values and right-only synthetic Nulls.
- Inspect NestedJoin's own ColumnLineage declarations: ensure right-side nested payload ancestry is represented before expansion, not merely inferred by ExpandTableColumn from the nested column name.
- Locate and characterize the core valuesEqualWithContext implementation for Error values before adding default-comparer Error-key assertions; do not infer equality from custom comparer behavior.
- Run the complete Go test, race, and vet workflow once Actions assigns a runner.


## P7-593 follow-up

- Review whether the NestedJoin nested-column dependency should expose all right-side columns or support field-specific nested lineage metadata without inventing dependencies.
- Add lineage coverage for left pass-through fields under RightOuter/FullOuter nullable schema and verify plan snapshots remain detached.
- Characterize ordinary equality behavior for Error-valued keys only after locating the authoritative equality implementation and matching M semantics.
- Run go test ./..., go test -race ./..., and go vet ./... on an assigned Actions runner; report exact-head execution.


## P7-594 follow-up

- Add a direct TraceColumnLineageGraph assertion for NestedJoin source-edge paths and verify JSON round-trip retains them.
- Consider path-aware graph traversal for expanded nested fields: the current graph preserves field selectors on edges but still exposes the full nested-table dependency set at the NestedJoin node.
- Add coverage for nested field selectors when the right input itself is a projected, renamed, or expanded plan.
- Characterize ordinary Error-key equality only after confirming the canonical M equality implementation and expected semantics.
- Validate the latest commit with the complete test, race, and vet workflow when an Actions runner is assigned.


## P7-605 follow-up

- Extend detached-result ownership tests to added/removed node and edge payloads, including edge reference slices, not only changed nodes and output-source records.
- Audit other lineage query result APIs for nested slice aliasing at public boundaries; reuse the same snapshot helpers where ownership contracts require detachment.
- Run gofmt, go test ./..., go test -race ./..., and go vet ./... on the exact main HEAD once an Actions runner is available.


## P7-606 follow-up

- Extend ownership tests to mutate nested edge `References` entries for added, removed, and changed edges, verifying that the element payload is detached in addition to the slice header.
- Add table-driven Diff cases for root replacement, unresolved-state transitions, empty graphs, and identical graphs; assert deterministic ordering across repeated runs.
- Measure allocations for large graph diffs before claiming the clone-helper refactor improves performance.
- Run gofmt, go test ./..., go test -race ./..., and go vet ./... on exact main HEAD once a hosted runner executes steps.


## P7-607 follow-up

- Extend reference snapshot tests to changed-edge records and verify all reference value fields (including source spans) remain detached.
- Add explicit empty-graph and root-only graph diff cases if the graph validation contract permits them.
- Add allocation benchmarks for 1k/10k-node graph diffs and compare map construction, clone cost, and sorting cost before changing the algorithm.
- Review whether graph diffs should expose root-only changes as a first-class collection in addition to `OutputChanges`; preserve the existing JSON/API contract unless a concrete consumer need is established.
- Execute gofmt, go test ./..., go test -race ./..., and go vet ./... on the exact HEAD.


## P7-608 follow-up

- Run `go test ./runtime -run 'TestDiffTableLineageGraphs' -count=1` and `go test ./runtime -run '^$' -bench '^BenchmarkDiffTableLineageGraphs$' -benchmem` on the exact HEAD.
- Compare baseline and optimized benchmark results for ns/op, B/op, and allocs/op at 1K/10K/100K.
- Profile `diffOutputLineage` separately; it currently builds dependency matrices for both snapshots and may dominate end-to-end Diff cost.
- Consider a reusable immutable graph snapshot/index only after benchmark evidence demonstrates repeated full validation or dependency-matrix construction is the dominant cost.


## P7-609 follow-up

- Run indexed-vs-direct Diff parity tests and the 1K/10K/100K benchmark suite on exact HEAD.
- Record index construction cost separately from repeated indexed-diff cost; callers should reuse indexes when comparing multiple revisions.
- Evaluate memory retained by cached dependency matrices, especially for graphs with many alternate source paths.
- Add an explicit cache-size/retention benchmark for wide DAGs with shared subgraphs and path fan-out.
- Consider a batch API for comparing one baseline index against multiple candidate indexes only if real call sites need it; avoid premature API expansion.
- Run gofmt, go test ./..., go test -race ./..., and go vet ./... on the exact HEAD.


## P7-610 follow-up

- Verify change-set semantics and benchmarks on an environment with Go toolchain access.
- Measure apply-vs-rebuild cost and identify which derived structures dominate: adjacency maps, topological order, reachability validation, and output dependency matrix.
- Implement targeted maintenance for node/edge lookup and adjacency maps while retaining a full-validation fallback for structural changes.
- Introduce a dependency invalidation strategy: determine affected output roots from reverse reachability, then recompute only their dependency rows.
- Add randomized differential tests: apply a sequence of change sets and compare every resulting graph/index query with a freshly rebuilt index.
- Define version ancestry/change sequence metadata only when consumers need durable revision identities; avoid storing mutable history inside snapshots.


## P7-611 follow-up

- Measure metadata-only patch versus full rebuild at 1K/10K/100K nodes with benchmark results from an executable Go environment.
- Profile validation and dependency-matrix generation separately; these remain full-graph work after the current optimization.
- Investigate affected-root discovery through reverse adjacency and incremental dependency-row recomputation.
- For structural patches, prototype copy-on-write adjacency bucket updates and compare memory/time costs against full index reconstruction.
- Add randomized patch-sequence differential tests covering metadata changes, shared descendants, unresolved nodes, and multiple output roots before expanding the fast path.


## P7-612 follow-up

- Add randomized differential patch sequences that mutate multiple metadata fields across shared and disconnected subgraphs.
- Benchmark sparse-impact updates with many output roots, comparing selective recomputation against full dependency-matrix rebuild.
- Measure reverse-ancestor discovery and row traversal independently; consider cached root-to-node reachability only if profiles justify its memory cost.
- Evaluate whether validation and graph snapshot copying can be reduced without weakening atomicity or immutable snapshot guarantees.


## P7-613 follow-up

- Execute randomized differential tests and sparse-impact benchmarks in a Go-capable CI/local environment; investigate the current Actions job failure with retrievable logs.
- Add randomized structural patch differential sequences before introducing incremental adjacency mutations.
- Prototype copy-on-write Forward/Reverse adjacency bucket updates for edge additions/removals, with full validation and atomic publication retained.
- Benchmark high-fan-out, high-fan-in, shared-subgraph, and many-root workloads separately; report both time and allocations.


## P7-614 follow-up

- Add randomized structural patch sequences (edge additions/removals) and compare every revision against a full rebuild.
- Benchmark adjacency bucket copy costs at high fan-out and high fan-in; the current sparse benchmark uses independent roots and a single edge replacement.
- Investigate incremental topological-order maintenance for edge changes that do not introduce cycles; retain full recomputation when order validity cannot be established cheaply.
- Extend copy-on-write indexing to node additions/removals only after defining stable position semantics and safe handling of incident edges and roots.
- Keep full candidate validation and atomic publication until a separately verified incremental validation strategy exists.


## P7-615 follow-up

- Run exact-HEAD formatting, full tests, race detection, and vet; investigate the Actions runner/log availability before treating the patch as validated.
- Execute the high-fan-out benchmark and compare allocations/time against the P7-614 single-edge benchmark and a full rebuild baseline.
- Add deterministic randomized edge-patch sequences covering repeated endpoints, parallel edges, edge replacement, and shared-root dependency rows; compare every revision with a fresh index.
- Profile candidate validation, graph snapshot copying, and topological sorting separately before attempting further incrementalization.


## P7-616 follow-up

- Run exact-HEAD formatting, unit tests, race detection, and vet; obtain usable GitHub Actions logs or run locally to diagnose the recent opaque job failures.
- Extend randomized differential testing to node/root patches and invalid patch atomicity.
- Only after parity coverage is green, prototype incremental topological-order repair and compare it with the current full Kahn rebuild.


## P7-617 follow-up

- Validate exact-HEAD CI for the order-reuse fast path and randomized multi-revision edge patches.
- Measure reuse rate and benchmark forward-only insertions/removals against full Kahn rebuild.
- Prototype bounded affected-interval reordering for backward insertions; retain full rebuild fallback for wide intervals or uncertain cases.
- Add randomized backward-edge insertions and cycle-producing patches to verify atomic rejection and old-snapshot immutability.

- Verify cached-rank lifecycle across constructor, metadata-only patches, safe edge patches, and reorder fallback; add benchmarks isolating eligibility-check cost.


## P7-618 follow-up

- Review the bounded repair algorithm against adversarial DAG shapes and multi-edge batches; add randomized backward-edge patches and compare validity with full rebuild.
- Add an index from stable node position to node ID to avoid scanning the position map during bounded reachability.
- Benchmark interval repair against full Kahn rebuild at narrow, medium, and graph-wide affected intervals.
- Keep full candidate validation and Kahn fallback until randomized and exact-HEAD CI evidence is available.

- P7-618 refinement: benchmark the O(V) immutable slice-copy cost separately from bounded reachability/reordering; consider a chunked persistent sequence only if allocation profiles justify it.


## P7-619 follow-up

- Add edge-bearing node insertion fast path by composing node append with the edge-bucket patcher and topological repairer.
- Design stable tombstone positions for node removals before optimizing deletion; do not compact positions while older snapshots may still reference them.
- Add randomized mixed node/edge patch sequences and full-rebuild parity checks.
- Benchmark node append, edge-bearing append, and deletion separately.

- Extend the P7-619 node append fast path to added-edge batches; retain full rebuild for node removals, node metadata updates combined with topology changes, and edge removals until dedicated incremental algorithms are implemented.


## P7-620 follow-up

- Implemented safe incremental deletion for isolated append-only tail nodes.
- Preserve full rebuild for interior or edge-connected deletion until stable slot/tombstone indexing is introduced across all position-based algorithms.
- Next: randomized append/tail-delete sequences, then design slot-to-dense-position indirection before general deletion optimization.

- P7-621 introduces append-only identity slots with tombstones, preserved through safe full rebuilds. Dense traversal positions remain separate until slot-to-dense indirection is implemented.

- P7-622: stable-slot / dense-position bidirectional translation and invariant checks are implemented; next migrate adjacency and traversal consumers before attempting incremental interior deletion.

- P7-623: stable-slot forward/reverse adjacency views and parity validation are implemented. Next migrate selected graph walks to consume stable-slot adjacency.

- P7-624: shared BFS traversal now uses stable-slot state and adjacency; continue with path/multi-source traversal migration and deletion-local index maintenance.

- P7-625: migrate specialized simultaneous multi-source traversal to stable-slot state and adjacency, including tombstone-aware workspace sizing and forward/reverse regression coverage.

- P7-626: pure interior node deletions use copy-on-write adjacency buckets and stable-slot tombstones; topological ordering is rebuilt deterministically for parity.

- P7-627: selective dependency-row recomputation follows reverse reachability from deleted nodes; deterministic randomized deletion parity coverage is in place.

- P7-628: benchmark copy-on-write interior deletion against full rebuild at increasing graph sizes; next add mixed deletion/edge patch differential coverage and investigate local topological-order repair.

- P7-628: benchmark copy-on-write interior deletion against full rebuild at increasing graph sizes; collect Go benchmark results when CI runner capacity is restored.


- P7-629: mixed node deletion plus edge removal/addition now has deterministic full-rebuild differential coverage and invalid-patch atomicity checks. Next optimize this combination only after the parity baseline is green; preserve full rebuild fallback for unsupported mixed updates.


- P7-630: composed a deletion-first + edge-delta copy-on-write path for mixed node deletion/edge updates (without node additions, metadata updates, or root replacement). Next expand deterministic randomized mixed-patch sequences and compare every revision with a fresh rebuild; retain the conservative fallback for unsupported combinations.


- P7-631: added deterministic randomized multi-version mixed-patch parity (60 generated DAGs, up to five successive revisions each). Next add adversarial backward-edge insertions and cycle-rejection atomicity, then use benchmark evidence to decide whether to optimize local topological repair further.


- P7-632: added randomized backward-edge insertion parity to exercise bounded topological interval repair across sequential revisions. Next verify repair behavior for multi-edge batches and add explicit rank/order invariant checks before pursuing larger-scale benchmarks.


- P7-633: added randomized batched backward-edge parity and mixed-batch cycle atomicity coverage. Current repair remains sequential and conservative; next measure overlapping interval costs and only then design a merged repair algorithm.


- P7-634: topology repair now clones the working order/rank arrays once per batch instead of once per backward edge. Next profile the remaining per-edge interval searches and allocations; do not merge intervals without preserving sequential semantics and parity coverage.


- P7-635: reuse epoch-mark arrays, traversal queues, and reorder scratch storage across backward-edge insertions; detect cycle intersections during traversal. Next obtain exact-HEAD CI results and add allocation benchmarks before considering merged interval repair.


- P7-636: add helper-level deterministic randomized topology-repair batches, direct cycle-intersection coverage, and allocation benchmarks. Validate against exact-HEAD CI; investigate the Actions job's immediate failure independently of code changes.


- P7-637: validate malformed topology metadata at the helper boundary; keep CI infrastructure failures distinct from code failures. Next secure a runner-backed test result and execute allocation benchmarks before deeper batch interval coalescing.


## P7-648 — Batched output-reference index workspace

- [x] Reuse the output-reference BFS queue and visited set across output roots during immutable index construction.
- [x] Preserve per-root reachability semantics and deterministic output ordering.
- [x] Add reference-algorithm parity tests for shared/diamond dependency paths.
- [x] Add allocation benchmarks for 16, 64, and 256 roots.
- [ ] Run formatting, full tests, race tests, vet, and the new benchmark on the exact commit; review CI logs and record measured before/after results.


## P7-649 — Generation-stamped output reachability workspace

- [x] Replace per-root visited-map clearing with generation stamps.
- [x] Handle generation counter rollover safely.
- [x] Add rollover regression coverage.
- [x] Benchmark generation stamps against reused-map clearing and fresh per-root state.
- [ ] Run formatting, full tests, race tests, vet, pinned Unicode verification, lexer fuzz, and benchmark on the exact commit; record measured results and inspect CI logs.


## P7-650 — Generation-stamped dependency matrix workspace

- [x] Replace per-root clearing of visited and de-duplication maps with generation stamps.
- [x] Handle generation rollover safely.
- [x] Preserve path-aware shared-DAG source references.
- [x] Add rollover regression test and old-clear benchmark baseline.
- [ ] Run gofmt, full tests, race tests, vet, and benchmark on exact HEAD; inspect CI and record measured results.


## P7-651 — Structured dependency path interning

- [x] Replace formatted path strings in visited keys with compact path IDs.
- [x] Intern parent-linked path segments and materialize only at terminal output.
- [x] Bound path-pool logical lifetime to one batch invocation.
- [x] Add path identity, reconstruction, differential parity tests, and nested-path benchmarks.
- [ ] Run gofmt, full tests, race tests, vet, and benchmark on exact HEAD; inspect CI and record measured results.


## P7-652 — Structured lineage path differential stress coverage

- [x] Add deterministic randomized DAG parity tests against the formatted-path reference.
- [x] Cover shared routes, repeated path segments, terminal/unresolved states, and empty edge paths.
- [x] Verify workspace reuse across different graph batches.
- [x] Add deep-path benchmarks for 2/8/32 segments and 64 roots.
- [ ] Run gofmt, full tests, race tests, vet, and benchmarks on exact HEAD; inspect CI and record measured results.

## P7-653 — Dense node-slot dependency traversal

- [x] Build a batch-local mapping from graph lookup keys to dense uint32 node slots.
- [x] Convert forward adjacency to indexed edges and compact BFS/visited state.
- [x] Preserve unresolved/missing targets, source reference identity, and edge order.
- [x] Add targeted key-identity regression coverage and retain randomized DAG differential tests.
- [x] Improve CI test diagnostics with an always-uploaded JSON unit-test report.
- [ ] Obtain artifact/log output from a subsequent CI run, then run full tests, race, vet, and benchmarks on exact HEAD.

## P7-654 — Dense traversal stress coverage

- [x] Add high-fan-out/shared-DAG differential test with many roots and alternate paths.
- [x] Add deep-chain path reconstruction parity test.
- [x] Add high-fan-out benchmark matrix at multiple branching factors.
- [ ] Run gofmt, full tests, race, vet, and benchmarks on exact HEAD; inspect uploaded CI report.

## P7-655 — Reusable immutable graph index

- [x] Split graph-index construction from traversal.
- [x] Preserve the existing map-based helper as a wrapper.
- [x] Add multi-batch index/workspace reuse parity coverage.
- [x] Benchmark index-build and traversal costs separately.
- [ ] Run exact-HEAD formatting, full tests, race, vet, and benchmark matrix; obtain actionable CI logs.

## P7-656 — Dense source identities

- [x] Assign dense IDs to source-column names in the graph index.
- [x] Replace formatted reference identity strings with a structured key matching the existing identity contract.
- [x] Preserve terminal fallback paths in path identity and add differential coverage.
- [x] Add a benchmark for graphs with many distinct terminal sources.
- [ ] Run exact-HEAD gofmt, full tests, race, vet, and benchmark matrix; obtain actionable CI diagnostics.

## P7-657 — Appendable dependency result batches

- [x] Add append-oriented traversal over an immutable graph index and reusable workspace.
- [x] Preserve the existing allocating helper as a wrapper.
- [x] Test prefix preservation, backing-array reuse, multi-batch parity, and workspace isolation.
- [x] Benchmark allocating versus reusable result storage.
- [ ] Run exact-HEAD gofmt, full tests, race, vet, and benchmarks; obtain actionable CI diagnostics.


## P7-659 — Patched-index subgraph parity and tombstone lifecycle

- [x] Add differential tests for indexed output subgraphs after node deletion and insertion patches.
- [x] Verify deleted stable slots remain tombstones and are absent from the live slot lookup.
- [x] Verify indexed extraction parity before and after explicit stable-slot compaction.
- [x] Verify the compaction remap marks deleted slots as -1 and both stable-slot validators pass.
- [x] Exercise repeated delete/insert revisions to detect stale-slot traversal regressions.
- [ ] Run gofmt, full tests, race, vet, and benchmark on exact HEAD; obtain actionable CI diagnostics.
- [ ] Add randomized mixed node/edge/root patch differential tests once the current deterministic tombstone suite is green.


## P7-660 — Indexed before/after impact subgraphs

- [x] Add an indexed impact-subgraph API using the immutable before/after lineage indexes.
- [x] Reuse stable-slot indexed extraction for both sides of the diff.
- [x] Preserve added/removed output handling and deterministic affected-output ordering.
- [x] Add parity tests against the graph-based API, nil-index checks, and detached snapshot checks.
- [ ] Validate exact HEAD with gofmt, full tests, race, vet, and benchmark; restore actionable CI diagnostics.
- [ ] Extend indexed impact extraction with selective diffing for large snapshots after profiling identifies the dominant cost.


## P7-661 — Reverse-index affected-output queries

- [x] Add a public indexed query from source/intermediate node IDs to dependent output names.
- [x] Traverse reverse stable-slot adjacency rather than scanning every output's dependency closure.
- [x] Preserve root order and deduplicate overlapping paths and repeated source IDs.
- [x] Cover shared dependencies, root self-matches, tombstones, compaction, and invalid inputs.
- [ ] Run gofmt, `go test ./...`, `go test -race ./...`, and `go vet ./...` on the exact HEAD; diagnose the existing Actions failures.
- [ ] Add benchmark comparisons against per-output traversal before making performance claims.


## P7-662 — Batched changed-node impact extraction

- [x] Add a batch API that maps changed node IDs to affected outputs and their dependency subgraph.
- [x] Perform reverse reachability once for the whole change batch and extract all affected roots together.
- [x] Return a valid empty impact for isolated nodes without dependent outputs.
- [x] Test overlapping source/intermediate changes, parity with indexed extraction, input-slice isolation, and invalid batches.
- [ ] Validate exact HEAD with gofmt, `go test ./...`, race tests, vet, and targeted benchmarks.
- [ ] Add revision-to-revision incremental impact caching only after correctness and invalidation rules are specified.


## P7-663 — Snapshot reconciliation with impact result

- [x] Provide one API to apply a target graph snapshot and return its affected before/after output subgraphs.
- [x] Reuse the reconciliation diff during impact extraction instead of diffing the snapshots twice.
- [x] Preserve immutable base snapshots and support no-op transitions.
- [x] Compare transition impact against the standalone reference implementation.
- [ ] Validate exact HEAD with gofmt, `go test ./...`, race tests, vet, and targeted benchmarks.
- [ ] Add a bounded multi-revision impact accumulator with explicit coalescing semantics.


## P7-664 — Multi-revision impact aggregation

- [x] Aggregate impact across two or more adjacent immutable graph snapshots.
- [x] Preserve each transition diff while coalescing affected output names in deterministic first-seen order.
- [x] Retain intermediate add/remove semantics rather than collapsing them into a misleading endpoint no-op.
- [x] Extract first/final snapshot closures for the aggregate affected-output set.
- [x] Test three-revision transitions and invalid inputs.
- [ ] Validate exact HEAD with gofmt, `go test ./...`, race tests, vet, and targeted benchmarks.
- [ ] Add randomized multi-revision differential tests against independently computed per-transition impact.


## P7-665 — Multi-revision validation

- [x] Add deterministic randomized differential tests across variable revision counts and graph widths.
- [x] Compare every transition diff against independently computed indexed diffs.
- [x] Compare aggregate output ordering and endpoint subgraphs against independently assembled references.
- [x] Add a 12-revision × 500-output allocation-reporting benchmark.
- [ ] Run gofmt, `go test ./...`, `go test -race ./...`, `go vet ./...`, and the targeted benchmark on CI or a Go-enabled runner.
- [ ] Add mutation-heavy lifecycle scenarios (node/edge add, remove, and rewire) after baseline randomized coverage is validated.


## P7-666 — Net versus touched revision impact

- [x] Keep the union of all intermediate affected outputs for conservative reprocessing.
- [x] Add a first-to-last net diff and net affected-output set.
- [x] Test intermediate changes that revert exactly to the original graph.
- [x] Test net changes against the direct indexed diff reference.
- [ ] Run formatting, full tests, race detector, vet, and revision-impact benchmark in a Go-enabled CI environment.
- [ ] Continue with bounded/compact transition history and lifecycle mutation scenarios.


## P7-667 — Compact revision history projection

- [x] Provide a compact summary that omits heavy graph closures and transition diff payloads.
- [x] Preserve touched and endpoint-net output sets.
- [x] Identify transient-only outputs for audit/scheduling decisions.
- [x] Verify deterministic ordering and detached slice ownership.
- [ ] Add per-output revision-span lookup and lifecycle classification.
- [ ] Run gofmt, full tests, race detector, vet, and benchmarks on a Go-enabled runner.


## P7-668 — Per-output revision spans and lifecycle classification

- [x] Add an ordered per-output revision-span projection over a multi-revision impact.
- [x] Report zero-based first/last presence revisions and touched transition indexes.
- [x] Classify endpoint lifecycle as added, removed, changed, or transient.
- [x] Cover endpoint classifications, repeated touches, empty input, and detached result slices.
- [ ] Run gofmt, full tests, race, vet, and targeted benchmarks on the exact HEAD; obtain actionable CI diagnostics.

## Current continuation: P8-14 — Section-document execution conformance

P8-13 consolidates the program entry point and closes the syntax-diagnostic gate for both document forms. Next, validate the section-document contract end to end: malformed and duplicate declarations, shared/private member visibility, forward references, cross-section lookup, lazy failure timing, detached AST snapshots, and deterministic diagnostics. Preserve the unified `EvaluateProgram` API and add source-level tests before expanding section semantics.

## P8-14 — Section visibility and host-scope conformance

- [x] Verify non-shared members are not visible through cross-section exports.
- [x] Verify section expressions can resolve host-provided lexical bindings.
- [x] Verify local section members shadow parent bindings without modifying the parent.
- [ ] Run gofmt, full tests, race, vet, and exact-HEAD CI.

## Current continuation: P8-15 — Section graph preflight and failure isolation

Preflight the entire section document before creating runtime scopes: validate every section declaration, section name, member declaration, duplicate name, and AST value. Preserve lazy evaluation and cross-section forward references. Add tests proving malformed later sections do not cause writes to the caller's environment and that document errors are stable and deterministic.

## P8-15 — Section graph preflight and failure isolation

- [x] Reject mixed expression/section program shapes.
- [x] Preflight all section names and member declarations before creating the runtime scope.
- [x] Reject typed-nil member expressions as incomplete declarations.
- [x] Add malformed-later-section, nil-section, and host-environment isolation regressions.
- [ ] Run gofmt, full tests, race, vet, and exact-HEAD CI; investigate the previously observed Actions failure.

## Current continuation: P8-16 — Section document conformance matrix

Expand source-level coverage for empty sections, attributes, malformed nested expressions, forward references, cross-section visibility, and lazy failure timing. Ensure error identity and diagnostic ordering remain deterministic. Run focused tests first, then the full CI pipeline and fix any discovered failures before advancing.

## P8-16 — Section document conformance and CI repair

- [x] Remove the unused import that prevented `runtime` package compilation.
- [x] Apply typed-nil expression validation to direct `EvaluateSection` calls.
- [x] Cover empty-section exports and deterministic source-order duplicate-section errors.
- [ ] Obtain a fresh Actions run for exact HEAD and inspect its logs/artifacts.
- [ ] Confirm `go test ./...`, fuzz campaigns, `go vet ./...`, and `go test -race ./...`.

## Current continuation: P8-17 — Section metadata contract

Review the language specification and existing AST/parser behavior for section and member attributes. Document which attributes are retained as metadata, whether/how they are exposed to hosts, and whether attributes influence evaluation. Add tests for AST cloning and parser validation first. Do not invent runtime semantics or eagerly evaluate metadata without an explicit contract.

## P8-17 — M section visibility and global introspection

- [x] Permit qualified access to shared and non-shared members through `SectionName!Member`.
- [x] Resolve unique shared members by unqualified name across sections.
- [x] Preserve local-member shadowing over global shared names.
- [x] Raise `ErrAmbiguousSharedMember` lazily when a shared name has multiple definitions.
- [x] Add lazy `#sections` (all members) and `#shared` (shared members) records.
- [x] Correct the earlier P8-14 visibility assertion against the M specification.
- [ ] Merge host-provided global bindings into `#shared` with explicit collision semantics.
- [ ] Run tests, vet, race, and exact-HEAD CI when a runner executes job steps.

## Current continuation: P8-18 — Host global environment and section linking

Specify how caller-provided global bindings coexist with section-shared names, define collision behavior, and implement a stable merged `#shared` view. Then add document-linking support only after its opaque shared-record contract and closure behavior are tested.

## P8-18 — Host globals in #shared

- [x] Enumerate caller-visible host bindings from nearest to farthest lexical scope.
- [x] Include host bindings in the lazy `#shared` record.
- [x] Preserve lazy host-thunk evaluation while constructing and reading `#shared`.
- [x] Define lazy host/shared collision behavior with `ErrAmbiguousGlobalBinding`.
- [x] Add host-binding and collision regressions.
- [ ] Verify all semantics with executed Go tests, race, vet, and exact-HEAD CI.

## Current continuation: P8-19 — Shared-name resolution and linked documents

Audit name collisions involving section names, host globals, and shared members. Then design document linking around an opaque record of shared exports, ensuring linked closures remain isolated from accidental host-scope capture. Keep linking separate from ordinary in-document `#sections` / `#shared` introspection.

## P8-19 — Isolated section qualifier namespace

- [x] Move section-name bindings out of the ordinary identifier namespace.
- [x] Resolve `SectionName!Member` through the dedicated internal section namespace.
- [x] Include host bindings even when their spelling matches a section name.
- [x] Cover section/host and section/shared-member name collisions.
- [ ] Verify tests and race behavior on an executing runner.

## Current continuation: P8-20 — Linked document scope isolation

Define an explicit linked-document value that contains only a document's shared exports, does not capture the linking caller's lexical environment, and remains lazily evaluable. Add tests for name collisions across linked documents and for section-local values that must not leak into the linked export record.

## P8-20 — Linked document runtime

- [x] Add an opaque host `LinkedDocument` wrapper exposing shared exports as an M record.
- [x] Add `EvaluateLinkedDocument` for section documents only.
- [x] Snapshot host lexical binding tables at linked-document evaluation time.
- [x] Preserve lazy shared export thunks and exclude private section members.
- [x] Add `LinkDocuments` composition with deterministic duplicate-export rejection.
- [x] Cover host closure snapshots, laziness, composition, and invalid input.
- [ ] Add cross-document cycle, cancellation, and nested-scope stress tests.
- [ ] Confirm gofmt, tests, fuzz, vet, and race on a functioning CI runner.

## Current continuation: P8-21 — Linked document lifecycle and evaluation graph

Test cross-document dependency graphs, including cycles that cross a linked-record boundary. Verify repeated links preserve memoization semantics, host cancellation reaches nested linked exports, and nested host lexical scopes are captured with correct shadowing. Then add `Embedded.Value`-style retrieval only after the opaque embedding contract is stable.

## P8-21 — Linked document lifecycle and evaluation graph

- [x] Test a lazy dependency cycle crossing two linked documents.
- [x] Verify shared EvaluationContext propagation through linked record fields.
- [x] Verify repeated linking preserves export thunk memoization.
- [x] Verify canceled host contexts stop linked export reads before forcing members.
- [x] Verify nested host lexical scope shadowing survives environment snapshots.
- [ ] Execute the new tests, race detector, vet, and fuzz suites on a functioning runner.

## Current continuation: P8-22 — Embedded linked-document values

Add a typed host API for embedding and retrieving linked-document values, reject invalid embedded values explicitly, and verify that embedded records preserve lazy exports, closure boundaries, cancellation, and error propagation. Only after this API is stable should the standard library expose an `Embedded.Value`-compatible function.

## P8-22 — Embedded linked-document values

- [x] Add a validated host-side EmbeddedDocument handle.
- [x] Preserve lazy shared exports and install embedded exports in an Environment.
- [x] Reject nil handles and propagate lazy errors and cancellation.
- [ ] Do not claim M Embedded.Value support until a first-class Value representation exists.
- [ ] Execute the regression tests and all repository quality gates.

## Current continuation: P8-23 — First-class embedded-document Value design

Audit all Value operations before adding a dedicated kind: formatting/String, equality, clone/copy, metadata/type annotations, field access, record/list containment, serialization, error conversion, and standard-library registration. Define identity and evaluation-context rules, then implement the tag and M-level Embedded.Value intrinsic with conformance tests.

## P8-23 — First-class embedded-document Value

- [x] Add a distinct Value kind and host constructor/accessor.
- [x] Delegate lazy field access and enumeration to linked shared exports.
- [x] Preserve context cancellation and invalid-handle errors.
- [x] Integrate embedded values into field selection, record projection, and structural equality.
- [ ] Audit evaluator operators, type inference, equality, metadata, cloning, and serialization.
- [ ] Define embedded payload/path grammar and implement M Embedded.Value(value, path).
- [ ] Execute tests and repository quality gates.

### P8-23 continuation — Record and type standard library

- [x] Accept embedded values in record primitive and structural type checks.
- [x] Infer record shape through Type.ForValue.
- [x] Integrate Record field count/value/list/table/reorder/transform operations and lazy FieldOrDefault.
- [x] Keep process-local embedded handles out of the serializable host-value wire format.
- [ ] Complete audit of all value consumers, metadata/type operations, and cross-document lifecycle semantics.
- [ ] Execute tests and repository quality gates.

### P8-24 — Embedded record interoperability audit

- [x] Accept embedded values as Type.ForRecord field-descriptor records.
- [x] Accept embedded values in Error.Reason/Message/Detail field accessors.
- [x] Preserve embedded record reasons through explicit error and try conversion.
- [ ] Audit remaining record-kind gates and error conversion boundaries.
- [ ] Add nested embedded-document dependency/lifecycle and concurrency tests.
- [ ] Execute full Go tests, vet, and race gates with actionable CI logs.


## P8-70 — Generator terminal publication cancellation matrix

- [x] Reuse the post-callback owner-cancellation guard established in P8-69.
- [x] Cover canceled callbacks that return EOF and permanent errors.
- [x] Verify canceled terminal outcomes are discarded and a live consumer can retry.
- [ ] Execute focused tests, full tests, race detector, vet, and exact-HEAD CI on a functioning runner.

Next: continue the generator lifecycle audit at callback publication and consumer handoff boundaries, prioritizing uncovered interleavings over duplicating already-covered cases.


## P8-71 — Cancellation precedence over ignored transient errors

- [x] Cover a producer callback that ignores owner cancellation and returns a transient evaluation error.
- [x] Assert the canceled owner receives its context error rather than the callback's transient error.
- [x] Assert a live waiter takes over and publishes exactly one successful retry result.
- [ ] Execute focused tests, full tests, race detector, vet, and exact-HEAD CI on a functioning runner.

Next: continue auditing generator publication, wake-up, and terminal-state transitions for uncovered owner/waiter interleavings.


## P8-72 — Canceled successful owner and later-index takeover

- [x] Cover a live waiter requesting a later index while the initial producer is in flight.
- [x] Discard the successful callback result after its owner is canceled.
- [x] Verify takeover restarts at the first unpublished index and builds a contiguous prefix through the requested index.
- [ ] Execute focused tests, full tests, race detector, vet, and exact-HEAD CI on a functioning runner.

Next: inspect list-generator waiter wake-up and cancellation handoff under mixed-index contention; prioritize correctness gaps and production fixes over adding redundant scenario tests.


## P8-73 — Transient failure after all waiters cancel

- [x] Register multiple independent waiters on an in-flight producer.
- [x] Cancel all waiters without canceling the independent producer owner.
- [x] Return a transient error after no waiters remain.
- [x] Verify a later fresh consumer can take over and publish the first item.
- [ ] Execute focused tests, full tests, race detector, vet, and exact-HEAD CI on a functioning runner.

Next: audit mixed cancellation, transient failure, and later-index demand for any state transition that can strand `generating` or lose the producer callback; fix implementation defects where found.


## P8-74 — Canceled transient owner and later-index takeover

- [x] Combine owner cancellation with a callback that ignores cancellation and returns a transient error.
- [x] Keep a live waiter requesting a later index while the owner is in flight.
- [x] Verify cancellation takes precedence and the waiter rebuilds the contiguous prefix from index zero.
- [ ] Execute focused tests, full tests, race detector, vet, and exact-HEAD CI on a functioning runner.

Next: inspect generator lifecycle transitions around terminal EOF/permanent errors while consumers request mixed indexes; focus on any actual state inconsistency or redundant callback invocation.


## P8-75 — Mixed future-index waiters at EOF publication

- [x] Exercise multiple distinct future indexes waiting on one EOF callback.
- [x] Verify cached-prefix reads do not block behind EOF production.
- [x] Verify all future-index waiters receive the same out-of-range outcome and terminal references are released.
- [ ] Execute focused tests, full tests, race detector, vet, and exact-HEAD CI on a functioning runner.

Next: combine permanent-error publication with mixed-index consumers, distinguishing cached-prefix reads from indexes at and beyond the terminal failure boundary; investigate any inconsistent result or unnecessary producer invocation.


## P8-76 — Mixed-index consumers at permanent-error boundary

- [x] Combine cached-prefix reads with concurrent requests at and beyond a permanent-error boundary.
- [x] Verify prefix values survive, all future requests receive the memoized error, and no duplicate producer calls occur.
- [x] Verify permanent terminal state releases producer and pipeline references.
- [ ] Execute focused tests, full tests, race detector, vet, and exact-HEAD CI on a functioning runner.

Next: inspect cancellation arriving after a producer callback has returned but before terminal publication acquires the mutex; extend the deterministic publication-race coverage to both permanent errors and EOF, and fix any linearization inconsistency found.


## P8-77 — Cancellation exactly at terminal publication boundary

- [x] Deterministically pause after the producer callback returns and before terminal publication.
- [x] Verify cancellation overrides both EOF and permanent-error callback outcomes.
- [x] Verify no terminal state is published and a fresh consumer can take over.
- [ ] Execute focused tests, full tests, race detector, vet, and exact-HEAD CI on a functioning runner.

Next: inspect shared cancellation/wakeup paths and test custom contexts that cancel while many mixed-index waiters are parked; look for missed wakeups, leaked AfterFunc registrations, or waiters that fail to observe terminal publication.


## P8-78 — Waiter cancellation callback lifecycle

- [x] Audit `context.AfterFunc` registration and stop behavior around generator condition waits.
- [x] Add deterministic mixed canceled/live waiter lifecycle coverage.
- [x] Verify callback execution/completion for canceled waiters and successful callback stop for publication-woken waiters.
- [ ] Execute focused tests, full tests, race detector, vet, and exact-HEAD CI on a functioning runner.

Next: audit cancellation and condition broadcasts under repeated producer handoff and transient-error retries, including waiters arriving as `generating` changes; focus on missed wakeups and producer ownership handoff.


## P8-79 — Mixed-index repeated transient producer handoff

- [x] Add 24 mixed-index waiters and an initial transient failure.
- [x] Identify and cancel the actual retry owner while its callback ignores cancellation and returns a transient error.
- [x] Verify a remaining waiter takes ownership and serves the full prefix without duplicate production.
- [ ] Execute focused tests, full tests, race detector, vet, and exact-HEAD CI on a functioning runner.

Next: inspect producer handoff fairness and cancellation storms under repeated transient failures, including a waiter whose requested index is already cached while a later-index producer remains active.


## P8-80 — Cached-index reads during later-index production

- [x] Block a later-index producer after the existing prefix has been published.
- [x] Verify concurrent live readers of cached indexes bypass the active producer callback.
- [x] Verify canceled consumers still observe cancellation on cache hits.
- [x] Assert no duplicate production and no mutation of the active producer state.
- [ ] Execute focused tests, full tests, race detector, vet, and exact-HEAD CI on a functioning runner.

Next: continue the list-generator fairness audit with repeated transient failures and mixed cached/future-index demand; distinguish correctness from scheduling guarantees and avoid imposing FIFO semantics unless the M runtime contract requires it.


## P8-81 — Canceled producer panic and retry ownership

- [x] Block a producer callback, register a live waiter, cancel the producer owner, then release the callback into a panic.
- [x] Assert panic recovery does not override owner cancellation at the publication boundary.
- [x] Verify the canceled attempt does not poison shared terminal state.
- [x] Verify a live waiter retries the same unpublished index and publishes one contiguous value.
- [ ] Execute focused tests, full tests, race detector, vet, and exact-HEAD CI on a functioning runner.

Next: inspect panic recovery for nested generator callbacks and ensure panic conversion preserves useful error context without leaking or publishing canceled owner state.


## P8-82 — Nested generator cancellation and panic recovery

- [x] Compose an outer generator with an inner generator using the same EvaluationContext.
- [x] Cancel the outer owner while the inner callback is blocked, then release the inner callback into a panic.
- [x] Verify cancellation is not replaced by the recovered inner panic at either publication boundary.
- [x] Verify a live outer waiter retries and both generators publish one contiguous item.
- [ ] Execute focused tests, full tests, race detector, vet, and exact-HEAD CI on a functioning runner.

Next: audit nested generator permanent/transient error ownership and ensure terminal errors are memoized only at the correct lazy boundary.


## P8-83 — Nested generator error ownership

- [x] Verify permanent inner errors remain discoverable and memoized at both generator boundaries.
- [x] Verify permanent failure releases both producer closures and prevents repeated callbacks.
- [x] Verify transient resource-budget errors leave both generators retryable.
- [x] Verify a fresh EvaluationContext can retry the same nested index successfully.
- [ ] Run focused tests, full suite, race detector, vet, and exact-HEAD CI on a functioning runner.

Next: exercise mixed Thunk → Generator → Thunk nesting, including cancellation, permanent failure identity, and transient retry behavior.


## P8-84 — Mixed Thunk → Generator → Thunk chain

- [x] Verify successful values are memoized across all three lazy layers.
- [x] Verify transient inner-thunk budget failures leave all layers retryable.
- [x] Verify a fresh EvaluationContext retries the same chain and publishes one value.
- [x] Verify permanent root-cause identity survives all three layers and is memoized.
- [ ] Run focused tests, full suite, race detector, vet, and exact-HEAD CI on a functioning runner.

Next: audit nested lazy cycle detection and evaluation-depth accounting across mixed Thunk/Generator/record/list boundaries; repair any bypasses.


## P8-85 — Thunk depth accounting and mixed lazy recursion

- [x] Identify the gap: direct Thunk.Force chains did not reserve EvaluationContext depth frames.
- [x] Charge depth only to the caller that owns thunk evaluation; cached reads and waiters do not consume frames.
- [x] Leave a thunk pending and retryable when its depth reservation fails.
- [x] Verify depth release after depth rejection, successful retry, and indirect cycle failure.
- [ ] Run focused tests, full suite, race detector, vet, and exact-HEAD CI on a functioning runner.

Next: audit depth accounting at lazy record fields, list transforms, table row callbacks, and native/extension invocation boundaries; ensure every user-code callback is covered exactly once.


## P8-86 — Callable activation depth accounting

- [x] Reserve shared depth for eager/contextual NativeFunction callbacks.
- [x] Reserve shared depth for lazy NativeFunction callbacks.
- [x] Reserve shared depth for Closure body execution and return validation.
- [x] Add regression tests proving nested evaluator entry cannot bypass the call-frame budget and all frames are released.
- [ ] Validate focused tests, full suite, race detector, vet, and CI on a functioning Go runner.

Next: audit host extension/dispatcher execution and callbacks reached from table/list APIs, ensuring call boundaries are charged once without double-counting ordinary AST recursion.


## P8-87 — Legacy extension callable boundary

- [x] Identify the generic Callable fallback that bypassed callable activation accounting.
- [x] Reserve shared EvaluationContext depth around legacy Callable.Call without changing the public interface.
- [x] Add a regression test for an extension re-entering the evaluator through a captured context.
- [ ] Verify all List/Table higher-order callbacks and extension dispatch paths converge on the accounted dispatcher.
- [ ] Run focused tests, full suite, race detector, vet, and CI on a functioning Go runner.

Next: trace and test the callback dispatcher used by List.Transform/Select/TransformMany and Table.TransformRows/Columns/Group. Avoid adding redundant depth charges at both the library wrapper and callable dispatch boundary.


## P8-88 — Higher-order callback dispatcher

- [x] Audit List.Transform pipeline, List.TransformMany, and Table.Group callback dispatch.
- [x] Find and fix legacy Callable bypass in invokeHostFunction.
- [x] Add direct regression coverage for a context-capturing legacy extension dispatched as a higher-order callback.
- [ ] Trace invokeMFunction and Table.TransformColumns iterator callback paths.
- [ ] Add integration tests covering List/Table M callbacks and legacy extension callbacks across lazy/retry paths.
- [ ] Run focused tests, full suite, race detector, vet, and CI with usable logs.

Next: complete callback-path inventory and prove exactly-once depth charging, including Table.TransformRows, Table.TransformColumns, and Table.Group.


## P8-89 — Legacy Callable accounting consolidation

- [x] Consolidate evaluator and higher-order callback legacy Callable accounting in one helper.
- [x] Preserve specialized NativeFunction and Closure invocation paths.
- [x] Cover panic cleanup and nil-context behavior.
- [ ] Resolve the exact invokeMFunction implementation and verify its legacy Callable behavior.
- [ ] Add Table.TransformRows and List.Generate integration tests for legacy extension callbacks.
- [ ] Run focused tests, full suite, race detector, vet, and CI with usable logs.

Next: close the invokeMFunction trace and complete callback-path integration coverage before marking the shared depth-budget audit complete.


## P8-142 — ExpandListColumn iterator cleanup lifecycle

Audit and enforce the same terminal lifecycle contract across list/table adapters: explicit Close is idempotent and replays cleanup errors; EOF closes owned upstream iterators and reports close failures; permanent read failures aggregate with cleanup failures; transient context-scoped failures remain retryable without closing the source. Acceptance requires direct lifecycle tests, composed consumer coverage, gofmt, full tests, race, vet, pinned Unicode/fuzz gates, and exact-HEAD CI.


P8-142 follow-up: permanent failures from list-field evaluation, list iteration, row expansion, and working-set admission now pass through the same failure boundary: transient context errors remain retryable, while permanent failures close the owned source and retain cleanup causes. This closes the non-outer-Next failure paths in the adapter.

## P8-143 — ExpandTableColumn terminal lifecycle

Unify the outer and nested iterator ownership contract in `Table.ExpandTableColumn`: normal EOF closes the outer source; permanent outer/nested read or row-conversion failures terminate and clean up all owned iterators; cleanup errors remain discoverable with `errors.Is`; transient context failures retain resumable state; explicit Close detaches owned references and is idempotent. Require direct lifecycle regression tests and exact-HEAD formatting, unit, race, vet, fuzz, and compatibility validation.


## P8-144 — Combine / TransformColumns terminal lifecycle

Unify cleanup for sequential multi-source Combine and resumable per-cell TransformColumns. Permanent working-set failures must terminate and close owned iterators; transient budget/cancellation failures must preserve resumable cursor state. EOF and explicit Close must share idempotent cleanup, replay cleanup failures, and release retained references. Acceptance requires lifecycle regressions plus exact-HEAD formatting, unit, race, vet, fuzz, and compatibility validation.


## P8-145 — TransformRows terminal-state contract

Make the lazy TransformRows generator cache permanent open/read/transform/cleanup failures, distinguish successful EOF from failure, and never reopen after exhaustion. Preserve transient cancellation and evaluation-budget retry. Acceptance includes replay, exactly-once Close, read-plus-close aggregation, and repeat EOF tests.


## P8-146 — Shared transform iterator lifecycle

Harden the generic row transform adapter used by ExpandRecordColumn and other row-shaping operations. Permanent working-set failures must close owned upstream iterators and cache aggregated terminal errors; transient cancellation/budget errors must retain pending rows and remain retryable. Verify callback failure, EOF close failure, exactly-once cleanup, and retry behavior.


## P8-147 — Multi-source iterator lifecycle matrix

Add regression coverage for iterators owning nested/outer cursors or switching among input tables. Verify exactly-once cleanup, aggregated primary and cleanup errors, terminal error replay, and release of cursor/schema/pending-row references. Extend next to join/group operators with materialized and streaming sides.


## P8-148 — Join and Group terminal lifecycle

Make all permanent streaming Join failures replayable after cleanup, close the probe source at final EOF, and replay GroupLazy explicit inner-close failures. Extend tests across read/close aggregation, EOF cleanup, exactly-once close, and retained-reference release. Follow with GroupIncremental accumulator ownership and Join retained-reservation retry tests.


## P8-149 — GroupIncremental cleanup matrix

Verify reverse-order accumulator cleanup, source/accumulator cleanup-error aggregation, and exactly-once closure under multiple simultaneous failures. Follow with factory panic boundaries, accumulator identity assumptions, and reservation release under failing Close implementations.


## P8-150 — Accumulator ownership and factory panic safety

Make GroupIncremental reject typed-nil and reused pointer accumulators; convert factory panic into an ordinary error so already-owned instances are closed. Follow with a runtime-wide callback panic policy and reservation-release tests for failing Close callbacks.


## P8-151 — Cleanup panic isolation and reservation release

Isolate accumulator Close panics so cleanup continues in reverse ownership order; verify GroupIncremental releases all temporary working-set reservations after factory panic, Close error, and Close panic. Next audit iterator and operator cleanup callbacks before defining a broader panic policy.


## P8-161 — Filter → Project rejected-decision cancellation boundary

Add a direct regression for the Filter → Project fused path when a predicate returns false and cancels the caller context. The retry must commit the retained rejection, continue to the next source row, invoke each later predicate exactly once, and project only surviving rows. Assert callback counts, source advancement, output fields, and exactly-once Close. Continue with the Filter/Project/Distinct fused combinations and cross-context retained-byte reservation transfer tests.


## P8-162 — Distinct reservation transfer failure paths

Extend the successful cross-context reservation regression with a destination-budget failure case. A failed transfer must leave the old reservation and its balance untouched; a later retry after destination capacity is available must transfer exactly once. Also verify Close after failed transfer, idempotent cleanup, and balance release under the owning context.


## P8-163 — Distinct reservation transfer rollback

Verify that a failed destination reservation does not replace or release the old reservation. Cover successful retry with a new context, Close immediately after failed transfer, Close after successful retry, and repeated Close. Continue with real iterator-level context switching and fused Filter → Project → Distinct cancellation recovery.


## P8-164 — Distinct iterator live-index transfer failure

Move beyond helper-only tests: create retained hash-index state through actual Distinct.Next calls, reject a cross-context transfer under an insufficient budget without advancing the source, retry with a new context, and verify correct output and cleanup. Follow with fallback-index and fused-operator variants.


## P8-165 — Distinct fallback index context transfer

Force comparer-backed fallback storage, preserve its retained values when a destination context cannot afford the full balance, retry under a fresh context, and prove subsequent duplicate detection remains correct. Follow with cancellation while a fallback comparison is pending and fused pipeline coverage.


## P8-166 — Pending fallback decision across context switch

Cancel the active context immediately after a comparer returns a duplicate decision. Retry under a fresh context and verify that the completed decision is committed once, the comparer is not called again for that row, the next unique row is delivered, and retained resources are released correctly.


## P8-167 — Fused Project → Distinct cancellation recovery

Use the concrete fused wrapper with a comparer-backed fallback index. Cancel immediately after a duplicate decision, then resume under a new EvaluationContext. Verify the projected pending row, distinct decision, selected-field shape, source cursor, comparer call count, reservation ownership, and upstream cleanup. Follow with Filter → Project → Distinct composition.


## P8-168 — Filter → Project → Distinct recovery pipeline

Exercise the composed `filterProjectTableIterator` → `projectDistinctTableIterator` path with rejected, unique, duplicate, and trailing unique rows. Cancel after a completed comparer decision, migrate retained Distinct memory to a new EvaluationContext, and prove filter/comparer callbacks and upstream cursor progress are not replayed. Verify final projection shape and EOF cleanup.


## P8-169 — Failed context-transfer atomicity and pipeline accounting

In the Filter → Project → Distinct composition, interrupt after a completed duplicate decision, attempt migration to a destination context with insufficient byte budget, and verify no ownership, pending-state, source-cursor, callback, fallback-index, or operator-counter mutation. Then retry with sufficient budget and assert exact callback and Filter/Project accounting plus cleanup.


## P8-170 — Partial projection recovery in Project → Distinct

Use lazy record fields to force a transient failure partway through Project. Retry under a different EvaluationContext and verify completed fields are not evaluated again, the projection cursor resumes at the failed field, the source is not reread, and retained resources are rebound and released correctly.


## P8-171 — Repeated cancellation and resource transfer

Exercise a fused Filter → Project → Distinct pipeline where cancellation occurs after a Filter decision and again after a Distinct comparer decision. Verify both decisions survive retries, a failed destination-context reservation leaves the original owner untouched, a later transfer succeeds, and EOF closes/releases exactly once.


## P8-172 — Composed partial projection recovery

Exercise Filter → Project → Distinct with cancellation during a later projected field. Preserve upstream progress and completed fields; retry only the interrupted field. Follow with comparer-decision cancellation and repeated projection cancellation.

## P8-173 — Comparer decision cancellation boundary

Exercise comparer-backed Distinct when user callback code returns a decision and cancels the active context before commit. Preserve the decision across context switch without replaying observable user code. Follow with repeated cancellation at the projection boundary.

## P8-174 — Repeated projection cancellation

Cancel from a lazy projected-field thunk on consecutive consumer contexts in Filter → Project → Distinct. Verify field cursor, source row, Filter decision, and callback counts across all attempts. Next investigate the Actions runner failures and validate the accumulated regression suite before expanding the operator matrix.


## P8-175 — Group → Filter → Project recovery

Build a real lazy Group → Filter → Project chain. Cancel immediately after the Filter callback returns its decision, then retry with a fresh context and verify the decision is committed once, Project emits all expected grouped rows, and EOF cleanup is correct. Follow with Group → Filter → Project budget-transfer and cancellation during Group's blocking initialization.


## P8-176 — Distinct → Group aggregation recovery

Compose Distinct with local streaming Group and cancel after an aggregation callback has returned its result. Verify that the aggregation checkpoint is retained, duplicate source keys are removed upstream, later groups are emitted, and EOF releases resources. Follow with cross-context budget transfer and Group initialization retry.


## P8-177 — Join → Distinct → Group cancellation recovery

Compose hash Join, Distinct, and local streaming Group. Cancel after a user aggregation callback returns its first completed result. Verify duplicate joined rows are eliminated, the aggregation checkpoint is not replayed, the next group is delivered, and source resources close exactly once. Next focus: resource-budget ownership across contexts in the composed pipeline and cancellation during Join/Group initialization.


## P8-178 — Composed retained-budget transfer

Verify Join → Distinct → local streaming Group resource ownership across EvaluationContext switches. A failed transfer to an undersized context must be atomic, leave the original reservation untouched, and preserve the pending group. A later sufficient context must resume; Close must refund all context-owned reservations and close sources exactly once. Next: exercise cancellation during Join initialization and Group boundary discovery, then broaden source-level M query execution coverage.


## P8-179–P8-182 — Lifecycle and end-to-end M execution

- P8-179 audit: existing GroupIncremental tests cover aggregated source/accumulator cleanup errors, continued cleanup, panic recovery, and reservation release.
- P8-180 audit: existing Join build-cancellation test covers unpublished partial index rollback, retained snapshot retry, and no repeated key evaluation.
- P8-181 audit: existing Group EOF-cancellation test covers durable EOF, deferred aggregation, and exactly-once source close.
- P8-182: add parser-to-evaluator-to-standard-library-to-table integration coverage using an M source query with FromRows → Join → Distinct → Group → RowCount. Validate the materialized schema and values.
- Next focus: close remaining gaps between expression-level M execution and lazy table execution, especially context cancellation and error propagation across standard-library boundaries.


## P8-183 — M-source lazy Filter cancellation retry

Add expression-level cancellation coverage across parser, evaluator, standard-library invocation, and lazy table iteration. A contextual host function returns a predicate decision while canceling the active context; retry must commit the pending row without replaying either the callback or upstream source pull. Next: extend this pattern to M-source Group aggregations and Join build/probe cancellation, then address the failing Actions diagnostics so exact-HEAD validation can be restored.


## P8-184–P8-185 — M-source Group and error boundaries

- P8-184: exercise Table.Group aggregation cancellation through parsed M source and a contextual host function; preserve the completed aggregation across retry.
- P8-185: exercise a structured Error.Record raised from a lazy Table.AddColumn generator, forced by Table.ToRecords, and caught by M try.
- Next: P8-186/187 extend cancellation and failure recovery to Join through M source where its eager/lazy boundary permits, then add broader query acceptance and verify the failing Actions workflow.


## P8-186–P8-187 — M cancellation semantics and Join

- P8-186: distinguish host execution cancellation/deadline from ordinary M errors; `try` must not swallow cancellation.
- P8-187: verify the M `Table.Join` materialization path propagates host cancellation raised during lazy join-key evaluation and still closes its input.
- P8-188: exercise cancellation/error behavior across nested joins and composed query operators.
- P8-189: add broader standard-library acceptance coverage and investigate why Actions fails without exposing step summaries/artifacts.


## P8-188 — M-source JoinKind conformance

- Added parsed-M coverage for all six Table.Join kinds, checking result cardinality and output schema on asymmetric inputs.
- P8-189: extend the same source-level conformance to NestedJoin and ExpandTableColumn, including empty matches and unmatched rows.
- P8-190: continue broad standard-library acceptance and diagnose CI failures once step-level diagnostics become available.


## P8-189–P8-190 — NestedJoin and query composition

- P8-189: M-source coverage for NestedJoin + ExpandTableColumn, including empty right input with declared schema, unmatched left rows, and repeatable nested-table enumeration.
- P8-190: composed M-source acceptance pipeline through NestedJoin, expansion, filtering, grouping, and row conversion.
- P8-191: audit recent M-source tests for API/semantic assumptions and close gaps found by inspection.
- P8-192: continue query-engine acceptance coverage and obtain actionable CI diagnostics; do not treat missing logs as successful validation.


## P8-191–P8-194 — Nested expansion recovery and validation

- P8-191: M-source NestedJoin + ExpandTableColumn cancellation recovery with a lazy nested payload.
- P8-192: inspect and harden retry/cleanup boundaries for nested expansion, especially pending outer/nested row ownership and close behavior.
- P8-193: audit recent M-source tests against parser, table constructors, and evaluation-context contracts; repair any mismatched expectations.
- P8-194: restore actionable CI validation and expand end-to-end query conformance without marking unexecuted tests as passing.

## P8-192 — Nested expansion pending-row ownership

Audit the retry/cleanup boundary after a nested iterator yields a row but evaluation of one of its selected fields fails transiently. The iterator must retain the pending outer and nested rows so a healthy retry can resume without another source pull. Explicit Close must discard both retained values, clear ownership flags, and close nested and outer iterators exactly once. Regression coverage lives in `runtime/table_expand_table_column_pending_close_test.go`. Next: audit source-level tests and evaluation-context contracts, then restore actionable CI diagnostics before claiming validation.

## P8-193 — ExpandTableColumn lifecycle test declaration audit

The lifecycle follow-up test file was confirmed to start with a byte-for-byte copy of the original lifecycle test file, duplicating package-level declarations. Remove the redundant original and retain the follow-up superset, including its additional outer EOF, outer read/close aggregation, and nested EOF/outer cleanup tests. Continue auditing M-source fixtures and EvaluationContext assumptions. Validate the exact resulting HEAD with gofmt, go test, race, and vet when a functioning runner is available; do not infer test success from source inspection.

## P8-193 follow-up — M-source JoinKind row-value assertions

Strengthen the parsed-M `Table.Join` acceptance test to validate actual row values and order for Inner, LeftOuter, RightOuter, FullOuter, LeftAnti, and RightAnti. Include synthesized null values and anti-join side-only schemas. This complements lower-level stream-join tests by covering M standard-library dispatch and observable result values.

## P8-194 — M-source NestedJoin JoinKind conformance

Add parser-to-runtime acceptance coverage for every JoinKind accepted by `Table.NestedJoin`. Assert observable row ordering, unmatched-left behavior, synthetic right-only rows, and nested table cardinality. Follow with type/schema and comparer edge-case audits; do not treat these fixtures as passing until exact-HEAD CI or local Go execution is available.

## P8-195 — NestedJoin comparer argument boundary

Reject ambiguous multiple variadic comparer-list arguments rather than silently using only the first. Preserve the existing M-source validation matrix for comparer function kind, per-key arity, return values restricted to -1/0/1, and composite keys. Continue with null-key and error/cancellation propagation cases.

## P8-196 — Join NULL-key semantics

- Preserve M equality behavior for NULL join keys consistently across flat `Table.Join` and nested `Table.NestedJoin`.
- Extend conformance coverage to custom comparers, composite keys containing NULL, and equality-fallback values.
- Continue auditing comparer error/cancellation propagation and nested output schema metadata.

## P8-197 — Composite Join NULL components

- Keep flat and nested join equality consistent when composite keys contain NULL.
- Add coverage for comparer-driven composite keys and comparer errors/cancellation around NULL values.
- Follow with schema propagation tests for nested table columns and expanded fields.

## P8-198 — NestedJoin expansion schema

- Preserve nested table row field types and Optional metadata through NestedJoin and ExpandTableColumn.
- Keep required-nullable distinct from optional: NULL is a valid value for the former; an absent optional field is synthesized as NULL while retaining Optional in the schema.
- Next audit: nullable nested-table values, missing required nested fields, and type propagation through subsequent projection/transform operators.

## P8-199 — Nullable nested-table expansion

- Treat a NULL table-valued cell and an empty nested table as zero-row expansion inputs without discarding declared row schema.
- Preserve the distinction between required nullable fields and optional fields that are absent from a physical nested record.
- Next: test missing required nested fields as deterministic errors, then verify type metadata survives ExpandTableColumn followed by SelectColumns and TransformColumns.

## P8-200 — Required-field cleanup and schema pipeline

- Verify missing Required nested fields fail deterministically and release nested/outer iterator ownership exactly once.
- Verify expanded field type and Optional metadata survive SelectColumns, then are updated only when TransformColumns declares a new output type.
- Next: audit schema metadata propagation through RenameColumns, ReorderColumns, and nested projection paths; keep runtime semantics and schema metadata aligned.


## P8-201 — Synthesized-column structural type consistency

- Ensure `MissingField.UseNull` produces a complete structural `any` type, not only the legacy `TypeName` string, in `Table.SelectColumns` and `Table.ReorderColumns`.
- Assert `Type`, `TypeName`, and `Optional` agree for synthesized columns; preserve existing source-column metadata and lazy row behavior.
- Next: verify nested expansion metadata through RenameColumns and ReorderColumns, then audit schema propagation in nested projection paths and M-source acceptance.

## P8-202–P8-203 — Expanded schema through column reordering

- Add an end-to-end runtime regression for ExpandTableColumn → ReorderColumns.
- Assert expanded nested primitive types and Optional metadata remain unchanged after reordering.
- Verify optional nested fields absent from physical rows are materialized as null while their Optional schema marker remains intact.
- Assert output field order, row values, and lazy plan operation identities.
- Next: add rename coverage using the repository's actual RenameColumns implementation, then extend to multi-level nested projections and Table.Schema source-level assertions.

## P8-204 — Expanded schema through rename

- Add a regression that expands a nested table and renames the resulting fields using the public Table rename operation.
- Assert primitive type annotations and Optional metadata survive the rename, including an optional field absent from the physical nested row.
- Verify renamed values preserve the source values and optional absence becomes null.
- Note: the current eager Table.RenameColumnsWithContext path materializes lazy inputs; do not assert a lazy plan identity for this path until the operator is implemented as a lazy table transform.

## P8-205 — Lazy RenameColumns execution

- `Table.RenameColumnsWithContext` now keeps lazy input tables lazy instead of materializing them before renaming.
- The returned table exposes the renamed schema immediately and opens the source iterator only when consumed.
- Row transformation uses the shared retryable transform iterator, preserving source iteration and cleanup behavior.
- Preserve upstream column-lineage paths while updating output names; synthesize direct lineage only when the source has no recorded lineage.
- Add a regression asserting no source iterator is opened during rename, the plan reports `RenameColumns`, and materialization yields renamed values with the original type annotation.
- Remaining validation: run the complete Go test suite and inspect CI logs when GitHub exposes them; the Actions wrapper currently reports failed jobs but returns no downloadable log content.
## P8-206 — Expand → Rename → Reorder lineage composition

- Add an end-to-end plan regression for the three-operator sequence `ExpandTableColumn → RenameColumns → ReorderColumns`.
- Assert that the expanded output keeps its original nested source column and nested field path after renaming and reordering.
- Validate the traced lineage graph and assert the plan tree preserves all three operator nodes in order.
- This specifically protects provenance propagation across a schema-only rename between a nested expansion and a downstream projection/order operation.

## P8-207 — Preserve upstream lineage through ReorderColumns

- Fixed ReorderColumns lineage construction to retain an existing output column's complete provenance instead of replacing it with a shallow direct mapping.
- Preserve nested source paths, multi-input source descriptors, source columns, and expression references by cloning the existing lineage entry.
- Keep MissingField.UseNull synthesized columns absent from source lineage.
- The existing end-to-end ExpandTableColumn → RenameColumns → ReorderColumns regression now exercises the previously missing propagation case and validates the traced lineage graph.
- Full Go test execution remains pending; CI job logs are currently unavailable through the connected GitHub interface.


## P8-208 — Preserve upstream lineage through SelectColumns

- Updated the lazy standard-library SelectColumns operator to inherit complete lineage entries for projected columns instead of rebuilding shallow direct mappings.
- Preserve nested source paths and other provenance metadata through projection after ExpandTableColumn and RenameColumns.
- Keep MissingField.UseNull synthesized fields excluded from physical source lineage.
- When an upstream lineage entry is absent, retain the existing direct-lineage fallback.
- Full Go test execution and CI diagnosis remain outstanding; current Actions job metadata does not expose step logs.


## P8-209 — Eager column-transform lineage parity

- Eager `RenameColumnsWithContext` and `SelectColumnsWithContext` now preserve upstream column-lineage entries rather than returning a new table with empty provenance.
- Preserve nested source paths through eager materialization followed by rename and projection; record the eager operators and their input table in the execution plan.
- Rename lineage entries are deep-cloned so mutating output path/source slices cannot alias the input table's provenance.
- Added an eager nested-lineage regression covering ExpandTableColumn → Materialize → RenameColumns → SelectColumns and validating the traced lineage graph.
- CI remains failing with inaccessible job logs; no claim of local test success is made.


## P8-210 — Materialization preserves provenance

- Fixed `Table.Materialize` / `materializeWithReservationAndStats`: a snapshot now deep-copies the source table's complete column-lineage metadata instead of returning only detached columns and rows.
- The snapshot plan is represented as `Materialize` with the source table retained as its plan child, so lineage tracing and plan inspection can cross the eager snapshot boundary.
- Extended the eager nested-lineage regression to assert provenance immediately after materialization, before rename and projection.
- Validation status: GitHub Actions runs in this workstream have reported failure, and the connector has not exposed job logs/steps. No local Go test execution was available in this session; tests remain unverified.


## P8-211 — Direct SelectColumns remains lazy

- Changed `Table.SelectColumnsWithContext` for iterator-backed tables: it now validates the requested schema, reserves projection schema budget, and returns a lazy `NewLazyTable` projection instead of materializing the complete source first.
- Row projection is performed by `transformTableIterator`, preserving cancellation, row-budget accounting, retry behavior, and iterator close propagation.
- The projected plan records `SelectColumns` and its source table; selected columns inherit deep-cloned lineage, while columns without explicit lineage receive direct lineage.
- Added `TestSelectColumnsWithContextKeepsLazyInputLazy`, asserting the source factory is not invoked during projection construction, the output remains lazy, nested lineage survives, and the projected row is correct.
- Validation status: source changes and regression test committed; no local Go test runner was available. Recent GitHub Actions test jobs fail but expose no logs through the available interface, so CI cause remains undiagnosed.

## P8-212 — Lazy SelectColumns zero-column parity

- Align iterator-backed Table.SelectColumns with the eager contract for an empty projection: a non-empty table must fail rather than silently emit empty records.
- Preserve laziness: do not open the source iterator while constructing the projection; defer the error until the first row is consumed.
- Keep zero-column projection of an empty table valid, with an empty schema and no rows.
- Add regression coverage for deferred failure, exactly-once source opening, and the empty-table case.
- Validation status: implementation and regression test committed; exact-HEAD Go test and CI result still require confirmation.

## P8-213 — Verify zero-column projection on an iterator-backed empty source

- Strengthened the P8-212 regression so the valid empty-table case is exercised through NewLazyTable and its iterator factory, not only through a materialized table.
- The test now verifies that a lazy empty source can be projected to an empty schema and materialized without producing rows or a false zero-column error.
- Validation status: regression test committed; Go test execution and Actions result still need confirmation.
## P8-214 — Lazy RenameColumns budget parity and regression coverage

- Added a dedicated regression proving RenameColumns does not open an iterator-backed source during construction, preserves the renamed schema's structural type and Optional metadata, and remains repeatable across independent traversals.
- Lazy RenameColumns now reserves schema budget before returning its projected table and reserves per-row output-field budget before rebuilding each record.
- Reuses the existing retryable transform iterator so transient byte-budget failures retain the pending source row rather than dropping it.
- Validation status: implementation and regression test committed; GitHub Actions job logs remain unavailable, so exact test outcome is not yet confirmed.
- Follow-up regression: force a transient byte-budget failure while rebuilding a renamed row, assert temporary working-set bytes are released, then retry with a fresh evaluation context and verify the same pending row is returned without data loss.
## P8-215 — Lazy ReorderColumns budget parity and retry safety

- `Table.ReorderColumns` now normalizes a nil evaluation context, checks cancellation before constructing the lazy operator, and reserves output-schema memory before returning it.
- Each reordered row reserves output-field memory before allocating the reordered record, including synthesized `MissingField.UseNull` columns.
- Added a regression using an iterator-backed source: construction does not open the source, a deliberately insufficient byte budget produces a transient failure, temporary transform memory is released, and retry with a fresh context returns the same pending row in the requested order.
- Validation status: implementation and regression committed; Actions outcome must be checked separately and is not assumed to pass.
## P8-216 — Shared lazy record-projection execution path

- Introduced `newLazyRecordProjectionIterator` as the common execution boundary for schema-only row transformations. It checks cancellation, reserves the output-row budget before allocating the output field slice, validates the produced field count against the declared schema, and constructs the output Record.
- Routed standard-library `Table.SelectColumns`, `Table.ReorderColumns`, and `Table.RenameColumns` through the shared iterator.
- Routed the public `Table.RenameColumnsWithContext` lazy path through the same helper, removing its separate budget/record-construction implementation.
- Kept operator-specific field selection, missing-field handling, rename mapping, plan metadata, and column lineage in their respective operators.
- Validation status: code refactor committed. Exact Go test execution remains unverified because Actions jobs have continued to fail and their logs are not exposed through the available GitHub interface.
- Follow-up test correction: fixed the Lazy RenameColumns retry assertion to compare against `TextValue("seven").String()`; the earlier escaped literal expected a different representation and could itself fail despite correct row recovery.

## P8-217 — Compose pass-through column lineage across operators

- Changed the shared pass-through lineage builder to resolve each output field against the source table's existing lineage before falling back to a direct source mapping.
- A rename now changes only the output name; it no longer resets the original source column and source operation to the immediately preceding operator.
- Routed SelectColumns and ReorderColumns through the same composition helper. Synthesized MissingField.UseNull fields remain absent from physical-source lineage.
- Added a multi-operator regression covering Rename → Select → Rename → Reorder. It checks original source names and operations, validates the resulting lineage graph, and checks the dependency matrix.
- Validation status: implementation and regression committed. GitHub Actions run #7430 reports failure; job logs/steps are not available through the connector, so the cause and exact test result remain unknown.

## P8-218 — Multi-input lineage composition regression

- Audited the existing multi-input lineage representation used by Join and Combine. Both operators already record explicit input indexes and source-column identities; the recursive graph tracer follows those references into each input plan.
- Added an end-to-end Table.Combine regression where two independent inputs rename different physical fields (left_id, right_id) to the same output name (key). The resulting lineage graph must branch to both original source columns, retain input indexes 0 and 1, validate successfully, and expose both terminal references in the dependency matrix.
- This batch intentionally strengthens executable evidence before changing established multi-input lineage structures; no speculative schema change was made to Join/Combine metadata.
- Validation status: regression committed; exact test execution is pending. Prior Actions failures remain unresolved because job logs are unavailable.
## P8-219 — Join lineage composition across renamed inputs

- Added an end-to-end standard-library regression for a flat inner Join whose left and right inputs independently rename their physical join keys before joining.
- The test traces every output field through the Join node and the upstream Rename nodes, verifies the original physical source field, checks left/right child indexes, validates the complete table graph, and checks dependency-matrix source identity.
- Existing Join metadata already records explicit `ColumnLineageSource.InputIndex`; this change verifies that multi-input identity survives upstream single-input transformations rather than introducing a parallel lineage representation.
- Validation status: code and regression committed; CI result is checked separately. No local test execution is claimed.
## P8-220 — NestedJoin / ExpandTableColumn field-scoped lineage

- Fixed recursive lineage traversal so an ExpandTableColumn selector is carried into the NestedJoin multi-source mapping. An expanded output now follows only the matching nested right-side field instead of inheriting every field in the nested table.
- Made graph vertex identity selector-aware. Multiple expanded outputs that traverse the same NestedJoin node through different nested field paths now retain independent source edges and cannot suppress one another through node de-duplication.
- Added an end-to-end NestedJoin → ExpandTableColumn (two selected fields) → RenameColumns regression. It verifies each output reaches only its corresponding original right-side field, preserves the right input index and nested source path, validates the graph, and checks the full dependency matrix.
- Validation status: implementation and regression committed; Actions status is checked separately. No local test execution is claimed.
## P8-221 — Composable nested lineage selector paths

- Extended nested multi-source matching from exact path equality to path-prefix matching. A selector such as `payload.profile.name` can now resolve the NestedJoin source selector `payload`, while forwarding the remaining `profile.name` path into the right input lineage.
- Separated the path recorded on the current graph edge from the remaining selector passed into the child traversal. This preserves the operator-local selector while allowing deeper nested expansions to continue resolving upstream.
- Expansion mappings now carry their own source selector together with any remaining nested selector, so chained ExpandTableColumn / ExpandRecordColumn operations can compose paths without collapsing distinct path-specific graph vertices.
- Added an end-to-end NestedJoin → ExpandTableColumn → ExpandRecordColumn → ExpandRecordColumn regression over a nested right-side record. It checks graph validity, the terminal right-side source column, and the NestedJoin right-input selector.
- Validation status: source, regression, and plan updates committed. CI status is checked after the latest commit; no local test execution is claimed.

## P7-733 — Lineage revision generation exhaustion

- Add an explicit boundary regression for the monotonically increasing per-context revision token.
- Prove that attempting to allocate beyond the maximum `uint64` fails without wrapping or mutating the active generation.
- Prove that the existing maximum token remains usable for its guarded operation, so exhaustion does not strand already-started work.
- Validation status: regression committed; formatting, unit tests, race detection, vet, and exact-HEAD CI have not been run in this session.


## P7-734 — Generation-fenced obsolete cache cleanup regression

- Verify stale generations cannot remove shared or obsolete cache keys after a newer revision starts.
- Verify the stale rejection is atomic (zero removals) and leaves all cache values unchanged.
- Verify current-generation cleanup still deduplicates repeated keys and preserves unrequested entries.
- Validation status: regression committed; gofmt, full tests, race tests, vet, and exact-HEAD CI remain pending.


## P7-735 — Revision begin/cleanup linearizability regression

- Race new revision allocation against cleanup from the prior generation.
- Accept only full cleanup-before-begin or rejected-cleanup-after-begin; reject partial mutation.
- Verify a subsequent publication under the new generation remains visible.
- Validation status: regression committed; gofmt, full tests, race tests, vet, and exact-HEAD CI remain pending.


## P7-736 — Cancellation-aware lineage revision coordinator

- Implemented a per-execution-context revision lifecycle owner.
- Superseding a revision cancels its context; publish/cleanup are serialized against cancellation and still protected by cache generation fencing.
- Added lifecycle and isolation tests. Exact-HEAD CI validation pending.


## P7-737 — Explicit revision completion

- Add a Finish lifecycle distinct from cancellation, prevent post-finish cache mutations, cancel derived contexts, and release only the matching active slot.
- Test idempotence, slot reuse, and stale finish against a newer active revision.
- Validation status: committed; exact-HEAD CI and local Go validation pending.


## P7-738 — Cancellation and resource lifecycle

- Route revision cancellation through the coordinator and release the active slot.
- Add context-key cancellation and stale-revision identity fencing.
- Test slot reuse, stale cancellation isolation, and repeated cancellation.
- Validation status: committed; exact-HEAD CI and Go checks pending.


## P7-739 — Atomic incremental commit

- Provide one generation-fenced transaction for publishing result batches and removing obsolete keys.
- Close/release a revision only after successful commit; preserve it on validation failure.
- Keep the transaction capability optional for third-party cache compatibility.
- Validation status: committed; exact-HEAD Actions and Go checks pending.


## P7-740 — Revision-bound checkpoints

- Persist checkpoint identity by execution context and generation.
- Record running/prepared/committed/cancelled phases and opaque caller metadata.
- Provide in-memory store, deterministic listing, defensive copies, and terminal-state validation.
- Keep cross-resource cache/checkpoint atomicity explicit; durable adapters require idempotent recovery.
- Validation status: committed; exact-HEAD Actions and Go checks pending.


## P7-741 — Checkpoint recovery

- Add a generation-reader capability so checkpoints are never resumed against an unknown/currently different revision.
- Add coordinator resume and store-backed resume APIs that adopt the existing generation.
- Reject stale, terminal, and unsupported-cache recovery attempts.
- Keep evaluator continuation metadata interpretation in the host integration layer; durable adapters must persist generation fences.
- Validation status: committed; CI pending.


## P7-742 — Revision concurrency stress tests

- Stress concurrent Begin and verify newest-generation-only publication.
- Stress independent coordinators sharing a cache.
- Race checkpoint persistence with cancellation.
- Race checkpoint resume with a newer Begin and verify stale writes are fenced.
- Validation status: committed; exact-HEAD CI pending.


## P7-743 — Incremental execution / Revision integration

- Bind the incremental run to a lineage Revision and persist its identity.
- Coordinate cancellation, failed-run abort, and successful cache commit with the Revision lifecycle.
- Persist run and revision state as one combined checkpoint unit.
- Restore only against the exact schedule fingerprint and current cache generation; reject the legacy restore path for revision-bound snapshots.
- Validation status: implementation and tests committed; CI pending.


## P7-764 — Durable task completion manifest store

- Persist P7-763 task completion manifests through a file-backed store.
- Use versioned, checksummed envelopes, bounded decoding, atomic file replacement, fsync, and cooperating-process locking.
- Preserve immutable publication semantics: exact repeats are idempotent and conflicting operation sets fail closed.
- Add round-trip, corruption, identity, immutable-write, and multi-instance concurrency tests.
- Keep the producer ordering contract explicit: commit all operation journal records before publishing the manifest. Cross-file atomic publication remains a separate follow-up.
- Validation status: implementation and tests committed; exact-HEAD formatting, unit, race, vet, and CI checks pending.




## P7-765 — Producer-side multi-operation commit protocol

- Add a producer API that records all operation outputs before publishing a task completion manifest.
- Make retries idempotent and preserve the first committed payload for each operation identity.
- Do not publish the manifest after a partial operation commit or failed operation write.
- Keep manifest publication as a distinct capability from recovery reads.
- Add failure/retry and manifest exactness regression tests.
- Validation status: implementation and tests committed; exact-HEAD formatting, unit, race, vet, and CI checks pending.


## P7-766 — Strict committed-run recovery consistency audit

- Add a read-only run audit joining committed journal entries to immutable task completion manifests.
- Reject invalid record identity/state, duplicate keys, missing manifests, and manifests with missing/extra/mismatched operation keys.
- Keep strict audit semantics separate from legacy recovery compatibility for single-operation records.
- Return deterministic task-level audit details without touching the sink, scheduler, or checkpoints.
- Add regression coverage for valid sets, missing manifests, key-set divergence, and side-effect freedom.
- Validation status: implementation and tests committed; exact-HEAD formatting, unit, race, vet, and CI checks pending.



## P7-767 — Run-scoped producer/audit barrier

- Coordinate the producer's full operation journal + manifest publication batch with strict run audits.
- Use a shared producer gate and exclusive audit gate on the same in-memory run controller.
- Add synchronization regression coverage proving audits wait for active batches.
- Document that the guarantee is in-process only and requires a single shared run object plus producer API usage; cross-process locking and direct-store mutation remain outside this phase.
- Validation status: implementation and regression test committed; exact-HEAD formatting, unit, race, vet, and CI checks pending.



## P7-768 — Cross-process file-backed run barrier

- Add a shared run-scoped lock file around the entire durable producer publication batch and strict audit read/verification.
- Require task-result and completion-manifest file stores to share one root directory; reject mismatched roots.
- Reuse the existing exclusive lock-file protocol and its bounded wait/fail-closed stale-lock behavior.
- Add independent-store-instance contention tests and root-mismatch tests.
- Explicit limitation: this coordinates cooperating processes only; stale locks after process death require operator inspection. Automatic lock stealing and durable ownership/heartbeat protocol remain future work.
- Validation status: implementation and tests committed; exact-HEAD formatting, unit, race, vet, and CI checks pending.



## P7-769 — Lock ownership metadata and versioned audit snapshots

- Version lock metadata and add a unique cryptographic LockID, PID, hostname, and creation time.
- Expose read-only lock inspection for diagnostics.
- Make lock release ownership-aware so an old release closure does not remove a different lock instance.
- Add versioned deterministic audit snapshot digest over the normalized report and complete sorted journal contents.
- Add tests for lock replacement and stable snapshot identity.
- Safety constraint: do not infer process death from lock age or PID alone; no automatic stale-lock stealing. Explicit operator verification remains required.
- Validation status: implementation and tests committed; exact-HEAD gofmt, unit, race, vet, and CI checks pending.



## P7-770 — Durable immutable audit snapshot history

- Persist strict audit reports as versioned, checksummed immutable files.
- Provide save, load, and per-run digest listing APIs.
- Use hashed run identifiers in file names, bounded reads/writes, per-run locking, synced temporary files, atomic publication, and directory sync.
- Reject malformed report structures and content conflicts under an existing digest; return detached reports.
- Clearly distinguish the report-envelope checksum from the semantic audit digest, which requires the original journal records to recompute.
- Validation status: implementation and regression tests committed; exact-HEAD gofmt, unit, race, vet, and CI checks pending.



## P7-771 — Journal identity and historical audit comparison

- Add deterministic journal record count and SHA-256 identity to strict audit reports.
- Keep SnapshotDigest bound to both normalized task/operation audit and complete journal records.
- Compare a freshly computed report with a persisted historical snapshot and surface valid drift as a comparison result.
- Validate journal digest and count invariants; test both matching and drifted journals.
- Validation status: code and regression tests committed; exact-HEAD Go checks pending.



## P7-772 — Read-only cross-store recovery preflight

- Assess current scheduler state, durable checkpoint, task journal, and completion manifests before recovery writes.
- Validate checkpoint/schedule identity and task membership.
- Classify journal states, identify unresolved operations, and determine whether committed tasks are recoverable or already reconciled.
- Verify strict manifest audit and compare journal fingerprints across the audit interval.
- Keep preflight read-only and fail closed through Ready=false plus structured Issues.
- Validation status: implementation and regression tests committed; exact-HEAD Go checks pending.



## P7-773 — Deterministic recovery plan and durable publication

- Build a plan only after successful read-only preflight and a second strict audit.
- Bind the plan to checkpoint timestamp, audit digest, complete journal digest/count, and sorted committed-operation actions.
- Persist immutable plans using checksummed, bounded, atomic file publication.
- Reject corrupted, mutated, unsorted, or identity-mismatched plans on load.
- Next: revalidate plan against current preflight immediately before executing any sink action, then persist per-action receipts for crash-safe continuation.
- Validation status: implementation and regression tests committed; exact-HEAD Go checks pending.



## P7-796 — Nested callback variance regression coverage

- Lock down recursive generic mismatch paths through nested callback return positions and nested record fields.
- Ensure callback parameter domains remain excluded from covariant result-evidence paths at every nesting level.
- Cover missing callback return positions explicitly.
- Validation status: regression tests and documentation committed; exact-HEAD gofmt, semantic package tests, full suite, race detector, vet, and CI remain pending.


## P7-797 — Variance-aware nested generic unification

- Apply callback variance rules consistently when generic function types appear inside records, lists, and nested argument structures.
- Do not infer generic variables from contravariant callback parameter domains.
- Continue collecting evidence from covariant callback return positions.
- Validate with focused nested-shape regressions and exact-HEAD Go test/race/vet runs.
- Validation status: implementation and tests committed; execution of formatting, package/full tests, race detector, vet, and CI remains pending.

- P7-797 design clarification: preserve generic evidence from declared parameters of the root function signature while excluding nested callback parameter domains; validate this distinction explicitly.


## P7-798 — Generic bound and relation solver

- Introduce explicit lower and upper bounds for generic variables.
- Propagate bounds across subtype relations to a fixed point; lower bounds flow from subtype to supertype and upper bounds flow in reverse.
- Merge compatible lower evidence and reject contradictions against any upper bound.
- Keep upper-only variables unresolved; do not infer a concrete type from an upper bound alone.
- Return detached substitutions without mutating collected constraints.
- Validation status: solver and focused regression tests committed; exact-HEAD formatting, package/full tests, race detector, vet, and CI pending.


## P7-799 — Integrate generic bound solving

- Route transactional generic unification candidates through the P7-798 bound solver before publishing substitutions.
- Preserve unresolved aliases; resolve alias chains when concrete evidence arrives.
- Validate cyclic subtype relation convergence and alias-to-concrete inference.
- Next: extend variance-aware evidence collection to produce lower/upper bounds directly from nested structural positions, then verify exact-HEAD tests and CI diagnostics.


## P7-800 — Variance-aware bound collection

- Collect lower/upper constraints during structural traversal rather than reconstructing only lower evidence from completed substitutions.
- Preserve root argument inference while reversing polarity inside nested function parameter domains.
- Propagate polarity through List, Table, Nullable, Record and nested Function structures; encode variable relationships as subtype edges.
- Solve collected constraints together with candidate substitutions before transactional publication.
- Follow-up: add path-aware constraint diagnostics and broaden function assignability conformance around nested callbacks.


## P7-801 — Constraint provenance and diagnostics

- Preserve the structural origin of each collected lower/upper bound.
- Include both conflicting origins in solver diagnostics without changing existing AddLowerBound/AddUpperBound call sites.
- Propagate diagnostic paths through parameter, list/table item, record field, nested callback parameter, and return positions.
- Add collector-level regression coverage for cross-position bound conflicts.
- Next: expose a typed diagnostic result through generic inference call sites and reconcile all collected constraints with function assignability semantics.


## P7-802 — Typed generic constraint errors

- Replace string-only solver conflicts with an inspectable `GenericConstraintError` carrying variable, conflicting types, origin paths, and constraint category.
- Preserve readable `Error()` output and compatibility with ordinary `error` handling and `errors.As`.
- Test typed fields and source paths for both lower/upper conflict evidence.
- Next: carry typed diagnostics through the inference API instead of collapsing them to bool, and add deterministic multi-conflict selection.


## P7-803 — Detailed generic unification API

- Introduce an error-returning generic unification entry point while retaining the bool API as a compatibility wrapper.
- Preserve `GenericConstraintError` through the inference boundary and classify structural/collection failures with `GenericUnificationError`.
- Verify errors.As behavior, atomic substitution rollback, and deterministic multi-conflict selection.
- Follow-up: propagate detailed errors through semantic analyzer call sites and attach AST/source spans; replace generic stage-only structural errors with precise recursive mismatch paths.


### P7-803 follow-up — Structural mismatch paths

- Attach the first structural mismatch path to `GenericUnificationError` for function parameters/results, nested callback shape/results, nullable/list/table structure, and record fields.
- Keep nested callback parameter domains out of inference evidence while still checking their signature shape and optionality.
- Add path assertions to the detailed diagnostic tests.


## P7-804 — Semantic analyzer integration

- Replace bool-only generic unification at ordinary invocation argument sites with detailed errors and retain structural provenance in user-facing diagnostics.
- Add an error-returning callback inference API without changing its variance contract or the legacy bool wrapper.
- Surface callback shape, optionality, and result mismatch paths from invocation inference.
- Test the full analyzer path, not only internal solver helpers; ensure failed inference remains transactional and avoids duplicate diagnostics.
- Follow-up: attach exact AST source spans to individual structural path segments and reconcile all generic inference diagnostics with callback assignability rules.

- Follow-up: prefix low-level mismatch paths with the actual invocation parameter name so diagnostics identify the exact argument contract, not only a relative type-tree position.

## P7-825 — Nullability-preserving conditional type joins

- Make `any` dominate conditional branch joins before permissive assignability checks.
- Join `null` with a concrete branch as the corresponding nullable type; preserve nullable and null-only joins.
- Add parser-to-semantic regression coverage for both branch orders and `any` interactions.
- Validation: exact-HEAD Go checks and CI remain pending.
- Next: P7-826 — structural conditional joins for compatible record/table branches, preserving open/closed and optional-field constraints.

## P7-826 — Structural conditional branch joins

- Implement recursive joins for compatible lists, tables, and records.
- Preserve record field order, names, optionality, and openness; reject mismatched shapes.
- Regression coverage: record, nested record, nullable field, list item, table row, and shape rejection.
- Validation: exact-HEAD checks pending.
- Next: P7-827 — strengthen nullable structural joins and define nested wrapper edge cases.

## P7-827 — Nullable structural branch joins

- Recursively merge nullable structural payloads and restore the outer nullable wrapper.
- Refine nullable-unknown payloads from known compatible evidence without losing nullability.
- Cover nullable records, nested nullable fields, nullable/non-null pairs, unknown payloads, and nested list cases.
- Exact-HEAD validation remains pending.
- Next: P7-828 — define record openness and optional/missing-field join semantics.

## P7-828 — Record shape and optional-field joins

- Define a conservative common record shape for branches with different field sets.
- Preserve stable field order; join shared field types recursively; propagate optionality; make one-sided fields optional.
- Widen to an open result when input openness differs or field sets differ, preserving assignability from both source shapes.
- Reject incompatible shared-field types instead of masking them as `any`.
- Validation pending because the latest Actions run failed before exposing runner steps/logs.

## P7-830 — Function branch joins with variance

- Join function types only when arity and named parameter identifiers match.
- Use a conservative contravariant parameter-domain meet and covariant recursive return join.
- Require optionality in the common signature only when both implementations support omission.
- Reject unrelated parameter domains and do not invent intersection types.
- Validation pending: Actions jobs have no usable runner step/log details.

## P7-831 — Type-join invariant matrix

- Add table-driven join cases across primitive, nullable, list, record, and function types.
- Assert symmetric join availability, source-to-result assignability, and mutual assignability of forward/reverse results.
- Reject incompatible primitive pairs in both operand orders.
- Exact-HEAD validation pending due to Actions job diagnostics not being available.

## P7-829 — Optional field access after record joins

- Verify one-sided fields remain optional after conditional record widening.
- Ensure direct field reads return nullable values and projections preserve optional field metadata.
- Add parser-to-inference regressions for both operations.
- Exact-HEAD validation pending due to Actions runner diagnostics being unavailable.

## P7-832 — Generic variable identity in branch joins

- Preserve a generic variable only when both branches refer to the same variable.
- Reject distinct type variables and variable/concrete pairs without a solved substitution.
- Preserve identity through nullable wrappers.
- Add direct regression coverage and correct stale join-helper comments.
- Validation pending: exact-HEAD Go tests and CI must be confirmed.

## P7-833 — Function parameter-domain intersection with Any

- Correct function parameter-domain intersection so Any contributes no restriction and the narrower concrete or generic domain is preserved.
- Test operand-order symmetry for Any with concrete, generic-variable, and Any types.
- Keep return-type Any semantics separate from parameter-domain intersection semantics.
- Exact-HEAD validation pending.

## P7-834 — Nullable joins for generic type variables

- Apply null-branch widening before rejecting unresolved generic-variable pairs.
- Preserve identity for `T + T`; reject `T + U` and `T + concrete` without explicit constraints/substitution.
- Verify operand-order symmetry and recursive behavior in List, Record, Table, and Function return members.
- Exact-HEAD Go tests and CI diagnostics remain pending.

## P7-835 — Nested structural paths in generic constraint conflicts

- Extend typed generic constraint errors with the first nested structural mismatch path.
- Preserve the distinction between evidence origin, propagation route, and the nested mismatch location.
- Test nested Record conflicts inside Lists and ensure primitive conflicts do not report a misleading path.
- Exact-HEAD Go tests and CI diagnostics remain pending.

## P7-836 — Nested upper-bound mismatch diagnostics

- Add nested structural mismatch locations to lower-versus-upper bound failures.
- Keep diagnostic semantics consistent with lower-bound conflict reporting.
- Cover nested List/Record mismatches and evidence provenance.
- Exact-HEAD Go validation remains pending.

## P7-837 — Nested generic variable identity

- Preserve type-variable identity recursively inside composite generic evidence.
- Improve mismatch paths through List and Table nodes.
- Cover distinct and identical nested variables plus combined structural paths.
- Exact-HEAD Go validation remains pending.

## P7-838 — Preserve unresolved variables during nested substitution

- Separate identity-preserving substitution from general unresolved-to-unknown substitution.
- Preserve unbound nested variables during unification and constraint collection.
- Test transitive alias resolution and recursive composite types.
- Exact-HEAD Go validation remains pending.

## P8-205 — Explicit-close error propagation through composed table pipelines

- Cover early consumer shutdown independently from EOF-triggered cleanup.
- Verify a Group → Filter → Project → Distinct pipeline propagates an upstream Close failure when the consumer closes after its first row.
- Verify repeated Close returns the stable terminal cause and does not close the source twice.
- Exact-HEAD runtime tests and CI validation are pending.
- Next: extend the same explicit-close matrix to nested/branching table adapters, then run the full package and race suites before accepting the lifecycle slice.

## P8-206 — Preserve read and cleanup failures through a table pipeline

- Verify a non-transient upstream Next error and a distinct upstream Close error survive Filter → Project → Distinct composition.
- Preserve both causes for errors.Is and keep them stable across repeated Next calls.
- Assert exactly-once upstream cleanup.
- Exact-HEAD runtime tests and CI validation are pending.
- Next: broaden dual-failure coverage to Group and nested table adapters, then validate the complete lifecycle matrix.

## P8-207 — Preserve dual failures in local streaming Group

- Verify GroupLocalStreaming preserves both a source read failure and a distinct cleanup failure.
- Assert stable terminal errors across repeated Next and exactly-once upstream Close.
- Runtime execution and exact-HEAD CI validation remain pending.
- Next: audit nested/branching table adapters and add dual-failure coverage where ownership crosses iterator boundaries.

## P8-208 — Nested ExpandTableColumn cleanup failure retention

- Retain nested Close errors after nested iterator EOF and detachment.
- Ensure later explicit Close replays nested and outer cleanup failures without closing either iterator twice.
- Run focused and full runtime tests plus race validation when CI diagnostics are available.
- Next: continue auditing nested adapters for ownership handoff and cleanup error retention.

## P8-209 — Join build/probe cleanup error aggregation

- Cover simultaneous build-side read, build-side Close, and probe-side Close failures across Materialize → streaming Join.
- Verify error identity, terminal replay, and exactly-once cleanup.
- Continue with resource ownership tests for cancellation during build-side materialization and explicit Close after transient retry.
- Runtime execution and exact-HEAD CI validation remain pending.

## P8-210 — Join build cancellation and cleanup retry

- Cover cancellation after build-source row acquisition, combined with a build-source Close failure during materialization rollback.
- Verify cancellation remains transient, the next attempt reopens the source, and retained byte reservations are released.
- Next: cover cancellation during probe acquisition with cleanup failure and validate repeated cross-context retries.
- Local runtime and exact-HEAD CI validation remain pending.

## P8-211 — Probe-side cancellation retry

- Verify a probe row fetched during a cancellation-triggering `Next` is retained for a fresh-context retry.
- Ensure the source is not polled or reopened again for that row and is closed exactly once at EOF.
- Next: exercise repeated context changes during lazy probe-key evaluation and pending output construction.
- Local runtime and exact-HEAD CI validation remain pending.

## P8-212 — Repeated Join cancellation checkpoints

- Cover successive context cancellations during lazy probe-key extraction and pending output construction for the same row.
- Verify the third healthy retry emits retained output without repeating lazy thunks or upstream reads.
- Next: broaden cancellation checkpoint coverage to candidate comparison and outer-join unmatched-row synthesis, then validate with runtime and race suites.
- Local runtime and exact-HEAD CI validation remain pending.

## P8-213 — Outer Join unmatched-row recovery

- Cover left-outer unmatched output and right-outer tail output interrupted by context cancellation.
- Verify retry publishes the retained row exactly once and preserves null-side fields and tail cursor state.
- Next: extend the same matrix to Full Outer joins, matched-right bitmap commits, and candidate-comparison cancellation; run focused runtime/race suites when CI logs are available.
- Do not treat missing runner step metadata as a passing test result.

## P8-214 — Full Outer Join retry coverage

- Verify right-side match bitmap and candidate cursor are committed only after a staged Full Outer output is published.
- Exercise two context cancellations before a healthy retry; assert no duplicate lazy evaluation, probe reads, or unmatched-tail output.
- Next: candidate-comparison cancellation on semantic fallback joins, plus Full Outer unmatched-left and unmatched-right cancellation matrix.
- Do not claim tests pass without accessible runner step evidence.

## P8-215 — Join EOF resource cleanup

- Ensure every streaming join kind closes its owned probe iterator at EOF, including joins without right-tail tracking.
- Preserve cleanup failures as replayable terminal errors and verify exactly-once close.
- Re-run focused lifecycle tests and full validation on the exact resulting HEAD when a usable CI runner is available.


## P8-216 — Join EOF lifecycle matrix

- Exercise EOF cleanup for all six join kinds.
- Assert exactly-once probe read/close and stable repeated EOF behavior.
- Next: broaden retry/cancellation coverage to semantic fallback candidate comparisons and run the complete Go validation matrix on an exact HEAD.


## P8-217 — Semantic fallback comparison retry

- Cover cancellation during List-valued composite-key equality in the non-scalar hash fallback.
- Assert transactional candidate cursor behavior and retry without duplicate source production.
- Next: extend the same invariant to multiple fallback candidates and Full Outer unmatched-right tail publication; resolve exact-HEAD CI and run full Go validation.


## P8-218 / P8-219 — Join retry coverage

- Verify transactional candidate advancement across multiple semantic fallback candidates.
- Verify Full Outer unmatched-right tail publication is retry-safe after cancellation during lazy field forcing.
- Next: add source-level M integration coverage for nested Join and run Go formatting, unit tests, race detector, vet, and fuzz checks in a functioning runner. Diagnose the Actions jobs that currently terminate before exposing step output.


## P8-220 — Three-stage M-source pipeline

- Validate three sequential NestedJoin operations through the actual M parser/evaluator and standard library.
- Verify expanded intermediate columns remain usable as later join keys.
- Exercise Filter, Group, and ToRows over the chained result.
- Next: add source-level coverage for mixed join kinds across a multi-join pipeline, then resolve CI runner/log visibility and run formatting, unit, race, vet, and fuzz validation.


## P8-221 — Mixed Join-kind pipeline

- Exercise LeftOuter followed by Inner NestedJoin in a single M source expression.
- Verify unmatched intermediate keys are removed by the subsequent Inner join and do not corrupt downstream grouping.
- Next: add M-source Sort/Distinct/Join composition, then diagnose CI job initialization failures and obtain a full local or hosted Go validation run.


## P8-222 — Join / SortBy / Distinct

- Added direct runtime API coverage for Join, stable multi-key SortBy, and Distinct composition.
- Confirmed the distinction between the Go runtime API and the M standard-library surface: do not assume `Table.Sort` exists until a binding and source-level test are implemented.
- Next: audit the table standard-library surface, implement the missing M-facing sort binding if consistent with compatibility goals, then add source-level tests for Sort/Distinct/Join composition. Continue CI diagnosis separately.


## P8-223 — M-facing Table.Sort

- Implemented `Table.Sort(table, comparisonCriteria)` and registered it in the Table module.
- Supports multi-key sorting using `Order.Ascending` and `Order.Descending`; malformed criteria are rejected.
- Existing runtime stable sorting, key caching, cancellation, and working-set accounting are reused.
- Follow-up: validate broader M compatibility (null ordering, comparer semantics, culture-sensitive text ordering) against reference behavior; consider exposing custom comparer only after confirming its exact M signature. Run full Go tests and CI diagnostics.


## P8-224 — End-to-end M table pipeline

- Added M-source coverage for Join → Expand → Sort → Distinct → Group, including duplicate elimination and aggregation.
- Keep the M Table.Sort signature aligned with the supported comparison-criteria form; do not add a nonstandard third comparer parameter without compatibility evidence.
- Next: broaden Table.Sort semantic tests (nulls, mixed incomparable values, culture/text comparison), then continue M standard-library surface coverage and diagnose the failing CI workflow with actionable logs.


## P8-225 — Table.Sort semantic coverage

- Added M-source text-sort and mixed-incomparable-value regression cases.
- Next: inspect null ordering and comparer semantics against the M specification, add tests only where the runtime behavior is grounded; continue diagnosing CI failures with actual job logs.


## P8-226 — Empty Table.Sort criteria

- Treat an empty comparison-criteria list as a no-op and preserve the input table without materialization.
- Add M-source regression coverage for unchanged row order.
- Next: validate null ordering and comparer behavior against the M specification/reference behavior; do not infer culture or null semantics from Go ordering alone.
- Run focused tests, race, vet, and exact-HEAD CI when a usable runner is available.

## P8-227 — Table.Sort signature boundary

- Enforce the documented two-argument M-facing Table.Sort signature.
- Add regression coverage for unsupported extra arguments.
- Next: audit comparison semantics against the M specification and reference implementation, especially null ordering, type ordering, and culture-sensitive text comparison. Keep the Go runtime comparer API distinct from the M standard-library signature.
- Run focused tests, race, vet, and exact-HEAD CI when a usable runner is available.

## P8-228 — Table.Sort regression consistency

- Keep empty criteria as a no-op and ensure invalid-criteria tests do not contradict that contract.
- Cover both missing and extra argument arity.
- Run the full suite, race detector, vet, and CI against the exact updated HEAD before declaring this area stable.

## P8-229 — List.Sort coverage before comparator refactoring

- Establish regression coverage for every currently implemented List.Sort criteria form before changing shared comparison semantics.
- Next: use the CI results to fix any parser/runtime mismatches, then consolidate default scalar comparison behavior only after its null/type semantics are confirmed against M behavior.

## P8-230 — List.Sort cancellation safety

- Treat user callback cancellation as an immediate terminal boundary during key extraction and comparator execution.
- Next: verify CI and then consolidate shared scalar comparison behavior only after auditing current M compatibility rules and existing table/list tests.

## P8-231 — Default scalar sort semantics

- Consolidated List.Sort and Table.Sort default scalar ordering in `runtime/sort_compare.go`.
- Next: verify CI, then extend comparison support only alongside explicit runtime representations for additional M scalar types (date/time/duration) and conformance tests.

## P8-232 — Value comparison API

- Added a public Value.Compare method backed by the shared List.Sort/Table.Sort scalar comparator.
- Next: validate CI and add comparison conformance/property tests (antisymmetry, equality consistency, transitivity) before widening supported M scalar kinds.

## P8-233 — Comparison ordering laws

- Added pairwise antisymmetry/equality and triple-wise transitivity checks for the shared Value.Compare relation.
- Next: obtain a usable CI result, then add explicit cross-operation conformance tests proving List.Sort and Table.Sort preserve the shared comparator's ordering and errors.

## P8-234 — Public sort-path conformance

- Added M-source conformance coverage for List.Sort and Table.Sort across Number+Null, Logical, and Text inputs.
- Next: get a valid CI execution and inspect any actual test failures before extending scalar type support.

## P8-235 — Custom comparer result contract

- Centralized validation so List.Sort and Table.SortBy require exact integer -1/0/1 results.
- Next: verify current commits through a usable CI run; then review comparer consistency requirements (antisymmetry/transitivity) and whether to expose additional comparer APIs at the M level.

## P8-236 — Sort comparer boundaries

- Added Table.SortBy cancellation and stable-tie tests; reviewed the existing List.Sort cancellation checks.
- Next: inspect current CI failure diagnostics through an available runner/log route, then add sorting conformance cases for multiple criteria and descending order. Date/time scalar comparison waits for corresponding runtime value kinds.


## P9-56 — List cardinality runtime validation

- Validate List.Count and List.IsEmpty against empty, null-containing, finite generated, and unbounded generated lists.
- Preserve the distinction between full cardinality demand (Count) and first-item short-circuiting (IsEmpty).
- Next: run exact-HEAD tests; add cancellation/retry coverage and reconcile runtime/semantic/documented List inventories.


## P9-57 — Runtime/semantic List API alignment

- Implement runtime `List.NonNullCount` and `List.Buffer` to close the current semantic/runtime registration gap.
- Keep non-null counting context-aware and buffering explicitly materializing.
- Next: add cancellation/row-budget tests and a registry consistency audit so semantic declarations do not advertise unavailable runtime functions.


## P9-58 — List registration cleanup and resource-boundary tests

- Remove duplicate List builtin entries from the central standard-library block and retain the existing implementations in `stdlib_list_extra.go`.
- Keep `StandardLibraryVersion` aligned with the unchanged public API surface.
- Test `List.Buffer` byte-budget accounting and cancellation; test cancellation propagation from `List.NonNullCount`.
- CI blocker: current GitHub Actions jobs fail before runner assignment (`runner_id=0`, no steps); diagnose runner/workflow availability separately from source-level test failures.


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


## P9-85 — Incremental change summaries

- Added `MemberChangeSummary` and `DependencyGraphDiff.ChangeSummaries()` to consolidate all known change reasons per stable member identity.
- Summaries preserve fine-grained modification flags and expose added/removed direct dependency identities.
- Results and nested slices are deterministic, deduplicated, and detached from the source diff.
- Next: trace invalidation roots and reverse-dependency paths so the analysis plan can explain why each dependent member is scheduled.


## P9-86 — Incremental invalidation path provenance

- Added shortest reverse-dependency paths from changed roots to affected consumers.
- Retain previous/current graph snapshots separately so removed and newly introduced relationships remain explainable.
- Skip ambiguous declaration identities and preserve deterministic cycle-safe traversal.
- Next: expose path provenance directly on the incremental analysis plan and add reason/path consistency checks.


## P9-87 — Explainable incremental analysis plans

- Attach previous/current invalidation paths directly to `IncrementalAnalysisPlan`.
- Preserve provenance alongside the affected-member worklist and dependency-first SCC schedule.
- Add plan-level tests proving transitive path availability and detached result data.
- Next: validate that every scheduled member has a corresponding changed-root path and identify any unresolved/ambiguous members explicitly.


## P9-88 / P9-90 — Incremental plan consistency validation

- Implement a validator that cross-checks affected worklists, SCC schedules, and old/current invalidation paths.
- Diagnose missing provenance, missing scheduling, stale/unexpected provenance, duplicate schedule entries, ambiguous identities, and invalid dependency hops.
- Preserve SCC atomicity: scheduling additional members of an affected SCC is valid.
- Next: benchmark validation and provenance generation on deep chains, wide fan-out, and dense cyclic graphs; optimize repeated graph lookups if measurements justify it.


### P9-88 / P9-90 validation hardening

- Verify the exact dependency-first SCC schedule, not only whether affected identities appear somewhere in it.
- Report affected AST members without stable identities separately from duplicate/ambiguous identities.
- Preserve the distinction between invalid graph paths, missing provenance, and provenance omitted from the worklist.


## P10-01 / P10-02 — Invalidation traversal performance

- Reuse a deterministic, identity-ordered reverse-adjacency snapshot across all changed roots within one graph snapshot.
- Avoid repeated dependent-slice copies and per-root sorting during provenance BFS.
- Preserve fallback traversal for manually assembled graphs without a reverse index.
- Add benchmarks for 100/250-member dependency chains with sparse and dense changed-root sets.
- Next: measure with `go test ./semantic -bench=InvalidationPaths -benchmem`; use the results to decide whether a compact predecessor representation or shared traversal index is warranted. Full path materialization remains output-sensitive and can dominate allocation when many roots reach long chains.


## P10-03 / P10-04 / P10-05 — Shared invalidation closure and compact provenance

- Add `DependencyGraphDiff.InvalidationMembers` for callers that need only the old/new invalidation union, not every root-to-member path.
- Use a multi-source BFS per snapshot so each graph member is visited at most once for the summary result.
- Change detailed provenance BFS queue entries to store a predecessor index instead of copying the complete path at every enqueue; reconstruct paths only when emitting API results.
- Preserve deterministic dependent ordering, cycle safety, and manual-graph fallback behavior.
- Benchmark summary closure separately from full path materialization. Next investigate caching immutable ordered adjacency per graph or exposing an optional provenance mode on incremental plans.


## P10-06 — Cross-snapshot invalidation propagation

- The summary closure now expands changed roots through the previous snapshot first, then uses that closure as additional roots in the current snapshot. This preserves the two-stage semantics required when a declaration disappears from the current graph but its former consumers still lead to current downstream work.
- Added a regression test for a removed declaration whose former consumer is now the root of a current downstream chain.
- The result remains a sorted identity union; duplicate roots are compacted after sorting.


## P10-07 / P10-08 — Lightweight incremental plan and shared schedule construction

- Added `IncrementalAnalysisOptions` and `PlanIncrementalAnalysisWithOptions`. Callers can omit detailed invalidation paths while retaining the same affected-member worklist, dependency-first SCC schedule, cyclic-component metadata, and detached diff.
- Kept `PlanIncrementalAnalysis` backward compatible: it explicitly requests detailed invalidation paths, preserving its prior result shape.
- Extracted `affectedComponentsForMembers` so plan construction computes the affected-member closure once instead of independently recomputing it for the SCC schedule.
- Added equivalence tests for light/full scheduling and current-worklist coverage by the invalidation summary.
- Added `BenchmarkIncrementalPlanModes` comparing light and full plans at 100 and 250 members. Benchmark execution is pending; no performance claim is made.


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


## P10-11 — Snapshot metadata fidelity and malformed-node safety

- Preserve the exact `DependencyNode.Member` field when cloning graph snapshots; do not silently normalize it from the map key.
- Make cycle inspection robust to nil node records in manually assembled or partially recovered graphs.
- Add regression tests proving that missing node data does not imply a cycle and explicit self-edges remain detectable.
- Next: audit other public `DependencyGraph` readers for nil node records and define consistent behavior for incomplete/manual graphs before expanding snapshot reuse.


## P10-12 — SCC traversal over incomplete dependency graphs

- Define defensive behavior for incomplete manually assembled graphs: nil keys, nil node records, nil edges, and dangling targets are excluded from SCC traversal.
- Reject malformed SCC records in cycle queries rather than treating arbitrary multi-member slices as proven cycles.
- Add regression coverage that preserves valid cycles while ignoring malformed graph fragments.
- Next: audit identity-based invalidation and schedule APIs for dangling members and malformed cached indexes; establish a single graph-integrity validation contract.


## P10-13 — Reverse-index integrity during invalidation

- Validate reverse-index candidates against the current graph before adding them to invalidation worklists.
- Ignore nil, dangling, and stale candidates while preserving deduplication and deterministic ordering.
- Next: audit `DependentsOf`, identity indexes, and cached dependency schedules for stale entries; then consolidate the rules into an explicit graph-integrity validator.


## P10-14 / P10-15 — Reverse-index and identity-index query integrity

- Validate reverse-index results at the public `DependentsOf` boundary, including stale and duplicate entries.
- Apply consistent current-snapshot membership checks to identity lookups and identity-based invalidation.
- Next: P10-16 will audit cached `DependencyOrder` schedules against the current graph; P10-17 will expand snapshot mutation-isolation coverage; P10-18 will introduce a unified graph-integrity validation API.


## P10-16 — Cached dependency schedule membership validation

- Validate cached dependency schedule membership and rebuild when current graph membership diverges.
- Validate cached SCC partition coverage before deriving a topological schedule.
- P10-17: expand snapshot mutation-isolation coverage, including nil and malformed internal indexes.
- P10-18: introduce a unified graph-integrity validation API and document immutable-topology expectations.


## P10-17 / P10-18 — Snapshot fidelity and graph validation

- Preserve and test nil/empty distinctions for graph-owned snapshot collections.
- Add one structural validation API for nodes, forward/reverse edges, identity indexes, SCC partitions, and cached schedules.
- Next: P10-19 will add targeted topology/index mutation diagnostics and define the boundary between structural validation and immutable snapshot semantics; P10-20 will exercise incremental invalidation against validated graph states.


## P10-19 — SCC partition validation against current topology

- Validate cached SCC partitions against a fresh decomposition of current forward edges.
- Validate cached schedules preserve SCC units, not merely node coverage and topological ordering.
- P10-20: add mutation-oriented tests for stale forward/reverse indexes and incremental invalidation closure.
- P10-21: document snapshot immutability boundaries and expose actionable validation diagnostics.


## P10-20 / P10-21 — Invalidation oracle and bidirectional edge integrity

- Compare indexed and fallback invalidation closures with a forward-scan oracle across multi-root, cyclic, chain, and fan-out cases.
- Validate reverse-index completeness and exact forward/reverse edge agreement.
- P10-22: compare incremental graph-diff plans with independently rebuilt snapshots across deterministic edit transitions, including add/remove/rewire/cycle changes.
- P10-23: improve structured validation diagnostics and document immutable graph snapshot requirements.


## P10-22 / P10-23 — Incremental rebuild equivalence and diff integrity

- Add sequential edit-transition tests comparing incremental worklists with independent full-scan closures across previous and current graph snapshots.
- Validate the diff embedded in an incremental plan against a fresh graph comparison, detecting stale or forged change summaries.
- P10-24: define and enforce graph snapshot immutability boundaries, including mutation of exported graph containers and stale derived indexes.
- P10-25: add benchmark coverage for incremental plan construction versus full graph rebuild at varied graph sizes and edit densities.


## P10-24 — Topology-aware cache refresh

- Recompute/validate SCC partitions and dependency order against current graph topology so same-membership edge edits cannot leave stale schedules.
- Refresh cyclic-component data when the public adjacency map has changed.
- P10-25: benchmark incremental planning against full graph rebuilding at multiple graph sizes and edit densities; measure only after a working Go runner is available.


## P10-25 — Incremental planning benchmarks

- Add reproducible incremental-plan versus full-graph-rebuild benchmarks across graph sizes and edit densities.
- Report allocations and isolate semantic graph work from source parsing.
- P10-26: use repeated benchmark results to identify crossover points and add a documented fallback policy only if data supports it.
- P10-27: audit snapshot ownership and mutation boundaries, including AST read-only assumptions and derived-index lifetimes.


## P10-27 — Dependency snapshot lifecycle

- Define explicit ownership for graph-owned containers versus shared AST references.
- Make the `CloneSnapshot` contract clear: detached graph storage, shared read-only AST nodes.
- Keep `Validate` diagnostic-only; do not imply that topology-cache refresh repairs reverse/identity indexes.
- Add regression tests for shared AST references and stale index detection after unsupported in-place topology edits.
- P10-28: add API-boundary tests that distinguish topology-derived cache refresh from reverse/identity-index rebuild requirements.


## P10-28 — Derived-index refresh boundaries

- Verify topology-derived SCC/schedule refresh does not imply reverse/identity-index regeneration.
- Add explicit API-boundary regression coverage and document `Validate` as the integrity gate.
- P10-29: evaluate a controlled graph rebuild/update API only after AST ownership and resolver invalidation contracts are defined.


## P10-29 — Controlled dependency graph rebuild API

- Implement a candidate-snapshot rebuild boundary that regenerates forward/reverse edges, identity indexes, SCCs, and schedule together.
- Validate the candidate before returning it and compute the old/new semantic diff without mutating the old snapshot.
- Test initial build and add/remove/modify/dependency-rewire transitions.
- P10-30: compare controlled rebuild output and diff against independent full-build/full-scan oracles over generated edit sequences.


## P10-30 — Rebuild equivalence

- Compare controlled rebuild output with independent full builds across add/remove, rewire, cycle introduction and cycle removal transitions.
- Validate both snapshots, require empty semantic diff, and assert the previous snapshot remains unchanged.
- P10-31: define snapshot identity/version metadata and explicit invalidation semantics for downstream analysis plans.


## P10-31 / P10-32 — Snapshot versions and plan binding

- Assign process-local unique versions to builder-created snapshots and preserve versions through `CloneSnapshot`.
- Bind incremental analysis plans to their previous/current source versions and provide an explicit stale-snapshot validation method.
- Verify correct snapshot pairs, clone compatibility, and rejection of independently rebuilt equivalent snapshots.
- P10-33: add plan invalidation helpers and tests for edit-session transitions, while keeping versions process-local and separate from semantic identity.


## P10-33 — Target snapshot validation

- Provide a target-only freshness guard for queued analysis plans.
- Keep full provenance validation available when both source snapshots are retained.
- Test exact target, snapshot clone, semantically equivalent independent rebuild, and missing target.
- P10-34: exercise long edit-session sequences with plans retained across multiple rebuilds and prove stale plans are rejected after each publication.


## P10-34 — Multi-edit session regression

- Retain plans across a sequence of successive source snapshots.
- Verify each plan accepts its originating snapshot pair and rejects every later target snapshot.
- P10-35: assess snapshot publication helpers and lifecycle ownership; avoid implying thread-safe publication or persistent IDs without a dedicated design.

## P10-35 — Dependency snapshot lifecycle ownership

- Define ownership and lifetime boundaries for parsed ASTs, graph-owned containers, cloned snapshots, incremental plans, and process-local snapshot versions.
- Document the caller-side candidate-build, validation, plan, publication, and retirement sequence.
- Keep publication synchronization at the application layer; do not introduce an atomic store or imply concurrent mutation safety without a concrete consumer contract.
- Explicitly state that versions are process-local snapshot identities, not persistent IDs, and that plans may retain AST pointers.
- P10-36: inspect real edit-session consumers before introducing a publication abstraction; specify reader acquisition, writer serialization, cancellation, rollback, and old-snapshot retirement first.

## P10-36 — Incremental plan container cloning

- Add `IncrementalAnalysisPlan.Clone()` to detach diff slices, affected-member slices, nested SCC identity schedules, and invalidation-path slices.
- Preserve source/target snapshot versions so clones remain bound to the same logical snapshot pair.
- Keep AST declaration pointers shared and document the AST lifetime/read-only requirement explicitly.
- Add regression coverage for mutation isolation across every plan-owned container.
- P10-37: audit other long-lived analysis values for shallow-copy hazards; execute the full suite and race-enabled semantic tests in CI before claiming validation.

## P10-37 — Nil/empty fidelity in analysis snapshots

- Audit found that append-to-nil slice copies collapse non-nil empty slices to nil.
- Add a generic internal clone helper that preserves nilness and independently copies empty and populated slices.
- Apply it consistently to incremental-plan diff collections, affected-member slices, nested SCC identities, and invalidation paths.
- Extend regression tests to cover nil/empty distinctions and nested empty-container isolation.
- P10-38: audit AST pointer ownership in graph/diff APIs, including edge-source references and source-AST retention; execute full and race-enabled suites in CI.

## P10-38 — AST reference ownership across analysis clones

- Expose `DependencyGraphDiff.Clone()` for callers retaining diffs independently of incremental plans.
- Detach diff-owned slice storage while preserving nil/empty distinctions; retain previous/current AST declaration pointers by design.
- Verify graph snapshot clones detach node/edge records and adjacency slices while preserving AST source/declaration pointer identity.
- Document parser-owned AST lifetime, Go reachability, immutability requirements, and retirement by dropping obsolete graph/diff/plan references.
- P10-39: audit semantic query return values and exported graph containers for borrowed-versus-detached ownership contracts; run unit, vet, race, and fuzz workflows on a live runner.

## P10-39 — Detached semantic query results

- Audit dependency graph query APIs for borrowed internal slices versus caller-owned results.
- Fix `CyclicComponents` to detach both outer and inner component slices while preserving shared AST declaration pointers.
- Add mutation-isolation regression coverage and document container ownership for dependency graph query results.
- P10-40: audit semantic model and analysis outputs for exposed mutable maps/slices and cached type graph aliases; add detached accessors only where justified by concrete callers and tests.

## P10-40 — Diagnostic snapshot ownership

- Found nested slice aliasing in aggregated `Diagnostic.Related` values.
- Added a shared diagnostic snapshot copier and applied it to resolver and inference aggregation APIs.
- Added mutation-isolation tests covering model, resolver, and inference diagnostic sources.
- P10-41: audit symbol metadata, lexical scope maps, and cached type graph values; preserve canonical symbol identity and add explicit snapshot accessors where needed.

## P10-41 — Public detached semantic type snapshots

- Exposed `CloneType` for callers that need detached semantic type graph values.
- Reused the existing cycle-safe graph copier to preserve shared subgraphs and recursive pointer cycles.
- Added regression coverage for slice isolation, shared-node topology, and cycle preservation.
- P10-42: audit builtin registry descriptors and resolver symbol metadata for nested type pointer ownership and immutable registry lifetime.

## P10-42 — Builtin registry and symbol metadata ownership

- Centralized deep descriptor copying through `cloneBuiltinDescriptor` and public `CloneType`.
- Ensured registry construction, lookup, and ordered enumeration detach nested semantic signature graphs.
- Added `Symbol.Snapshot` for detached builtin metadata without changing canonical `SymbolFor` pointer identity.
- Added nested graph mutation-isolation tests for registry and resolver symbol snapshots.
- P10-43: audit semantic model and inference result map/slice ownership; add explicit snapshots without changing canonical AST identity.

## P10-43 — Semantic model and inference result snapshots

- Added `SemanticModel.Snapshot` to detach model maps, slices, diagnostics, and symbol metadata while preserving AST pointer identity and symbol cross-index identity.
- Added `TypeInference.TypeFor`, `TypesSnapshot`, and `Snapshot` to return detached semantic type graphs.
- Added ownership regression tests for model indexes and inference type maps.
- P10-44: design a top-level analysis snapshot spanning diagnostics, bindings, and dependency metadata while preserving cross-pass identity.

## P10-44 — Unified analysis-result snapshots

- Added `Resolution.Snapshot` for detached scopes, bindings, symbol indexes, reference lists, dependency indexes, and diagnostics.
- Added `AnalysisResult.Snapshot` to compose detached model, resolution, inference, and diagnostics.
- Preserved cross-pass pointer identity for the shared model and symbols while retaining canonical AST pointers.
- Added regression tests for resolution and unified analysis snapshot ownership.
- P10-45: broaden snapshot conformance coverage across nil/partial results, nested scopes, duplicate declarations, builtin symbols, and dependency-rich programs.


## P10-45 — Analysis snapshot conformance and optional dependency pass

- Complete snapshot coverage for nil/partial/full analysis results, nested scopes, duplicate declarations, builtins, and dependency-rich programs.
- Make dependency graph construction opt-in through `AnalyzeProgramWithDependencies`; preserve the existing graph-free `AnalyzeProgram` contract.
- Clone an attached dependency graph as part of `AnalysisResult.Snapshot` while preserving its snapshot identity and canonical AST references.
- Next: P10-46 adds diagnostic-only cross-pass `AnalysisResult.Validate` checks.


## P10-46 — Cross-pass analysis-result validation

- Add a read-only `AnalysisResult.Validate` contract for cross-pass identity and container integrity.
- Validate model/resolution linkage, lexical binding identity, declaration indexes, inference expression keys, and optional dependency graph structure.
- Preserve support for empty and partial results; never repair data during validation.
- Next: P10-47 adds property/fuzz coverage for valid snapshots and intentionally corrupted pass containers.


## P10-47 — Semantic analysis snapshot fuzzing

- Fuzz parser-valid source programs through the composed semantic pipeline and validate both fresh results and detached snapshots.
- Cover model/resolution identity and dependency graph clone isolation/version.
- Add a dedicated semantic fuzz campaign to CI while retaining ordinary seed-corpus execution in unit tests.
- Next: P10-48 strengthens diagnostic/index completeness validation and adds corruption fuzzing over detached result containers.


## P10-48 — Analysis snapshot corruption fuzzing

- Fuzz deliberate corruption of cloned node bindings, AST-node identity, symbols, lexical scopes, and compatibility identifier indexes.
- Assert corruption is detected without affecting the original analysis result.
- Add a dedicated CI fuzz campaign.
- Next: P10-49 strengthens diagnostic stream ownership and consistency checks.


## P10-49 — Aggregate diagnostic stream ownership

- Validate the top-level diagnostic aggregate against resolution and inference pass output.
- Preserve distinct findings at distinct source spans and ensure snapshot detachment includes nested related information.
- Keep partial results supported and validation read-only.
- Next: P10-50 adds an explicit configurable semantic analysis pipeline without changing the graph-free default API.


## P10-50 — Configurable semantic analysis pipeline

- Add an explicit options-based analysis entry point for builtins, optional dependency graphs, and validation.
- Preserve the existing graph-free `AnalyzeProgram` contract and compatibility wrappers.
- Next: P10-51 documents and tests the full parse → analyze → validate → snapshot → revalidate lifecycle.


## P10-51 — End-to-end semantic analysis lifecycle

- Cover parse → analyze with options → validate → snapshot → revalidate using a multi-section program with shared references and lexical scopes.
- Verify graph and diagnostic snapshot isolation.
- Next: P10-52 investigate Actions failures with no runner IDs/log URLs, restore executable CI, and verify the full test/vet/race/Unicode/fuzz matrix.


## P10-52 — Diagnostic snapshot API and semantic ownership contract

- Add a focused detached diagnostic snapshot API with nested related-information isolation.
- Document semantic entry points, lifecycle, AST pointer identity, snapshot and concurrency ownership, and compatibility boundaries.
- Track Actions runner failure separately: latest retry failed across all jobs without runner IDs, executed steps, or retrievable logs; do not misclassify as a source-code failure.
- Next: P10-53 expands semantic API conformance tests for nil/partial results and retained snapshot generations while CI recovery remains an infrastructure blocker.


## P10-53 — Partial-result and snapshot-generation conformance

- Expand snapshot coverage across independently present model, resolution, inference, dependency, and diagnostic passes.
- Include typed-nil corruption and repeated snapshot generations.
- Next: P10-54 assert cross-generation mutable-container isolation and within-generation canonical Symbol identity.


## P10-54 — Cross-generation symbol identity and isolation

- Verify canonical symbol pointer identity within each result generation and detachment between generations.
- Cover model indexes, lexical scopes, declaration indexes, and section-access bindings.
- Next: P10-55 audit nested mutable maps/slices in resolver and dependency graph snapshots, with explicit edge-reference and reverse-index aliasing tests.


## P10-55 — Dependency graph nested snapshot isolation

- Audit and test mutable containers copied by dependency graph snapshots: node records, edges, reverse indexes, identity indexes, SCCs, and dependency order.
- Preserve canonical AST source/target references while detaching mutable slices and records.
- Next: P10-56 audit resolver nested dependency-reference maps, binding records, and scope-parent topology across snapshots.


## P10-56 — Resolver snapshot nested-index and scope-topology conformance

- Cover all nested resolver reference indexes, adjacency slices, binding/symbol records, and lexical scope parent topology across snapshots.
- Preserve AST identity while isolating mutable maps, slices, and records; include nil and empty partial resolution cases.
- Next: P10-57 establish a semantic snapshot benchmark and allocation baseline on large synthetic programs before optimizing copy paths.


## P10-57 — Semantic snapshot benchmark baseline

- Add reproducible allocation-reporting benchmarks for resolver and complete analysis snapshots at two source sizes.
- Establish measurements before optimization; do not invent numbers when no runner is available.
- Next: P10-58 benchmark dependency graph snapshot cloning and repeated snapshot generations; require all P10-52–P10-56 ownership invariants to remain intact during optimization.


## P10-58 — Dependency graph and repeated-generation benchmarks

- Benchmark dependency graph cloning and repeated analysis snapshot generations at 100 and 1,000 members.
- Next: P10-59 document reproducible benchmark commands and a baseline capture format including Go version, platform, commit, ns/op, B/op, and allocs/op. Capture real results before optimization.


## P10-59 — Reproducible benchmark protocol

- Document exact snapshot benchmark commands, environment metadata, output fields, interpretation, and optimization acceptance criteria.
- Next: P10-60 inspect incremental runtime implementation and add differential correctness/benchmark baselines for edit batches, cache hits, invalidation fan-out, and full-evaluation fallback.


## P10-60 — Incremental edit-batch differential coverage

- Extend incremental runtime differential correctness from single-root changes to multi-component edit batches.
- Benchmark 1, 10, and 50 edited chains in a 1,000-member program, including cache reuse/invalidation metrics.
- Next: P10-61 assert cache-accounting boundaries for unchanged independent components versus changed roots and descendants; assess explainability of cache rejection reasons.


## P10-61 — Incremental edit-batch cache accounting

- Assert exact cache accounting boundaries between changed dependency components and untouched independent components.
- Cross-check candidate-level and aggregate inheritance metrics.
- Next: P10-62 cover structural add/remove/rename/rewire edits and environment fingerprint changes, including report category exclusivity and full-evaluation equivalence.


## P10-62 — Structural edit cache-report categories

- Cover add/remove/rename/dependency-rewire operations with mutually exclusive cache report categories.
- Verify all incremental outputs against fresh full evaluation.
- Next: P10-63 prove environment fingerprint changes reject otherwise structurally eligible cache values without leaking them into the destination session.


## P10-63 — Host environment mutation cache isolation

- Verify cache rejection after mutating the same host Environment lineage, not only swapping Environment objects.
- Confirm zero cache merges, current-environment result equivalence, and parent snapshot stability.
- Next: P10-64 audit atomicity between environment snapshot capture and fingerprinting under concurrent host binding mutation; add race-oriented coverage or tighten the boundary.


## P10-64 — Concurrent environment snapshot generation consistency

- Audit existing lineage fingerprint/copy/retry protocol and add concurrent multi-scope mutation coverage.
- Next: P10-65 review consistency among program AST snapshot, dependency graph, resolver, and environment snapshot during session construction; ensure published session state belongs to one captured program generation.


## P10-65 — Session program/graph generation consistency

- Verify full and incremental sessions build graph indexes from their exact owned AST snapshot generation.
- Document no concurrent caller-side AST mutation during snapshot construction.
- Next: P10-66 stress incremental session creation while parent evaluation and caller environment mutation overlap; verify parent immutability and coherent child environment capture.


## P10-66 — Concurrent session environment capture

- Stress concurrent incremental child construction while a host binding transitions from declared/uninitialized to initialized.
- Verify each child captures a coherent fingerprint/value generation and parent snapshots remain immutable.
- Next: P10-67 add package/API documentation clarifying EvaluationSession immutability, AST/environment capture boundaries, and top-level versus per-member lazy evaluation.


## P10-67 — Runtime session lifecycle documentation

- Add package-level runtime documentation describing EvaluationSession ownership, lazy evaluation, scalar cache inheritance, environment fingerprinting, and dependency graph semantics.
- Refresh historical P54 scope note to reflect subsequent incremental cache implementation.
- Next: P10-68 add public API examples for observing cache inheritance and member lifecycle without forcing evaluation, including safe handling of partial/in-progress sessions.


## P10-68 — Evaluation session observability guide

- Document non-forcing status, member lifecycle, aggregate statistics, cache inheritance reports, and detached dependency snapshots.
- Clarify top-level record initialization versus lazy member evaluation and candidate eligibility versus actual cache merge.
- Next: P10-69 audit report accounting semantics and add invariants that candidate-level and aggregate metrics reconcile across multiple ancestors and environment rejection.


## P10-69 — Cache inheritance report reconciliation

- Reconcile candidate and aggregate cache metrics across duplicate ancestor candidates and environment rejection.
- Clarify candidate-level structural eligibility versus aggregate actual merges.
- Next: P10-70 add an internal cache report consistency validator for merge totals, environment rejection totals, and per-candidate category bounds, while allowing duplicate identities across ancestor snapshots.


## P10-70 — Cache inheritance report invariant validation

- Add a report validator that reconciles candidate totals with aggregate merged/rejected counts while allowing duplicate observations across ancestors.
- Run the validator before publishing an incremental child session; add valid and corrupted report tests.
- Next: P10-71 audit whether report validation adds meaningful construction overhead; benchmark the report checker and consider keeping it as a cheap invariant gate.


## P10-71 — Cache report validator benchmark

- Added a benchmark harness for cache report validation across increasing ancestor candidate counts.
- Measure before making performance claims; validator is intended to remain linear in candidate count.
- Next: P10-72 validate candidate-count metadata and distinguish direct-cache reports from session-aggregate reports without rejecting empty candidates or duplicate ancestor observations.


## P10-72 — Cache report candidate metadata validation

- Validate candidate count/depth and environment metadata in addition to category/merge reconciliation.
- Preserve valid empty candidate records and duplicate observations across ancestors.
- Next: P10-73 add fuzz coverage for valid cache reports and generated counter/metadata corruption.


## P10-73 — Cache report validation fuzzing

- Fuzz candidate count/depth, aggregate counters, candidate partitions, merge counts, and environment outcome flags.
- Integrate the runtime report fuzz campaign into CI.
- Next: P10-74 test zero-value and empty-candidate reports, including all-empty ancestor chains and aggregate environment flags.


## P10-74 — Empty cache report and ancestor-chain conformance

- Verify zero-value, empty direct, and all-empty ancestor report forms are accepted.
- Preserve the distinction between empty-candidate fingerprint match and aggregate environment acceptance when there are no values.
- Next: P10-75 inspect the updated Actions workflow and latest runner/job state after adding the runtime cache-report fuzz campaign.


## P10-75 — CI workflow audit after runtime fuzz integration

- Confirm runtime cache-report fuzz campaign is present in the active workflow and the existing matrix remains intact.
- Latest run fails all five jobs without runner/step/log/artifact evidence; do not infer a source-code failure or change Actions security settings without evidence.
- Next: P10-76 inspect available repository Actions metadata and check-suite records; if unavailable, record the limitation and continue source-level review.


## P10-76 — Actions metadata and check-suite audit

- Inspect repository visibility/permissions, check suites, check runs, job step summaries, logs, and artifacts for the latest failure.
- Next: P10-77 continue code-level review of report validator and newly added runtime regression tests; do not alter repository Actions permissions or visibility without an actionable diagnostic.


## P10-76 — Repository Actions metadata and check-suite audit

- Record repository visibility and linked-account permissions; inspect job runner IDs, steps, logs, artifacts, and independent check suites.
- Evidence still points to failure before visible runner execution but does not identify the root cause.
- Next: P10-77 source-level review of cache report validation and runtime test fixtures; keep Actions infrastructure issue open without speculative permission changes.


## P10-77 — Source-level audit of incremental cache report changes

- Review new runtime fixtures and strengthen report validator for negative counters and generated corruptions.
- Next: P10-78 cover direct cache report branches for nil/empty graphs, ambiguous identities, and malformed internal scalar cache values; verify all RetainUnchangedWithReport outputs satisfy direct-report accounting.


## P10-78 — Direct cache report edge-branch coverage

- Cover nil cache, nil/empty graphs, ambiguous identities, and malformed internal scalar cache state for direct retention reports.
- Next: P10-79 audit all report Validate call sites and ensure session reports are validated before publication; allow direct projection callers to opt into validation without breaking the existing return signature.


## P10-79 — Cache report validation call-site audit

- Audit session-level report publication and direct cache projection call sites; preserve existing public signatures.
- Next: P10-80 document direct report validation for external/persisted reports, then shift effort toward dependency-aware incremental evaluation scheduling.


## P10-80 — Direct cache report validation API example

- Document explicit validation for direct cache projection reports without changing the public return signature.
- Next: P10-81 review semantic dependency-first SCC plans as a runtime scheduling input, preserving non-forcing behavior for unaffected members.


## P9-151 — Generic constraint component-graph cache contract

- Added regressions proving that the public component-graph snapshot is detached at every slice level: mutating returned components, edges, or topological order cannot corrupt the cached graph.
- Added cache lifecycle coverage: lower/upper bound evidence must not invalidate relation topology, while adding a subtype relation must advance the topology version and rebuild the component graph.
- This is a regression-hardening step for the relation-graph cache used by generic constraint solving; it does not claim a solver behavior or performance change.
- Exact-HEAD Go execution is not yet confirmed. Latest Actions jobs failed before runner allocation (runner_id=0, zero steps), so no test pass is claimed.
- Next: P9-152 audit cache publication and invalidation under graph mutation boundaries, then add end-to-end generic inference cases that exercise the component graph through Solve and function-signature constraint collection.


## P9-152 — SCC solver integration across cached topology and fresh evidence

- Added an integration regression that solves once, adds new lower-bound evidence, and solves again while asserting the unchanged relation-component cache is reused.
- The second solve must observe the new evidence, report the downstream conflict at the propagated variable, and retain both source and propagation explanations.
- Added a polarity regression for `Sub <: Super`: lower evidence propagates `Sub -> Super`, while upper evidence propagates `Super -> Sub`; incompatible evidence must be diagnosed at `Sub`.
- Exact-HEAD Go execution remains unverified; do not claim passing tests until a runner executes the workflow or local Go validation is available.
- Next: P9-153 cover cyclic SCC fixed-point behavior with both lower and upper evidence, including multiple entry points and deterministic diagnostics under relation/evidence insertion permutations.


## P9-153 — Multi-entry cyclic SCC fixed points and deterministic diagnostics

- Added a cyclic three-variable SCC case with multiple lower-bound and upper-bound entry points; all variables must receive the compatible fixed-point substitution.
- Added a conflicting multi-entry SCC case that permutes both relation insertion order and lower-bound evidence insertion order, requiring byte-for-byte stable diagnostics.
- These tests target SCC-local propagation and evidence-order determinism; they do not claim broader parser or runtime integration.
- Exact-HEAD Go execution remains unverified while Actions jobs fail before runner allocation.
- Next: expand generated differential coverage to multiple lower/upper seeds per cyclic graph and compare both substitutions and conflict locations against an independent full-scan reference.


## P9-154 — Multi-seed SCC differential validation

- Added an independent repeated-full-scan reference for multiple lower-bound and upper-bound seeds.
- Added deterministic generated condensation DAGs containing multiple cyclic SCCs and multiple evidence entry points.
- For each generated graph, compare the production solver's conflict/no-conflict result and earliest conflict variable against the reference fixed point.
- Reverse relation insertion and both evidence insertion orders to detect order-sensitive propagation or diagnostics.
- Next: add consistent multi-seed substitution comparisons and benchmark SCC-local propagation under dense cross-component edges.


## P9-155 — Compatible multi-seed substitutions and dense SCC benchmark

- Added generated differential coverage for compatible multiple lower-bound and upper-bound seeds, comparing the complete substitution map against the independent full-scan reference.
- Exercise forward and reverse relation/evidence insertion orders across generated cyclic components.
- Added a benchmark with dense complete-bipartite links between adjacent SCCs while preserving a forward-only condensation DAG.
- Benchmark sizes: 8, 32, 128, and 256 components, each containing four vertices.
- Next: execute the full semantic test suite and benchmark on a runner; use measurements to identify whether cross-component arc scheduling or per-bound metadata dominates.


## P9-156 — Reuse SCC propagation queue across components

- Reuse a single local work-queue backing slice across SCCs instead of allocating a fresh queue for every component and polarity.
- Preserve the existing per-component reset, queue membership bitmap, fixed-point processing, and queue compaction behavior.
- Add a focused benchmark for 256, 1,024, and 4,096 singleton SCCs to expose allocation behavior on large condensation DAGs.
- No performance improvement is claimed until benchmark measurements are available on a functioning runner.
- Next: validate queue reuse against the full semantic suite, race detector, and generated SCC differential tests; then inspect remaining per-SCC allocations.


## P9-157 — Index SCC arc ranges by propagation polarity

- Exploit the deterministic arc ordering to record the Lower/Upper boundary for each component's internal and incoming-cross arc lists.
- Visit only the current polarity's contiguous arc range during each condensation pass, avoiding repeated scans and polarity checks over the opposite range.
- Add a regression test covering lower propagation forward and upper propagation backward across multiple SCCs, including provenance and route diagnostics.
- Existing dense SCC DAG and singleton-SCC benchmarks remain the measurement targets; no runtime gain is claimed until CI can execute them.


## P9-158 — Compact per-node SCC adjacency storage

- Replace the map of per-node outgoing-arc slices with a compact CSR-style representation: node-name indexes, prefix offsets, and one flat arc-index array.
- Keep component-local arc lists and polarity boundaries unchanged; the new adjacency is used only to schedule outgoing internal arcs after evidence changes.
- Add a dense single-SCC regression test with both lower and upper seeds and a benchmark at 64, 256, and 1,024 nodes.
- Validate against the independent SCC reference solver and run allocation benchmarks when CI runners are available; do not claim measured savings before execution.


## P9-159 — Flatten component-level SCC arc indexes

- Replace per-component `[][]int` internal and incoming-cross arc storage with flat arc-index arrays and prefix offsets.
- Preserve each component's Lower/Upper split as a relative offset into its flat range.
- Keep deterministic arc ordering, component traversal order, and per-node compact outgoing adjacency unchanged.
- Add a multi-component regression test that exercises both propagation polarities across cyclic components.
- Validate against SCC reference/equivalence tests and measure allocation changes on an available CI runner; make no unmeasured performance claims.


## P9-160 — Validate flat SCC arc storage boundaries

- Add focused coverage for isolated evidence-bearing variables, disconnected SCCs, lower-only component ranges, empty incoming ranges, and the no-relation case.
- Recheck that component-relative Lower/Upper offsets are valid for empty ranges and for components with no Upper arcs.
- Keep the P9-158/P9-159 contiguous storage layout stable while running the existing randomized SCC/reference equivalence suite on a functioning runner.
- Close the storage-only optimization series after this validation and return to M language generic inference/runtime integration.


## P9-161 — End-to-end generic callback inference

- Verify that generic data-argument evidence flows into contextual callback parameter typing, and callback result types flow back into generic return substitution.
- Add a negative public-expression case for callback parameter variance: a callback accepting a narrower/incompatible parameter domain must be rejected after generic variables are substituted.
- Run the semantic suite on an available runner before extending inference to nested structural callback results.
- Next: cover nested List/Record callback results, multiple data-argument evidence conflicts, and evaluator/native invocation agreement. Do not resume SCC storage micro-optimizations without measurements.


## P9-162 — Nested structural generic callback results

- Exercise generic variables nested inside callback Record return types through the full parser/resolver/inference invocation path.
- Extend coverage to nested List results, optional/open Record fields, and evidence conflicts from multiple callback/result paths.
- Validate the semantic suite before connecting substitutions to evaluator/native invocation contracts.


## P9-163 — Multi-argument generic evidence merging

- Verify shared type-variable evidence merging across ordinary arguments.
- Report incompatible evidence with the originating parameter names and preserve registered signatures after failure.
- Next: optional/open Record constraints and callback-return evidence interactions.


## P9-164 — Open and closed Record generic contracts

- Verify extra-field compatibility for open Record generic parameters and strict rejection for closed Records.
- Continue with optional-field presence/absence and nested open Record evidence, then align generic substitutions with runtime/native invocation contracts.


## P9-165 / P9-166 — Optional and nested Record constraints

- Optional Record fields contribute generic evidence only when present; absence does not invent a type binding.
- Required fields reject optional actual fields.
- Nested optional Record/List paths propagate generic evidence and reject contradictory evidence atomically.
- Next: trace instantiated semantic types into runtime native/closure invocation and verify how runtime type validation handles unresolved type variables.


## P9-167 — Runtime NativeFunction generic instantiation

- Runtime can now create an isolated NativeFunction descriptor specialized by semantic type substitutions, including nested parameter and return types.
- Generic specialization does not yet happen automatically during evaluator dispatch. Next: trace semantic invocation results into evaluator calls and unify specialized native/closure invocation contracts.


## P9-168 — Automatic generic NativeFunction specialization

- Generic inference can now be performed from actual runtime argument types and applied automatically at eager NativeFunction dispatch.
- Follow-up: carry static semantic invocation substitutions into runtime without re-inferring from values; define lazy NativeFunction generic behavior; share specialization contracts with Closure and compiled call sites.

- P9-168 follow-up: nested List inference is verified with materialized runtime values; lazy containers remain unforced during generic evidence collection unless declared type metadata is available.


## P9-169 — Lazy NativeFunction generic specialization

- Lazy native calls can specialize from already-completed thunk values without evaluating pending arguments. Validators remain lazy and the specialized return contract is checked after execution.
- Next: attach semantic type metadata to invocation thunks, propagate static substitutions to runtime, and unify NativeFunction/Closure specialization.


## P9-170 — Static type metadata on lazy invocation thunks

- Add detached static semantic types to invocation thunks using conservative AST inference. Lazy generic calls can infer from literal/operator/list/record syntax without evaluating arguments.
- Next: propagate generic substitutions consistently into Closure invocation and enrich binding inference without forcing values.


## P9-171 — Shared callable generic specialization

- Unify NativeFunction and Closure runtime type substitution through one non-forcing evidence collector. Closure parameter and return validation now use the specialized signature.
- Next: introduce explicit generic type-variable representation in the language type grammar and semantic resolver, then test end-to-end generic M closures.


## P9-172 — Explicit generic type-variable syntax

- Add `typevar T` in function parameter and return type annotations; parser, AST clone, and semantic conversion preserve the variable.
- Source-level tests exercise identity inference and conflicting argument evidence.
- Next: formalize generic variable declaration scope, constraints/bounds, and runtime end-to-end invocation tests.


## P9-181 — Recursive generic signature type safety

Acceptance: reject recursive pointer graphs in generic function declarations, declared bounds, and actual callable types before inference traversals; preserve shared acyclic subgraphs and existing inference/cache behavior. Regression tests cover all three input locations. See [P9-181](P9-181.md).


### P9-183 — Declared generic-bound propagation

- [x] Add non-dependent declared lower/upper bounds to the generic constraint graph before solving.
- [x] Convert direct binder-to-binder bounds into correctly directed subtype relations.
- [x] Cover lower- and upper-bound propagation with public GenericSignature instantiation regressions.
- [ ] Extend propagation to dependent structural bounds (for example, `List<U>` as a bound on `T`) without admitting unresolved composite types into the finite-tree solver.
- [ ] Run full Go tests, race detector, vet, and fuzz campaigns in a diagnostic CI environment.


### P9-184 — Structural dependent generic-bound propagation

- [x] Match dependent structural bounds against concrete inferred candidates.
- [x] Preserve lower/upper-bound polarity when extracting nested variable evidence.
- [x] Merge extracted evidence into the shared constraint graph and re-solve until stable.
- [x] Add lower-bound conflict and upper-bound nested-evidence regression tests.
- [ ] Add structural dependent-bound conflict provenance assertions and multi-hop cyclic dependency tests.
- [ ] Run full Go tests, race detector, vet, and fuzz campaigns in a diagnostic CI environment.


### P9-185 — Multi-hop structural bound propagation and provenance

- [x] Cover a three-binder structural dependency requiring multiple propagation rounds.
- [x] Assert nested-bound conflict binder, polarity, and source provenance.
- [ ] Add structural dependency cycle/convergence stress tests.
- [ ] Cover callback variance combined with nested structural bounds.
- [ ] Verify inference-cache behavior when later propagation rounds add evidence.
- [ ] Run full tests, race detector, vet, and fuzz campaigns with retrievable CI logs.


### P9-186 — Structural propagation cache isolation and cycle rejection

- [x] Verify initial and post-propagation solver states use distinct inference-cache entries and are reused independently.
- [x] Reject incompatible mutually dependent structural upper bounds with finite candidates.
- [x] Require a stable constraint fingerprint before accepting structural propagation; reject repeated states and pass-budget exhaustion.
- [ ] Cover stable finite structural dependency cycles.
- [ ] Cover callback variance nested in List/Record/Table dependent bounds.
- [ ] Assert source provenance on cycle-induced failures.
- [ ] Run full tests, race detector, vet, and fuzz campaigns with retrievable CI logs.


### P9-187 — Nested callback variance

- [x] Reject nested callback arity and return-presence shape mismatches during structural constraint collection.
- [x] Verify callback input upper-bound and callback result lower-bound inference through Table/Record/List nesting.
- [x] Verify failed callback collection is atomic.
- [ ] Cover optional-parameter mismatch and nested callback double-variance reversal.
- [ ] Run full semantic tests and CI with retrievable logs.


### P9-188 — Double callback variance and optionality

- [x] Verify two nested callback parameter reversals restore lower-bound inference.
- [x] Reject nested optional-parameter incompatibility atomically.
- [ ] Include precise nested callback paths in structural shape-mismatch diagnostics.
- [ ] Cover three-level callback nesting and mixed callback return/parameter positions.
- [ ] Run semantic tests and CI with retrievable logs.


### P9-189 — Nested callback mismatch diagnostics

- [x] Report nested callback parameter-count mismatch paths.
- [x] Report callback return-presence mismatch paths.
- [x] Report nested optionality mismatch paths.
- [x] Apply callback path diagnostics to structural dependent bounds.
- [ ] Extend diagnostics to missing record fields and incompatible nested primitive/container kinds.
- [ ] Execute semantic tests and CI with retrievable logs.


## P9-190 — Nested structural mismatch diagnostics

- [x] Report missing required Record fields with structural paths.
- [x] Report unexpected fields for closed Records and required/optional field mismatches.
- [x] Report concrete primitive and nested container-kind mismatches.
- [x] Preserve inference behavior for type variables, Any, and Unknown.
- [ ] Run semantic tests, full Go tests, race detector, vet, and fuzz campaigns with retrievable CI diagnostics.


## P9-191 — Deterministic structural diagnostics

- [x] Sort expected Record fields before selecting missing/optional/nested mismatch diagnostics.
- [x] Sort actual fields before selecting unexpected closed-Record field diagnostics.
- [x] Add declaration-order permutation regressions for both mismatch classes.
- [ ] Run semantic tests, full Go tests, race detector, vet, and fuzz campaigns with retrievable CI diagnostics.


## P9-192 — Structured generic diagnostics

- [x] Add stable machine-readable generic diagnostic codes.
- [x] Add structured path metadata to GenericSignatureError.
- [x] Populate shape mismatch code/path for callable and dependent-bound failures.
- [x] Add public API regression tests for structured diagnostics.
- [ ] Populate codes consistently across all inference, bound, validation, and propagation failures.
- [ ] Run semantic tests, full Go tests, race detector, vet, and fuzz campaigns with retrievable CI diagnostics.


## P9-193 — Generic constraint evidence chains

- [x] Add structured lower/upper generic constraint evidence.
- [x] Preserve original source paths and variable propagation routes on conflicts.
- [x] Populate structured evidence for lower/lower and lower/upper conflicts.
- [x] Add a multi-variable propagation-chain regression.
- [ ] Extend evidence chains to structural dependent-bound extraction and all validation failures.
- [ ] Run semantic tests, full Go tests, race detector, vet, and fuzz campaigns with retrievable CI diagnostics.


## P9-194 — Unified generic diagnostic envelope

- [x] Introduce shared GenericDiagnostic with stable code/path/message/evidence fields.
- [x] Adapt GenericSignatureError and GenericConstraintError without breaking their existing APIs.
- [x] Snapshot solver evidence with detached type graphs.
- [x] Add unified-envelope, defensive-copy, and nil-receiver regressions.
- [ ] Extend source spans and related-information collections through AST/type-checker integration.
- [ ] Run semantic tests, full Go tests, race detector, vet, and fuzz campaigns.


## P9-195 — Source locations and related information

- [x] Add source spans with explicit offset and coordinate conventions.
- [x] Add related-information locations for declarations and contributing arguments.
- [x] Carry primary and evidence locations through both generic diagnostic adapters.
- [x] Add defensive-copy regressions for primary, related, and evidence locations.
- [ ] Populate these fields from parser and type-checker AST source spans.
- [ ] Run semantic tests, full Go tests, race detector, vet, and fuzz campaigns.


## P9-196 — AST source-span bridge

- [x] Convert AST half-open token ranges into semantic SourceSpan values.
- [x] Preserve explicit source-file identity without adding file I/O to AST or semantic packages.
- [x] Convert AST nodes into GenericRelatedInformation.
- [x] Cover offsets, line/column coordinates, file identity, and nil nodes.
- [ ] Attach AST locations automatically at generic inference and bound-checking error sites.
- [ ] Restore actionable CI logs and run semantic/full Go tests, race detector, vet, and fuzz campaigns.


## P9-197 — Generic declaration location propagation

- [x] Extend generic binders with declaration and lower/upper-bound source spans.
- [x] Attach primary/related locations to statically invalid bound declarations.
- [x] Enrich solver conflicts with binder and declared-bound locations.
- [x] Add regression coverage for validation and solver diagnostic location propagation.
- [ ] Populate GenericParameter locations automatically from the AST generic-signature builder.
- [ ] Add actual invocation argument spans to constraint evidence during AST-driven inference.
- [ ] Diagnose CI failures with reproducible local test and workflow logs.


## P9-198 — Invocation argument source evidence

- [x] Add an AST-aware generic instantiation entry point without changing the existing Instantiate API.
- [x] Map positional and named invocation arguments to generic constraint evidence paths.
- [x] Preserve argument SourceSpan values on GenericConstraintEvidence and use one as the primary diagnostic location.
- [x] Add regression tests for positional and named conflicting call arguments.
- [ ] Wire the source-aware entry point into every AST-driven generic invocation analysis path.
- [ ] Cover named, optional, nested callback, and dependent-bound argument evidence end to end.
- [ ] Restore a reliable CI signal and run the complete Go test suite.


## P9-199 — Canonical invocation binding for generic source evidence

- [x] Reuse the canonical invocation argument binder when mapping generic evidence to AST argument spans.
- [x] Cover mixed named and positional arguments, including a named first parameter followed by a positional argument.
- [x] Preserve nested evidence-path prefix matching.
- [ ] Add generic signature construction from a future generic declaration syntax or external signature provider.
- [ ] Run local Go tests and restore a reliable CI signal with retrievable job logs.


## P9-209 — Stable subtype relation identity and source locations

- [x] Add a source-aware subtype-relation API while preserving the existing endpoint-only API.
- [x] Assign deterministic identity to each logical directed subtype relation.
- [x] Preserve relation identity and optional source spans through clone, merge, fingerprints, and graph snapshots.
- [x] Carry relation metadata on lower/upper solver arcs and expose it in structured propagation evidence.
- [x] Deep-copy nested relation locations in diagnostic snapshots.
- [x] Add lower/upper propagation, identity stability, fingerprint invalidation, and snapshot-detachment regressions.
- [ ] Populate relation spans automatically from AST-driven generic inference.
- [ ] Run gofmt, semantic/full Go tests, race detection, vet, and fuzz campaigns on the exact commit.


## P9-210 — Declared generic-bound provenance integration

- [x] Feed lower-bound declaration spans into variable-to-variable subtype relations during generic signature instantiation.
- [x] Feed upper-bound declaration spans into variable-to-variable subtype relations during generic signature instantiation.
- [x] Preserve relation IDs and declaration spans through the existing solver evidence pipeline.
- [x] Add a signature-level regression proving a declared relation's source span reaches propagated conflict evidence.
- [ ] Populate source spans for structural (non-variable) dependent-bound constraints and retain their originating AST path.
- [ ] Run gofmt, `go test ./...`, `go test -race ./...`, `go vet ./...`, and fuzz campaigns on an exact commit.


## P9-211 — Structural dependent-bound relation provenance

- [x] Add a location-aware structural generic-bound collector while retaining the existing location-free helper.
- [x] Thread the originating lower/upper bound span through nullable, list, table, record, and callback recursion.
- [x] Create nested variable-to-variable relations through `AddSubtypeRelationAt`.
- [x] Wire `GenericSignature.InstantiateCached` to pass the active dependent-bound declaration span.
- [x] Add a Record → Table → Record → List regression for nested relation identity and exact declaration span.
- [ ] Add end-to-end conflict diagnostics proving nested structural relation spans are visible alongside argument evidence.
- [ ] Run gofmt, `go test ./...`, race detection, vet, and fuzz campaigns on an exact commit.


## P9-212 — End-to-end structural generic conflict diagnostics

- [x] Recover dependent-bound declaration locations from structured evidence source segments.
- [x] Attach originating lower/upper declaration spans to evidence even when another binder owns the reported conflict.
- [x] Surface relation-edge declaration locations in `GenericConstraintError.Related`.
- [x] Add an end-to-end AST invocation regression checking both call-site argument and originating structural-bound spans.
- [x] Add a regression for nested relation declaration locations in common diagnostics.
- [ ] Add ordering/overlap tests for multiple structural origins and duplicate relation spans.
- [ ] Run gofmt, `go test ./...`, race detection, vet, and fuzz campaigns on an exact commit.


## P9-213 — Deterministic generic diagnostic provenance

- [x] Canonicalize related diagnostic entries by file, byte range, line/column, and message.
- [x] Preserve distinct explanations at one span while deduplicating identical message/span pairs.
- [x] Add a permutation regression proving evidence and binder traversal order do not change Related output.
- [ ] Extend deterministic ordering to multi-conflict evidence aggregation and cache-hit diagnostics where applicable.
- [ ] Run gofmt, `go test ./...`, race detection, vet, and fuzz campaigns on an exact commit.


## P9-214 — Constraint merge provenance and cache isolation

- [x] Verify that merging independently collected copies of one bound retains every distinct source path.
- [x] Verify clone mutation does not leak through bound provenance maps.
- [x] Verify cache reads detach nested type graphs from stored substitutions.
- [ ] Extend one logical subtype relation to retain multiple declaration spans while preserving the existing primary-span API.
- [ ] Run gofmt, `go test ./...`, race detection, vet, and fuzz campaigns on an allocated runner.


## P9-215 — Multi-origin generic subtype relation provenance

- [x] Retain all declaration spans for one logical subtype edge without changing its stable ID.
- [x] Preserve the primary `Location` compatibility field and add canonical `Locations`.
- [x] Carry all relation spans through propagation evidence, diagnostic cloning, and Related output.
- [x] Include all relation spans in constraint fingerprints and graph snapshots.
- [x] Cover merge, clone, duplicate suppression, evidence, diagnostic output, and snapshot detachment.
- [ ] Run gofmt, `go test ./...`, race detection, vet, and fuzz campaigns on an allocated runner.


## P9-216 — Stable identities for generic relation origins

- [x] Derive stable per-declaration origin IDs from logical relation identity and complete source span.
- [x] Preserve origin IDs in relation state, propagation evidence, diagnostic cloning, fingerprints, and graph snapshots.
- [x] Remove one declaration origin without deleting the logical subtype edge.
- [x] Invalidate graph snapshots after origin removal and test insertion-order independence.
- [ ] Run gofmt, `go test ./...`, race detection, vet, and fuzz campaigns on an allocated runner.


## P9-217 — Transactional generic subtype relation lifecycle

- [x] Add explicit complete logical-edge removal, distinct from per-origin removal.
- [x] Add canonical replacement of declaration origins while preserving the logical edge.
- [x] Add atomic batch remove/add updates using a detached staging clone.
- [x] Test graph refresh, canonicalization, successful replacement, and rollback on invalid additions.
- [ ] Run gofmt, `go test ./...`, race detection, vet, and fuzz campaigns on an allocated runner.


## P9-942 — Complete generic signature validation diagnostics

- [x] Assign stable diagnostic codes and paths to empty and duplicate generic binders.
- [x] Preserve both source locations for duplicate binders: the duplicate declaration is primary and the first declaration is related information.
- [x] Attach bound-expression and binder locations to recursive and unbound-variable validation failures.
- [x] Give incompatible lower/upper bounds a stable path and preserve both bound locations.
- [x] Classify non-function and recursive actual callable shapes in generic instantiation.
- [x] Add regression coverage for structured codes, paths, primary locations, and related locations.
- [ ] Run gofmt, focused semantic tests, full Go tests, race detection, vet, and fuzz campaigns on the exact commit; current Actions log retrieval is failing with BlobNotFound.


## P9-943 — Complete generic instantiation diagnostic classification

- [x] Assign structured shape-mismatch diagnostics when callable structure cannot be collected.
- [x] Classify invalid declared lower/upper bounds and subtype relations with stable paths and declaration locations.
- [x] Classify structural dependent-bound propagation cycles and non-convergence.
- [x] Classify missing concrete substitutions and structural-unification failures as inference failures.
- [x] Add regressions for unused generic binders and optional callback-shape mismatches.
- [ ] Run focused semantic tests, full Go tests, race detection, vet, and fuzz campaigns on the exact commit; Actions runner allocation remains unreliable.


## P9-944 — Preserve named-argument contracts in generic instantiation cache identity

- [x] Keep structural type fingerprints canonical for record field declaration order.
- [x] Include a canonical materialization identity that retains function parameter names at every nesting depth.
- [x] Keep recursive/deep type traversal iterative and operate on detached graphs.
- [x] Add regression coverage proving nested function parameter names cannot leak across cache hits.
- [x] Retain cache reuse for equivalent signatures whose record fields are declared in different orders.
- [ ] Execute focused semantic tests, full Go tests, race detector, vet, and fuzz campaigns on the exact HEAD; CI runner execution remains unavailable.


## P9-945 — Unambiguous callable identity in generic instantiation caches

- [x] Add a dedicated length-delimited structural fingerprint that optionally retains function parameter names.
- [x] Keep ordinary type-equivalence fingerprint semantics unchanged.
- [x] Remove diagnostic display strings from generic instantiation cache identity.
- [x] Cover ambiguous display signatures, nested callback names, and record-order canonicalization.
- [ ] Run focused tests, full tests, race detector, vet, and fuzz campaigns on a functioning CI runner.


## P9-946 — Resolve generic evidence paths with complete M identifiers

- [x] Resolve evidence paths against known formal parameter names instead of splitting blindly at the first dot.
- [x] Resolve dotted formal parameter names using complete path segments; reject ambiguous parameter-versus-field matches rather than misattribute locations.
- [x] Preserve the existing standalone helper behavior when no signature context is available.
- [x] Add source-location regression coverage for dotted generalized identifiers.
- [ ] Execute focused semantic tests and the full validation suite on a functioning runner.


## P9-947 — Guard generic source mapping against invalid calls

- [x] Reuse invocation binder diagnostics as the validity gate for generic evidence source mapping.
- [x] Avoid guessed primary/evidence/related source locations when argument binding is invalid.
- [x] Add regression tests for duplicate/unknown named arguments, excess positional arguments, and missing argument values combined with generic constraint conflicts.
- [ ] Run focused semantic tests and the complete validation suite on a functioning runner.


## P9-948 — Reject missing invocation argument nodes

- [x] Diagnose nil argument entries instead of silently shifting later positional bindings.
- [x] Cover nil-node positional shifts with a generic diagnostic source-mapping regression test.
- [ ] Run focused semantic tests and full validation when CI logs/runner are available.


## P9-949 — Guard outer generic diagnostic source mapping

- [x] Prevent generic builtin errors from mapping to partial argument bindings after binder diagnostics.
- [x] Preserve precise argument spans for valid, uniquely attributable invocations.
- [x] Reject ambiguous dotted parameter/field provenance paths in the outer diagnostic mapper.
- [x] Add regression tests for valid/invalid bindings and ambiguous/unique dotted paths.
- [ ] Run focused semantic tests and the full validation suite on a functioning runner.


## P9-950 — Align semantic and runtime argument ordering

- [x] Reject positional arguments after the first named argument during semantic binding.
- [x] Preserve the named argument binding and leave rejected positional parameters unsupplied.
- [x] Add binder-level and inference-level regression tests.
- [ ] Verify focused semantic tests and full CI on a functioning runner.


## P10-157 — Versioned native binding reconciliation

### Delivered

- Atomic owner-scoped replacement of one registry's local native bindings in an Environment.
- Stable per-registry identity, stale binding removal, collision protection against host-owned or other-registry bindings, and monotonic applied-revision fencing against out-of-order snapshots.
- Versioned reconciliation API with snapshot revision reporting.

### Acceptance and follow-up

- Verify reconciliation under concurrent registry mutation and concurrent calls targeting the same Environment; stale snapshots must never roll back a newer installed revision.
- Exercise the API through host executor installation/reload workflows, including environment snapshots and closures that retain old callable values.
- Run the complete formatting, unit, race, and vet gates on the exact commit before marking this slice validated.
- Continue with a host-facing registry lifecycle API only after the ownership and concurrency contracts are validated.


## P10-158 — Atomic Host Executor to NativeRegistry bridge

### Delivered

- Declarative HostFunctionSpec and batch registration from HostRegistry into NativeRegistry.
- One atomic NativeRegistry publication after all host names, executor references, and capability grants validate.
- Close is excluded during batch construction/publication, so the backing executor lifecycle cannot be closed midway through a successful commit.

### Acceptance and follow-up

- Verify successful M-expression invocation through the complete HostRegistry → NativeRegistry → Environment chain.
- Verify capability and duplicate-name failures preserve the target registry's names and revision.
- Verify post-close adapters fail deterministically and in-flight calls still drain before executor close.
- Run exact-HEAD gofmt, focused tests, full tests, race detector, and vet.
- Next: introduce owner-scoped host function replacement/removal and a generation-aware reload policy without deleting unrelated native functions.


## P10-159 — Ownership-aware host function lifecycle

### Delivered

- Track successfully published host function names per NativeRegistry identity.
- Atomically unregister only functions owned by the calling HostRegistry.
- Atomically replace only previously owned functions, with no implicit takeover of unrelated native names.
- Serialize lifecycle transactions against HostRegistry.Close.

### Follow-up acceptance

- Reconcile already-installed Environment instances after host function replacement/removal.
- Define explicit in-flight generation semantics for executor replacement and graceful draining.
- Add deterministic concurrent lifecycle tests and run full race/vet checks.


## P10-160 — Generation-fenced HostExecutor replacement

### Delivered

- Give each registered executor a monotonically increasing generation.
- Route every invocation through the active generation, including NativeFunction descriptors created before a replacement.
- Publish the replacement before waiting for the retired generation, allowing new calls to proceed while old calls drain.
- Close a retired executor only after its in-flight lease count reaches zero; use sync.Once to coordinate replacement and registry shutdown.
- Preserve capability grants across replacement so existing descriptors cannot silently gain or lose permissions.
- Retire and close all remaining generations during HostRegistry.Close.

### Follow-up acceptance

- Add context-aware draining and explicit shutdown deadlines without leaking retired executors.
- Expose generation and lifecycle diagnostics for host adapters.
- Add stress coverage for concurrent invocation, replacement, and Close; verify under the race detector.


## P10-161 — Cancellable executor replacement and lifecycle snapshots

### Delivered

- Add ReplaceExecutorContext(ctx, ...) while retaining ReplaceExecutor as the compatibility wrapper.
- Reject a pre-canceled context before publishing a replacement.
- If cancellation occurs after publication, return promptly but retain the retired generation in registry tracking; background cleanup waits for drain, closes it once, and removes it from snapshots.
- Expose deterministic ExecutorStatuses snapshots with active/draining state, generation, and in-flight call count.
- Coordinate background retirement with HostRegistry.Close through the existing generation close-once gate.

### Follow-up acceptance

- Add bounded shutdown APIs with explicit semantics for executors that ignore cancellation.
- Add aggregate and per-executor metrics hooks without exposing mutable internal counters.
- Run replacement/Close/invocation stress tests under the race detector.


## P10-162 — Context-aware graceful HostRegistry shutdown

### Delivered

- Add CloseContext(ctx) while preserving Close() as an unbounded compatibility wrapper.
- Shutdown closes admission immediately and snapshots all managed generations.
- Track a cancel function for every in-flight host invocation. When the caller's shutdown context expires, cancel those invocation contexts and return promptly.
- Continue shutdown asynchronously after timeout. Do not close an executor until its Execute method has actually returned and its generation has drained.
- Add regressions for cancellation propagation, close ordering, repeated Close, and graceful no-deadline shutdown.

### Follow-up acceptance

- Add a structured per-executor metrics snapshot: total calls, active calls, successes, failures, cancellations, and execution duration.
- Add concurrent stress tests spanning Execute, ReplaceExecutorContext, and CloseContext.
- Specify policy for Close implementations that themselves block or ignore cancellation; Close() cannot be forcibly interrupted through io.Closer.


## P10-163 — Per-generation host execution metrics

### Delivered

- Add immutable ExecutorMetrics snapshots for active, draining, and closed executor generations.
- Track total calls, active calls, successes, failures, cancellations, cumulative execution duration, and average duration.
- Settle counters and durations atomically under the HostRegistry lock as invocation leases finish.
- Retain closed-generation snapshots after replacement and registry shutdown for diagnostics.
- Add tests for success/failure accounting, duration values, and historical generation retention.

### Follow-up acceptance

- Add bounded retention or caller-controlled pruning for long-lived registries with frequent hot replacement.
- Add concurrent metric-read/write stress coverage and run it under the race detector.
- Add optional histogram/quantile aggregation without imposing external dependencies.


## P10-164 — Bounded metrics history retention

### Delivered

- Closed-generation metric history now has a configurable retention cap (default 128).
- SetMetricsHistoryLimit(0) disables retained history; negative values are rejected.
- Shrinking the cap prunes oldest generations immediately; active and draining snapshots are unaffected.
- Added replacement/pruning and zero-retention regression tests.
- Added concurrent Execute/Replace/Metrics/Close stress coverage with snapshot consistency checks.

### Follow-up acceptance

- Add deterministic concurrent stress coverage for metric reads during Execute/Replace/Close.
- Validate with go test -race and the complete fuzz/static-analysis workflow.


## P10-204 — Strict terminal resource lifecycle validation

- [x] Require releasing entries to have zero references, no leases, and a cleanup callback.
- [x] Reject failed-cleanup entries that are still creating while preserving the retry-in-progress releasing state.
- [x] Reject orphaned zero-reference entries without a failure or active transition.
- [x] Add regression coverage for invalid and valid lifecycle states.
- [ ] Run focused resource-pool tests, full tests, race detection, and vet on a functioning runner.


## P10-205 — Explicit resource lifecycle snapshots

- [x] Define a stable exported lifecycle vocabulary for resource entries.
- [x] Centralize read-only lifecycle classification, including cleanup retry-in-progress.
- [x] Expose deterministic detached ResourcePool.ResourceStatuses() snapshots.
- [x] Add classification, ordering, detachment, and end-to-end cleanup retry transition regressions.
- [ ] Run focused resource-pool tests, full tests, race detection, and vet on a functioning runner.


## P10-206 — Bounded resource lifecycle event history

- [x] Add immutable event values for resource state transitions.
- [x] Expose detached chronological event snapshots.
- [x] Bound per-pool event retention and preserve monotonic sequence numbers across eviction.
- [x] Record acquire, release, rollback, retry, and shutdown transitions.
- [x] Add retry ordering, detachment, and retention-bound tests.
- [ ] Run focused resource-pool tests, full tests, race detection, and vet on a functioning runner.


## P10-207 — Manager-wide failed cleanup recovery

- [x] Snapshot managed pools without holding the manager lock during cleanup callbacks.
- [x] Discover failed-cleanup entries through detached pool lifecycle snapshots.
- [x] Retry failed entries in deterministic pool/key order.
- [x] Continue after independent failures and return per-resource outcomes plus an aggregate error.
- [x] Record retry outcomes in the manager audit stream and honor context cancellation.
- [ ] Run focused resource-manager tests, full tests, race detection, and vet on a functioning runner.

 
## P10-208 — Bounded resource recovery scheduler

- [x] Add fixed-size worker pool and bounded task queue.
- [x] Deduplicate queued/running recovery tasks by pool and resource key.
- [x] Implement configurable maximum attempts and capped exponential backoff.
- [x] Support per-task context cancellation and interruptible backoff.
- [x] Expose queue, worker, attempt, success, and failure statistics.
- [x] Stop accepting work and drain accepted tasks during Close.
- [ ] Run focused scheduler tests, full tests, race detection, and vet on a functioning runner.


## P10-209 — Persisted resource recovery task lifecycle

- [x] Define a storage interface independent of any database or external dependency.
- [x] Add a concurrency-safe in-memory task store.
- [x] Persist Pending, Running, Succeeded, Failed, and Canceled states with attempts and error details.
- [x] Restore Pending and interrupted Running tasks during scheduler construction.
- [x] Expose single-task and ordered task-history queries.
- [x] Add tests for detached snapshots, restart restoration, and terminal state persistence.
- [ ] Add task timeout/expiry and stale-running lease recovery.
- [ ] Add priority scheduling and dependency-aware recovery ordering.
- [ ] Run focused scheduler tests, full tests, race detection, and vet on a functioning runner.


## P10-210 — File-backed resource recovery task store

- [x] Add a standard-library JSON file store implementing ResourceRecoveryTaskStore.
- [x] Use atomic temporary-file replacement and sync the file before rename.
- [x] Restrict data-file permissions to owner read/write where supported.
- [x] Validate file version, task identity, state, attempt count, and duplicate IDs.
- [x] Restore scheduler work from a reopened file store.
- [x] Add concurrent-save, canceled-context, and corrupt-file tests.
- [ ] Add stale-running leases, task expiry, and priority/dependency scheduling.
- [ ] Run focused tests, full tests, race detection, and vet on a functioning runner.


## P10-211 — Recovery task leases and execution timeouts

- [x] Persist lease owner and expiry on Running task records.
- [x] Renew task leases while cleanup callbacks are running.
- [x] Reclaim expired and legacy Running records during scheduler startup.
- [x] Reject scheduler startup when a persisted task still has an unexpired lease.
- [x] Add configurable cleanup callback timeout with a distinct terminal TimedOut state.
- [x] Persist TimedOut as a distinct terminal state and expose a separate metric.
- [x] Add tests for stale leases, active lease protection, heartbeat renewal, timeout behavior, and file persistence.
- [ ] Add task priority and dependency-aware scheduling.
- [ ] Add retention/pruning policies for terminal task history.
- [ ] Run focused tests, full tests, race detection, and vet on a functioning runner.


## P10-212 — Bounded terminal recovery task history

- [x] Add optional terminal-record deletion capability without expanding the required task-store interface.
- [x] Implement idempotent in-memory deletion and atomic file-store deletion.
- [x] Add deterministic count-based and age-based terminal-history pruning.
- [x] Preserve Pending and Running tasks under all pruning policies.
- [x] Add count, age, cancellation, unsupported-store, and persistence regressions.
- [ ] Run focused scheduler tests, full tests, race detection, and vet on a functioning runner.


## P10-213 — Priority and dependency-aware resource recovery scheduling

- [x] Persist task priority and dependency metadata without breaking existing JSON snapshots.
- [x] Add ScheduleWithOptions while preserving existing scheduling APIs.
- [x] Dispatch ready tasks by descending priority with stable FIFO tie-breaking.
- [x] Gate dependent tasks until all prerequisites succeed and propagate prerequisite failures.
- [x] Reject missing, duplicate, self, invalid, and cyclic dependencies.
- [x] Preserve detached dependency snapshots in memory and file stores.
- [x] Protect prerequisites referenced by unfinished tasks from terminal-history pruning.
- [ ] Run focused scheduler tests, full tests, race detection, and vet on a functioning runner.


## P10-214 — Scheduling fairness, cancellation, and attempt telemetry

- [x] Add opt-in priority aging for starvation resistance.
- [x] Propagate failed, canceled, and timed-out dependency outcomes.
- [x] Persist individual attempt outcomes, errors, and timestamps.
- [x] Extend cumulative queue-wait and execution-time metrics.
- [x] Deep-copy attempt history in memory and file stores.
- [x] Add regression tests for retry history, aging, cancellation propagation, and persistence.
- [ ] Verify formatting, compilation, full unit suite, race detector, and vet on a functioning CI runner.


## P10-215 — Resource recovery task lifecycle controls

- [x] Add scheduler-wide Pause and Resume without preempting running tasks.
- [x] Add queued-task cancellation with immediate durable terminal state.
- [x] Add running-task cancellation through owned contexts.
- [x] Define explicit unknown-task cancellation behavior.
- [x] Ensure Close wakes paused workers and drains accepted work.
- [x] Add lifecycle regression tests.
- [ ] Verify formatting, compilation, focused tests, full suite, race detector, and vet on a functioning CI runner.


## P10-216 — Extensible recovery executors and per-pool concurrency

- [x] Add named executor registration with backward-compatible default cleanup handler.
- [x] Persist task executor name, opaque payload, and successful result.
- [x] Validate executor availability when scheduling and restoring tasks.
- [x] Add per-pool concurrency caps and saturated-pool dispatch skipping.
- [x] Expose detached per-pool queue/running metrics.
- [x] Add executor, payload isolation, pool fairness, validation, and file-store tests.
- [ ] Verify formatting, compilation, focused tests, full suite, race detector, and vet on a functioning runner.


## P10-217 — Task state machine and durable transition events

- [x] Centralize and validate legal task state transitions in built-in stores.
- [x] Preserve explicit retry/reschedule transitions while making Succeeded immutable.
- [x] Persist append-only task state events in memory and file stores.
- [x] Expose ordered task event history through scheduler API.
- [x] Preserve compatibility with version-1 file snapshots that omit the optional event list.
- [x] Add transition, event ordering, scheduler API, and file reopen tests.
- [ ] Verify gofmt, compilation, focused tests, full suite, race detector, fuzzing, and vet on a functioning runner.


## P10-218 — Bounded live task-event subscriptions

- [x] Add a bounded, non-blocking event dispatcher.
- [x] Add TaskID/Pool/Key event filters and per-subscriber drop accounting.
- [x] Add safe idempotent subscription close semantics.
- [x] Integrate dispatch after successful memory/file store event commits.
- [x] Expose live subscription through scheduler API while retaining durable event replay.
- [x] Add filtering, backpressure, close, scheduler delivery, and file-store tests.
- [ ] Verify gofmt, compilation, focused tests, full suite, race detector, fuzzing, and vet on a functioning runner.


## P10-313 — Verify committed WAL active-file identity during recovery

- [x] Re-open the committed target active path after Lstat and compare the opened inode with the inspected path using os.SameFile.
- [x] Reject non-regular opened files and propagate open/stat/close failures.
- [x] Add directory and symlink regressions proving failed verification leaves the committed manifest and intent unchanged.
- [ ] Run gofmt, focused recovery tests, full tests, race detector, and vet on a functioning runner.


## P10-314 — Exercise real WAL writer and rotation fencing

- [x] Verify rotation refuses to seal while a real file WAL writer owns the active segment.
- [x] Verify the writer can continue appending after a rejected rotation and that rotation succeeds after writer close.
- [x] Verify a writer cannot open the active segment while the rotation-owned sibling fence exists, and can open after fence release.
- [ ] Run formatting, focused tests, full tests, race detector, and vet on a functioning runner.


## P10-315 — Durable WAL coordination lock lifecycle

- [x] Add O_EXCL coordination lock acquisition with owner metadata, file sync, and parent-directory sync.
- [x] Verify inode ownership before lock release; never unlink a replacement path.
- [x] Apply durable locks to rotation serialization, active writer fencing, recovery serialization, and recovery writer fencing.
- [x] Add lock exclusivity, permissions, release/reacquisition, and replacement-path regressions.
- [ ] Propagate deferred lock-release errors through rotation/recovery return paths.
- [ ] Run formatting, focused tests, full tests, race detector, and vet on a functioning runner.


## P10-316 — WAL coordination lock cleanup error propagation

- [x] Propagate rotation lock release failures into the returned error.
- [x] Propagate active-writer fence release failures into the returned error.
- [x] Propagate recovery serialization and old-active fence release failures.
- [x] Preserve descriptor-close failures when lock ownership is lost.
- [ ] Add injectable filesystem operations and operation-level cleanup fault-injection tests.
- [ ] Run formatting, focused tests, full tests, race detector, and vet.


## P10-317 — WAL coordination lock concurrency regressions

- [x] Add 32-way simultaneous lock acquisition test with exactly one winner.
- [x] Verify losing contenders preserve the winner's lock and release permits reacquisition.
- [x] Reject empty and directory lock paths.
- [ ] Add subprocess-level lock ownership/crash tests.
- [ ] Add injectable filesystem seam and fault-injection coverage for create/write/sync/remove failures.
- [ ] Run formatting, focused tests, full tests, race detector, and vet.


## P10-318 — WAL lock filesystem fault-injection seam

- [x] Add instance-scoped injectable operations for lock create, Lstat, unlink, and directory sync.
- [x] Test create failure, acquisition directory-sync failure/cleanup, release unlink failure, and release directory-sync failure.
- [ ] Extend injection to lock-file write/chmod/file Sync/Stat/Close operations.
- [ ] Add subprocess crash and stale-lock recovery tests.
- [ ] Inject rotation intent/manifest persistence failures and verify restart reconciliation.
- [ ] Run formatting, focused tests, full tests, race detector, and vet.


## P10-319 — WAL lock file-operation fault injection

- [x] Abstract lock-file Write, Chmod, Sync, Stat, and Close behind a narrow instance-owned interface.
- [x] Inject Chmod, Write, Sync, one-shot Stat, and cleanup Close failures; verify error propagation and owned-path cleanup.
- [x] Inject release Close failure and verify the handle is cleared and lock path remains absent.
- [ ] Inject rotation intent/manifest persistence failures and verify restart reconciliation.
- [ ] Add subprocess crash/restart tests for lock and rotation boundaries.
- [ ] Run formatting, focused tests, full tests, race detector, and vet.


## P10-320 — WAL manifest persistence fault boundary

- [x] Add an instance-owned Manifest persistence function, defaulting to the existing atomic file writer.
- [x] Fail closed if the persistence operation is absent.
- [x] Inject a pre-commit persistence failure; verify committed bytes and generation remain unchanged after reopening.
- [ ] Inject each temp-file operation (create, chmod, write, file Sync, close, rename, directory open/Sync/close).
- [ ] Add equivalent Rotation Intent persistence injection and crash-window recovery matrix.
- [ ] Run formatting, focused tests, full tests, race detector, and vet.

## P10-322 — WAL Manifest atomic writer fault injection

- [x] Add per-store temp-file creation, rename and cleanup-remove operation seams.
- [x] Add a narrow temp-file interface backed by os.File in production.
- [x] Detect short writes even when Write returns a nil error.
- [x] Inject create, chmod, write, short-write, file Sync, file Close and Rename failures.
- [x] Verify every injected pre-rename failure preserves previously committed Manifest bytes.
- [ ] Inject cleanup Remove and directory Open/Sync/Close independently.
- [ ] Run formatting, focused tests, full suite, race detector and vet on a functioning runner.

## P10-323 — WAL Manifest cleanup failure semantics

- [x] Preserve temporary-file Remove errors using errors.Join.
- [x] Preserve the primary persistence error when cleanup also fails.
- [x] Avoid cleanup after successful Rename.
- [x] Test simultaneous injected file Sync and cleanup Remove failures.
- [ ] Independently inject directory Open, Sync and Close failures.
- [ ] Implement Rotation Intent persistence fault injection and restart reconciliation.
- [ ] Diagnose failed CI and run formatting, focused tests, full suite, race detector and vet.

## P10-324 — WAL Manifest directory durability fault injection

- [x] Add per-store directory opener and narrow Sync/Close interface.
- [x] Preserve both Sync and Close errors when both fail.
- [x] Inject directory Open, Sync, Close and combined Sync+Close failures.
- [x] Verify all post-Rename failures are classified as durability uncertain.
- [ ] Implement Rotation Intent persistence fault injection and restart reconciliation.
- [ ] Diagnose CI failures and run formatting, focused tests, full suite, race detector and vet.

## P10-325 — WAL Rotation Intent atomic persistence hardening

- [x] Add instance-scoped temp create, rename, cleanup Remove and directory-open seams.
- [x] Detect short writes.
- [x] Preserve primary and cleanup errors with errors.Join.
- [x] Classify post-Rename directory durability failures with a dedicated uncertainty sentinel.
- [x] Inject create, chmod, write, short-write, file Sync, file Close, Rename and Remove failures.
- [x] Inject directory Open, Sync, Close and combined Sync+Close failures.
- [ ] Add subprocess crash/restart tests for intent/manifest transaction boundaries.
- [ ] Extend recovery reconciliation for all prepared/active_created/committed crash windows.
- [ ] Diagnose CI failures and run formatting, focused tests, full suite, race detector and vet.

## P10-326 — Reconcile uncertain Manifest publication during WAL rotation recovery

- [x] Inject post-Rename Manifest directory Sync failure during rotation publication.
- [x] Assert uncertainty sentinel and underlying filesystem cause both survive.
- [x] Reopen Manifest store to model loss of in-memory process state.
- [x] Recover from the authoritative target generation and finalize Intent as committed.
- [x] Compare recovery result with a fresh persisted Manifest load.
- [ ] Add subprocess crash/power-loss harness and platform-specific durability validation.
- [ ] Diagnose CI failures and run formatting, focused tests, full suite, race detector and vet.

## P10-327 — Reconcile uncertain CAS from inside WAL rotation recovery

- [x] Inject post-Rename directory Sync failure from the recovery function's own Manifest CAS.
- [x] Reconcile by reloading the authoritative Manifest and proving the exact intent target.
- [x] Finalize Intent after uncertain CAS and compare with persisted Manifest bytes.
- [x] Verify repeated recovery is idempotent.
- [ ] Add deterministic seams for recovery Intent-write failures and lock-release failures.
- [ ] Add subprocess interruption tests and diagnose the CI failure baseline.

## P10-328 — Retry WAL rotation after committed Intent finalization failure

- [x] Add per-recovery Intent persistence injection without package-global hooks.
- [x] Inject failure after target Manifest publication but before durable Intent `committed` transition.
- [x] Verify retry recognizes the already-committed Manifest and safely finalizes the Intent.
- [ ] Add deterministic lock-release failure injection and verify returned-result semantics.
- [ ] Add subprocess interruption tests and resolve CI failure baseline.


## P10-337 — Checkpoint-authorized WAL retention Manifest transition

- [x] Add a pure validator for an exact current Manifest prefix selected by a durable retention intent.
- [x] Require source/target generation agreement and exactly one generation increment.
- [x] Preserve all unselected sealed segments, their order, and immutable metadata.
- [x] Preserve Active Segment identity and first sequence.
- [x] Reject non-Prepared intent publication, forged prefix metadata, middle-segment selection, suffix removal/reordering, and generation mismatch.
- [ ] Recompute checkpoint proof under the retention fence immediately before publication.
- [ ] Add a dedicated retention-authorized Manifest CAS path without weakening ordinary append-only CAS.
- [ ] Implement crash-recoverable post-publication prefix unlink and restart reconciliation.
- [ ] Run gofmt, focused tests, full suite, race detector, and vet on a functioning runner.


## P10-338 — Proof-bound WAL retention Manifest CAS

- [x] Add a separate retention-only Manifest CAS, preserving ordinary append-only CAS semantics.
- [x] Require a durable retention fence marker and Prepared intent.
- [x] Bind the CAS to exact checkpoint/proof identity and selected-prefix frame coverage.
- [x] Recheck authoritative Manifest generation under the cross-instance Manifest lock.
- [x] Validate exact prefix removal and preserve the unselected suffix and Active Segment.
- [x] Add CAS success and rejection tests.
- [ ] Build the end-to-end retention executor that freshly recomputes proof under the fence and persists each transaction phase.
- [ ] Add post-publication segment unlink with inode/digest verification and directory sync.
- [ ] Add crash-recovery reconciliation for ManifestPublished/FilesRemoved/Committed phases.
- [ ] Fence all checkpoint writers, replay/recovery entry points, and external readers before enabling deletion.
- [ ] Run gofmt, focused/full tests, race detector, and vet on a functioning CI runner.


## P10-339 — Crash-retryable WAL retained-prefix file finalization

- [x] Acquire the durable retention fence during post-publication cleanup.
- [x] Require intent phase ManifestPublished/FilesRemoved and exact target Manifest generation.
- [x] Refuse deletion while any selected segment ID or filename remains in the Manifest.
- [x] Verify regular-file type, exact byte size and SHA-256; recheck inode identity before unlink.
- [x] Sync directory and persist FilesRemoved then Committed.
- [x] Make retries safe when unlink succeeded before intent phase update.
- [x] Add success, idempotency, referenced-file, and tamper tests.
- [ ] Implement a single end-to-end planner that rebuilds checkpoint proof under fence and coordinates Prepared -> Retention CAS -> ManifestPublished -> finalization.
- [ ] Make every sealed-segment reader and lifecycle mutation participate in a compatible reader/writer fence before production GC.
- [ ] Run gofmt, focused/full tests, race detector, and vet on functioning CI.


## P10-340 — WAL retention planner and transaction executor

- [x] Integrate proof construction, immutable Prepared intent, proof-bound Manifest CAS, ManifestPublished and physical finalization.
- [x] Fence active writer while assembling proof input from verified sealed segments and active WAL bytes.
- [x] Select only complete sealed prefix segments fully covered by the committed checkpoint.
- [x] Recover the CAS-success/intent-phase-update crash window fail-closed.
- [x] Retire a prior Committed intent durably before starting a new transaction.
- [x] Correct retention CAS to recognize the actual regular-file lock marker.
- [ ] Replace writer-only exclusion with a compatible reader/writer lifecycle fence adopted by every WAL reader and mutator.
- [ ] Add full integration fixtures with coordination snapshots and resolver-backed proof verification.
- [ ] Define automated reconciliation for Prepared-at-source crashes and prove retry behavior across process restarts.
- [ ] Run gofmt, focused/full tests, race detector, and vet on functioning CI.


## P10-341 — Durable WAL Retention Anchor chain

- [x] Define immutable anchor with original prefix digest and checkpoint identity.
- [x] Add canonical anchor digest and strict validation.
- [x] Add atomic load/save with file and directory synchronization.
- [x] Enforce monotonic sequence/generation and predecessor hash continuity.
- [x] Test persistence, advancement, idempotency, tamper and broken-chain rejection.
- [ ] Extend checkpoint proof verification to accept a trusted anchor and verify only subsequent WAL frames/effects.
- [ ] Define and implement a composable chained WAL digest for post-anchor frames; preserve backward compatibility with existing full-prefix SHA-256 checkpoints.
- [ ] Publish anchor as part of retention transaction before physical segment deletion and recover every crash window.
- [ ] Integrate compatible reader/writer fencing into every WAL reader and mutator.
- [ ] Run gofmt, focused/full tests, race detector, and vet on functioning CI.


## P10-342 — Composable WAL chain digest

- [x] Define stream-specific domain-separated chain digest genesis.
- [x] Bind previous digest, global sequence, encoded frame length and canonical frame bytes at every step.
- [x] Enforce sequence continuity and reject invalid/tampered frames.
- [x] Test batch composability and tamper/gap rejection.
- [ ] Add versioned checkpoint metadata for digest algorithm, base Anchor hash/sequence and chain digest.
- [ ] Update coordination snapshot validation, cloning, file and memory stores with backward-compatible legacy checkpoint migration.
- [ ] Commit checkpoint and chain identity atomically under one coordination revision.
- [ ] Implement anchor-aware proof verification and integrate anchor publication/recovery into retention transaction.


## P10-343 — Versioned WAL checkpoint identity

- [x] Define versioned checkpoint metadata with algorithm, base Anchor identity and chain digest.
- [x] Preserve legacy full-prefix SHA-256 meaning through explicit adapter.
- [x] Validate anchored base sequence, Anchor hash, algorithm and coordination revision.
- [x] Add legacy/anchored/invalid metadata tests.
- [ ] Wire versioned checkpoint map into Coordination Snapshot V2 without dropping legacy map/data.
- [ ] Update deep clone, validation, JSON file store and memory store CAS.
- [ ] Update checkpoint writer to commit chain identity with matching coordination revision.
- [ ] Add anchor-aware proof verifier and integrate transaction recovery.


## P10-344 — Coordination Snapshot V2 versioned checkpoint integration

- [x] Add versioned checkpoint map to Snapshot V2.
- [x] Validate versioned identity and legacy/versioned consistency.
- [x] Deep-clone versioned checkpoint state.
- [x] Commit legacy and versioned checkpoint identities under one CAS/revision.
- [x] Add legacy conversion helper preserving checkpoint identity.
- [x] Add file/memory store round-trip and atomicity tests.
- [ ] Add on-disk legacy snapshot load-and-CAS migration coverage across multiple checkpoint streams.
- [ ] Implement anchored-chain checkpoint write path and anchor-aware retention proof verifier.
- [ ] Enable retention only after reader lifecycle fencing and end-to-end crash/recovery tests.

- [x] Backfill a versioned identity when an idempotent checkpoint retry encounters a legacy-only record, preserving checkpoint provenance.

## P10-352 — Retry WAL reader lease release after directory-sync failure

- [x] Inject a directory-sync failure after successful lease unlink.
- [x] Verify the lease retains its descriptor and records the removed-name state for retry.
- [x] Verify retry performs the directory sync without repeating unlink or reporting lost ownership.
- [ ] Run gofmt, focused reader-lease tests, full tests, race detector, and vet on a functioning runner.


## P10-465 — Idempotent completed WAL cleanup retirement replay

- [x] Treat an absent cleanup tombstone as the already-completed terminal state during retirement replay.
- [x] Preserve fail-closed checks for every present tombstone: SidecarRemoved phase, exact Manifest generation/name/digest, and absent ownership sidecar.
- [x] Add a regression that retires a real committed rotation tombstone, repeats retirement, and verifies the authoritative Manifest digest is unchanged.
- [x] Add a two-process retirement race with a parent-controlled readiness/release barrier and Manifest digest assertions.
- [x] Add a fresh-process restart regression for unlink-before-directory-sync/phase-advance using the public cleanup executor.
- [ ] Extend subprocess coverage to the remaining cleanup durability boundaries and injected directory-sync failures.
- [ ] Run gofmt, focused cleanup tests, full tests, race detector, vet, and exact-HEAD CI.


### P10-467 — WAL cleanup retirement durability confirmation
- [x] Treat absent tombstone as a state requiring a fresh WAL directory sync before replay success.
- [x] Add injectable retirement filesystem operations for deterministic sync/unlink failure tests.
- [x] Verify pre-unlink sync failure preserves the tombstone.
- [x] Verify post-unlink sync failure returns durability-uncertain and retry confirms absence with another directory sync.
- [ ] Execute focused/full Go tests, race detector, vet, and exact-HEAD CI.


## Next batch after P10-511

1. Execute focused `List.LastN` / `List.RemoveLastN` tests, then `go test ./...`, `go test -race ./...`, `go vet ./...`, and gofmt on the exact HEAD.
2. Audit count- and predicate-based suffix adapters as a single semantic family: retry boundaries, permanent-error memoization, indexed repeatability, cancellation after successful callbacks/reads, and composition through nested List views.
3. Consolidate shared suffix-discovery state only after differential tests prove identical callback counts, output order, error timing, and context isolation.
4. Resume standard-library signature/conformance inventory beyond the recent List slicing additions; API presence is not equivalent to Microsoft M semantic compatibility.


## Next batch after P10-512

1. Add deterministic cancellation seams for dynamic List length discovery and indexed item reads; cover cancellation after successful source work but before adapter state publication.
2. Run focused `List.LastN`/`List.RemoveLastN` tests, then gofmt, `go test ./...`, `go test -race ./...`, and `go vet ./...` on exact HEAD.
3. Extend the same publication-boundary audit to `List.FirstN`, `List.Skip`, `List.RemoveFirstN`, `List.Take`, and `List.Range` without changing established callback counts or EOF semantics.
4. Add differential M-source tests for nested suffix views and repeated/out-of-order indexed reads.


## Next batch after P10-513

1. Audit count-based `List.Skip` / `List.RemoveFirstN` iterator cursor semantics when cancellation occurs after `NextWithContext` succeeds.
2. Add state-publication checkpoints to streaming `List.FirstN`, `List.Take`, and `List.Range`, preserving output indices and iterator ownership on retry.
3. Add M-source integration tests for predicate overload dispatch, omitted optional counts, and EOF/error behavior.
4. Run gofmt, focused List tests, `go test ./...`, `go test -race ./...`, and `go vet ./...` on exact HEAD.


## Next batch after P10-514

1. Add streaming cancellation/retry regressions for count-based `List.FirstN`, `List.Take`, and offset/count `List.Range`.
2. Audit adapter EOF and close behavior, especially early termination at Take/Range count boundaries and source errors while skipping offsets.
3. Add differential tests comparing eager finite-list results with streaming generator results for FirstN, Take, Skip, RemoveFirstN, and Range.
4. Run gofmt, focused List tests, `go test ./...`, `go test -race ./...`, and `go vet ./...` on exact HEAD; diagnose the previously failing CI jobs before claiming validation.


## Next batch after P10-515

1. Add differential tests comparing eager finite-list and dynamic-generator results for FirstN, Take, Skip, RemoveFirstN, and Range.
2. Cover Range offset beyond EOF, count zero, omitted count, and exact-end boundaries for dynamic sources.
3. Verify early termination closes adapter-owned iterators exactly once and does not close independent cursors over the same source.
4. Diagnose the previously failing CI jobs and run gofmt, focused List tests, `go test ./...`, `go test -race ./...`, and `go vet ./...` on exact HEAD.


## P10-517 — Next List reliability batch

1. Add dynamic Range tests for zero count, omitted count, exact-end offset, and offset beyond EOF; align finite/dynamic error behavior where the M contract requires it.
2. Verify FirstN/Take/Range early termination releases iterator-held references promptly, including when the consumer abandons the result before requesting EOF.
3. Add cancellation and row-budget retry tests for independent iterators sharing a generator.
4. Obtain a successful exact-HEAD CI run and diagnose any failing workflow jobs before claiming validation.


## Next batch after P10-517

1. Inspect adapter-owned iterator lifetime on consumer abandonment; decide whether explicit close/cancel ownership belongs in the public List generator contract or a dedicated stream wrapper.
2. Add row-budget exhaustion and retry tests for two independent iterators sharing one dynamic generator.
3. Add error-boundary tests for Range and Skip where the source fails during offset traversal versus output traversal.
4. Diagnose failing CI jobs from accessible logs or reproduce locally; do not mark the branch green without exact-HEAD evidence.


## P10-519 follow-up

1. Add a symmetric test where a consumer is canceled after another iterator has already published a shared item; verify cancellation remains cursor-local and retry consumes the cached item.
2. Add adapter-level budget retry coverage for List.FirstN, List.Take, and List.Range, including offset traversal.
3. Review stream-adapter close paths and ensure terminal errors/EOF/count completion release iterator references without closing shared generators.
4. Obtain actionable CI diagnostics; workflow inspection confirms independent jobs but does not establish the failure cause.


## P10-537 — List.Generate callback commit boundaries

1. Commit a successful `next` callback state before reporting cancellation observed immediately after the callback; retries must not repeat a completed transition.
2. Audit `initial`, `condition`, and `selector` for the same success-before-cancellation boundary, while preserving established lazy demand and callback ordering.
3. Add M-source nested consumer tests for cancellation/budget interruption between List.Generate stages and verify exact callback counts and output order.
4. Run gofmt, focused List.Generate tests, `go test ./...`, `go test -race ./...`, and `go vet ./...` on the exact HEAD; inspect exact-HEAD CI before claiming validation.


## P10-538 — List.Generate four-stage callback commit matrix

1. Preserve successful `initial` values, `condition` decisions (including terminal false), `next` states, and `selector` projections before reporting cancellation observed after callback completion.
2. Verify callback errors remain retryable only when classified transient; permanent failures must remain terminal and must not publish partial callback results.
3. Add source-level nested-consumer coverage for cancellation and row/byte budget interruption, including callback invocation counts, output order, EOF, and concurrent consumers.
4. Run gofmt, focused List.Generate tests, `go test ./...`, `go test -race ./...`, and `go vet ./...` on the exact HEAD; inspect exact-HEAD CI before claiming validation.


## P10-539 — Nested lazy pipeline verification

1. Exercise `List.Generate` through nested `List.Transform` and `List.FirstN` using M source text, not only direct runtime constructors.
2. Verify cancellation after successful selector completion resumes the same logical item without duplicate callback execution.
3. Verify transient Row Budget and Byte Budget failures preserve the pending item and can be retried with a fresh evaluation context.
4. Verify same-index concurrent consumers share one published result and do not duplicate state-machine callbacks.
5. Run exact-HEAD gofmt, focused List.Generate tests, `go test ./...`, `go test -race ./...`, and `go vet ./...`; diagnose any CI failures from job logs before changing implementation.


### P10-540 — State-machine callback completion boundary

1. Verify scoped post-cancellation deferral applies only while a `List.Generate` callback is running and is always restored on success, error, and panic.
2. Preserve pre-invocation cancellation checks and ordinary non-generator native/closure cancellation semantics.
3. Cover typed native callbacks and typed M closures where result validation interacts with cancellation.
4. Validate P10-539 nested M-source cancellation, row/byte budget retry, and same-index concurrency with exact-HEAD tests, race detector, and CI.


## P10-540 — Scoped cancellation lifecycle and typed callback coverage

1. Test that ordinary NativeFunction and Closure calls still surface cancellation after callback completion.
2. Test that a callback running inside the generator's scoped deferral can return a successful value for state-machine commit.
3. Test typed NativeFunction and typed M Closure return validation under that scope.
4. Assert deferral restoration after success, returned error, and panic, and assert repeated restore is harmless.
5. Run exact-HEAD formatting, focused tests, full tests, race, vet, and CI; do not close the item until the actual command results are available.


### P10-541 — Cancellation precedence and error classification

1. Define and test precedence when a callback returns a permanent error, a transient budget error, or `context.Canceled` while the host context is canceled.
2. Ensure cancellation before callback entry always wins and callback code does not run.
3. Verify type validation errors are not accidentally masked by a canceled host context during the scoped publication window.
4. Review panic recovery boundaries and Generator terminal-state transitions after callback failures.
5. Obtain actionable CI diagnostics and run exact-HEAD Go validation before marking P10-540 complete.


### P10-541 refinement — typed validation precedence

- Verify a successful callback with a type-valid result can be committed before cancellation.
- Verify a callback whose returned value violates its declared type still returns the type-contract error while scoped cancellation deferral is active.
- Verify callback-returned errors retain their established transient/permanent classification and that the Generator's terminal state is not advanced on transient failures.


## P10-546 — List.Accumulate

- [x] Register `List.Accumulate(list, seed, accumulator)` in the standard List module.
- [x] Implement left-to-right accumulation through the context-aware iterator, including generated and lazy sources.
- [x] Preserve accumulator callback errors with item-index context and enforce list/function argument kinds.
- [x] Add M-source tests for numeric, text, empty, list-valued, and generated-source folds.
- [x] Cover callback failure and row-budget exhaustion.
- [ ] Run gofmt, focused List.Accumulate tests, full tests, race detector, and vet on exact HEAD; diagnose the Actions runner failure before claiming CI validation.


## P10-547 — List predicate quantifiers

- [x] Register `List.MatchesAll(list, condition)` and `List.MatchesAny(list, condition)` with native type metadata.
- [x] Evaluate predicates in source order with short-circuit behavior and active consumer-context iteration.
- [x] Cover empty-list identities, generated lists, lazy short-circuit boundaries, invalid results, and callback failures in M-source tests.
- [ ] Run gofmt, focused/full Go tests, race, vet, and exact-HEAD CI before accepting the milestone.


## P10-548 — List membership quantifiers

- [x] Add two-argument `List.ContainsAll` and `List.ContainsAny` using structural equality.
- [x] Preserve lazy traversal and short-circuit both requested-values iteration and source searches.
- [x] Close the shared list-search iterator on all return paths.
- [x] Add M-source regressions for empty inputs, generated inputs, invalid arguments, and early termination.
- [x] Implement optional equation-criteria overloads with M-compatible comparison callback semantics (completed in P10-551).
- [ ] Run gofmt, focused/full Go tests, race, vet, and exact-HEAD CI before acceptance.

## P10-549 — Build validation gate

- [x] Repair missing separators in standard-library module registration.
- [x] Record the observed workflow failure mode and validation limitation.
- [ ] Obtain a runner-backed workflow execution with job steps and logs.
- [ ] Verify formatting, full tests, vet, and race detector before expanding the next compatibility surface.

## P10-550 — Standard-library syntax acceptance gate

- [x] Remove the remaining duplicate separator from the Number module registration.
- [x] Scan registration boundaries for duplicate/missing separators.
- [ ] Obtain runner-backed CI logs with executed steps.
- [ ] Verify gofmt, full unit tests, vet, and race detector on exact HEAD.

## P10-551 — List membership equation criteria

- [x] Add optional third-argument metadata and semantic signatures for List.Contains, List.ContainsAll, and List.ContainsAny.
- [x] Support unary key selectors, three-way binary comparers, and selector/comparer pairs across all three membership functions.
- [x] Preserve lazy traversal, short-circuiting, callback error propagation, cancellation checks, and iterator cleanup.
- [x] Add M-source and signature metadata regression cases.
- [ ] Verify gofmt, full tests, vet, race, and exact-HEAD CI when the runner executes jobs.


## P10-602 — List materialization backing-array budget

1. Charge every replacement backing array in `Value.ListWithContext` before allocation, using the shared Value-slice growth policy.
2. Preserve iterator close behavior on success, cancellation, budget exhaustion, and producer errors.
3. Verify exact-budget success, rejected growth without overcharging, and empty-list zero-allocation behavior.
4. Run gofmt, focused tests, `go test ./...`, `go test -race ./...`, and `go vet ./...` on the exact HEAD before marking validation complete.


## P10-603 — List.Zip tuple materialization budget

1. Reserve the full Zip tuple backing array before evaluating any source item.
2. Keep budget rejection side-effect-free with respect to source generators; retry under a larger budget must produce the same row.
3. Cover exact-budget success, failed growth, empty Zip tuples, and source callback counts.
4. Inspect other per-item composite allocations (including List.Transform argument tuples and generated list caches) for equivalent unbudgeted paths.
5. Run gofmt, focused tests, `go test ./...`, `go test -race ./...`, and `go vet ./...` on exact HEAD; inspect Actions job logs before claiming validation.


## P10-604 — List callback argument tuple budgeting

1. Reserve one- and two-Value callback argument tuples before allocation and callback execution.
2. Apply the reservation consistently to Transform pipelines/views, TransformMany, Generate, Select, Matches, Accumulate, and equation-criteria selectors/comparers.
3. Preserve lazy execution, callback side-effect boundaries, cancellation handling, and retry semantics.
4. Add exact-budget and rejected-budget tests, including a TransformMany retry that must not repeat the already-successful collection callback.
5. Audit the remaining Runtime callback sites and non-Value temporary containers; run gofmt, focused tests, full tests, race, and vet on exact HEAD when a functioning runner is available.


## P10-605 — Table callbacks and lazy generator cache budgeting

1. Route Table iterator and conversion callbacks through the shared one-argument budget reservation helper.
2. Audit remaining lazy List predicate callbacks and remove direct temporary []Value construction.
3. Charge generator cache backing-array growth before publication; retain completed-but-unpublished values across byte-budget failures so callbacks are not repeated.
4. Test callback rejection, lazy retry, and generator cache publication under exact and insufficient budgets.
5. Continue auditing other Table and Record callback sites and non-Value temporary containers; run gofmt, focused tests, full tests, race, and vet on exact HEAD once the CI runner starts reporting steps.


## Current runtime-hardening workstream — P10-635

The current implementation work is validating ownership transfer in the shared
retained-byte reservation primitive used by lazy table operators. The acceptance
gate includes concurrent Transfer/Release and Reserve/Transfer interleavings,
exact context-balance assertions, and exact-HEAD formatting, unit, race, vet,
and CI checks. This work improves runtime resource-accounting reliability; it
does not count as additional M grammar or standard-library compatibility.


## P10-636 — Reservation concurrency matrix

Extend retained-byte reservation verification beyond two-operation races. Acceptance requires multi-destination transfer convergence, partial-refund/transfer ordering, exact per-context balance assertions, and successful exact-HEAD formatting, unit, race, vet, and CI validation. Do not count this reliability work as new M-language feature coverage.


## P10-637 — Blocking operator composition gate

Add end-to-end tests for sequences of eager/blocking table operators. At each boundary, assert both semantic output and the expected budget equation: prior retained outputs + new output + required source-validation charges, with temporary operator working sets fully released. Expand from GroupIncremental → Distinct → SortBy to Group, Join, and other blocking operators after the baseline is validated.


## P10-638 — NestedJoin resource accounting

Align eager NestedJoin's temporary index accounting with streaming Join. Charge hash bucket and composite fallback slice capacity slack before allocation, use shared checked key and match-tracking estimators, and cover arithmetic boundaries. Follow-up: audit other eager operators for slices/maps whose geometric allocation exceeds their logical entry count.


## P10-639 — ExpandTableColumn working-set accounting

Audit lazy expansion operators for simultaneous temporary vectors. For each row, reserve detached source fields, selected nested fields, and output fields independently before allocation; use checked item arithmetic and account for dynamic-width records. Extend the same lifetime analysis to ExpandRecordColumn, ExpandListColumn, and Unpivot.


## P10-664 — Explicit matching criteria preserve lazy lookup fields

1. Avoid enumerating all lookup-record fields when `equationCriteria` explicitly names a text column or list of columns.
2. Keep full field enumeration only for the default/null criteria path where comparison columns are inferred from the lookup record.
3. Verify both RemoveMatchingRows and ReplaceMatchingRows through lazy lookup fields; selected fields may be evaluated, unrelated fields must not be forced.
4. Run gofmt, focused matching-row tests, full tests, race, vet, and exact-HEAD CI when a functioning runner is available.


## P10-665 — Matching-row rule storage budget admission

1. Charge retained matching/replacement rule-vector capacity before allocation.
2. Use checked arithmetic and the actual runtime struct slot size.
3. Add exact budget-boundary coverage proving rejection occurs before allocation.
4. Continue auditing per-rule column snapshots and temporary criterion materialization; do not assume this reservation covers all preparation allocations.
5. Run gofmt, focused matching-row budget tests, full tests, race, vet, and exact-HEAD CI when a functioning runner is available.


## P10-666 — Matching-row criteria and fallback snapshot accounting

1. Normalize explicit text/list criteria once per operation and share the immutable column-name slice across rules.
2. Reserve the comparison-name slice and list-to-Value staging vector before materialization.
3. Reserve default-criteria RecordField snapshots and derived column-name slices before forcing lookup fields.
4. Remove avoidable per-rule copies and duplicate-detection map allocation.
5. Verify exact-budget admission and fail-before-force behavior; continue with cancellation, malformed criteria, and high-cardinality stress coverage.


## P10-667 — Bounded replacement-pair inspection

1. Avoid materializing each replacement pair into a temporary `[]Value`.
2. Read exactly the two required elements and inspect only index 2 to validate pair cardinality.
3. Preserve dynamic-list EOF, cancellation, and producer-error semantics.
4. Add `List.Generate` regressions for valid pairs and overlong pairs, proving bounded demand.
5. Next audit outer replacement argument materialization and repeated normalized replacement-row retention.


## P10-668 — Incremental MatchingRows rule preparation

1. Remove the standard-library adapter's eager `ListWithContext` snapshot for matching-row inputs.
2. Prepare rules directly from `ListIterator`, one entry at a time.
3. Reserve exact rule storage for known-length lists and pre-budget each geometric backing allocation for dynamic lists.
4. Preserve existing slice-based Go APIs while sharing the iterator-backed implementation.
5. Add generated-list and row-budget tests; next inspect retained replacement normalization and callback lifecycle costs.


## P10-669 — Replacement normalization input budgeting

1. Account for the temporary one-element `[]Value` used to normalize each replacement row.
2. Reserve its slot before invoking the table constructor.
3. Add a byte-budget boundary test that verifies rejection before normalization.
4. Continue auditing transient per-rule normalization allocations and constructor snapshots.


## P10-670 — Reserve dynamic rule capacity before list demand

1. Move dynamic rule-vector reservation before `ListIterator.NextWithContext` so a budget failure cannot trigger a generator side effect first.
2. Check cancellation before reserving or allocating the next capacity.
3. Add initial-capacity and growth-boundary tests asserting generator demand stops before the rejected item.
4. Continue the repeated replacement-schema normalization audit after this ordering fix.


## P10-671 — Budget List.Buffer backing-array growth

1. Charge the full replacement backing array before every append that grows the List.Buffer output slice.
2. Preserve the existing per-item logical allocation charge; backing capacity and logical output accounting are separate costs.
3. Keep old backing allocations charged while they coexist during slice copying.
4. Add exact-budget tests for the first allocation, logical-slot rejection, and geometric capacity replacement.
5. Next audit other eager List materializers for the same distinction between logical slots and backing-array capacity, including iterator cleanup and retry behavior.


## P10-672 — List range argument validation and lazy demand

1. Parse and validate index/count scalar arguments before materializing source lists in InsertRange, RemoveRange, and ReplaceRange.
2. Preserve existing output construction, budget reservation, and range-boundary checks.
3. Add generated-list regressions proving malformed scalar arguments do not invoke source producers.
4. Continue the materializer audit with List.Split and other nested/eager outputs; check allocation order, output-slot reservations, and error precedence.
5. Run gofmt, focused tests, full tests, race, and vet on the exact resulting HEAD; distinguish setup-level CI failures from code failures.


## P10-673 — List.Split validation order

1. Validate pageSize's integer and positive constraints before ListWithContext consumes the source.
2. Keep existing page partitioning, output-buffer reservation, and page ownership semantics unchanged.
3. Cover non-integer and zero page sizes against a generated source and assert no producer demand.
4. Continue reviewing eager List operations for scalar argument validation that can safely precede lazy source forcing.


## P10-674 — List.Split output allocation budget regression

1. Verify the budget accounts for every published inner-page Value slot and the outer page-list Value slot.
2. Assert exact-budget success and one-byte-under failure before any output reservation is retained.
3. Verify uneven page partitioning (3 items split by 2 -> pages of 2 and 1).
4. Continue the List materializer audit with nested output ownership and temporary allocations; avoid changing semantics where the implementation already reserves correctly.


## P10-675 — List range output budget boundaries

- Cover InsertRange, RemoveRange, and ReplaceRange with exact-budget and one-byte-under tests.
- Assert output content and published Value-slot accounting.
- Assert rejected reservations leave output bytes unconsumed.
- Next: audit stream adapter closure on EOF, permanent failure, and early termination; extend lifecycle coverage to prefix/range adapters.

## Recent continuation — P10-676 List.Range

Implemented and registered `List.Range(list, offset, optional count)` in the List module. Positive offsets are lazy and bounded counts do not demand the source tail; negative offsets are end-relative and require source materialization. Zero count avoids source demand. Output budget failures preserve a pending item for retry with a fresh EvaluationContext. StandardLibraryVersion is 91. Tests cover source-level invocation, demand boundaries, negative offsets, and retry behavior. Formatting, Go tests, race, vet, and exact-HEAD Actions remain unverified until executed.


## P10-677 — List.Range argument and boundary conformance

1. Expand invalid scalar argument coverage and assert no source demand for malformed offset/count values.
2. Cover offsets beyond both ends, negative suffix semantics, omitted count, and explicit null count.
3. Verify negative-offset output allocation is rejected before publication and leaves no partial output charge.
4. Keep StandardLibraryVersion unchanged because the public intrinsic surface did not change.
5. Next: inspect list iterator ownership/close behavior for range adapters, then run formatting, focused/full tests, race, and vet on the exact resulting HEAD.


## P10-678 — List.Range cancellation and lifecycle conformance

Add regression tests that establish cancellation is transient, the source cursor can retry the same index under a fresh context, bounded ranges release their iterator at EOF, and permanent source failures are memoized while producer references are released. No public API change; StandardLibraryVersion remains 91. Next development should shift from repeated List.Range-only increments toward the broader List standard-library compatibility inventory and type-signature coverage.


## P10-679 — List slicing conformance matrix

Establish shared behavior and regression coverage for List.FirstN, List.Take, List.LastN, List.Skip, List.RemoveFirstN, and List.RemoveLastN. Cover count boundaries, default/null arguments, laziness, zero-count short-circuiting, and validation before source demand. The next feature increment should inspect missing List functions and move into broader Record/Table/Text coverage rather than continuing to add isolated slice-only tests. StandardLibraryVersion remains 91 because no public intrinsic was added.


## P10-680 — Record.Combine overwrite semantics

Correct the duplicate-field behavior of Record.Combine: process input records in order, replace earlier values with later ones, and preserve the first-seen field position. Preserve laziness, validate all input values before publication, and reserve output storage before allocation. Follow with a systematic Record/Table/Text compatibility inventory and executable conformance cases. StandardLibraryVersion remains 91 because the public intrinsic inventory did not expand.


## P10-681 — Record.FieldOrDefault

Implement the documented optional Record.FieldOrDefault intrinsic, preserving contextual lookup and lazy evaluation. Verify missing-vs-null behavior, nullable record input, invalid argument types, optional signature metadata, and ensure unrelated record fields are not forced. Continue the Record/Table conformance inventory after this API addition. StandardLibraryVersion advances to 92.



## Current continuation: P10-714 — Composite probe-cache reservation retry

The composite Join probe-cache admission boundary now has a dedicated retry regression. A rejected reservation must leave the probe row pending and the cache unpublished; a later consumer with sufficient budget must be able to prepare the cache and release its reservation deterministically. This is regression coverage only and does not constitute completion of Join compatibility or resource-lifecycle acceptance.

Next: continue the Join execution audit across cancellation after reservation, partial key-value population, probe-row advancement, iterator close, and repeated traversal. Preserve the rule that transient consumer failures do not become permanent source failures and that every retained reservation has one observable release path.


## Current continuation: P10-715 — Partial composite probe-key cache retry

The Join fallback path now has regression coverage for a transient failure after a prefix of the composite probe key has been evaluated. Continue the lifecycle audit from this point: cancellation after reservation, cache release on probe-row replacement, explicit iterator close, terminal errors, and repeated traversal. For each path, verify both the retained reservation owner and the exact release point; do not infer resource safety from slice clearing alone.


## Current continuation: P10-716 — Join Close releases composite probe cache

Explicit iterator shutdown now has a regression for releasing retained composite probe-cache budget exactly once. Continue with automatic cleanup on probe-row replacement, cancellation after cache reservation, terminal error cleanup, and build/index reservation release. Prefer lifecycle tests that assert exact owner byte counts and underlying iterator close counts rather than only checking nil slices.


## Current continuation: P10-717 — Automatic Join probe-cache cleanup

Probe-row replacement and permanent candidate errors now have byte-accounting regressions for automatic composite-key cache release. Next inspect cancellation specifically in the reservation-to-publication window, then verify build/index reservation release across retry, terminal failure, and close. Keep transient context errors retryable and do not turn cancellation into a permanent source error.


## Current continuation: P10-718 — Join build-key cancellation rollback

A lazy build-key thunk that cancels the consumer while returning a valid key must not allow the local hash index to publish. The completed build snapshot remains charged to its original owner; the unpublished index reservation rolls back; a fresh-context retry reuses the memoized key and owns the published index. Continue by validating equivalent cancellation boundaries in probe-key preparation and output construction, then audit Right/Full join tail emission and close behavior.


## Current continuation: P10-720 — Join tail lifecycle matrix

Extend the cancellation/resource matrix across RightOuter, FullOuter, RightAnti, and RightSemi. Focus on empty build/probe sides, multiple unmatched tail rows, cancellation between consecutive emissions, repeated EOF/Close, and exact ownership of retained build snapshot, match bitmap, index, and escaped output. Avoid duplicating existing cancellation tests; add coverage only for missing state transitions or fix concrete runtime defects.

## P10-758 — Table.View OnJoin argument contract

Verify the complete M-visible callback payload for Table.View join folding. The acceptance test must assert the receiving side, original left/right tables, side-specific key list, and join kind in one callback, and must distinguish a valid dispatch from fallback caused by an incorrect payload. Follow with right-side key-list and non-inner join-kind coverage, then transient cancellation and incompatible handler-result schema behavior. Keep the local join as the semantic fallback and do not claim Table.NestedJoin interception.
