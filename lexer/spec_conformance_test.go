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


func TestLineCommentsTerminateAtEverySpecifiedNewline(t *testing.T) {
	newlines := []struct {
		name string
		seq  string
	}{
		{"CR", "\r"},
		{"LF", "\n"},
		{"CRLF", "\r\n"},
		{"NEL", "\u0085"},
		{"LineSeparator", "\u2028"},
		{"ParagraphSeparator", "\u2029"},
	}
	for _, tt := range newlines {
		t.Run(tt.name, func(t *testing.T) {
			source := "// comment /* not a block comment */" + tt.seq + "value"
			got := New(source).Scan()
			if len(got) != 2 || got[0].Kind != token.Identifier ||
				got[0].Literal != "value" || got[0].Start.Line != 2 ||
				got[0].Start.Column != 1 || got[1].Kind != token.EOF {
				t.Fatalf("line comment did not stop at %s: %#v", tt.name, got)
			}
			if got[0].Start.Offset != len("// comment /* not a block comment */")+len(tt.seq) {
				t.Fatalf("byte offset after %s = %d", tt.name, got[0].Start.Offset)
			}
		})
	}
}

func TestMalformedCharacterEscapeSequences(t *testing.T) {
	inputs := []string{
		"\"#()\"",
		"\"#(cr,)\"",
		"\"#(cr,,lf)\"",
		"\"#(000)\"",
		"\"#(000000000)\"",
		"\"#(GGGG)\"",
		"\"#(D800)\"",
		"\"#(110000)\"",
		"\"#(cr\"",
	}
	for _, source := range inputs {
		t.Run(source, func(t *testing.T) {
			got := New(source).NextToken()
			if got.Kind != token.Illegal {
				t.Fatalf("%q: got %#v, want ILLEGAL", source, got)
			}
		})
	}
}


func TestQuotedIdentifierUsesTextLiteralGrammar(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{name: "empty", source: `#""`, want: ""},
		{name: "operator characters", source: `#"A + B / C"`, want: "A + B / C"},
		{name: "doubled quote", source: `#"A ""quoted"" name"`, want: `A "quoted" name`},
		{name: "escaped line break", source: `#"line#(cr,lf)break"`, want: "line\r\nbreak"},
		{name: "escaped non-graphic scalar", source: `#"control #(0001)"`, want: "control \x01"},
		{name: "hash not followed by parenthesis", source: `#"A # B"`, want: "A # B"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := New(tt.source).NextToken()
			if got.Kind != token.QuotedIdentifier || got.Literal != tt.want {
				t.Fatalf("%q: got %#v, want quoted identifier %q", tt.source, got, tt.want)
			}
		})
	}
}

func TestTextLiteralHashAndEscapeIntroducerBoundaries(t *testing.T) {
	tests := []struct {
		source string
		kind   token.Kind
		want   string
	}{
		{source: `"#"`, kind: token.Text, want: "#"},
		{source: `"#x"`, kind: token.Text, want: "#x"},
		{source: `"##"`, kind: token.Text, want: "##"},
		{source: `"#(000A)"`, kind: token.Text, want: "\n"},
		{source: `"#("`, kind: token.Illegal, want: "invalid M character escape"},
		{source: `"##(bad)"`, kind: token.Illegal, want: "invalid M character escape"},
	}
	for _, tt := range tests {
		got := New(tt.source).NextToken()
		if got.Kind != tt.kind || got.Literal != tt.want {
			t.Errorf("%q: got %#v, want %s %q", tt.source, got, tt.kind, tt.want)
		}
	}
}


func TestNumberLiteralProductionAlternatives(t *testing.T) {
	for _, source := range []string{
		"0", "1234567890", "1.25", ".25",
		"4e5", "6E+7", "8e-9", "1.25E-3",
		"0xA", "0XfF", "0x0123456789abcdef",
	} {
		got := New(source).NextToken()
		if got.Kind != token.Number || got.Literal != source {
			t.Errorf("%q: got %#v, want NUMBER %q", source, got, source)
		}
	}
}

func TestDelimitedCommentEmptyAndAsteriskProductions(t *testing.T) {
	for _, source := range []string{"/**/value", "/***/value", "/* ***/value"} {
		got := New(source).Scan()
		if len(got) != 2 || got[0].Kind != token.Identifier ||
			got[0].Literal != "value" || got[1].Kind != token.EOF {
			t.Errorf("%q: comment production did not close at the expected delimiter: %#v", source, got)
		}
	}
	if got := New("/*/").NextToken(); got.Kind != token.Illegal {
		t.Errorf("unterminated /*/ comment: got %#v, want ILLEGAL", got)
	}
}


func TestControlCharacterEscapeSpellingsAreExact(t *testing.T) {
	accepted := []struct {
		source string
		want   string
	}{
		{source: "\"#(cr)\"", want: "\r"},
		{source: "\"#(lf)\"", want: "\n"},
		{source: "\"#(tab)\"", want: "\t"},
		{source: "\"#(cr,lf,tab)\"", want: "\r\n\t"},
		{source: "\"#(0000000a)\"", want: "\n"},
	}
	for _, tt := range accepted {
		got := New(tt.source).NextToken()
		if got.Kind != token.Text || got.Literal != tt.want {
			t.Errorf("%q: got %#v, want TEXT %q", tt.source, got, tt.want)
		}
	}

	// The control escape terminals are exact, case-sensitive grammar tokens.
	// Whitespace is not permitted inside an escape list either.
	rejected := []string{
		"\"#(CR)\"",
		"\"#(Lf)\"",
		"\"#(TAB)\"",
		"\"#( cr)\"",
		"\"#(lf )\"",
		"\"#(cr, lf)\"",
	}
	for _, source := range rejected {
		if got := New(source).NextToken(); got.Kind != token.Illegal {
			t.Errorf("%q: got %#v, want ILLEGAL", source, got)
		}
	}
}


func TestAdjacentOperatorAndDotLongestMatch(t *testing.T) {
	source := "??? .... <=> ??= ==> a.b a..b a...b"
	got := New(source).Scan()
	want := []struct {
		kind token.Kind
		lit  string
	}{
		{token.Coalesce, "??"}, {token.Question, "?"},
		{token.Ellipsis, "..."}, {token.Dot, "."},
		{token.LessEq, "<="}, {token.Greater, ">"},
		{token.Coalesce, "??"}, {token.Assign, "="},
		{token.Assign, "="}, {token.FatArrow, "=>"},
		{token.Identifier, "a.b"},
		{token.Identifier, "a"}, {token.DotDot, ".."}, {token.Identifier, "b"},
		{token.Identifier, "a"}, {token.Ellipsis, "..."}, {token.Identifier, "b"},
		{token.EOF, ""},
	}
	if len(got) != len(want) {
		t.Fatalf("got %#v (%d tokens), want %d tokens", got, len(got), len(want))
	}
	for i, expected := range want {
		if got[i].Kind != expected.kind || got[i].Literal != expected.lit {
			t.Errorf("token %d = %#v, want %s %q", i, got[i], expected.kind, expected.lit)
		}
	}
}
