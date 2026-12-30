# Parser Conformance Matrix

This matrix tracks syntax implementation separately from runtime semantics. A passing parser test proves the documented source shape is represented by the AST; it does not claim Microsoft implementation compatibility or evaluation correctness.

## Expression syntax

| Area | Initial implementation | Test coverage | Status |
|---|---|---|---|
| Literal and identifier expressions | Numbers, text, verbatim text, logical/null, identifiers | Core parser tests | Partial |
| Parenthesized expressions | Parenthesized expression | Source-span test | Implemented |
| Unary and binary expressions | Prefix operators and precedence tiers | Arithmetic precedence and unary tests | Partial; precedence audit open |
| Let and if | Bindings and conditional branches | Let/if tree test | Implemented |
| Lists and records | List/record literals and list ranges | Nested list/record and range tests | Partial |
| Function expressions | Optional parameters and type annotations | Function signature tests | Partial |
| Invocation and selectors | Positional/named args, item and field selection, implicit-target selection, record/table projection and optional markers | Postfix, implicit-selector and projection tests | Partial |
| Each, try and error | Each, try/otherwise and error expressions | Try/otherwise test | Partial |
| Metadata | Metadata expression | No dedicated fixture yet | Partial |
| Implicit field selection | `[Field]` and `[Field]?` shorthand | Implicit-target selection test | Initial implementation |
| Projection | `x[[A],[B]]`, optional and implicit-target forms | Explicit/implicit projection test | Initial implementation |
| Section access | Section!Member | Section access test | Initial implementation |
| Not-implemented expression | Ellipsis expression | Ellipsis test | Implemented initial |
| Section documents | Multiple `section` declarations, optional literal attributes, `shared` members and semicolon-terminated expressions | Section/member/attribute and recovery tests | Initial implementation |

## Type syntax

