# Unicode 3.0 lexical category data

The lexer uses committed Unicode 3.0.0 ranges in `lexer/unicode_3_0.go` for all category-based lexical decisions. It does not consult Go's evolving Unicode tables.

## Provenance

- Dataset: Unicode 3.0.0 `UnicodeData.txt`.
- Archived source: `unicode-org/unicodetools`, commit `013a5971c6dd7b2129a4048a58a0db38d289f2dd`, path `unicodetools/data/ucd/3.0.0-Update/UnicodeData.txt`.
- Identifier start: `Lu`, `Ll`, `Lt`, `Lm`, `Lo`, `Nl` (258 merged ranges).
- Identifier continuation: start categories plus `Nd`, `Pc`, `Mn`, `Mc`, `Cf` (352 merged ranges).
- Graphic characters in unescaped text-literal source: `L`, `M`, `N`, `P`, `S`, `Zs` (357 merged ranges).
- Space separators used by whitespace classification: `Zs` (6 merged ranges).
- All ranges are sorted, inclusive, and merged across adjacent code points.

The M whitespace predicate combines the pinned `Zs` table with the explicit tab, vertical-tab, form-feed, and newline code points handled by the lexer. Character escapes are decoded separately and may produce non-graphic Unicode scalar values; this is intentional and is covered by tests. Because the data is pinned to Unicode 3.0.0, U+200B is a space separator in this version, and U+20DD (an enclosing mark) is Graphic under the M category rule.

## Regeneration

Use the Go standard-library-only generator with the archived input file:

```sh
go run ./tools/genunicode -input /path/to/UnicodeData-3.0.0.txt -output lexer/unicode_3_0.go
go test ./...
```

The generator handles UnicodeData `First`/`Last` range records. It does not download input data; obtain the file from the recorded source and verify its provenance separately. Runtime behavior has no generator or external dependency.

## Validation

The GitHub Actions workflow downloads the input from the pinned source commit, runs `tools/genunicode`, and compares the generated file byte-for-byte with `lexer/unicode_3_0.go`. Go tests additionally validate table counts, canonical range ordering, representative category boundaries, accepted Unicode 3.0 characters, and rejection of representative post-3.0 assignments. These checks do not replace the full grammar-derived lexical conformance suite.
