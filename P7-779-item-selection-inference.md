# P7-779 — List and table item selection inference

## Item selection

The semantic inference pass now treats item selection as a typed operation rather than an untyped AST node.

- List selection returns the inferred item type.
- Table selection returns the declared/inferred row record type.
- A statically known index must be numeric.
- Optional selection and selection through a nullable container widen a known result to a nullable type.
- Unknown and any targets remain conservative; known scalar and unrelated targets produce a targeted diagnostic.

## Record literal validation

Record literal inference now detects duplicate field names. The first declaration determines the structural field slot, and later duplicate declarations are diagnosed rather than silently creating ambiguous duplicate entries. Optional field declarations are retained in the inferred record shape.

## Tests

Regression coverage includes ordinary and optional list item access, nonnumeric indices, scalar item selection, and duplicate record field declarations.

## Verification

Committed to main. GitHub Actions has continued to fail without usable step details or downloadable logs. The new tests have not been confirmed by CI; local gofmt and go test ./... remain outstanding.


## Each expressions

The same increment also corrects the semantic type of `each expression`. An each expression is a unary function with the implicit `_` parameter; its function return type is inferred from the body. The parameter remains contextually unknown until a higher-order function supplies an element type. Tests cover both standalone each expressions and immediate invocation.
