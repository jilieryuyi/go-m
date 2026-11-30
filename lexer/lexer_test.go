package lexer

import (
	"fmt"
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


func TestAllNewlineSequencesAdvanceOneLine(t *testing.T) {
	for _, newline := range []string{"\r", "\n", "\r\n", "\u0085", "\u2028", "\u2029"} {
		t.Run(fmt.Sprintf("%U", []rune(newline)[0]), func(t *testing.T) {
			got := New("a" + newline + "b").Scan()
			if len(got) != 3 || got[0].Kind != token.Identifier ||
				got[1].Kind != token.Identifier || got[1].Start.Line != 2 ||
				got[1].Start.Column != 1 || got[2].Kind != token.EOF {
				t.Fatalf("newline %U produced positions/tokens %#v", []rune(newline)[0], got)
			}
			if got[1].Start.Offset != 1+len(newline) {
				t.Fatalf("newline %U byte offset = %d, want %d", []rune(newline)[0], got[1].Start.Offset, 1+len(newline))
			}
		})
	}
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
	for _, input := range []string{"$", `"unfinished`, `#"unfinished` } {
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
	tests := []struct {
		source string
		kinds  []token.Kind
		lits   []string
	}{
		{"1.", []token.Kind{token.Number, token.Dot, token.EOF}, []string{"1", ".", ""}},
		{"1.e3", []token.Kind{token.Number, token.Dot, token.Identifier, token.EOF}, []string{"1", ".", "e3", ""}},
		{"1e+", []token.Kind{token.Number, token.Identifier, token.Plus, token.EOF}, []string{"1", "e", "+", ""}},
		{"0x", []token.Kind{token.Number, token.Identifier, token.EOF}, []string{"0", "x", ""}},
		{"0xG", []token.Kind{token.Number, token.Identifier, token.EOF}, []string{"0", "xG", ""}},
		{"0XG", []token.Kind{token.Number, token.Identifier, token.EOF}, []string{"0", "XG", ""}},
		{"0x1G", []token.Kind{token.Number, token.Identifier, token.EOF}, []string{"0x1", "G", ""}},
		{"1e", []token.Kind{token.Number, token.Identifier, token.EOF}, []string{"1", "e", ""}},
		{".5e", []token.Kind{token.Number, token.Identifier, token.EOF}, []string{".5", "e", ""}},
		{".5e+", []token.Kind{token.Number, token.Identifier, token.Plus, token.EOF}, []string{".5", "e", "+", ""}},
	}
	for _, tt := range tests {
		got := New(tt.source).Scan()
		if len(got) != len(tt.kinds) {
			t.Errorf("%q: got %#v, want %v", tt.source, got, tt.kinds)
			continue
		}
		for i := range tt.kinds {
			if got[i].Kind != tt.kinds[i] || got[i].Literal != tt.lits[i] {
				t.Errorf("%q token %d = %#v, want %s %q", tt.source, i, got[i], tt.kinds[i], tt.lits[i])
			}
		}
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
	got := New("a\x00b").Scan()
	if got[0].Kind != token.Identifier || got[1].Kind != token.Illegal || got[2].Kind != token.Identifier || got[3].Kind != token.EOF {
		t.Fatalf("unexpected tokens for embedded NUL: %#v", got)
	}
}

func TestMTextEscapes(t *testing.T) {
	got := New("\"a#(cr,lf,tab,#,0041,0001F600)\"").NextToken()
	want := "a\r\n\t#A😀"
	if got.Kind != token.Text || got.Literal != want { t.Fatalf("got %#v, want text %q", got, want) }
	control := New("\"#(0000,001B)\"").NextToken()
	if control.Kind != token.Text || control.Literal != "\x00\x1b" {
		t.Fatalf("escaped non-graphic code points should be preserved: %#v", control)
	}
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


func TestInvalidUTF8InTriviaIsReported(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{name: "whitespace", input: " \xffx"},
		{name: "line comment", input: "// hidden \xff still comment\nx"},
		{name: "delimited comment", input: "/* hidden \xff still comment */x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := New(tt.input).Scan()
			if len(got) != 3 || got[0].Kind != token.Illegal || got[1].Kind != token.Identifier || got[1].Literal != "x" || got[2].Kind != token.EOF {
				t.Fatalf("unexpected token stream: %#v", got)
			}
			if got[0].Start.Offset < 0 || got[0].End.Offset != got[0].Start.Offset+1 {
				t.Fatalf("invalid-byte span should cover exactly one byte: %#v", got[0])
			}
		})
	}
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

func TestAllOperatorAndPunctuatorTokens(t *testing.T) {
	got := New(", ; = < <= > >= <> + - * / & ( ) [ ] { } @ ! ? ?? => .. ...").Scan()
	want := []token.Kind{
		token.Comma, token.Semicolon, token.Assign, token.Less, token.LessEq,
		token.Greater, token.GreaterEq, token.NotEqual, token.Plus, token.Minus,
		token.Star, token.Slash, token.Ampersand, token.LeftParen, token.RightParen,
		token.LeftBracket, token.RightBracket, token.LeftBrace, token.RightBrace,
		token.At, token.Bang, token.Question, token.Coalesce, token.FatArrow,
		token.DotDot, token.Ellipsis, token.EOF,
	}
	kinds := make([]token.Kind, len(got))
	for i := range got { kinds[i] = got[i].Kind }
	if !reflect.DeepEqual(kinds, want) { t.Fatalf("got %#v, want %#v", kinds, want) }
}

func TestIntrinsicKeywordInventory(t *testing.T) {
	for _, spelling := range []string{"#binary", "#date", "#datetime", "#datetimezone", "#duration", "#infinity", "#nan", "#sections", "#shared", "#table", "#time"} {
		got := New(spelling).NextToken()
		if got.Kind != token.IntrinsicKeyword || got.Literal != spelling { t.Errorf("%q: got %#v", spelling, got) }
	}
}

func TestNullableIsNotReservedKeyword(t *testing.T) {
	if got := New("nullable").NextToken(); got.Kind != token.Identifier { t.Fatalf("got %#v, want identifier", got) }
	if got := New("#").NextToken(); got.Kind != token.Illegal { t.Fatalf("got %#v, want illegal", got) }
}

func FuzzLexerTerminatesAndAdvances(f *testing.F) {
	for _, seed := range []string{
		"", " ", "\t\v\f", "\u00a0", "\u0085", "\u2028", "\u2029",
		"// line comment\rnext", "/* block comment */",
		"let x = 1 in x", "if true then false else null",
		"and as catch each else error false if in is let meta not null or otherwise section shared then true try type",
		"#binary #date #datetime #datetimezone #duration #infinity #nan #sections #shared #table #time",
		"identifier dotted.name _private", "#\"quoted identifier\"", "Base Line",
		"0 123 1.25 .5 1e3 1.2E-3 0xff 0XCAFE",
		"\"text\"", "\"\"", "\"a \"\"quoted\"\" value\"",
		"\"#(cr,lf,tab,#,000A,0000000A)\"", "#\"quoted #(000A)\"", "#!\"verbatim\"",
		", ; = < <= > >= <> + - * / & ( ) [ ] { } @ ! ? ?? => .. ...",
		string([]byte{0xff, 0x00}), string([]byte{0x20, 0xff, 'x'}),
		string([]byte{'/', '/', ' ', 0xff, '\n', 'x'}),
		string([]byte{'/', '*', ' ', 0xff, ' ', '*', '/', 'x'}),
		"\"#(110000)\"", "\"#(FDD0)\"", "// comment\u0085next",
		"1..10", ".5e-2", "1.", "1.e3", "1e+", ".5e+", "0x", "0xG", "#datetimezone",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, source string) {
		l := New(source)
		lastEnd := -1
		lastEndLine, lastEndColumn := 1, 1
		for i := 0; i <= len(source)+2; i++ {
			tok := l.NextToken()
			if tok.Start.Offset < 0 || tok.End.Offset < tok.Start.Offset || tok.End.Offset > len(source)+1 {
				t.Fatalf("token span is outside normalized source: input length=%d token=%#v", len(source), tok)
			}
			if tok.Start.Line < 1 || tok.Start.Column < 1 || tok.End.Line < 1 || tok.End.Column < 1 {
				t.Fatalf("token has non-positive source position: %#v", tok)
			}
			if tok.End.Line < tok.Start.Line ||
				(tok.End.Line == tok.Start.Line && tok.End.Column < tok.Start.Column) {
				t.Fatalf("token end position precedes its start: %#v", tok)
			}
			if tok.Start.Line < lastEndLine ||
				(tok.Start.Line == lastEndLine && tok.Start.Column < lastEndColumn) {
				t.Fatalf("token source position moved backwards: %#v after %d:%d", tok, lastEndLine, lastEndColumn)
			}
			if tok.Kind == token.EOF {
				return
			}
			if tok.End.Offset <= tok.Start.Offset {
				t.Fatalf("token did not consume input: %#v", tok)
			}
			if tok.Start.Offset < lastEnd {
				t.Fatalf("token byte offsets moved backwards: %#v after %d", tok, lastEnd)
			}
			lastEnd = tok.End.Offset
			lastEndLine, lastEndColumn = tok.End.Line, tok.End.Column
		}
		t.Fatalf("lexer failed to terminate for input of %d bytes", len(source))
	})
}

func TestReservedKeywordInventory(t *testing.T) {
	for _, spelling := range []string{"and", "as", "catch", "each", "else", "error", "false", "if", "in", "is", "let", "meta", "not", "null", "or", "otherwise", "section", "shared", "then", "true", "try", "type"} {
		got := New(spelling).NextToken()
		if got.Kind == token.Identifier || got.Literal != spelling { t.Errorf("%q: got %#v", spelling, got) }
	}
}

func TestUnicodeIdentifierCategories(t *testing.T) {
	for _, spelling := range []string{"_name", "变量", "Ⅳ", "a١", "a\u203f", "a\u0301", "a\u200c"} {
		got := New(spelling).NextToken()
		if got.Kind != token.Identifier || got.Literal != spelling { t.Errorf("%q: got %#v", spelling, got) }
	}
	if got := New("\u0301name").NextToken(); got.Kind != token.Illegal {
		t.Fatalf("combining mark cannot start an identifier: %#v", got)
	}
}



func TestDottedRegularIdentifiers(t *testing.T) {
	// Available identifier segments form one regular-identifier token. Dots
	// not absorbed into that production remain visible for contextual grammar.
	got := New("Contoso.Data.Table a..b a. .").Scan()
	want := []token.Kind{
		token.Identifier, token.Identifier, token.DotDot, token.Identifier,
		token.Identifier, token.Dot, token.Dot, token.EOF,
	}
	kinds := make([]token.Kind, len(got))
	for i := range got { kinds[i] = got[i].Kind }
	if !reflect.DeepEqual(kinds, want) {
		t.Fatalf("got %#v, want %#v", kinds, want)
	}
	if got[0].Literal != "Contoso.Data.Table" { t.Fatalf("dotted identifier literal = %q", got[0].Literal) }
}

func TestReservedWordsRemainAvailableForGeneralizedIdentifierParsing(t *testing.T) {
	got := New("let.foo foo.let").Scan()
	want := []token.Kind{token.Let, token.Dot, token.Identifier, token.Identifier, token.Dot, token.Let, token.EOF}
	kinds := make([]token.Kind, len(got))
	for i := range got { kinds[i] = got[i].Kind }
	if !reflect.DeepEqual(kinds, want) { t.Fatalf("got %#v, want %#v", kinds, want) }
}


func TestGeneralizedIdentifierLexicalPartsRemainSeparate(t *testing.T) {
	got := New("Base Line 1Rate Base.let").Scan()
	want := []token.Kind{
		token.Identifier, token.Identifier, token.Number, token.Identifier,
		token.Identifier, token.Dot, token.Let, token.EOF,
	}
	kinds := make([]token.Kind, len(got))
	for i := range got {
		kinds[i] = got[i].Kind
	}
	if !reflect.DeepEqual(kinds, want) {
		t.Fatalf("got %#v, want %#v", kinds, want)
	}
}

func TestQuotedIdentifierEscapeAndEmptyIdentifier(t *testing.T) {
	got := New("#\"a#(0020)b\" #\"\"").Scan()
	if len(got) != 3 || got[0].Kind != token.QuotedIdentifier || got[0].Literal != "a b" ||
		got[1].Kind != token.QuotedIdentifier || got[1].Literal != "" || got[2].Kind != token.EOF {
		t.Fatalf("unexpected quoted identifiers: %#v", got)
	}
}

func TestMalformedEscapeListBoundaries(t *testing.T) {
	for _, source := range []string{
		"\"#(cr,)\"", "\"#(,cr)\"", "\"#(cr,,lf)\"",
		"\"#(12345)\"", "\"#(123456789)\"", "\"#(12G4)\"",
	} {
		if got := New(source).NextToken(); got.Kind != token.Illegal {
			t.Errorf("%q: got %#v, want ILLEGAL", source, got)
		}
	}
}


func TestMalformedLiteralRecoveryConsumesLiteralTail(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{name: "bad escape", input: "\"#(unknown)tail\" next"},
		{name: "quoted identifier", input: "#\"bad#(unknown)\" next"},
		{name: "verbatim literal", input: "#!\"bad#(unknown)\" next"},
		{name: "missing escape close", input: "\"#(000D\" next"},
		{name: "non graphic", input: "\"line\nbreak\" next"},
		{name: "invalid UTF-8", input: string([]byte{'"', 'a', 0xff, 'b', '"', ' ', 'n', 'e', 'x', 't'})},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := New(tt.input).Scan()
			if len(got) != 3 || got[0].Kind != token.Illegal ||
				got[1].Kind != token.Identifier || got[1].Literal != "next" ||
				got[2].Kind != token.EOF {
				t.Fatalf("malformed literal leaked tokens from its body: %#v", got)
			}
		})
	}
}

