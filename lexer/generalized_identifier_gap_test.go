package lexer

import (
	"testing"

	"github.com/jilieryuyi/go-m/token"
)

// Generalized identifiers may join parts only across U+0020 blanks. The
// scanner deliberately discards trivia as tokens, so the parser must use the
// original source and token byte spans to distinguish other trivia.
func TestGeneralizedIdentifierNonBlankTriviaDoesNotJoinSegments(t *testing.T) {
	tests := []struct {
		name string
		src  string
		gap  string
	}{
		{name: "line comment with LF", src: "Base// comment\nLine", gap: "// comment\n"},
		{name: "line comment after ASCII blank", src: "Base // comment\nLine", gap: " // comment\n"},
		{name: "line comment with CRLF", src: "Base// comment\r\nLine", gap: "// comment\r\n"},
		{name: "Unicode line separator", src: "Base\u2028Line", gap: "\u2028"},
		{name: "CRLF whitespace", src: "Base\r\nLine", gap: "\r\n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := New(tt.src).Scan()
			if len(got) != 3 {
				t.Fatalf("got %#v, want two identifier components and EOF", got)
			}
			if got[0].Kind != token.Identifier || got[0].Literal != "Base" ||
				got[1].Kind != token.Identifier || got[1].Literal != "Line" ||
				got[2].Kind != token.EOF {
				t.Fatalf("unexpected token components: %#v", got)
			}

			gap := tt.src[got[0].End.Offset:got[1].Start.Offset]
			if gap != tt.gap {
				t.Fatalf("source gap = %q, want %q", gap, tt.gap)
			}
		})
	}
}
