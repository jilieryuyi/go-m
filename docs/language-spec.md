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

The initial lexer is deliberately a first vertical slice. It recognizes common keywords, identifiers, number/text literals, quoted identifiers, punctuation, common operators, whitespace and line comments. It is not yet certified against every lexical production in the specification. In particular, keyword/contextual-name rules, exact numeric forms, Unicode identifier classes, escape behavior, and any grammar-specific lexical edge cases require further conformance work.

No parser or runtime conformance is claimed at this stage.