func TestMalformedTextEscapesAndNonGraphicCharacters(t *testing.T) {
	for _, source := range []string{"\"#(unknown)\"", "\"#(D800)\"", "\"#(110000)\"", "\"line\nbreak\""} {
		if got := New(source).NextToken(); got.Kind != token.Illegal { t.Errorf("%q: got %#v, want ILLEGAL", source, got) }
	}
}


func TestCharacterEscapeCompositions(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{source: "\"#(#)(\"", want: "#("},
		{source: "\"#(cr)#(lf)\"", want: "\r\n"},
		{source: "\"#(cr,lf)\"", want: "\r\n"},
		{source: "\"#(0000,001B)\"", want: "\x00\x1b"},
		{source: "\"#(0010FFFF)\"", want: "\U0010ffff"},
		{source: "\"#(FDD0)\"", want: "\uFDD0"},
	}
	for _, tt := range tests {
		got := New(tt.source).NextToken()
		if got.Kind != token.Text || got.Literal != tt.want {
			t.Errorf("%s: got %#v, want text %q", tt.source, got, tt.want)
		}
	}
}

func TestSingleLineCommentsStopAtEveryNewlineClass(t *testing.T) {
	for _, newline := range []string{"\r", "\n", "\r\n", "\u0085", "\u2028", "\u2029"} {
		got := New("// comment" + newline + "value").Scan()
		if len(got) != 2 || got[0].Kind != token.Identifier || got[0].Literal != "value" || got[1].Kind != token.EOF {
			t.Errorf("newline %U did not terminate line comment: %#v", []rune(newline)[0], got)
		}
		if got[0].Start.Line != 2 || got[0].Start.Column != 1 {
			t.Errorf("newline %U produced wrong position: %#v", []rune(newline)[0], got[0].Start)
		}
	}
}

