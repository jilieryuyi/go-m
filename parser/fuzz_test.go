package parser

import (
	"strings"
	"testing"
)

// FuzzParserDoesNotPanic exercises parser recovery with arbitrary source bytes.
// The size guard keeps fuzz workers bounded while still covering malformed,
// Unicode, deeply nested, and section-oriented inputs.
func FuzzParserDoesNotPanic(f *testing.F) {
	seeds := []string{
		"1 + 2 * 3",
		"let Source = {1, 2, 3} in List.Sum(Source)",
		"[A = 1, B = [C = true]][B][C]",
		"(optional x as nullable number) as number => x ?? 0",
		"section Example; shared Value = 42;",
		"try error \"failure\" catch (e) => e",
		"type table [A = number, optional B = text]",
		"type function (callback as function (value as number) as text) as logical",
		"type table [Callback = function (x as number) as text, Value = nullable number]",
		"type [Values = {nullable number}, Callback = function (x as number) as text]",
		"type function (x as nullable, y as text) as logical",
		"if true then \"yes\" else \"no\"",
		"[[A]]",
		"let = in",
		"{1,}",
		"f(1,)",
		"[A = 1,]",
		"{1,,2}",
		"f(1,,2)",
		"[A = 1,, B = 2]",
		"if true then else",
		"if true then else 2",
		"let x = in 1",
		"([)]",
		"\xff\xfe\x80",
		strings.Repeat("(", MaxParseDepth+32) + "0" + strings.Repeat(")", MaxParseDepth+32),
		strings.Repeat("nullable ", MaxParseDepth+32) + "number",
		"type " + strings.Repeat("nullable ", MaxParseDepth+32) + "number",
	}
	for _, seed := range seeds {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, source string) {
		if len(source) > 1<<16 {
			t.Skip()
		}
		_, _ = Parse(source)
	})
}
