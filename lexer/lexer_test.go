package lexer

import (
	"reflect"
	"testing"

	"github.com/jilieryuyi/go-m/token"
)

func TestScanKeywordsAndOperators(t *testing.T) {
	input := `let x = 1 in if x >= 1 and true then x <> 0 else null`
	got := New(input).Scan()
	want := []token.Kind{
		token.Let, token.Identifier, token.Assign, token.Number, token.In,
		token.If, token.Identifier, token.GreaterEq, token.Number, token.And,
		token.True, token.Then, token.Identifier, token.NotEqual,
		token.Number, token.Else, token.Null, token.EOF,
	}
	kinds := make([]token.Kind, len(got))
	for i := range got { kinds[i] = got[i].Kind }
	if !reflect.DeepEqual(kinds, want) { t.Fatalf("token kinds\n got: %#v\nwant: %#v", kinds, want) }
}

func TestScanTextAndQuotedIdentifier(t *testing.T) {
	got := New(`"a ""quoted"" value" #"Column ""A""" `).Scan()
	if got[0].Kind != token.Text || got[0].Literal != `a "quoted" value` {
		t.Fatalf("unexpected text token: %#v", got[0])
	}
	if got[1].Kind != token.QuotedIdentifier || got[1].Literal != `Column "A"` {
		t.Fatalf("unexpected quoted identifier: %#v", got[1])
	}
}

func TestPositionsAcrossUnicodeAndNewlines(t *testing.T) {
	got := New("变量\n  value").Scan()
	if got[0].Start.Line != 1 || got[0].Start.Column != 1 { t.Fatalf("first position: %#v", got[0].Start) }
	if got[1].Start.Line != 2 || got[1].Start.Column != 3 { t.Fatalf("second position: %#v", got[1].Start) }
}

func TestCommentsAndNumberRangeOperator(t *testing.T) {
	got := New("1..10 // comment\n2.5e+2").Scan()
	want := []token.Kind{token.Number, token.DotDot, token.Number, token.Number, token.EOF}
	kinds := make([]token.Kind, len(got))
	for i := range got { kinds[i] = got[i].Kind }
	if !reflect.DeepEqual(kinds, want) { t.Fatalf("got %#v", kinds) }
	if got[3].Literal != "2.5e+2" { t.Fatalf("number literal: %q", got[3].Literal) }
}

func TestIllegalAndUnterminatedLiterals(t *testing.T) {
	for _, input := range []string{"$", `"unfinished`, `#"unfinished`, "1e+"} {
		if got := New(input).NextToken(); got.Kind != token.Illegal {
			t.Errorf("New(%q): got %s, want ILLEGAL", input, got.Kind)
		}
	}
}

func TestEmptySourceReturnsEOF(t *testing.T) {
	got := New("").NextToken()
	if got.Kind != token.EOF || got.Start.Line != 1 || got.Start.Column != 1 {
		t.Fatalf("unexpected EOF: %#v", got)
	}
}

func TestNumberGrammarBoundaries(t *testing.T) {
	for _, input := range []string{"0xff", "0XCAFE", ".5", ".5e+2", "12.5", "12e-2"} {
		got := New(input).NextToken()
		if got.Kind != token.Number { t.Errorf("New(%q): got %s (%q), want NUMBER", input, got.Kind, got.Literal) }
	}
	for _, input := range []string{"0x", "1.", "1.e3", "1e+"} {
		got := New(input).NextToken()
		if got.Kind != token.Illegal { t.Errorf("New(%q): got %s, want ILLEGAL", input, got.Kind) }
	}
}

func TestDelimitedCommentsAndUnicodeWhitespace(t *testing.T) {
	got := New("/* first\n second */\u00a0value// tail\u2028next").Scan()
	want := []token.Kind{token.Identifier, token.Identifier, token.EOF}
	kinds := make([]token.Kind, len(got))
	for i := range got { kinds[i] = got[i].Kind }
	if !reflect.DeepEqual(kinds, want) { t.Fatalf("got %#v, want %#v", kinds, want) }
	if got[1].Start.Line != 3 { t.Fatalf("second token line = %d, want 3", got[1].Start.Line) }
}

func TestEmbeddedNULIsNotEOF(t *testing.T) {
	got := New("a\r\nb\u2028c").Scan()
	if got[0].Kind != token.Identifier || got[1].Kind != token.Illegal || got[2].Kind != token.Identifier || got[3].Kind != token.EOF {
		t.Fatalf("unexpected tokens for embedded NUL: %#v", got)
	}
}

func TestMTextEscapes(t *testing.T) {
	got := New("\"a#(cr,lf,tab,#,0041,0001F600)\"").NextToken()
	want := "a\r\n\t#A😀"
	if got.Kind != token.Text || got.Literal != want { t.Fatalf("got %#v, want text %q", got, want) }
}

func TestVerbatimAndIntrinsicKeywords(t *testing.T) {
	got := New("#!\"not valid M\" #table #datetimezone").Scan()
	if got[0].Kind != token.Verbatim || got[0].Literal != "not valid M" { t.Fatalf("verbatim: %#v", got[0]) }
	for i, want := range []string{"#table", "#datetimezone"} {
		if got[i+1].Kind != token.IntrinsicKeyword || got[i+1].Literal != want { t.Fatalf("intrinsic %d: %#v", i, got[i+1]) }
	}
}

func TestUnterminatedDelimitedCommentIsIllegal(t *testing.T) {
	got := New("1 /* never closed").Scan()
	if got[0].Kind != token.Number || got[1].Kind != token.Illegal || got[2].Kind != token.EOF { t.Fatalf("got %#v", got) }
}

func TestCRLFAndUnicodeNewlinePositions(t *testing.T) {
	got := New("a\r\nb\u2028c").Scan()
	if got[1].Start.Line != 2 || got[2].Start.Line != 3 { t.Fatalf("positions: %#v", got) }
}

func TestInvalidUTF8IsIllegal(t *testing.T) {
	got := New(string([]byte{0xff})).NextToken()
	if got.Kind != token.Illegal { t.Fatalf("got %#v, want ILLEGAL", got) }
}

func TestDocumentEOFNormalization(t *testing.T) {
	if got := New("x\x1a").Scan(); len(got) != 2 || got[0].Kind != token.Identifier {
		t.Fatalf("trailing Control-Z should be removed: %#v", got)
	}
	got := New("x").Scan()
	if got[len(got)-1].Start.Line != 2 || got[len(got)-1].Start.Column != 1 {
		t.Fatalf("non-terminated document should receive a final CR: %#v", got[len(got)-1])
	}
}