func TestCommentsDoNotNestOrStartInsideText(t *testing.T) {
	got := New("/* outer /* inner */ value \"/* text */\"").Scan()
	if len(got) != 3 || got[0].Kind != token.Identifier || got[1].Kind != token.Text || got[1].Literal != "/* text */" {
		t.Fatalf("unexpected tokens: %#v", got)
	}
}


func TestIdentifierStartAndContinueCategoryBoundaries(t *testing.T) {
	// M identifier-start categories: Lu, Ll, Lt, Lm, Lo, Nl.
	for _, spelling := range []string{"A", "a", "ǅ", "ʰ", "字", "Ⅳ"} {
		got := New(spelling).NextToken()
		if got.Kind != token.Identifier || got.Literal != spelling {
			t.Errorf("start category %U (%q): got %#v", []rune(spelling)[0], spelling, got)
		}
	}

	// M identifier-part adds Nd, Pc, Mn, Mc and Cf.
	for _, spelling := range []string{"a١", "a‿", "á", "aः", "a‌"} {
		got := New(spelling).NextToken()
		if got.Kind != token.Identifier || got.Literal != spelling {
			t.Errorf("continuation category in %q: got %#v", spelling, got)
		}
	}

	// Enclosing marks and other-number characters are not identifier parts;
	// combining marks and other numbers are not valid first characters.
	for _, spelling := range []string{"\u20DDname", "²name"} {
		got := New(spelling).NextToken()
		if got.Kind != token.Illegal {
			t.Errorf("disallowed identifier start %q: got %#v", spelling, got)
		}
	}
	for _, spelling := range []string{"a\u20DD", "a²"} {
		l := New(spelling)
		first, second := l.NextToken(), l.NextToken()
		if first.Kind != token.Identifier || first.Literal != "a" || second.Kind != token.Illegal {
			t.Errorf("disallowed identifier continuation %q: got %#v then %#v", spelling, first, second)
		}
	}
}


