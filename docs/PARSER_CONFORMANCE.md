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
| Section documents | Not implemented | None | Open |

## Type syntax

The implementation follows the type productions documented in the [Microsoft M type specification](https://learn.microsoft.com/powerquery-m/m-spec-types).

| Production | Implementation | Test coverage | Status |
|---|---|---|---|
| Primitive type | PrimitiveType | Primitive/nullable type fixtures | Partial |
| Nullable type | NullableType | Nullable value and annotation tests | Implemented initial |
| List type | ListType | type { number } | Implemented initial |
| Record type | RecordType, optional fields and open marker | Open record fixture | Implemented initial |
| Function type | Named/optional parameters and return type | type function (...) as ... | Implemented initial |
| Table type | TableType with closed row record | type table [ A = number, B = text ] | Implemented initial |
| Expression-backed type | TypeFromExpression for parenthesized expression in type context | type nullable (Type.ForList(...)) | Initial |
| Type value expression | TypeValueExpr | Type-value tests | Implemented initial |
| Table keys | Not represented in source grammar; runtime type metadata remains future work | None | Open |
| Generalized identifiers | Record field names and field selectors join only U+0020-separated segments; keyword and digit-prefixed forms retained | Generalized identifier and forbidden-gap fixtures | Initial implementation |

## Known parser limitations

- Generalized identifiers are currently assembled for record fields, record type fields and field selectors. The complete lexical grammar audit for every generalized-identifier-part form remains open.
- Section documents (section, shared, member declarations) are not parsed.
- Error recovery currently reports local errors but does not synchronize at grammar-defined recovery points.
- The full expression grammar and operator precedence/associativity still require production-by-production audit and positive/negative fixtures.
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
