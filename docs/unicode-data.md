# Unicode 3.0.0 data provenance

The lexer pins the Unicode general-category decisions used by the M lexical
scanner to Unicode 3.0.0. This prevents the accepted identifier, whitespace,
and direct-text character repertoire from changing when the Go toolchain is
upgraded.

## Source

- Repository: [unicode-org/unicodetools](https://github.com/unicode-org/unicodetools)
- Source commit: `013a5971c6dd7b2129a4048a58a0db38d289f2dd`
- File: `unicodetools/data/ucd/3.0.0-Update/UnicodeData.txt`
- Generated output: `lexer/unicode_3_0.go`

The source file is not downloaded during builds and is not a runtime dependency.
The generated Go tables are committed to this repository.

## Regeneration

Obtain the exact source file from the repository and commit above, then run:

```sh
go run ./tools/genunicode -input /path/to/UnicodeData.txt -output lexer/unicode_3_0.go
gofmt -w lexer/unicode_3_0.go
go test ./...
```

The GitHub Actions workflow downloads the same pinned source revision, runs this
Go generator, and compares the result byte-for-byte with the committed table.
This guards against accidental edits and generator drift; the workflow result
must still be checked for each change to the generator or source tables.

The generator uses only the Go standard library. It validates UnicodeData
First/Last range pairing, merges adjacent code-point ranges, and emits four
tables:

| Table | Included general categories |
|---|---|
| Identifier start | Lu, Ll, Lt, Lm, Lo, Nl |
| Identifier continuation | Identifier start plus Nd, Pc, Mn, Mc, Cf |
| Graphic | L, M, N, P, S, Zs |
| Space separator | Zs |

The lexer additionally handles the explicit M whitespace characters and
newline sequences in its scanner predicates. These tables define category
membership only; they do not replace the lexical grammar or its explicit
character rules.

## Compatibility policy

Do not replace these tables with `unicode.Is*` or `unicode.In` calls. Go's
Unicode database changes across toolchain releases. Any deliberate Unicode
version change must update the source provenance, regenerate the tables, add
boundary fixtures, and document the compatibility impact.
