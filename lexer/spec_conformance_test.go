package lexer

import (
	"reflect"
	"testing"

	"github.com/jilieryuyi/go-m/token"
)

func TestKeywordAndIntrinsicKeywordBoundaries(t *testing.T) {
	tests := []struct {
		source string
		kind   token.Kind
	}{
		{"let", token.Let},
		{"letx", token.Identifier},
		{"Let", token.Identifier},
		{"#date", token.IntrinsicKeyword},
		{"#datetime", token.IntrinsicKeyword},
		{"#datetimezone", token.IntrinsicKeyword},
		{"#datetimezoneX", token.Illegal},
		{"#datex", token.Illegal},
	}
	for _, tt := range tests {
		got := New(tt.source).NextToken()
		if got.Kind != tt.kind {
			t.Errorf("%q: got %#v, want kind %s", tt.source, got, tt.kind)
		}
	}
}

func TestDelimitedCommentsUseFirstClosingDelimiter(t *testing.T) {
	// Delimited comments do not nest: the first */ closes the comment.
	got := New("/* outer /* inner */ visible */ tail").Scan()
	want := []token.Kind{
		token.Identifier, token.Star, token.Slash, token.Identifier, token.EOF,
	}
	kinds := make([]token.Kind, len(got))
	for i := range got {
		kinds[i] = got[i].Kind
	}
	if !reflect.DeepEqual(kinds, want) {
		t.Fatalf("got %#v, want %#v", kinds, want)
	}
	if got[0].Literal != "visible" || got[3].Literal != "tail" {
		t.Fatalf("unexpected tokens after non-nested comment: %#v", got)
	}
}

func TestTextLiteralUnicode30GraphicCategoryMatrix(t *testing.T) {
	// Representative members of the Unicode 3.0 graphic categories L/M/N/P/S/Zs.
	for _, value := range []string{
		"é",       // L: letter
		"\u0301", // M: combining mark
		"\u0661", // N: Arabic-Indic digit
		"!",       // P: punctuation
		"©",       // S: symbol
		"\u00a0", // Zs: no-break space
	} {
		source := "\"" + value + "\""
		got := New(source).NextToken()
		if got.Kind != token.Text || got.Literal != value {
			t.Errorf("graphic value %U (%q): got %#v", []rune(value), value, got)
		}
	}

	// Controls and characters introduced after Unicode 3.0 are not direct
	// graphic text characters; use an M escape for such values instead.
	for _, value := range []string{"\x00", "\t", "\u205f", string(rune(0x1e4d0))} {
		source := "\"" + value + "\""
		if got := New(source).NextToken(); got.Kind != token.Illegal {
			t.Errorf("non-graphic value %U: got %#v, want ILLEGAL", []rune(value), got)
		}
	}
}