The implementation follows the type productions documented in the [Microsoft M type specification](https://learn.microsoft.com/powerquery-m/m-spec-types).

| Production | Implementation | Test coverage | Status |
|---|---|---|---|
| Primitive type | PrimitiveType | Primitive/nullable type fixtures | Partial |
| Nullable type | NullableType | Nullable value and annotation tests | Implemented initial |
| List type | ListType | type { number } | Implemented initial |
| Record type | RecordType, optional fields and open marker; every field requires an explicit `= type-expression` | Open record fixture; missing annotation rejection and recovery fixtures | Initial implementation; required field annotations enforced |
| Function type | Named/optional parameters and return type | type function (...) as ... | Implemented initial |
| Table type | TableType with closed row record | type table [ A = number, B = text ] | Implemented initial |
| Expression-backed type | TypeFromExpression for parenthesized expression in type context | type nullable (Type.ForList(...)) | Initial |
| Type value expression | TypeValueExpr | Type-value tests | Implemented initial |
| Table keys | Not represented in source grammar; runtime type metadata remains future work | None | Open |
| Generalized identifiers | Record field names and field selectors join only U+0020-separated segments; keyword and digit-prefixed forms retained | Generalized identifier and forbidden-gap fixtures | Initial implementation |

## Known parser limitations

- Generalized identifiers are currently assembled for record fields, record type fields and field selectors. The complete lexical grammar audit for every generalized-identifier-part form remains open.
- Section attributes and member attributes support literal records, lists and nested literal values. Attribute expression validation is initial; exact diagnostic/recovery behavior still needs broader fixtures.
- Error recovery currently reports local errors but does not synchronize at grammar-defined recovery points.
- Operator precedence tiers and representative associativity are aligned with the consolidated grammar; the full expression grammar still requires production-by-production positive/negative fixtures.
- Type assertion and conformance operands (`as`/`is`) accept both primitive/nullable-primitive and composite type expressions. The open-record marker `...` is accepted in a `table` row type so a table type can describe extra columns.
- This parser is syntax infrastructure only. It does not evaluate expressions or assert runtime semantics.


## Generalized identifier rules implemented

- Generalized identifiers are accepted only in record field names, record type field names and field selectors.
- Adjacent lexical segments are joined only when the original source gap consists exclusively of one or more U+0020 blanks.
- Tabs, line breaks and comments do not qualify as separators.
- Keyword tokens are accepted in generalized-identifier positions; quoted identifiers remain a distinct single-token form.
- Digit-prefixed names are accepted when followed by an identifier segment.
- Optional field and item selectors use the M postfix `?` marker after the closing `]` or `}` respectively.


## Additional expression productions

- List items support the `start..end` range form.
- Try expressions support an optional `otherwise` fallback.
- Section member access uses the `section!member` form.
- The ellipsis token is represented by a not-implemented expression node.
- Optional field and item selection use the postfix `?` marker after the selector close token.


## Field selection and projection forms

- Required/optional explicit field selection: `x[Field]`, `x[Field]?`.
- Implicit-target field selection: `[Field]`, `[Field]?`; the AST records an implicit target rather than synthesizing a source identifier.
- Required/optional explicit projection: `x[[A],[B]]`, `x[[A],[B]]?`.
- Implicit-target projection: `[[A],[B]]`, `[[A],[B]]?`.
- Projection AST preserves the ordered field list, explicit target (when present), optional marker and source span.


## Section document forms implemented

- A document may contain multiple section declarations: `section Section1; ... section Section2; ...`.
- Each section has an identifier name and a semicolon-terminated header.
- Section members have an identifier name, optional `shared` modifier, an expression value and a terminating semicolon.
- Optional literal attributes are retained on sections and members as record AST nodes.
- Attribute values are restricted to literal values and recursively nested list/record literals.
- Missing member terminators report a diagnostic while preserving synchronization at the next section declaration.

## Operator precedence audit — initial pass

The Pratt parser follows the precedence tiers documented by Microsoft: primary, unary, metadata, multiplicative, additive, relational, equality, `as`, `is`, logical `and`, logical `or`, and coalesce. The consolidated grammar places `&` in additive-expression. The consolidated grammar's recursion directions are followed for equality, relational, logical-or, additive (including `&`), and multiplicative expressions (right-recursive), and logical-and (left-recursive); `as` and `is` are left-recursive. The operator-behavior page contains differing arithmetic/logical productions, so this discrepancy is tracked as a specification-source conflict rather than hidden. Representative AST-shape tests cover these cases; this is not yet a complete grammar acceptance claim.

- `as` and `is` accept a primitive, nullable primitive or composite type operand (`table [...]`, `[...]`, `{...}`, `function (...) as ...`, `type ...`); only unknown named types are rejected in these operator positions.
- Associativity is now tested against the published consolidated grammar: additive (`+`, `-`, `&`) and multiplicative (`*`, `/`) are right-recursive; equality, relational, logical-or and coalesce are right-recursive; logical-and, `as` and `is` are left-recursive. The separate M Operators page gives conflicting recursive forms for arithmetic and logical-and; see the tracked source discrepancy above.


## Error-handling expressions

- `try ... otherwise ...` is parsed and covered by an AST test.
- `try ... catch (parameter) => function-body` and the zero-parameter form `try ... catch () => function-body` are now represented by `TryExpr.Catch` as a `FunctionExpr`.
- The lexer recognizes `catch` as a reserved keyword.
- Parsing support does not imply runtime error capture semantics. Evaluation of protected expressions, construction of the `[HasErrors]/[Value]/[Error]` result record, handler invocation, and propagation of errors raised by handlers remain runtime work.
- The parser currently accepts one optional handler (either `otherwise` or `catch`); conformance and malformed-handler recovery need further audit.


## Initial semantic analysis

A separate `semantic` package now provides `Analyze(*ast.Program)`. Its initial checks are:

- Duplicate section declarations.
- Duplicate member declarations within one section.
- Explicit `Section!Member` reference resolution, including forward references across sections.
- Nested section references inside supported expression nodes.

This pass intentionally does not resolve ordinary identifiers or validate let/function lexical scopes, intrinsic names, environment names, types, or dependency cycles. Parsing remains independent: semantic diagnostics are produced only after a syntactically parsed program is available.


## P8-02 — Required record type field annotations

- Record-type fields now diagnose a missing `= type-expression` rather than silently producing an untyped field.
- Recovery preserves commas and closing brackets and continues parsing subsequent fields.
- The same rule applies to table row record types through the shared parser.
- Regression fixtures cover missing equals signs, missing types, optional fields without types, and preservation of later valid fields.
