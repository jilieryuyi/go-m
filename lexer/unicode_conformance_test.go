package lexer

import (
	"testing"

	"github.com/jilieryuyi/go-m/token"
)

func TestUnicode30SpaceSeparatorClassification(t *testing.T) {
	// NBSP is a Unicode 3.0 Zs character and remains whitespace.
	if got := New("\u00a0value").Scan(); len(got) != 2 || got[0].Kind != token.Identifier {
		t.Fatalf("Unicode 3.0 space separator: got %#v", got)
	}

	// U+205F MEDIUM MATHEMATICAL SPACE was assigned after Unicode 3.0.
	// It must not become whitespace merely because the host Go tables know it.
	got := New("\u205fvalue").Scan()
	if len(got) != 3 || got[0].Kind != token.Illegal || got[1].Kind != token.Identifier || got[2].Kind != token.EOF {
		t.Fatalf("post-Unicode-3.0 space separator: got %#v", got)
	}
}

func TestUnicode30GraphicCharacterClassification(t *testing.T) {
	// A pre-existing graphic character remains valid in a text literal.
	if got := New("\"é\"").NextToken(); got.Kind != token.Text || got.Literal != "é" {
		t.Fatalf("Unicode 3.0 graphic character: got %#v", got)
	}

	// NAG MUNDARI LETTER O was assigned long after Unicode 3.0. It must not
	// silently enter the direct-text graphic repertoire through Go's tables.
	if got := New("\"" + string(rune(0x1E4D0)) + "\"").NextToken(); got.Kind != token.Illegal {
		t.Fatalf("post-Unicode-3.0 graphic character: got %#v, want ILLEGAL", got)
	}
}
