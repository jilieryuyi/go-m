# Unicode data documentation

The canonical Unicode 3.0.0 source provenance, category mapping, generator usage, and compatibility policy are maintained in [unicode-data.md](unicode-data.md).

This file is retained as a compatibility link for existing references. The lexer pins identifier, whitespace, and direct-text Graphic categories to the generated tables in lexer/unicode_3_0.go; it does not use Go's evolving Unicode tables for these classifications.
