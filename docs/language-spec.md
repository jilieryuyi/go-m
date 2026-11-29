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

The initial lexer is deliberately a first vertical slice. A subsequent conformance pass has added decimal and hexadecimal forms, leading-dot decimals, Unicode whitespace/newline classes, Unicode identifier categories, dotted regular identifiers, and delimited-comment skipping. Dotted regular identifiers with available segments are emitted as one identifier token. A dot that cannot be absorbed into such an identifier is retained as a separator token for parser-context productions such as generalized identifiers; it is not an operator. Text escapes, verbatim literals, intrinsic keywords, malformed UTF-8 rejection (including trivia), and unterminated-comment diagnostics are implemented. Generalized identifiers remain a parser-context concern. The scanner also applies the specification's trailing Control-Z removal and final carriage-return normalization. Unicode category behavior currently follows the Go toolchain's Unicode tables; the M specification's historical Unicode-version reference remains an explicit compatibility item for the conformance audit.

No parser or runtime conformance is claimed at this stage.
