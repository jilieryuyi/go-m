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


func TestUnicode30GraphicCategoryBoundaries(t *testing.T) {
	accepted := []struct {
		name string
		r    rune
	}{
		{"letter", 'A'},
		{"mark", '\u0301'},
		{"number", '7'},
		{"punctuation", '\u2014'},
		{"symbol", '\u2603'},
		{"space separator", '\u00a0'},
		{"enclosing mark", '\u20dd'},
	}
	for _, tt := range accepted {
		if !inRuneRanges(tt.r, unicode30Graphic[:]) {
			t.Errorf("%s U+%04X must be graphic", tt.name, tt.r)
		}
	}
	rejected := []struct {
		name string
		r    rune
	}{
		{"control", '\u0001'},
		{"format", '\u200c'},
		{"line separator", '\u2028'},
		{"paragraph separator", '\u2029'},
		{"post-3.0 symbol", '\U0001FAE8'},
	}
	for _, tt := range rejected {
		if inRuneRanges(tt.r, unicode30Graphic[:]) {
			t.Errorf("%s U+%04X must not be graphic", tt.name, tt.r)
		}
	}
}

func TestUnicode30WhitespaceCategoryBoundaries(t *testing.T) {
	for _, r := range []rune{' ', '\u00a0', '\u1680', '\u2000', '\u200a', '\u200b', '\u202f', '\u3000'} {
		if !isWhitespace(r) {
			t.Errorf("Unicode 3.0 whitespace U+%04X was not accepted", r)
		}
	}
	for _, r := range []rune{'\u205f', '\u3001'} {
		if isWhitespace(r) {
			t.Errorf("non-Zs character U+%04X was accepted as whitespace", r)
		}
	}
}
