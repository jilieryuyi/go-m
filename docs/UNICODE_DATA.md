# Unicode 3.0 lexical category data

The lexer uses committed Unicode 3.0.0 ranges in `lexer/unicode_3_0.go` for all category-based lexical decisions. It does not consult Go's evolving Unicode tables.

## Provenance

- Dataset: Unicode 3.0.0 `UnicodeData.txt`.
- Archived source: `unicode-org/unicodetools`, commit `013a5971c6dd7b2129a4048a58a0db38d289f2dd`, path `unicodetools/data/ucd/3.0.0-Update/UnicodeData.txt`.
- Identifier start: `Lu`, `Ll`, `Lt`, `Lm`, `Lo`, `Nl` (258 merged ranges).
- Identifier continuation: start categories plus `Nd`, `Pc`, `Mn`, `Mc`, `Cf` (352 merged ranges). The underscore is included through its `Pc` category.
- Graphic characters in unescaped text-literal source: `L`, `M`, `N`, `P`, `S`, `Zs` (357 merged ranges).
- Space separators used by whitespace classification: `Zs` (6 merged ranges).
- All ranges are sorted, inclusive, and merged across adjacent code points.

The M whitespace predicate combines the pinned `Zs` table with the explicit tab, vertical-tab, form-feed, and newline code points handled by the lexer. Character escapes are decoded separately and may produce non-graphic Unicode scalar values; this is intentional and is covered by tests.

## Regeneration

Use the archived Unicode 3.0.0 input file and the standard-library-only Python generator:

```sh
python3 scripts/generate_unicode_3_0.py /path/to/UnicodeData-3.0.0.txt
gofmt -w lexer/unicode_3_0.go
go test ./lexer
```

The generator emits all four tables and handles UnicodeData `First`/`Last` range records. It does not download input data; obtain the file from the recorded source and verify its provenance separately. The runtime has no Python or external dependency.

## Validation boundary

Go tests validate table counts, canonical range ordering, representative category boundaries, accepted Unicode 3.0 characters, and rejection of representative post-3.0 assignments. The generator has not yet been run against the archived input in CI, so byte-for-byte reproducibility of the committed table remains an open validation item. These checks do not replace the full grammar-derived lexical conformance suite.
