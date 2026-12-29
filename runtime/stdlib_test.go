package runtime

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jilieryuyi/go-m/parser"
)

func evalWithStandardLibrary(t *testing.T, source string) Value {
	t.Helper()
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse %q: %v", source, diagnostics)
	}
	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatal(err)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, environment)
	if err != nil {
		t.Fatalf("evaluate %q: %v", source, err)
	}
	return value
}

// evalToString renders an evaluated result for assertion. Value.String is a
// deliberately non-forcing diagnostic formatter (see docs/P7-348.md), so
// evaluated values must be materialized before rendering.
func evalToString(t *testing.T, source string) string {
	t.Helper()
	return materializedDiagnostic(t, evalWithStandardLibrary(t, source))
}

// materializedDiagnostic forces lazy containers recursively, then renders the
// evaluated value in M source form.
func materializedDiagnostic(t *testing.T, value Value) string {
	t.Helper()
	rendered, err := renderMaterializedValue(value, NewEvaluationContext(), 0)
	if err != nil {
		t.Fatalf("materialize diagnostic: %v", err)
	}
	return rendered
}

func renderMaterializedValue(value Value, context *EvaluationContext, depth int) (string, error) {
	if depth > 64 {
		return "", fmt.Errorf("diagnostic materialization exceeded depth limit")
	}
	switch value.Kind() {
	case KindList:
		items, err := value.ListWithContext(context)
		if err != nil {
			return "", err
		}
		rendered := make([]string, len(items))
		for index, item := range items {
			if rendered[index], err = renderMaterializedValue(item, context, depth+1); err != nil {
				return "", err
			}
		}
		return "{" + strings.Join(rendered, ", ") + "}", nil
	case KindRecord:
		fields, err := value.FieldsWithContext(context)
		if err != nil {
			return "", err
		}
		rendered := make([]string, len(fields))
		for index, field := range fields {
			item, err := renderMaterializedValue(field.Value, context, depth+1)
			if err != nil {
				return "", err
			}
			rendered[index] = field.Name + " = " + item
		}
		return "[" + strings.Join(rendered, ", ") + "]", nil
	default:
		return value.String(), nil
	}
}

func TestStandardLibraryNumberLogicalAndText(t *testing.T) {
	if got := evalToString(t, "Number.Abs(-12)"); got != "12" {
		t.Fatalf("Number.Abs = %s", got)
	}
	if got := evalToString(t, "Number.Sign(-7)"); got != "-1" {
		t.Fatalf("Number.Sign = %s", got)
	}
	if got := evalToString(t, "Number.FromText(\"0.125\")"); got != "1/8" {
		t.Fatalf("Number.FromText = %s", got)
	}
	if got := evalToString(t, "Logical.Not(false)"); got != "true" {
		t.Fatalf("Logical.Not = %s", got)
	}
	if got := evalToString(t, "Text.Upper(\"Go M\")"); got != "\"GO M\"" {
		t.Fatalf("Text.Upper = %s", got)
	}
	if got := evalToString(t, "Text.Length(\"aé\")"); got != "2" {
		t.Fatalf("Text.Length = %s", got)
	}
	if got := evalToString(t, "Text.Combine({\"a\", \"b\"}, \"-\")"); got != "\"a-b\"" {
		t.Fatalf("Text.Combine = %s", got)
	}
}

