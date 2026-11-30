package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func evalWithStandardLibrary(t *testing.T, source string) Value {
	t.Helper()
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil { t.Fatal(err) }
	value, err := NewEvaluator().Evaluate(program.Expression, environment)
	if err != nil { t.Fatalf("evaluate %q: %v", source, err) }
	return value
}

func TestStandardLibraryNumberLogicalAndText(t *testing.T) {
	if got := evalWithStandardLibrary(t, "Number.Abs(-12)").String(); got != "12" { t.Fatalf("Number.Abs = %s", got) }
	if got := evalWithStandardLibrary(t, "Number.Sign(-7)").String(); got != "-1" { t.Fatalf("Number.Sign = %s", got) }
	if got := evalWithStandardLibrary(t, "Number.FromText(\"0.125\")").String(); got != "1/8" { t.Fatalf("Number.FromText = %s", got) }
	if got := evalWithStandardLibrary(t, "Logical.Not(false)").String(); got != "true" { t.Fatalf("Logical.Not = %s", got) }
	if got := evalWithStandardLibrary(t, "Text.Upper(\"Go M\")").String(); got != "\"GO M\"" { t.Fatalf("Text.Upper = %s", got) }
	if got := evalWithStandardLibrary(t, "Text.Length(\"aé\")").String(); got != "2" { t.Fatalf("Text.Length = %s", got) }
	if got := evalWithStandardLibrary(t, "Text.Combine({\"a\", \"b\"}, \"-\")").String(); got != "\"a-b\"" { t.Fatalf("Text.Combine = %s", got) }
}


func TestStandardLibraryTextEditingAndUnicodeFunctions(t *testing.T) {
	tests := []struct{ source, want string }{
		{`Text.Start("aé🙂z", 2)`, `"aé"`},
		{`Text.End("aé🙂z", 2)`, `"🙂z"`},
		{`Text.Insert("aéz", 2, "🙂")`, `"aé🙂z"`},
		{`Text.Remove("aé🙂z", 1, 2)`, `"az"`},
		{`Text.Remove("abcdef", 3)`, `"abc"`},
		{`Text.Replace("aé🙂z", 1, 2, "XY")`, `"aXYz"`},
		{`Text.PadStart("é", 4, "ab")`, `"abaé"`},
		{`Text.PadEnd("é", 4, "🙂")`, `"é🙂🙂🙂"`},
		{`Text.ToList("aé🙂")`, `{"a", "é", "🙂"}`},
		{`Text.Reverse("aé🙂")`, `"🙂éa"`},
	}
	for _, test := range tests {
		if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryTextEditingRejectsInvalidRanges(t *testing.T) {
	for _, source := range []string{
		`Text.Start("abc", -1)`,
		`Text.End("abc", 1.5)`,
		`Text.Insert("abc", 4, "x")`,
		`Text.Remove("abc", 4)`,
		`Text.PadStart("x", 3, "")`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected error", source)
		}
	}
}

func TestStandardLibraryListHigherOrderFunctions(t *testing.T) {
	if got := evalWithStandardLibrary(t, "List.Transform({1, 2, 3}, each _ * 10)").String(); got != "{10, 20, 30}" { t.Fatalf("List.Transform = %s", got) }
	if got := evalWithStandardLibrary(t, "List.Select({1, 2, 3, 4}, each _ > 2)").String(); got != "{3, 4}" { t.Fatalf("List.Select = %s", got) }
	if got := evalWithStandardLibrary(t, "List.Accumulate({1, 2, 3}, 0, (state, current) => state + current)").String(); got != "6" { t.Fatalf("List.Accumulate = %s", got) }
	if got := evalWithStandardLibrary(t, "List.Count({1, 2, 3})").String(); got != "3" { t.Fatalf("List.Count = %s", got) }
}

func TestStandardLibraryRecordFunctionsAndTypeErrors(t *testing.T) {
	if got := evalWithStandardLibrary(t, "Record.Field([a = 7], \"a\")").String(); got != "7" { t.Fatalf("Record.Field = %s", got) }
	if got := evalWithStandardLibrary(t, "Record.HasFields([a = 7, b = 8], {\"a\", \"b\"})").String(); got != "true" { t.Fatalf("Record.HasFields = %s", got) }
	if got := evalWithStandardLibrary(t, "Record.FieldNames([a = 7, b = 8])").String(); got != "{\"a\", \"b\"}" { t.Fatalf("Record.FieldNames = %s", got) }
	program, diagnostics := parser.Parse("Number.Abs(\"wrong\")")
	if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
	if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil { t.Fatal("expected argument type error") }
}
