# M Language Specification Inventory

## Primary references

- [Power Query M language specification](https://learn.microsoft.com/en-us/powerquery-m/power-query-m-language-specification)
- [M type system](https://learn.microsoft.com/en-us/powerquery-m/power-query-m-type-system)
- [M standard library reference](https://learn.microsoft.com/en-us/powerquery-m/)

These references are the starting point for implementation. The project is an independent implementation and does not copy Microsoft's parser or runtime.

## Areas to map

### Lexical and syntactic structure

- Whitespace and comments
- Identifiers and quoted identifiers
- Keywords and contextual grammar
- Numeric and text literals
- Punctuation and operators
- Let expressions and variable declarations
- If expressions
- Function expressions and invocation
- Lists, records, field access and item access
- Type expressions and nullable types
- Error and try/otherwise expressions
- Sections and shared members
- Metadata expressions

### Semantic/runtime structure

- Primitive values and null
- Number and logical semantics
- Text and binary
- Date, time, datetime, datetimezone and duration
- Lists, records and tables
- Functions, closures and lexical scope
- Types and type compatibility
- Lazy and streaming evaluation
- Error values, propagation and handling
- Metadata
- Standard library behavior

## Current lexical implementation boundary

The initial lexer is deliberately a first vertical slice. A subsequent conformance pass has added stricter decimal forms, hexadecimal numbers, leading-dot decimals, Unicode whitespace/newline classes, Unicode identifier continuation categories, and delimited-comment skipping. The scanner is still not certified against every lexical production. Text escapes, verbatim literals, intrinsic keywords, malformed UTF-8 rejection and unterminated-comment diagnostics are now implemented in the scanner. Generalized identifiers remain a parser-level concern; exhaustive lexical conformance fixtures remain open. The scanner also applies the specification's trailing Control-Z removal and final carriage-return normalization.

No parser or runtime conformance is claimed at this stage.
