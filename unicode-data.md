# Unicode data documentation

The canonical Unicode 3.0.0 provenance, category mapping, generator usage,
compatibility policy, and validation record are maintained in
[UNICODE_DATA.md](UNICODE_DATA.md).

This lowercase filename is retained as a compatibility link for existing
references. The lexer uses the generated tables in
`lexer/unicode_3_0.go`; it does not consult Go's evolving Unicode tables.