func TestTokenOffsetsAndColumnsUseBytesAndRunes(t *testing.T) {
	got := New("变量\r\nx\u0085y").Scan()
	if len(got) != 4 {
		t.Fatalf("unexpected token stream: %#v", got)
	}
	want := []struct {
		literal string
		startOffset, endOffset int
		startLine, startColumn int
		endLine, endColumn int
	}{
		{"变量", 0, 6, 1, 1, 1, 3},
		{"x", 8, 9, 2, 1, 2, 2},
		{"y", 11, 12, 3, 1, 3, 2},
	}
	for i, expected := range want {
		tok := got[i]
		if tok.Kind != token.Identifier || tok.Literal != expected.literal ||
			tok.Start.Offset != expected.startOffset || tok.End.Offset != expected.endOffset ||
			tok.Start.Line != expected.startLine || tok.Start.Column != expected.startColumn ||
			tok.End.Line != expected.endLine || tok.End.Column != expected.endColumn {
			t.Errorf("token %d = %#v, want %#v", i, tok, expected)
		}
	}
	if eof := got[3]; eof.Kind != token.EOF || eof.Start.Offset != 13 ||
		eof.Start.Line != 4 || eof.Start.Column != 1 {
		t.Errorf("EOF position = %#v, want byte 13 at 4:1", eof)
	}
}


