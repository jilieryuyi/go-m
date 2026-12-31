package lexer

import (
	"testing"

	"github.com/jilieryuyi/go-m/token"
)

func TestRegularIdentifierSegmentBoundaries(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want []token.Kind
	}{
		{
			name: "dotted identifier",
			src:  "alpha.beta",
			want: []token.Kind{token.Identifier, token.EOF},
		},
		{
			name: "reserved word terminates dotted identifier",
			src:  "alpha.if",
			want: []token.Kind{token.Identifier, token.Dot, token.If, token.EOF},
		},
		{
			name: "reserved first segment",
			src:  "let.alpha",
			want: []token.Kind{token.Let, token.Dot, token.Identifier, token.EOF},
		},
		{
			name: "empty segment is not absorbed",
			src:  "alpha..beta",
			want: []token.Kind{token.Identifier, token.DotDot, token.Identifier, token.EOF},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := New(tt.src).Scan()
			if len(got) != len(tt.want) {
				t.Fatalf("got %d tokens (%#v), want %d (%#v)", len(got), got, len(tt.want), tt.want)
			}
			for i, kind := range tt.want {
				if got[i].Kind != kind {
					t.Errorf("token %d = %s (%q), want %s", i, got[i].Kind, got[i].Literal, kind)
				}
			}
		})
	}
}

func TestIdentifierUnicodeCategoryBoundaries(t *testing.T) {
	// These characters exercise the category families named by the M
	// identifier grammar: Nl at start, and Nd/Pc/Mn/Mc/Cf in continuation.
	accepted := []string{
		"\u2160x",       // Nl: Roman numeral one
		"a\u0661",       // Nd: Arabic-Indic digit one
		"a\u203F",       // Pc: undertie
		"a\u0301",       // Mn: combining acute accent
		"a\u0903",       // Mc: devanagari sign visarga
		"a\u200C",       // Cf: zero-width non-joiner
	}
	for _, src := range accepted {
		got := New(src).Scan()
		if len(got) != 2 || got[0].Kind != token.Identifier || got[0].Literal != src || got[1].Kind != token.EOF {
			t.Errorf("%U sequence %q: got %#v, want one identifier", []rune(src), src, got)
		}
	}

	// Me (enclosing marks) and No (other numbers) are deliberately excluded
	// from continuation characters by the M grammar.
	for _, src := range []string{"a\u20DD", "a\u00B2"} {
		got := New(src).Scan()
		if len(got) != 3 || got[0].Kind != token.Identifier || got[1].Kind != token.Illegal || got[2].Kind != token.EOF {
			t.Errorf("excluded category sequence %q: got %#v", src, got)
		}
	}
}

func TestIdentifierRejectsCharactersAddedAfterUnicode30(t *testing.T) {
	// Both characters were assigned long after Unicode 3.0. The lexer must
	// reject them even when the current Go toolchain classifies them as letters
	// or combining marks.
	tests := []struct {
		src string
		first token.Kind
		illegalIndex int
	}{
		{src: "\U0001E4D0", first: token.Illegal, illegalIndex: 0},
		{src: "a\U0001E4EC", first: token.Identifier, illegalIndex: 1},
	}
	for _, tt := range tests {
		got := New(tt.src).Scan()
		if len(got) <= tt.illegalIndex+1 || got[tt.illegalIndex].Kind != token.Illegal || got[0].Kind != tt.first || got[len(got)-1].Kind != token.EOF {
			t.Errorf("post-Unicode-3.0 sequence %q: got %#v", tt.src, got)
		}
	}
}

func TestGeneralizedIdentifierSourceSeparatorsRemainRecoverable(t *testing.T) {
	tests := []struct {
		name       string
		source     string
		wantKinds  []token.Kind
		wantGap    string
	}{
		{
			name: "single ASCII blank",
			source: "Base Line",
			wantKinds: []token.Kind{token.Identifier, token.Identifier, token.EOF},
			wantGap: " ",
		},
		{
			name: "multiple ASCII blanks",
			source: "Base  Line",
			wantKinds: []token.Kind{token.Identifier, token.Identifier, token.EOF},
			wantGap: "  ",
		},
		{
			name: "tab is not a generalized identifier blank",
			source: "Base\tLine",
			wantKinds: []token.Kind{token.Identifier, token.Identifier, token.EOF},
			wantGap: "\t",
		},
		{
			name: "newline is not a generalized identifier blank",
			source: "Base\nLine",
			wantKinds: []token.Kind{token.Identifier, token.Identifier, token.EOF},
			wantGap: "\n",
		},
		{
			name: "non-breaking space is not an ASCII generalized identifier blank",
			source: "Base\u00a0Line",
			wantKinds: []token.Kind{token.Identifier, token.Identifier, token.EOF},
			wantGap: "\u00a0",
		},
		{
			name: "comment trivia is not a generalized identifier blank",
			source: "Base/* comment */Line",
			wantKinds: []token.Kind{token.Identifier, token.Identifier, token.EOF},
			wantGap: "/* comment */",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := New(tt.source).Scan()
			if len(got) != len(tt.wantKinds) {
				t.Fatalf("got %#v, want %d tokens", got, len(tt.wantKinds))
			}
			for i, kind := range tt.wantKinds {
				if got[i].Kind != kind {
					t.Fatalf("token %d = %s, want %s", i, got[i].Kind, kind)
				}
			}
			gap := tt.source[got[0].End.Offset:got[1].Start.Offset]
			if gap != tt.wantGap {
				t.Fatalf("source gap = %q, want %q (tokens %#v)", gap, tt.wantGap, got)
			}
		})
	}
}

func TestGeneralizedIdentifierDigitAndDottedSegments(t *testing.T) {
	tests := []struct {
		source string
		want   []token.Kind
	}{
		{
			source: "1Rate",
			want: []token.Kind{token.Number, token.Identifier, token.EOF},
		},
		{
			source: "1.Rate",
			want: []token.Kind{token.Number, token.Dot, token.Identifier, token.EOF},
		},
		{
			source: "Base.let",
			want: []token.Kind{token.Identifier, token.Dot, token.Let, token.EOF},
		},
		{
			source: "Base . Line",
			want: []token.Kind{token.Identifier, token.Dot, token.Identifier, token.EOF},
		},
	}
	for _, tt := range tests {
		t.Run(tt.source, func(t *testing.T) {
			got := New(tt.source).Scan()
			if len(got) != len(tt.want) {
				t.Fatalf("got %#v, want token kinds %v", got, tt.want)
			}
			for i, kind := range tt.want {
				if got[i].Kind != kind {
					t.Errorf("token %d = %s (%q), want %s", i, got[i].Kind, got[i].Literal, kind)
				}
			}
		})
	}
}
