# Unicode 3.0 identifier data

The regular-identifier scanner uses the committed ranges in `lexer/unicode_3_0.go`; it does not consult Go's current Unicode tables for identifier start or continuation.

## Provenance

- Dataset: Unicode 3.0.0 `UnicodeData.txt`.
- Archived source: `unicode-org/unicodetools`, commit `013a5971c6dd7b2129a4048a58a0db38d289f2dd`, path `unicodetools/data/ucd/3.0.0-Update/UnicodeData.txt`.
- Start categories: `Lu`, `Ll`, `Lt`, `Lm`, `Lo`, `Nl`.
- Continuation categories: start categories plus `Nd`, `Pc`, `Mn`, `Mc`, `Cf`; underscore is included by the M grammar.
- Adjacent code points are merged into sorted inclusive ranges and looked up with binary search.

## Regeneration

Use the archived Unicode 3.0.0 input file and the standard-library-only generator:

```sh
python3 scripts/generate_unicode_3_0.py /path/to/UnicodeData-3.0.0.txt
gofmt -w lexer/unicode_3_0.go
go test ./lexer
```

The generator handles UnicodeData `First`/`Last` range records. It intentionally does not download data; the input and its provenance must be obtained and verified separately. Runtime behavior has no Python or external dependency.

## Scope and remaining compatibility work

This pinning applies only to regular identifier classification. The lexer still uses Go's `unicode.IsGraphic` for unescaped text-literal characters and `unicode.Zs` for whitespace. Those predicates can vary with the Go toolchain and require a separate specification audit and version-pinned implementation before claiming complete lexical Unicode conformance. Newline code points and ASCII control whitespace are handled explicitly.

Tests validate range ordering, boundaries, category examples, and rejection of representative characters assigned after Unicode 3.0. They do not replace a full grammar-derived lexical conformance suite.