func TestIntrinsicKeywordRequiresIdentifierBoundary(t *testing.T) {
	for _, source := range []string{"#tablex", "#table1", "#table_", "#table\u0301", "#datetimezoneX"} {
		got := New(source).Scan()
		if len(got) != 3 || got[0].Kind != token.Illegal ||
			got[1].Kind != token.Identifier || got[2].Kind != token.EOF {
			t.Errorf("%q: intrinsic prefix must not consume an identifier suffix: %#v", source, got)
		}
	}
	got := New("#table.").Scan()
	if len(got) != 3 || got[0].Kind != token.IntrinsicKeyword ||
		got[1].Kind != token.Dot || got[2].Kind != token.EOF {
		t.Fatalf("punctuator after intrinsic keyword: %#v", got)
	}
}


func TestDocumentFinalNewlineNormalizationMatchesMGrammar(t *testing.T) {
	tests := []struct {
		name       string
		source     string
		wantLine   int
		wantColumn int
	}{
		{name: "empty document", source: "", wantLine: 1, wantColumn: 1},
		{name: "CR", source: "\r", wantLine: 2, wantColumn: 1},
		{name: "LF", source: "\n", wantLine: 2, wantColumn: 1},
		{name: "CRLF", source: "\r\n", wantLine: 2, wantColumn: 1},
		{name: "line separator", source: "\u2028", wantLine: 2, wantColumn: 1},
		{name: "paragraph separator", source: "\u2029", wantLine: 2, wantColumn: 1},
		// NEL is a newline for lexical scanning, but is not one of the four
		// terminal characters exempt from the document's appended CR rule.
		{name: "next line", source: "\u0085", wantLine: 3, wantColumn: 1},
		{name: "content followed by next line", source: "x\u0085", wantLine: 3, wantColumn: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := New(tt.source).Scan()
			eof := got[len(got)-1]
			if eof.Kind != token.EOF || eof.Start.Line != tt.wantLine ||
				eof.Start.Column != tt.wantColumn || eof.End != eof.Start {
				t.Fatalf("EOF = %#v, want %d:%d", eof, tt.wantLine, tt.wantColumn)
			}
		})
	}
}