func TestStandardLibraryExactNumberRoundingAndModulo(t *testing.T) {
	tests := []struct{ source, want string }{
		{`Number.Round(2.5)`, `2`},
		{`Number.Round(3.5)`, `4`},
		{`Number.Round(-2.5)`, `-2`},
		{`Number.Round(1.2345, 2)`, `123/100`},
		{`Number.Round(1.235, 2, RoundingMode.AwayFromZero)`, `31/25`},
		{`Number.Round(1.235, 2, RoundingMode.TowardZero)`, `123/100`},
		{`Number.Round(-1.235, 2, RoundingMode.Up)`, `-123/100`},
		{`Number.Round(-1.235, 2, RoundingMode.Down)`, `-31/25`},
		{`Number.RoundDown(-1.21)`, `-2`},
		{`Number.RoundUp(-1.21)`, `-1`},
		{`Number.Floor(-1.21)`, `-2`},
		{`Number.Ceiling(-1.21)`, `-1`},
		{`Number.RoundDown(1234.5, -2)`, `1200`},
		{`Number.RoundUp(1234.5, -2)`, `1300`},
		{`Number.Mod(10.5, 0.2)`, `1/10`},
		{`Number.Mod(-5, 3)`, `-2`},
		{`Number.Mod(5, -3)`, `2`},
		{`Number.Round(null)`, `null`},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryNumberRoundingRejectsInvalidArguments(t *testing.T) {
	for _, source := range []string{
		`Number.Round(1.2, 1.5)`,
		`Number.Round(1.2, 0, 9)`,
		`Number.Round(1.2, 10001)`,
		`Number.Mod(1, 0)`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected error", source)
		}
	}
}

func TestStandardLibraryExactIntegerNumberFunctions(t *testing.T) {
	tests := []struct{ source, want string }{
		{`Number.IntegerDivide(6, 4)`, `1`},
		{`Number.IntegerDivide(8.3, 3)`, `2`},
		{`Number.IntegerDivide(-8.3, 3)`, `-2`},
		{`Number.IntegerDivide(8.3, -3)`, `-2`},
		{`Number.IsEven(82)`, `true`},
		{`Number.IsEven(-82)`, `true`},
		{`Number.IsEven(81)`, `false`},
		{`Number.IsOdd(-81)`, `true`},
		{`Number.IsOdd(2.5)`, `false`},
		{`Number.Factorial(0)`, `1`},
		{`Number.Factorial(10)`, `3628800`},
		{`Number.Combinations(5, 3)`, `10`},
		{`Number.Permutations(5, 3)`, `60`},
		{`Number.Permutations(5, 0)`, `1`},
		{`Number.Combinations(5, null)`, `null`},
		{`Number.Permutations(5, null)`, `null`},
		{`Number.Factorial(null)`, `null`},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryIntegerNumberFunctionsRejectInvalidArguments(t *testing.T) {
	for _, source := range []string{
		`Number.IntegerDivide(1, 0)`,
		`Number.Combinations(5)`,
		`Number.Permutations(5)`,
		`Number.Factorial(-1)`,
		`Number.Factorial(1.5)`,
		`Number.Combinations(4, 5)`,
		`Number.Permutations(4, 5)`,
		`Number.Factorial(10001)`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected error", source)
		}
	}
}

func TestStandardLibraryTextEditingAndUnicodeFunctions(t *testing.T) {
	tests := []struct{ source, want string }{
		{`Text.Start("#(0061,00E9,0001F642,007A)", 2)`, `"aé"`},
		{`Text.End("#(0061,00E9,0001F642,007A)", 2)`, `"🙂z"`},
		{`Text.Insert("#(0061,00E9,007A)", 2, "#(0001F642)")`, `"aé🙂z"`},
		{`Text.Range("#(0061,00E9,0001F642,007A)", 1, 2)`, `"é🙂"`},
		{`Text.Range("abcdef", 3)`, `"def"`},
		{`Text.Remove("#(0061,00E9,0001F642,007A)", "#(00E9,0001F642)")`, `"az"`},
		{`Text.Remove("banana", {"a", "n"})`, `"b"`},
		{`Text.Replace("#(0061,00E9,0001F642,007A)", "#(00E9,0001F642)", "XY")`, `"aXYz"`},
		{`Text.PadStart("é", 4, "x")`, `"xxxé"`},
		{`Text.PadEnd("é", 4, "#(0001F642)")`, `"é🙂🙂🙂"`},
		{`Text.Split("a--b--", "--")`, `{"a", "b", ""}`},
		{`Text.Split("#(0061,00E9,0001F642)", "")`, `{"a", "é", "🙂"}`},
		{`Text.BeforeDelimiter("111-222-333", "-")`, `"111"`},
		{`Text.BeforeDelimiter("111-222-333", "-", 1)`, `"111-222"`},
		{`Text.BeforeDelimiter("111-222-333", "-", {1, RelativePosition.FromEnd})`, `"111"`},
		{`Text.AfterDelimiter("111-222-333", "-", 1)`, `"333"`},
		{`Text.AfterDelimiter("111-222-333", "-", {1, RelativePosition.FromEnd})`, `"222-333"`},
		{`Text.BetweenDelimiters("[a][b][c]", "[", "]")`, `"a"`},
		{`Text.BetweenDelimiters("<a><b><c>", "<", ">", 1, 1)`, `"b"`},
		{`Text.ToList("#(0061,00E9,0001F642)")`, `{"a", "é", "🙂"}`},
		{`Text.Reverse("#(0061,00E9,0001F642)")`, `"🙂éa"`},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryTextDelimiterFunctionsRejectInvalidArguments(t *testing.T) {
	for _, source := range []string{
		`Text.BeforeDelimiter("abc", "-")`,
		`Text.AfterDelimiter("abc", "")`,
		`Text.BeforeDelimiter("a-b", "-", -1)`,
		`Text.BeforeDelimiter("a-b", "-", {0, 9})`,
		`Text.BetweenDelimiters("abc", "[", "]")`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		environment := NewEnvironment(nil)
		if err := InstallStandardLibrary(environment); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, environment); err == nil {
			t.Errorf("%s: expected error", source)
		}
	}
}

func TestStandardLibraryTextEditingRejectsInvalidRanges(t *testing.T) {
	for _, source := range []string{
		`Text.Start("abc", -1)`,
		`Text.End("abc", 1.5)`,
		`Text.Insert("abc", 4, "x")`,
		`Text.Range("abc", 4)`,
		`Text.PadStart("x", 3, "")`,
		`Text.PadStart("x", 3, "ab")`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected error", source)
		}
	}
}

func TestStandardLibraryRecordTransformations(t *testing.T) {
	tests := []struct{ source, want string }{
		{`Record.AddField([a = 1], "b", 2)`, `[a = 1, b = 2]`},
		{`Record.RemoveFields([a = 1, b = 2, c = 3], {"a", "c"})`, `[b = 2]`},
		{`Record.SelectFields([a = 1, b = 2, c = 3], {"c", "a"})`, `[a = 1, c = 3]`},
		{`Record.RenameFields([a = 1, b = 2], {{"a", "x"}, {"b", "y"}})`, `[x = 1, y = 2]`},
		{`Record.Combine({[a = 1], [b = 2, c = 3]})`, `[a = 1, b = 2, c = 3]`},
		{`Record.Combine({[], []})`, `[]`},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryRecordTransformationsRejectConflicts(t *testing.T) {
	for _, source := range []string{
		`Record.AddField([a = 1], "a", 2)`,
		`Record.SelectFields([a = 1], "missing")`,
		`Record.RenameFields([a = 1], {{"a", "x"}, {"a", "y"}})`,
		`Record.RenameFields([a = 1, b = 2], {{"a", "b"}})`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected error", source)
		}
	}
}

func TestStandardLibraryListHigherOrderFunctions(t *testing.T) {
	if got := evalToString(t, "List.Transform({1, 2, 3}, each _ * 10)"); got != "{10, 20, 30}" {
		t.Fatalf("List.Transform = %s", got)
	}
	if got := evalToString(t, "List.Select({1, 2, 3, 4}, each _ > 2)"); got != "{3, 4}" {
		t.Fatalf("List.Select = %s", got)
	}
	if got := evalWithStandardLibrary(t, "List.Accumulate({1, 2, 3}, 0, (state, current) => state + current)").String(); got != "6" {
		t.Fatalf("List.Accumulate = %s", got)
	}
	if got := evalToString(t, "List.Count({1, 2, 3})"); got != "3" {
		t.Fatalf("List.Count = %s", got)
	}
}

func TestStandardLibraryRecordFunctionsAndTypeErrors(t *testing.T) {
	if got := evalToString(t, "Record.Field([a = 7], \"a\")"); got != "7" {
		t.Fatalf("Record.Field = %s", got)
	}
	if got := evalToString(t, "Record.HasFields([a = 7, b = 8], {\"a\", \"b\"})"); got != "true" {
		t.Fatalf("Record.HasFields = %s", got)
	}
	if got := evalToString(t, "Record.FieldNames([a = 7, b = 8])"); got != "{\"a\", \"b\"}" {
		t.Fatalf("Record.FieldNames = %s", got)
	}
	program, diagnostics := parser.Parse("Number.Abs(\"wrong\")")
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
		t.Fatal("expected argument type error")
	}
}

func TestStandardLibraryRecordFieldOrDefaultIsLazy(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{`Record.FieldOrDefault([a = 7], "a", error "unused default")`, "7"},
		{`Record.FieldOrDefault([a = 7], "missing", 42)`, "42"},
		{`Record.FieldOrDefault([a = 7], "missing")`, "null"},
		{`Record.FieldOrDefault(record = [a = 7], field = "a", defaultValue = error "unused named default")`, "7"},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryRecordFieldOrDefaultEvaluatesOnlyRequiredArguments(t *testing.T) {
	for _, source := range []string{
		`Record.FieldOrDefault(error "unused record", "a", 1)`,
		`Record.FieldOrDefault([a = 1], error "unused field", 2)`,
		`Record.FieldOrDefault([a = 1], "missing", error "required default")`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		environment := NewEnvironment(nil)
		if err := InstallStandardLibrary(environment); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, environment); err == nil {
			t.Errorf("%s: expected demanded argument error", source)
		}
	}
}

func TestStandardLibraryListFirstAndLastUseLazyDefaults(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{`List.First({1, error "unused first tail"}, error "unused first default")`, "1"},
		{`List.First({1, 2, 3}, error "unused first default")`, "1"},
		{`List.Last({error "unused last head", 3}, error "unused last default")`, "3"},
		{`List.Last({1, 2, 3}, error "unused last default")`, "3"},
		{`List.First({}, 42)`, "42"},
		{`List.Last({}, 42)`, "42"},
		{`List.First({})`, "null"},
		{`List.Last({})`, "null"},
		{`List.First(list = {7}, defaultValue = error "unused named default")`, "7"},
		{`List.Last(list = {}, defaultValue = 9)`, "9"},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryListFirstAndLastPropagateDemandedErrors(t *testing.T) {
	for _, source := range []string{
		`List.First(error "first list", 1)`,
		`List.Last(error "last list", 1)`,
		`List.First({}, error "first default")`,
		`List.Last({}, error "last default")`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		environment := NewEnvironment(nil)
		if err := InstallStandardLibrary(environment); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, environment); err == nil {
			t.Errorf("%s: expected demanded argument error", source)
		}
	}
}

func TestStandardLibraryListSingleUsesLazyDefault(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{`List.SingleOrDefault({7}, error "unused single default")`, "7"},

		{`List.SingleOrDefault({}, 42)`, "42"},
		{`List.SingleOrDefault({})`, "null"},
		{`List.Single(list = {9})`, "9"},
		{`List.SingleOrDefault(list = {9}, defaultValue = error "unused named default")`, "9"},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryListSingleRejectsMultipleItemsAndPropagatesErrors(t *testing.T) {
	for _, source := range []string{
		`List.Single({1, 2})`,
		`List.SingleOrDefault({1, 2}, 3)`,
		`List.Single({error "single element is demanded"})`,
		`List.Single(error "single list")`,
		`List.SingleOrDefault({}, error "single default")`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		environment := NewEnvironment(nil)
		if err := InstallStandardLibrary(environment); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, environment); err == nil {
			t.Errorf("%s: expected error", source)
		}
	}
}

func TestStandardLibraryListSingleChecksCardinalityWithoutForcingItems(t *testing.T) {
	program, diagnostics := parser.Parse(`List.Single({error "must not force", 2})`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatal(err)
	}
	_, err := NewEvaluator().Evaluate(program.Expression, environment)
	if err == nil || !strings.Contains(err.Error(), "expected exactly one item") {
		t.Fatalf("List.Single error = %v, want cardinality error without forcing elements", err)
	}
}

func TestStandardLibraryListMetadataDoesNotForceElements(t *testing.T) {
	if got := evalToString(t, `List.Count({1, error "unused count tail"})`); got != "2" {
		t.Fatalf("List.Count = %s, want 2", got)
	}
	if got := evalToString(t, `List.IsEmpty({error "unused emptiness item"})`); got != "false" {
		t.Fatalf("List.IsEmpty(non-empty) = %s, want false", got)
	}
	if got := evalToString(t, `List.IsEmpty({})`); got != "true" {
		t.Fatalf("List.IsEmpty(empty) = %s, want true", got)
	}
}

func TestStandardLibraryListHigherOrderFunctionsEvaluateInOrder(t *testing.T) {
	tests := []string{
		`List.First(List.Transform({1, error "unused transform tail"}, each error "stop transform"))`,
		`List.Select({1, error "unused select tail"}, each "not logical")`,
		`List.Accumulate({1, error "unused accumulate tail"}, 0, (state, current) => error "stop accumulate")`,
	}
	for _, source := range tests {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected first-item failure", source)
		} else if strings.Contains(err.Error(), "unused") {
			t.Errorf("%s: later list item was evaluated before the first-item failure: %v", source, err)
		}
	}
}

func TestStandardLibraryListSlicesRemainLazy(t *testing.T) {
	tests := []struct{ source, want string }{
		{`List.First(List.FirstN({1, error "unused firstN tail"}, 1))`, "1"},
		{`List.First(List.Take({1, error "unused take tail"}, 1))`, "1"},
		{`List.Last(List.LastN({error "unused lastN head", 2}, 1))`, "2"},
		{`List.First(List.Skip({error "skipped prefix", 2, 3}, 1))`, "2"},
		{`List.First(List.Range({error "skipped range prefix", 2, 3}, 1, 1))`, "2"},
		{`List.FirstN({1, 2}, 9)`, "{1, 2}"},
		{`List.LastN({1, 2}, 0)`, "{}"},
		{`List.Skip({1, 2}, 9)`, "{}"},
		{`List.Range({1, 2, 3}, 1)`, "{2, 3}"},
		{`List.Count(List.FirstN({1..1000000000}, 999999999))`, "999999999"},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryListSlicesRejectInvalidArguments(t *testing.T) {
	for _, source := range []string{
		`List.FirstN({1, 2}, -1)`,
		`List.LastN({1, 2}, 1.5)`,
		`List.Skip({1, 2}, "1")`,
		`List.Range({1, 2}, 0, -1)`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected error", source)
		}
	}
}

func TestStandardLibraryListReverseRemainsLazy(t *testing.T) {
	tests := []struct{ source, want string }{
		{`List.First(List.Reverse({error "unused reverse tail", 2, 3}))`, "3"},
		{`List.Last(List.Reverse({1, 2, error "unused reverse head"}))`, "1"},
		{`List.First(List.Reverse({}))`, "null"},
		{`List.First(List.Reverse({1..1000000000}))`, "1000000000"},
		{`List.Last(List.Reverse({1..1000000000}))`, "1"},
		{`List.Count(List.Reverse({1..1000000000}))`, "1000000000"},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryReverseAndSliceComposeOnNumericRanges(t *testing.T) {
	tests := []struct{ source, want string }{
		{`List.First(List.FirstN(List.Reverse({1..1000000000}), 3))`, "1000000000"},
		{`List.First(List.LastN(List.Reverse({1..1000000000}), 3))`, "3"},
		{`List.Last(List.LastN(List.Reverse({1..1000000000}), 3))`, "1"},
		{`List.First(List.Skip(List.Reverse({1..1000000000}), 999999999))`, "1"},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryListTransformIsDemandDriven(t *testing.T) {
	tests := []struct{ source, want string }{
		{`List.First(List.Transform({2, error "unused transform tail"}, each _ * 2))`, "4"},
		{`List.Last(List.Transform({1, 2, 3}, each _ * 2))`, "6"},
		{`List.First(List.Reverse(List.Transform({1, 2, 3}, each _ * 2)))`, "6"},
		{`List.First(List.Skip(List.Transform({error "skipped transform source", 2}, each _ * 2), 1))`, "4"},
		{`List.Count(List.Transform({1..1000000000}, each _ + 1))`, "1000000000"},
		{`List.First(List.Transform({1..1000000000}, each _ + 1))`, "2"},
		{`List.First(List.FirstN(List.Transform({1, 2, error "unused"}, each _ + 10), 2))`, "11"},
	}
	for _, test := range tests {
		value := evalWithStandardLibrary(t, test.source)
		got := value.String()
		if test.source == `List.Combine({{1, 2}, {3}, {}, {4, 5}})` || test.source == `List.Zip({{1, 2, 3}, {4, 5}})` {
			got = materializedListString(t, value)
		}
		if got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestListIteratorTraversesOnDemandAndStopsAtEnd(t *testing.T) {
	source := lazyListValue([]*Thunk{
		NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(10), nil }),
		NewThunk(func(*EvaluationContext) (Value, error) { return NumberFromInt64(20), nil }),
	})
	iterator, err := NewListIterator(source, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if iterator.Remaining() != 2 {
		t.Fatalf("remaining = %d, want 2", iterator.Remaining())
	}
	first, ok, err := iterator.Next()
	if err != nil || !ok {
		t.Fatalf("first Next = %v, %v", ok, err)
	}
	if got := first.String(); got != "10" {
		t.Fatalf("first = %s", got)
	}
	if iterator.Remaining() != 1 {
		t.Fatalf("remaining = %d, want 1", iterator.Remaining())
	}
	second, ok, err := iterator.Next()
	if err != nil || !ok {
		t.Fatalf("second Next = %v, %v", ok, err)
	}
	if got := second.String(); got != "20" {
		t.Fatalf("second = %s", got)
	}
	if _, ok, err := iterator.Next(); err != nil || ok {
		t.Fatalf("terminal Next = %v, %v; want false, nil", ok, err)
	}
}

func TestStandardLibraryListCombineAndZipAreLazy(t *testing.T) {
	tests := []struct{ source, want string }{
		{`List.Combine({{1, 2}, {3}, {}, {4, 5}})`, "{1, 2, 3, 4, 5}"},
		{`List.First(List.Combine({{1, error "unused segment tail"}, {error "unused later segment"}}))`, "1"},
		{`List.Zip({{1, 2, 3}, {4, 5}})`, "{{1, 4}, {2, 5}}"},
		{`List.First(List.Zip({{1, error "unused source tail"}, {10, 20}}))`, "{1, 10}"},
		{`List.First(List.Reverse(List.Combine({{1, 2}, {3, 4}})))`, "4"},
		{`List.First(List.Skip(List.Combine({{1}, {2, 3}}), 1))`, "2"},
		{`List.Count(List.Combine({{1..1000}, {1001..2000}}))`, "2000"},
		{`List.First(List.Combine({{1..1000000000}, {1000000001..2000000000}}))`, "1"},
	}
	for _, test := range tests {
		value := evalWithStandardLibrary(t, test.source)
		got := value.String()
		if test.source == `List.Combine({{1, 2}, {3}, {}, {4, 5}})` || test.source == `List.Zip({{1, 2, 3}, {4, 5}})` {
			got = materializedListString(t, value)
		}
		if got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryListCombineAndZipRejectNonLists(t *testing.T) {
	for _, source := range []string{
		`List.Combine({{1}, 2})`,
		`List.Zip({{1}, "not a list"})`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil {
			t.Fatal(err)
		}
		value, err := NewEvaluator().Evaluate(program.Expression, env)
		if err == nil && value.Kind() == KindList {
			_, err = value.ListWithContext(NewEvaluationContext())
		}
		if err == nil {
			t.Errorf("%s: expected type error", source)
		}
	}
}

func TestStandardLibraryGenerateIsDemandDriven(t *testing.T) {
	tests := []struct{ source, want string }{
		{`List.First(List.Generate(()=>1, each true, each error "unused next"))`, "1"},
		{`List.Count(List.FirstN(List.Generate(()=>1, each _ <= 10, each _ + 1), 3))`, "3"},
		{`List.Count(List.Generate(()=>1, each _ <= 5, each _ + 1))`, "5"},
		{`List.Last(List.Generate(()=>1, each _ <= 5, each _ + 1))`, "5"},
		{`List.First(List.Transform(List.Generate(()=>1, each _ <= 1000000, each _ + 1), each _ * 2))`, "2"},
	}
	for _, test := range tests {
		value := evalWithStandardLibrary(t, test.source)
		if got := value.String(); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryTransformManyIsDemandDriven(t *testing.T) {
	tests := []struct{ source, want string }{
		{`List.First(List.TransformMany({1, error "unused outer item"}, each {_, _ * 10}, (x, y) => x + y))`, "2"},
		{`List.Count(List.FirstN(List.TransformMany({1, 2}, each {_, _ * 10}, (x, y) => x + y), 3))`, "3"},
		{`List.Count(List.TransformMany({1, 2}, each {}, (x, y) => x + y))`, "0"},
		{`List.First(List.TransformMany(List.Generate(()=>1, each _ <= 1000000, each _ + 1), each {_}, (x, y) => x + y))`, "2"},
	}
	for _, test := range tests {
		value := evalWithStandardLibrary(t, test.source)
		if got := value.String(); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestDynamicListsComposeWithStreamingSlices(t *testing.T) {
	tests := []struct{ source, want string }{
		{`List.First(List.Skip(List.Generate(()=>1, each _ <= 10, each _ + 1), 5))`, "6"},
		{`List.First(List.Range(List.Generate(()=>1, each _ <= 10, each _ + 1), 4, 2))`, "5"},
		{`List.First(List.FirstN(List.TransformMany({1, 2}, each {_, _ * 10}, (x, y) => x + y), 1))`, "2"},
		{`List.IsEmpty(List.Generate(()=>1, each false, each _ + 1))`, "true"},
		{`List.Count(List.Generate(()=>1, each _ <= 3, each _ + 1))`, "3"},
	}
	for _, test := range tests {
		value := evalWithStandardLibrary(t, test.source)
		if got := value.String(); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestDynamicListAccessorsPreserveDemandAndErrors(t *testing.T) {
	if got := evalWithStandardLibrary(t, `List.First(List.Generate(()=>1, each false, each _ + 1), 42)`).String(); got != "42" {
		t.Fatalf("empty generated First default = %s, want 42", got)
	}
	if got := evalWithStandardLibrary(t, `List.Single(List.Generate(()=>7, each _ <= 7, each _ + 1))`).String(); got != "7" {
		t.Fatalf("single generated item = %s, want 7", got)
	}
	program, diagnostics := parser.Parse(`List.Single(List.Generate(()=>1, each _ <= 2, each _ + 1))`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
		t.Fatal("List.Single over two generated items should fail")
	}
}

func TestStandardLibraryTableFromList(t *testing.T) {
	tests := []struct{ source, want string }{
		{`Table.ToRecords(Table.FromList({1, 2, 3}))`, `{[Column1 = 1], [Column1 = 2], [Column1 = 3]}`},
		{`Table.ToRecords(Table.FromList({1, null, 3}, null, {"value"}))`, `{[value = 1], [value = null], [value = 3]}`},
		{`Table.ColumnNames(Table.FromList({1}, null, {"item"}))`, `{"item"}`},
		{`Table.ToRecords(Table.FromList({1}, null, 2))`, `{[Column1 = 1, Column2 = null]}`},
		{`Table.RowCount(Table.FromList({}))`, `0`},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryTableFromListRejectsUnsupportedShapes(t *testing.T) {
	for _, source := range []string{
		`Table.FromList("not a list")`,
		`Table.FromList({1}, null, "")`,
		`Table.FromList({1}, null, 0)`,
		`Table.FromList({1}, null, "value")`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		environment := NewEnvironment(nil)
		if err := InstallStandardLibrary(environment); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, environment); err == nil {
			t.Errorf("%s: expected error", source)
		}
	}
}

func TestStandardLibrarySplitterAndTableFromList(t *testing.T) {
	tests := []struct{ source, want string }{
		{`Table.ToRecords(Table.FromList({1, 2, 3}, Splitter.SplitByNothing()))`, `{[Column1 = 1], [Column1 = 2], [Column1 = 3]}`},
		{`Table.ToRecords(Table.FromList({1, 2}, each {_, _ * 10}, {"value", "ten"}))`, `{[value = 1, ten = 10], [value = 2, ten = 20]}`},
		{`Table.ColumnNames(Table.FromList({1}, each {_, _ + 1}))`, `{"Column1", "Column2"}`},
		{`Table.ToRecords(Table.FromList({1, null}, null, {"item"}))`, `{[item = 1], [item = null]}`},
		{`Table.RowCount(Table.FromList({}))`, `0`},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryTableFromListRejectsInvalidSplitters(t *testing.T) {
	for _, source := range []string{
		`Table.FromList({1}, 42)`,
		`Table.FromList({1}, each 42)`,
		`Table.FromList({1}, each {_, _}, {"same", "same"})`,
		`Table.FromList({1}, each {_, _}, {"a"})`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		environment := NewEnvironment(nil)
		if err := InstallStandardLibrary(environment); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, environment); err == nil {
			t.Errorf("%s: expected error", source)
		}
	}
}

func TestStandardLibrarySplitterByDelimiter(t *testing.T) {
	tests := []struct{ source, want string }{
		{`Splitter.SplitByDelimiter(",")("a,b,c")`, `{"a", "b", "c"}`},
		{`Splitter.SplitByDelimiter("--")("a----b--")`, `{"a", "", "b", ""}`},
		{`Splitter.SplitByDelimiter(",")("a,""b,c"",d")`, `{"a", "b,c", "d"}`},
		{`Splitter.SplitByDelimiter(",")("a,""b""""c"",d")`, `{"a", "b\"c", "d"}`},
		{`Splitter.SplitTextByDelimiter("|", QuoteStyle.None)("a||b|")`, `{"a", "", "b", ""}`},
		{`Splitter.SplitByDelimiter(",")("")`, `{""}`},
	}
	for _, test := range tests {
		value := evalWithStandardLibrary(t, test.source)
		if got := value.String(); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibrarySplitterByDelimiterErrors(t *testing.T) {
	for _, source := range []string{
		`Splitter.SplitByDelimiter("")`,
		`Splitter.SplitByDelimiter(",", 9)`,
		`Splitter.SplitByDelimiter(",")("a,""unterminated")`,
		`Splitter.SplitByDelimiter(",")(42)`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected error", source)
		}
	}
}

func TestStandardLibrarySplitterIntegratesWithTableFromList(t *testing.T) {
	got := evalWithStandardLibrary(t, `Table.ToRecords(Table.FromList({"a,b", "c,d"}, Splitter.SplitByDelimiter(","), {"left", "right"}))`).String()
	want := `{[left = "a", right = "b"], [left = "c", right = "d"]}`
	if got != want {
		t.Fatalf("Table.FromList with delimiter splitter = %s, want %s", got, want)
	}
}

func TestStandardLibraryTableFromListDefaultsAndExtraValues(t *testing.T) {
	tests := []struct{ source, want string }{
		{`Table.ToRecords(Table.FromList({"a,apple", "b,ball"}, null, {"letter", "word"}))`, `{[letter = "a", word = "apple"], [letter = "b", word = "ball"]}`},
		{`Table.ToRecords(Table.FromList({"a,b", "c"}, null, {"x", "y"}, "missing"))`, `{[x = "a", y = "b"], [x = "c", y = "missing"]}`},
		{`Table.ToRecords(Table.FromList({"a,b,c"}, null, {"x", "y"}, null, ExtraValues.Ignore))`, `{[x = "a", y = "b"]}`},
		{`Table.ToRecords(Table.FromList({"a,b,c"}, null, {"x", "y"}, null, ExtraValues.List))`, `{[x = "a", y = {"b", "c"}]}`},
		{`Table.ToRecords(Table.FromList({"a,b"}, null, 2))`, `{[Column1 = "a", Column2 = "b"]}`},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryTableToListAndCombiner(t *testing.T) {
	tests := []struct{ source, want string }{
		{`Table.ToList(Table.FromList({"a,b", "c,d"}, null, {"x", "y"}))`, `{"a,b", "c,d"}`},
		{`Table.ToList(Table.FromList({"a,b", "c,d"}, null, {"x", "y"}), Combiner.CombineTextByDelimiter("|"))`, `{"a|b", "c|d"}`},
		{`Table.ToList(Table.FromList({"a,b", "c,d"}, null, {"x", "y"}), each Text.Combine(_, "-"))`, `{"a-b", "c-d"}`},
		{`Table.ToList(Table.FromList({}))`, `{}`},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryTableToListRejectsNonTextDefaultCombiner(t *testing.T) {
	source := `Table.ToList(Table.FromList({1, 2}))`
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
		t.Fatal("expected default text combiner to reject numbers")
	}
}

func TestStandardLibraryTextCleanAndSelect(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{`Text.Clean("#(0009,0041,001F,0001F642)")`, `"A🙂"`},
		{`Text.Clean("plain text")`, `"plain text"`},
		{`Text.Select("abracadabra", "abc")`, `"abacaaba"`},
		{`Text.Select("#(0061,00E9,0001F642,007A)", {"é", "#(0001F642)"})`, `"é🙂"`},
		{`Text.Select("anything", {})`, `""`},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryTextSelectRejectsInvalidCharacterLists(t *testing.T) {
	for _, source := range []string{
		`Text.Select("abc", 1)`,
		`Text.Select("abc", {"a", 1})`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		environment := NewEnvironment(nil)
		if err := InstallStandardLibrary(environment); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, environment); err == nil {
			t.Errorf("%s: expected error", source)
		}
	}
}

func TestStandardLibraryTextRangeEditing(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{`Text.RemoveRange("abcdef", 2, 2)`, `"abef"`},
		{`Text.RemoveRange("aé#(0001F642)z", 1, 2)`, `"az"`},
		{`Text.RemoveRange("abcdef", 3)`, `"abc"`},
		{`Text.RemoveRange("abcdef", 6, 10)`, `"abcdef"`},
		{`Text.ReplaceRange("abcdef", 2, 2, "XY")`, `"abXYef"`},
		{`Text.ReplaceRange("aé#(0001F642)z", 1, 2, "界")`, `"a界z"`},
		{`Text.ReplaceRange("abcdef", 6, 0, "!")`, `"abcdef!"`},
		{`Text.ReplaceRange("abcdef", 2, 20, "!")`, `"ab!"`},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryTextRangeEditingRejectsInvalidArguments(t *testing.T) {
	for _, source := range []string{
		`Text.RemoveRange("abc", -1)`,
		`Text.RemoveRange("abc", 4)`,
		`Text.RemoveRange("abc", 1, -1)`,
		`Text.ReplaceRange("abc", 4, 0, "x")`,
		`Text.ReplaceRange("abc", 1, 1.5, "x")`,
		`Text.ReplaceRange("abc", 1, 1, 2)`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		environment := NewEnvironment(nil)
		if err := InstallStandardLibrary(environment); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, environment); err == nil {
			t.Errorf("%s: expected error", source)
		}
	}
}

func TestStandardLibraryTextSplitAny(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{`Text.SplitAny("a,b;c", ",;")`, `{"a", "b", "c"}`},
		{`Text.SplitAny("a,,b;", ",;")`, `{"a", "", "b", ""}`},
		{`Text.SplitAny("é#(0001F642)界", "#(0001F642)")`, `{"é", "界"}`},
		{`Text.SplitAny("", ",;")`, `{""}`},
		{`Text.SplitAny("unchanged", "")`, `{"unchanged"}`},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryTextSplitAnyRejectsNonTextArguments(t *testing.T) {
	for _, source := range []string{
		`Text.SplitAny(1, ",")`,
		`Text.SplitAny("abc", 1)`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected error", source)
		}
	}
}

func TestStandardLibraryTextPositionSearch(t *testing.T) {
	tests := []struct{ source, want string }{
		{`Text.PositionOf("bananas", "na")`, `2`},
		{`Text.PositionOf("bananas", "na", 1)`, `4`},
		{`Text.PositionOf("bananas", "na", 2)`, `{2, 4}`},
		{`Text.PositionOf("bananas", "na", Occurrence.All)`, `{2, 4}`},
		{`Text.PositionOfAny("abcde", "xzdc", Occurrence.All)`, `{2, 3}`},
		{`Text.PositionOf("bananas", "missing")`, `-1`},
		{`Text.PositionOf("aé#(0001F642)aé", "é", 2)`, `{1, 4}`},
		{`Text.PositionOfAny("abcde", "xzdc", 2)`, `{2, 3}`},
		{`Text.PositionOfAny("aé#(0001F642)z", "#(0001F642)é")`, `1`},
		{`Text.PositionOfAny("abcdef", "xz", 1)`, `-1`},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryTextPositionSearchRejectsInvalidArguments(t *testing.T) {
	for _, source := range []string{
		`Text.PositionOf(1, "a")`,
		`Text.PositionOf("abc", 1)`,
		`Text.PositionOf("abc", "a", 3)`,
		`Text.PositionOfAny("abc", 1)`,
		`Text.PositionOfAny("abc", "a", -1)`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected error", source)
		}
	}
}

func TestStandardLibraryNumberToTextExactAndGeneralFormatting(t *testing.T) {
	tests := []struct{ source, want string }{
		{`Number.ToText(0)`, `"0"`},
		{`Number.ToText(123)`, `"123"`},
		{`Number.ToText(1/8)`, `"0.125"`},
		{`Number.ToText(-125/100)`, `"-1.25"`},
		{`Number.ToText(1/3)`, `"0.333333333333333"`},
		{`Number.ToText(1/8, "G")`, `"0.125"`},
		{`Number.ToText(1/8, "g", "en-US")`, `"0.125"`},
		{`Number.ToText(null)`, `null`},
		{`Number.ToText(1, "N2")`, `"1.00"`},
		{`Number.ToText(1, null, "fr-FR")`, `"1"`},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryNumberToTextRejectsUnsupportedFormatsAndCultures(t *testing.T) {
	for _, source := range []string{
		`Number.ToText("1")`,
		`Number.ToText(1, 42)`,
		`Number.ToText(1, "R")`,
		`Number.ToText(1, null, 42)`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected validation error", source)
		}
	}
}

func TestStandardLibraryTextFromScalarValues(t *testing.T) {
	tests := []struct{ source, want string }{
		{`Text.From("already text")`, `"already text"`},
		{`Text.From(true)`, `"true"`},
		{`Text.From(false)`, `"false"`},
		{`Text.From(125/100)`, `"1.25"`},
		{`Text.From(1/3)`, `"0.333333333333333"`},
		{`Text.From(12, "en-US")`, `"12"`},
		{`Text.From(12, "invariant")`, `"12"`},
		{`Text.From(null)`, `null`},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryTextFromRejectsUnsupportedConversions(t *testing.T) {
	for _, source := range []string{
		`Text.From({1, 2})`,
		`Text.From([x = 1])`,
		`Text.From(1, 42)`,
		`Text.From(1, "fr-FR")`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected conversion/argument error", source)
		}
	}
}

func TestStandardLibraryNumberFromTextWithCulture(t *testing.T) {
	tests := []struct{ source, want string }{
		{`Number.FromText("123")`, `123`},
		{`Number.FromText(" 1.25 ")`, `5/4`},
		{`Number.FromText("1.25", "en-US")`, `5/4`},
		{`Number.FromText("1e3", "invariant")`, `1000`},
	}
	for _, test := range tests {
		got := evalWithStandardLibrary(t, test.source)
		number, ok := got.Number()
		if !ok {
			t.Errorf("%s did not return a number: %s", test.source, got.String())
			continue
		}
		want, err := NumberFromString(test.want)
		if err != nil {
			t.Fatal(err)
		}
		expected, _ := want.Number()
		if number.Cmp(expected) != 0 {
			t.Errorf("%s = %s, want %s", test.source, number.RatString(), expected.RatString())
		}
	}
}

func TestStandardLibraryNumberFromTextRejectsInvalidCultureAndInput(t *testing.T) {
	for _, source := range []string{
		`Number.FromText(1)`,
		`Number.FromText("1,25", "en-US")`,
		`Number.FromText("1", 42)`,
		`Number.FromText("not a number")`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected parsing/argument error", source)
		}
	}
}

func TestStandardLibraryNumberFromScalarValues(t *testing.T) {
	tests := []struct{ source, want string }{
		{`Number.From(0)`, `0`},
		{`Number.From(12/5)`, `12/5`},
		{`Number.From(true)`, `1`},
		{`Number.From(false)`, `0`},
		{`Number.From("1.25")`, `5/4`},
		{`Number.From("1e3", "en-US")`, `1000`},
		{`Number.From(null)`, `null`},
	}
	for _, test := range tests {
		got := evalWithStandardLibrary(t, test.source)
		if got.String() != test.want {
			t.Errorf("%s = %s, want %s", test.source, got.String(), test.want)
		}
	}
}

func TestStandardLibraryNumberFromRejectsUnsupportedValuesAndCultures(t *testing.T) {
	for _, source := range []string{
		`Number.From({1, 2})`,
		`Number.From([x = 1])`,
		`Number.From("1,25", "en-US")`,
		`Number.From(1, 42)`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s: expected conversion/argument error", source)
		}
	}
}

// TestStandardLibraryTableTranspose covers the M transpose operation and its
// optional output schema forms.
func TestStandardLibraryTableTranspose(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{
			`Table.ToRecords(Table.Transpose(Table.FromRows({{"Full Name", "Fred"}, {"Age", 42}, {"Country", "UK"}})))`,
			`{[Column1 = "Full Name", Column2 = "Age", Column3 = "Country"], [Column1 = "Fred", Column2 = 42, Column3 = "UK"]}`,
		},
		{
			`Table.ColumnNames(Table.Transpose(Table.FromRows({{1, 2}, {3, 4}}, {"A", "B"}), 2))`,
			`{"Column1", "Column2"}`,
		},
		{
			`Table.ToRecords(Table.Transpose(Table.FromRows({{1, 2}, {3, 4}}, {"A", "B"}), {"First", "Second"}))`,
			`{[First = 1, Second = 3], [First = 2, Second = 4]}`,
		},
		{
			`Table.ToRecords(Table.Transpose(Table.FromRows({{1, 2}, {3, 4}}, {"A", "B"}), type table [Left = number, Right = number]))`,
			`{[Left = 1, Right = 3], [Left = 2, Right = 4]}`,
		},
		{
			`Table.ColumnNames(Table.Transpose(Table.FromRows({})))`,
			`{}`,
		},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryTableTransposeRejectsInvalidSchemas(t *testing.T) {
	for _, source := range []string{
		`Table.Transpose(Table.FromRows({{1, 2}, {3, 4}}), 1)`,
		`Table.Transpose(Table.FromRows({{1, 2}, {3, 4}}), {"OnlyOne"})`,
		`Table.Transpose(Table.FromRows({{1, 2}, {3, 4}}), {"Same", "Same"})`,
		`Table.Transpose(Table.FromRows({{1, 2}, {3, 4}}), 1.5)`,
		`Table.Transpose(Table.FromRows({{1, 2}, {3, 4}}), "invalid")`,
		`Table.Transpose(Table.FromRows({{1, 2}, {3, 4}}), type table [OnlyOne = number])`,
		`Table.Transpose(Table.FromRows({{1, 2}, {3, 4}}), type table [Left = text, Right = text])`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		environment := NewEnvironment(nil)
		if err := InstallStandardLibrary(environment); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, environment); err == nil {
			t.Errorf("%s: expected transpose validation error", source)
		}
	}
}

func TestStandardLibraryTableColumnCountAndIsEmpty(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{`Table.ColumnCount(Table.FromRows({{1, 2, 3}}, {"A", "B", "C"}))`, `3`},
		{`Table.IsEmpty(Table.FromRows({}))`, `true`},
		{`Table.IsEmpty(Table.FromRows({{1}}, {"A"}))`, `false`},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

type tableIsEmptyProbeIterator struct {
	row        Value
	hasRow     bool
	nextCalls  int
	closeCalls int
}

func (it *tableIsEmptyProbeIterator) Next(_ *EvaluationContext) (Value, bool, error) {
	it.nextCalls++
	if !it.hasRow {
		return Value{}, false, nil
	}
	it.hasRow = false
	return it.row, true, nil
}

func (it *tableIsEmptyProbeIterator) Close() error {
	it.closeCalls++
	return nil
}

func (it *tableIsEmptyProbeIterator) tableIteratorCleanupPending() bool { return false }

func TestTableIsEmptyShortCircuitsAndClosesIterator(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "Value", Value: NumberFromInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	var probe *tableIsEmptyProbeIterator
	table, err := NewLazyTable([]TableColumn{{Name: "Value"}}, func() (TableRowIterator, error) {
		probe = &tableIsEmptyProbeIterator{row: row, hasRow: true}
		return probe, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	empty, err := table.IsEmpty(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if empty {
		t.Fatal("non-empty lazy table reported empty")
	}
	if probe == nil || probe.nextCalls != 1 || probe.closeCalls != 1 {
		t.Fatalf("iterator calls = next:%d close:%d, want next:1 close:1", probe.nextCalls, probe.closeCalls)
	}
}

func TestStandardLibraryRegistersTransformManyExactlyOnce(t *testing.T) {
	modules, err := NewStandardLibrary()
	if err != nil {
		t.Fatalf("build standard library: %v", err)
	}
	listModule, ok := modules["List"]
	if !ok {
		t.Fatal("List module is missing")
	}
	fields, ok := listModule.Fields()
	if !ok {
		t.Fatal("List module is not a record")
	}
	count := 0
	for _, field := range fields {
		if field.Name == "TransformMany" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("List.TransformMany registrations = %d, want exactly 1", count)
	}
	if err := InstallStandardLibrary(NewEnvironment(nil)); err != nil {
		t.Fatalf("install standard library: %v", err)
	}
}

func TestStandardLibraryEnumModulesAreInstalledAndUsableFromM(t *testing.T) {
	modules, err := NewStandardLibrary()
	if err != nil {
		t.Fatalf("build standard library: %v", err)
	}
	for _, name := range StandardLibraryModuleNames() {
		module, ok := modules[name]
		if !ok {
			t.Errorf("standard library module %q is missing", name)
			continue
		}
		fields, ok := module.Fields()
		if !ok || len(fields) == 0 {
			t.Errorf("standard library module %q must be a non-empty record", name)
		}
	}
	tests := []struct{ source, want string }{
		{`JoinKind.Inner = 0 and JoinKind.LeftOuter = 1 and JoinKind.RightOuter = 2`, `true`},
		{`JoinKind.FullOuter = 3 and JoinKind.LeftAnti = 4 and JoinKind.RightAnti = 5`, `true`},
		{`GroupKind.Global = 0 and GroupKind.Local = 1`, `true`},
		{`RoundingMode.Up = 0 and RoundingMode.Down = 1 and RoundingMode.AwayFromZero = 2 and RoundingMode.TowardZero = 3 and RoundingMode.ToEven = 4`, `true`},
		{`RelativePosition.FromStart = 0 and RelativePosition.FromEnd = 1`, `true`},
		{`Occurrence.First = 0 and Occurrence.Last = 1 and Occurrence.All = 2`, `true`},
	}
	for _, tc := range tests {
		if got := evalToString(t, tc.source); got != tc.want {
			t.Errorf("%s = %s, want %s", tc.source, got, tc.want)
		}
	}
}

func TestStandardLibraryGroupKindControlsGroupingExecution(t *testing.T) {
	source := `let
		t = Table.FromRows({{1, "a"}, {1, "b"}, {2, "c"}, {1, "d"}}, {"key", "value"}),
		globalGroups = Table.Group(t, "key", {{"rows", each Table.RowCount(_), Int64.Type}}, GroupKind.Global),
		localGroups = Table.Group(t, "key", {{"rows", each Table.RowCount(_), Int64.Type}}, GroupKind.Local)
	in
		{Table.RowCount(globalGroups), Table.RowCount(localGroups)}`

	got := evalToString(t, source)
	if want := `{2, 3}`; got != want {
		t.Fatalf("GroupKind consumer result = %s, want %s", got, want)
	}
}

func TestStandardLibraryGroupKindRejectsUnknownEnumValue(t *testing.T) {
	source := `let
		t = Table.FromRows({{1, "a"}}, {"key", "value"})
	in
		Table.Group(t, "key", {}, 2)`
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse %q: %v", source, diagnostics)
	}
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil || !strings.Contains(err.Error(), "unsupported GroupKind value 2") {
		t.Fatalf("unknown GroupKind error = %v, want unsupported value diagnostic", err)
	}
}

func TestMetadataScopeAcrossTableRowAndColumnExtraction(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{
			name:   "ToRecords preserves metadata attached to a cell",
			source: `Value.Metadata(Table.ToRecords(Table.FromRows({{Value.ReplaceMetadata(1, [Origin = "cell"])}}, {"A"})){0}.A)`,
			want:   `[Origin = "cell"]`,
		},
		{
			name:   "ToRows preserves metadata attached to a cell",
			source: `Value.Metadata(Table.ToRows(Table.FromRows({{Value.ReplaceMetadata(1, [Origin = "cell"])}}, {"A"})){0}{0})`,
			want:   `[Origin = "cell"]`,
		},
		{
			name:   "Column preserves metadata attached to a cell",
			source: `Value.Metadata(Table.Column(Table.FromRows({{Value.ReplaceMetadata(1, [Origin = "cell"])}}, {"A"}), "A"){0})`,
			want:   `[Origin = "cell"]`,
		},
		{
			name:   "SelectColumns preserves metadata attached to retained cells",
			source: `Value.Metadata(Table.ToRecords(Table.SelectColumns(Table.FromRows({{Value.ReplaceMetadata(1, [Origin = "cell"])}}, {"A"}), {"A"})){0}.A)`,
			want:   `[Origin = "cell"]`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := evalWithStandardLibrary(t, test.source)
			if rendered := materializedDiagnostic(t, got); rendered != test.want {
				t.Fatalf("metadata = %s, want %s", rendered, test.want)
			}
		})
	}
}

func TestTableMetadataDoesNotFlowIntoExtractedCells(t *testing.T) {
	tests := []struct {
		name   string
		source string
	}{
		{
			name:   "ToRecords",
			source: `Value.Metadata(Table.ToRecords(Value.ReplaceMetadata(Table.FromRows({{1}}, {"A"}), [Origin = "table"])){0}.A)`,
		},
		{
			name:   "ToRows",
			source: `Value.Metadata(Table.ToRows(Value.ReplaceMetadata(Table.FromRows({{1}}, {"A"}), [Origin = "table"])){0}{0})`,
		},
		{
			name:   "Column",
			source: `Value.Metadata(Table.Column(Value.ReplaceMetadata(Table.FromRows({{1}}, {"A"}), [Origin = "table"]), "A"){0})`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := evalWithStandardLibrary(t, test.source)
			if got.String() != "[]" {
				t.Fatalf("metadata = %s, want []", got.String())
			}
		})
	}
}

func TestMetadataScopeAcrossTableBufferAndLazyMaterialization(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{
			name:   "Buffer preserves cell metadata",
			source: `Value.Metadata(Table.ToRecords(Table.Buffer(Table.FromRows({{Value.ReplaceMetadata(1, [Origin = "cell"])}}, {"A"}))){0}.A)`,
			want:   `[Origin = "cell"]`,
		},
		{
			name:   "lazy SelectRows materialization preserves cell metadata",
			source: `Value.Metadata(Table.ToRecords(Table.SelectRows(Table.FromRows({{Value.ReplaceMetadata(1, [Origin = "cell"])}, {2}}, {"A"}), each [A] = 1)){0}.A)`,
			want:   `[Origin = "cell"]`,
		},
		{
			name:   "Buffer does not copy table metadata to cells",
			source: `Value.Metadata(Table.ToRecords(Table.Buffer(Value.ReplaceMetadata(Table.FromRows({{1}}, {"A"}), [Origin = "table"]))){0}.A)`,
			want:   `[]`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := evalWithStandardLibrary(t, test.source)
			if rendered := materializedDiagnostic(t, got); rendered != test.want {
				t.Fatalf("metadata = %s, want %s", rendered, test.want)
			}
		})
	}
}

func TestMetadataScopeAcrossTableCellTransformations(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{
			name:   "TransformColumns preserves metadata returned by transformer",
			source: `Value.Metadata(Table.ToRecords(Table.TransformColumns(Table.FromRows({{1}}, {"A"}), {{"A", each Value.ReplaceMetadata(_, [Origin = "transformed"])}})){0}.A)`,
			want:   `[Origin = "transformed"]`,
		},
		{
			name:   "AddColumn preserves metadata returned by generator",
			source: `Value.Metadata(Table.ToRecords(Table.AddColumn(Table.FromRows({{1}}, {"A"}), "B", each Value.ReplaceMetadata([A], [Origin = "generated"]))){0}.B)`,
			want:   `[Origin = "generated"]`,
		},
		{
			name:   "AddColumn preserves metadata when generator explicitly returns the source cell",
			source: `Value.Metadata(Table.ToRecords(Table.AddColumn(Table.FromRows({{Value.ReplaceMetadata(1, [Origin = "source"])}}, {"A"}), "B", each [A])){0}.B)`,
			want:   `[Origin = "source"]`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := evalWithStandardLibrary(t, test.source)
			if rendered := materializedDiagnostic(t, got); rendered != test.want {
				t.Fatalf("metadata = %s, want %s", rendered, test.want)
			}
		})
	}
}

func TestMetadataScopeAcrossTableCombineAndGroup(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{
			name:   "Combine preserves metadata on cells from input tables",
			source: `Value.Metadata(Table.ToRecords(Table.Combine({Table.FromRows({{Value.ReplaceMetadata(1, [Origin = "left-cell"])}}, {"A"}), Table.FromRows({{2}}, {"A"})})){0}.A)`,
			want:   `[Origin = "left-cell"]`,
		},
		{
			name:   "Group aggregation preserves metadata of explicitly returned cell",
			source: `Value.Metadata(Table.ToRecords(Table.Group(Table.FromRows({{"k", Value.ReplaceMetadata(7, [Origin = "source-cell"])}}, {"K", "A"}), "K", {{"first", each List.First(Table.Column(_, "A")), type any}})){0}.first)`,
			want:   `[Origin = "source-cell"]`,
		},
		{
			name:   "Group key output retains key cell metadata",
			source: `Value.Metadata(Table.ToRecords(Table.Group(Table.FromRows({{Value.ReplaceMetadata("k", [Origin = "key-cell"]), 7}}, {"K", "A"}), "K", {{"count", each Table.RowCount(_), Int64.Type}})){0}.K)`,
			want:   `[Origin = "key-cell"]`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := evalWithStandardLibrary(t, test.source)
			if rendered := materializedDiagnostic(t, got); rendered != test.want {
				t.Fatalf("metadata = %s, want %s", rendered, test.want)
			}
		})
	}
}

func TestMetadataScopeAcrossFlatAndNestedTableJoins(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{
			name:   "flat Join preserves left-side cell metadata",
			source: `Value.Metadata(Table.ToRecords(Table.Join(Table.FromRows({{1, Value.ReplaceMetadata("left", [Origin = "left-cell"])}}, {"K", "A"}), "K", Table.FromRows({{1, "right"}}, {"K2", "B"}), "K2", JoinKind.Inner)){0}.A)`,
			want:   `[Origin = "left-cell"]`,
		},
		{
			name:   "flat Join preserves right-side cell metadata",
			source: `Value.Metadata(Table.ToRecords(Table.Join(Table.FromRows({{1, "left"}}, {"K", "A"}), "K", Table.FromRows({{1, Value.ReplaceMetadata("right", [Origin = "right-cell"])}}, {"K2", "B"}), "K2", JoinKind.Inner)){0}.B)`,
			want:   `[Origin = "right-cell"]`,
		},
		{
			name:   "NestedJoin preserves right-side cell metadata in nested table",
			source: `Value.Metadata(Table.ToRecords(Table.ToRecords(Table.NestedJoin(Table.FromRows({{1}}, {"K"}), "K", Table.FromRows({{1, Value.ReplaceMetadata("nested", [Origin = "nested-cell"])}}, {"K2", "B"}), "K2", "Matches")){0}.Matches){0}.B)`,
			want:   `[Origin = "nested-cell"]`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := evalWithStandardLibrary(t, test.source)
			if rendered := materializedDiagnostic(t, got); rendered != test.want {
				t.Fatalf("metadata = %s, want %s", rendered, test.want)
			}
		})
	}
}

func TestMetadataScopeAcrossJoinKindsAndUnmatchedRows(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{
			name:   "LeftOuter preserves matched left cell metadata",
			source: `Value.Metadata(Table.ToRecords(Table.Join(Table.FromRows({{1, Value.ReplaceMetadata("L", [Origin = "left"])}}, {"K", "A"}), "K", Table.FromRows({{1, "R"}}, {"K2", "B"}), "K2", JoinKind.LeftOuter)){0}.A)`,
			want:   `[Origin = "left"]`,
		},
		{
			name:   "RightOuter preserves matched right cell metadata",
			source: `Value.Metadata(Table.ToRecords(Table.Join(Table.FromRows({{1, "L"}}, {"K", "A"}), "K", Table.FromRows({{1, Value.ReplaceMetadata("R", [Origin = "right"])}}, {"K2", "B"}), "K2", JoinKind.RightOuter)){0}.B)`,
			want:   `[Origin = "right"]`,
		},
		{
			name:   "FullOuter preserves metadata on matched values",
			source: `Value.Metadata(Table.ToRecords(Table.Join(Table.FromRows({{1, Value.ReplaceMetadata("L", [Origin = "left"])}}, {"K", "A"}), "K", Table.FromRows({{1, Value.ReplaceMetadata("R", [Origin = "right"])}}, {"K2", "B"}), "K2", JoinKind.FullOuter)){0}.B)`,
			want:   `[Origin = "right"]`,
		},
		{
			name:   "LeftAnti retains unmatched left rows",
			source: `Table.RowCount(Table.Join(Table.FromRows({{2, Value.ReplaceMetadata("L", [Origin = "left"])}}, {"K", "A"}), "K", Table.FromRows({{1, "R"}}, {"K2", "B"}), "K2", JoinKind.LeftAnti))`,
			want:   `1`,
		},
		{
			name:   "RightAnti retains unmatched right rows",
			source: `Table.RowCount(Table.Join(Table.FromRows({{1, "L"}}, {"K", "A"}), "K", Table.FromRows({{2, Value.ReplaceMetadata("R", [Origin = "right"])}}, {"K2", "B"}), "K2", JoinKind.RightAnti))`,
			want:   `1`,
		},
		{
			name:   "Join output does not inherit left table container metadata",
			source: `Value.Metadata(Table.Join(Value.ReplaceMetadata(Table.FromRows({{1}}, {"K"}), [Origin = "left-table"]), "K", Table.FromRows({{1}}, {"K2"}), "K2", JoinKind.Inner))`,
			want:   `[]`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := evalWithStandardLibrary(t, test.source)
			if rendered := materializedDiagnostic(t, got); rendered != test.want {
				t.Fatalf("result = %s, want %s", rendered, test.want)
			}
		})
	}
}

func TestMetadataScopeAcrossUnmatchedAndDuplicateJoinRows(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{
			name:   "LeftOuter unmatched left payload retains source metadata",
			source: `Value.Metadata(Table.ToRecords(Table.Join(Table.FromRows({{2, Value.ReplaceMetadata("left-only", [Origin = "left-cell"])}}, {"K", "A"}), "K", Table.FromRows({{1, "right"}}, {"K2", "B"}), "K2", JoinKind.LeftOuter)){0}.A)`,
			want:   `[Origin = "left-cell"]`,
		},
		{
			name:   "LeftOuter synthesized right null has no metadata",
			source: `Value.Metadata(Table.ToRecords(Table.Join(Table.FromRows({{2, "left-only"}}, {"K", "A"}), "K", Table.FromRows({{1, Value.ReplaceMetadata("right", [Origin = "right-cell"])}}, {"K2", "B"}), "K2", JoinKind.LeftOuter)){0}.B)`,
			want:   `[]`,
		},
		{
			name:   "RightOuter unmatched right payload retains source metadata",
			source: `Value.Metadata(Table.ToRecords(Table.Join(Table.FromRows({{1, "left"}}, {"K", "A"}), "K", Table.FromRows({{2, Value.ReplaceMetadata("right-only", [Origin = "right-cell"])}}, {"K2", "B"}), "K2", JoinKind.RightOuter)){0}.B)`,
			want:   `[Origin = "right-cell"]`,
		},
		{
			name:   "RightOuter synthesized left null has no metadata",
			source: `Value.Metadata(Table.ToRecords(Table.Join(Table.FromRows({{1, Value.ReplaceMetadata("left", [Origin = "left-cell"])}}, {"K", "A"}), "K", Table.FromRows({{2, "right-only"}}, {"K2", "B"}), "K2", JoinKind.RightOuter)){0}.A)`,
			want:   `[]`,
		},
		{
			name:   "FullOuter right-only row retains right payload metadata",
			source: `Value.Metadata(Table.ToRecords(Table.Join(Table.FromRows({{1, "left-only"}}, {"K", "A"}), "K", Table.FromRows({{2, Value.ReplaceMetadata("right-only", [Origin = "right-cell"])}}, {"K2", "B"}), "K2", JoinKind.FullOuter)){1}.B)`,
			want:   `[Origin = "right-cell"]`,
		},
		{
			name:   "FullOuter synthesized left null has no metadata",
			source: `Value.Metadata(Table.ToRecords(Table.Join(Table.FromRows({{1, "left-only"}}, {"K", "A"}), "K", Table.FromRows({{2, "right-only"}}, {"K2", "B"}), "K2", JoinKind.FullOuter)){1}.A)`,
			want:   `[]`,
		},
		{
			name:   "duplicate matches retain metadata independently for each right payload",
			source: `Value.Metadata(Table.ToRecords(Table.Join(Table.FromRows({{1, "left"}}, {"K", "A"}), "K", Table.FromRows({{1, Value.ReplaceMetadata("first", [Origin = "first"])}, {1, Value.ReplaceMetadata("second", [Origin = "second"])}}, {"K2", "B"}), "K2", JoinKind.Inner)){1}.B)`,
			want:   `[Origin = "second"]`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := evalWithStandardLibrary(t, test.source)
			if rendered := materializedDiagnostic(t, got); rendered != test.want {
				t.Fatalf("metadata = %s, want %s", rendered, test.want)
			}
		})
	}
}

func TestListRemovalAndPredicateSkipConformance(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{`List.RemoveFirstN({1, 2, 3, 4, 5}, 2)`, "{3, 4, 5}"},
		{`List.RemoveFirstN({1, 2, 3, 4, 5}, each _ < 3)`, "{3, 4, 5}"},
		{`List.RemoveFirstN({1, 2, 3}, 0)`, "{1, 2, 3}"},
		{`List.RemoveLastN({1, 2, 3, 4, 5}, 2)`, "{1, 2, 3}"},
		{`List.RemoveLastN({1, 2, 3, 4, 5}, each _ > 3)`, "{1, 2, 3}"},
		{`List.RemoveLastN({1, 2, 3}, 0)`, "{1, 2, 3}"},
		{`List.Skip({1, 2, 3, 4, 5}, each _ < 3)`, "{3, 4, 5}"},
		{`List.Skip({1, 2, 3}, null)`, "{2, 3}"},
		{`List.Skip({1, 2, 3})`, "{2, 3}"},
	}
	for _, test := range tests {
		t.Run(test.source, func(t *testing.T) {
			value := evalWithStandardLibrary(t, test.source)
			if got := materializedListString(t, value); got != test.want {
				t.Fatalf("%s = %s, want %s", test.source, got, test.want)
			}
		})
	}
}

func TestListRemovalAndPredicateSkipRejectInvalidPredicateResults(t *testing.T) {
	tests := []string{
		`List.RemoveFirstN({1, 2, 3}, each "not logical")`,
		`List.RemoveLastN({1, 2, 3}, each "not logical")`,
		`List.Skip({1, 2, 3}, each "not logical")`,
	}
	for _, source := range tests {
		t.Run(source, func(t *testing.T) {
			program, diagnostics := parser.Parse(source)
			if len(diagnostics) != 0 {
				t.Fatalf("parse: %v", diagnostics)
			}
			env := NewEnvironment(nil)
			if err := InstallStandardLibrary(env); err != nil {
				t.Fatal(err)
			}
			if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
				t.Fatalf("%s unexpectedly succeeded", source)
			}
		})
	}
}

func TestStandardLibraryDateTimeZoneToLocalUsesDeterministicUTCDefault(t *testing.T) {
	value := evalWithStandardLibrary(t, `DateTimeZone.ToLocal(DateTimeZone.FromText("2024-06-01T12:00:00+08:00"))`)
	temporal, ok := value.Temporal()
	if !ok {
		t.Fatalf("DateTimeZone.ToLocal returned %d, want temporal", value.Kind())
	}
	if got, want := temporal.String(), "2024-06-01T04:00:00Z"; got != want {
		t.Fatalf("DateTimeZone.ToLocal = %s, want %s", got, want)
	}
}

func TestStandardLibraryDateTimeZoneFromUsesDeterministicDefaultContext(t *testing.T) {
	tests := []struct{ source, want string }{
		{`DateTimeZone.From(DateTime.FromText("2024-06-01 12:34:56"))`, `2024-06-01T12:34:56Z`},
		{`DateTimeZone.From(Date.FromText("2024-06-01"))`, `2024-06-01T00:00:00Z`},
		{`DateTimeZone.From(Time.FromText("08:09:10"))`, `1899-12-30T08:09:10Z`},
	}
	for _, test := range tests {
		value := evalWithStandardLibrary(t, test.source)
		temporal, ok := value.Temporal()
		if !ok {
			t.Fatalf("%s returned %d, want temporal", test.source, value.Kind())
		}
		if got := temporal.String(); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func evalWithStandardLibraryContext(t *testing.T, source string, context *EvaluationContext) Value {
	t.Helper()
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse %q: %v", source, diagnostics)
	}
	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatal(err)
	}
	value, err := NewEvaluator().EvaluateWithContext(program.Expression, environment, context)
	if err != nil {
		t.Fatalf("evaluate %q: %v", source, err)
	}
	return value
}

func TestTemporalIntrinsicsUseEvaluationConversionContext(t *testing.T) {
	plusFiveThirty := time.FixedZone("UTC+05:30", 5*60*60+30*60)
	context := NewEvaluationContextWithTemporalConversionContext(nil, NewTemporalConversionContext(plusFiveThirty))
	fromDateTime := evalWithStandardLibraryContext(t,
		`DateTimeZone.From(DateTime.FromText("2024-06-01 12:34:56"))`, context)
	zoned, ok := fromDateTime.Temporal()
	if !ok {
		t.Fatalf("DateTimeZone.From returned %d", fromDateTime.Kind())
	}
	if got, want := zoned.String(), "2024-06-01T12:34:56+05:30"; got != want {
		t.Fatalf("DateTimeZone.From with evaluation context = %s, want %s", got, want)
	}

	minusThree := time.FixedZone("UTC-03", -3*60*60)
	context = NewEvaluationContextWithTemporalConversionContext(nil, NewTemporalConversionContext(minusThree))
	toLocal := evalWithStandardLibraryContext(t,
		`DateTimeZone.ToLocal(DateTimeZone.FromText("2024-06-01T12:00:00Z"))`, context)
	local, ok := toLocal.Temporal()
	if !ok {
		t.Fatalf("DateTimeZone.ToLocal returned %d", toLocal.Kind())
	}
	if got, want := local.String(), "2024-06-01T09:00:00-03:00"; got != want {
		t.Fatalf("DateTimeZone.ToLocal with evaluation context = %s, want %s", got, want)
	}
}

func TestEvaluationContextDefaultsTemporalPolicyToUTC(t *testing.T) {
	context := NewEvaluationContext()
	if got := context.TemporalConversionContext().location().String(); got != "UTC" {
		t.Fatalf("default temporal location = %q, want UTC", got)
	}
}

func TestDateTimeZoneFromSupportsNumericSerialAndCultureText(t *testing.T) {
	location := time.FixedZone("UTC+05:30", 5*60*60+30*60)
	context := NewEvaluationContextWithTemporalConversionContext(nil, NewTemporalConversionContext(location))

	numeric := evalWithStandardLibraryContext(t, `DateTimeZone.From(1.5)`, context)
	numericTemporal, ok := numeric.Temporal()
	if !ok {
		t.Fatalf("DateTimeZone.From(number) returned %d", numeric.Kind())
	}
	if got, want := numericTemporal.String(), "1899-12-31T12:00:00+05:30"; got != want {
		t.Fatalf("DateTimeZone.From(1.5) = %s, want %s", got, want)
	}

	localized := evalWithStandardLibraryContext(t,
		`DateTimeZone.From("29.02.2024 12:34:56", "de-DE")`, context)
	localizedTemporal, ok := localized.Temporal()
	if !ok {
		t.Fatalf("DateTimeZone.From(text, culture) returned %d", localized.Kind())
	}
	if got, want := localizedTemporal.String(), "2024-02-29T12:34:56+05:30"; got != want {
		t.Fatalf("DateTimeZone.From localized text = %s, want %s", got, want)
	}

	explicit := evalWithStandardLibraryContext(t,
		`DateTimeZone.From("2024-02-29T12:34:56-04:00", "de-DE")`, context)
	explicitTemporal, ok := explicit.Temporal()
	if !ok {
		t.Fatalf("DateTimeZone.From(explicit offset) returned %d", explicit.Kind())
	}
	if got, want := explicitTemporal.String(), "2024-02-29T12:34:56-04:00"; got != want {
		t.Fatalf("DateTimeZone.From explicit offset = %s, want %s", got, want)
	}
}

func TestDateTimeFromDateTimeZoneUsesEvaluationLocalZone(t *testing.T) {
	location := time.FixedZone("UTC-03", -3*60*60)
	context := NewEvaluationContextWithTemporalConversionContext(nil, NewTemporalConversionContext(location))
	value := evalWithStandardLibraryContext(t,
		`DateTime.From(DateTimeZone.FromText("2024-06-01T12:00:00+08:00"))`, context)
	temporal, ok := value.Temporal()
	if !ok || temporal.Kind() != TemporalDateTime {
		t.Fatalf("DateTime.From(DateTimeZone) returned %d", value.Kind())
	}
	if got, want := temporal.String(), "2024-06-01T01:00:00"; got != want {
		t.Fatalf("DateTime.From(DateTimeZone) = %s, want %s", got, want)
	}
}

func TestDateTimeZoneFromRejectsInvalidNumericSerialAndCulture(t *testing.T) {
	for _, source := range []string{
		`DateTimeZone.From(3000000)`,
		`DateTimeZone.From("29.02.2024 12:34:56", "xx-YY")`,
		`DateTimeZone.From("29.02.2024 12:34:56", 1)`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		environment := NewEnvironment(nil)
		if err := InstallStandardLibrary(environment); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, environment); err == nil {
			t.Errorf("%s unexpectedly succeeded", source)
		}
	}
}

// P10-2145: calendar arithmetic on DateTimeZone is wall-calendar arithmetic.
// It preserves the stored fixed offset (unlike SwitchZone, which preserves
// the instant and changes the wall-clock representation).
func TestDateAddCalendarArithmeticPreservesDateTimeZoneOffset(t *testing.T) {
	tests := []struct {
		name, source, want string
	}{
		{
			name:   "AddDays across DST boundary keeps frozen offset",
			source: `Date.AddDays(DateTimeZone.FromText("2024-03-09T12:00:00-05:00"), 1)`,
			want:   `2024-03-10T12:00:00-05:00`,
		},
		{
			name:   "AddMonths clamps leap-year month end",
			source: `Date.AddMonths(DateTimeZone.FromText("2024-01-31T12:34:56.123456789+05:45"), 1)`,
			want:   `2024-02-29T12:34:56.123456789+05:45`,
		},
		{
			name:   "AddMonths clamps non-leap February",
			source: `Date.AddMonths(DateTimeZone.FromText("2023-01-31T12:34:56-03:30"), 1)`,
			want:   `2023-02-28T12:34:56-03:30`,
		},
		{
			name:   "AddYears clamps leap day",
			source: `Date.AddYears(DateTimeZone.FromText("2024-02-29T08:09:10+05:30"), 1)`,
			want:   `2025-02-28T08:09:10+05:30`,
		},
		{
			name:   "negative month addition clamps to previous month",
			source: `Date.AddMonths(DateTimeZone.FromText("2024-03-31T00:00:00Z"), -1)`,
			want:   `2024-02-29T00:00:00Z`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			value := evalWithStandardLibrary(t, test.source)
			temporal, ok := value.Temporal()
			if !ok || temporal.Kind() != TemporalDateTimeZone {
				t.Fatalf("%s returned %d, want DateTimeZone", test.source, value.Kind())
			}
			if got := temporal.String(); got != test.want {
				t.Fatalf("%s = %s, want %s", test.source, got, test.want)
			}
		})
	}
}

func TestDateAddCalendarArithmeticPreservesDateTimeWallClockAndPrecision(t *testing.T) {
	tests := []struct{ source, want string }{
		{
			source: `Date.AddMonths(DateTime.FromText("2024-01-31 23:59:58.123456789"), 1)`,
			want:   `2024-02-29T23:59:58.123456789`,
		},
		{
			source: `Date.AddYears(DateTime.FromText("2024-02-29 23:59:58.000000001"), 1)`,
			want:   `2025-02-28T23:59:58.000000001`,
		},
		{
			source: `Date.AddDays(Date.FromText("2024-02-28"), 1)`,
			want:   `2024-02-29`,
		},
	}
	for _, test := range tests {
		value := evalWithStandardLibrary(t, test.source)
		temporal, ok := value.Temporal()
		if !ok {
			t.Fatalf("%s returned %d, want temporal", test.source, value.Kind())
		}
		if got := temporal.String(); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestDateAddCalendarArithmeticRejectsOutOfRangeResults(t *testing.T) {
	for _, source := range []string{
		`Date.AddDays(Date.FromText("9999-12-31"), 1)`,
		`Date.AddDays(Date.FromText("0001-01-01"), -1)`,
		`Date.AddYears(Date.FromText("9999-02-28"), 1)`,
		`Date.AddYears(Date.FromText("0001-02-28"), -1)`,
	} {
		program, diagnostics := parser.Parse(source)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", source, diagnostics)
		}
		env := NewEnvironment(nil)
		if err := InstallStandardLibrary(env); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEvaluator().Evaluate(program.Expression, env); err == nil {
			t.Errorf("%s unexpectedly succeeded", source)
		}
	}
}

func TestDateTimeAddZoneAndRemoveZoneMSourceRoundTrip(t *testing.T) {
	tests := []struct{ source, want string }{
		{
			source: `DateTime.AddZone(DateTime.FromText("2024-06-01 12:34:56.123456789"), 5, 45)`,
			want:   `2024-06-01T12:34:56.123456789+05:45`,
		},
		{
			source: `DateTimeZone.RemoveZone(DateTime.AddZone(DateTime.FromText("2024-06-01 12:34:56.123456789"), -3, -30))`,
			want:   `2024-06-01T12:34:56.123456789`,
		},
	}
	for _, test := range tests {
		value := evalWithStandardLibrary(t, test.source)
		temporal, ok := value.Temporal()
		if !ok {
			t.Fatalf("%s returned %d, want temporal", test.source, value.Kind())
		}
		if got := temporal.String(); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestDateTimeZoneDurationArithmeticMSourcePreservesOffset(t *testing.T) {
	tests := []struct{ source, want string }{
		{
			source: `DateTimeZone.FromText("2024-01-01T00:00:00.000000001-03:30") + Duration.From(1)`,
			want:   `2024-01-02T00:00:00.000000001-03:30`,
		},
		{
			source: `DateTimeZone.FromText("2024-01-01T00:00:00.000000002+05:45") - Duration.From(1)`,
			want:   `2023-12-31T00:00:00.000000002+05:45`,
		},
	}
	for _, test := range tests {
		value := evalWithStandardLibrary(t, test.source)
		temporal, ok := value.Temporal()
		if !ok || temporal.Kind() != TemporalDateTimeZone {
			t.Fatalf("%s returned %d, want DateTimeZone", test.source, value.Kind())
		}
		if got := temporal.String(); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}
