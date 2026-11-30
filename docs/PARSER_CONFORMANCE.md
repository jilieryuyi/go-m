# Parser Conformance Matrix

This matrix tracks syntax implementation separately from runtime semantics. A passing parser test proves the documented source shape is represented by the AST; it does not claim Microsoft implementation compatibility or evaluation correctness.

## Expression syntax

| Area | Initial implementation | Test coverage | Status |
|---|---|---|---|
| Literal and identifier expressions | Numbers, text, verbatim text, logical/null, identifiers | Core parser tests | Partial |
| Parenthesized expressions | Parenthesized expression | Source-span test | Implemented |
| Unary and binary expressions | Prefix operators and precedence tiers | Arithmetic precedence and unary tests | Partial; precedence audit open |
| Let and if | Bindings and conditional branches | Let/if tree test | Implemented |
| Lists and records | Literal forms | Nested list/record test | Partial; generalized field names open |
| Function expressions | Optional parameters and type annotations | Function signature tests | Partial |
| Invocation and selectors | Positional/named args, item and field access, optional field selector | Postfix tests | Partial |
| Each, try and error | Initial expression nodes | Syntax and interface tests | Partial |
| Metadata | Metadata expression | No dedicated fixture yet | Partial |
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
| Generalized identifiers | Not yet assembled from lexer token spans | None | Open |

## Known parser limitations

- Generalized identifiers are context-sensitive and must be assembled using the lexer token sequence and original source gaps. The current parser accepts only one identifier token for names.
- Section documents (section, shared, member declarations) are not parsed.
- Error recovery currently reports local errors but does not synchronize at grammar-defined recovery points.
- The full expression grammar and operator precedence/associativity still require production-by-production audit and positive/negative fixtures.
- This parser is syntax infrastructure only. It does not evaluate expressions or assert runtime semantics.
