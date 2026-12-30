package runtime

import (
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestStandardLibraryTableSortMultipleColumns(t *testing.T) {
	source := `Table.ToRecords(Table.Sort(
		Table.FromRecords({
			[id = 2, region = "South", label = "b"],
			[id = 1, region = "North", label = "z"],
			[id = 3, region = "North", label = "a"],
			[id = 4, region = "South", label = "a"]
		}),
		{{"region", Order.Ascending}, {"id", Order.Descending}}
	))`
	want := `{[id = 3, region = "North", label = "a"], [id = 1, region = "North", label = "z"], [id = 4, region = "South", label = "a"], [id = 2, region = "South", label = "b"]}`
	if got := evalToString(t, source); got != want {
		t.Fatalf("Table.Sort = %s, want %s", got, want)
	}
}

func TestStandardLibraryTableSortDescendingAndStableTies(t *testing.T) {
	source := `Table.ToRecords(Table.Sort(
		Table.FromRecords({
			[id = 1, rank = 2, label = "first"],
			[id = 2, rank = 1, label = "middle"],
			[id = 3, rank = 2, label = "second"]
		}),
		{{"rank", Order.Descending}}
	))`
	want := `{[id = 1, rank = 2, label = "first"], [id = 3, rank = 2, label = "second"], [id = 2, rank = 1, label = "middle"]}`
	if got := evalToString(t, source); got != want {
		t.Fatalf("Table.Sort stable descending = %s, want %s", got, want)
	}
}

func TestStandardLibraryTableSortRejectsInvalidCriteria(t *testing.T) {
	table, err := TableFromRecords([]Value{mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})})
	if err != nil { t.Fatal(err) }
	cases := []struct {
		name string
		criteria Value
	}{
		{name: "invalid order", criteria: ListValue(ListValue(TextValue("id"), NumberFromInt64(9)))},
		{name: "unknown column", criteria: ListValue(ListValue(TextValue("missing"), NumberFromInt64(0)))},
		{name: "duplicate column", criteria: ListValue(ListValue(TextValue("id"), NumberFromInt64(0)), ListValue(TextValue("id"), NumberFromInt64(1)))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tableSort([]Value{TableValue(table), tc.criteria}, NewEvaluationContext()); err == nil {
				t.Fatal("expected Table.Sort criteria error")
			}
		})
	}
}

func TestStandardLibraryTableSortTextValues(t *testing.T) {
	source := `Table.ToRecords(Table.Sort(
		Table.FromRecords({
			[id = 1, name = "pear"],
			[id = 2, name = "Apple"],
			[id = 3, name = "banana"],
			[id = 4, name = "apple"]
		}),
		{{"name", Order.Ascending}}
	))`
	want := `{[id = 2, name = "Apple"], [id = 4, name = "apple"], [id = 3, name = "banana"], [id = 1, name = "pear"]}`
	if got := evalToString(t, source); got != want {
		t.Fatalf("Table.Sort text = %s, want %s", got, want)
	}
}

func TestStandardLibraryTableSortRejectsIncomparableMixedValues(t *testing.T) {
	source := `Table.Sort(
		Table.FromRecords({
			[id = 1, key = 1],
			[id = 2, key = "one"]
		}),
		{{"key", Order.Ascending}}
	)`
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 {
		t.Fatalf("parse M source: %v", diagnostics)
	}
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatalf("install standard library: %v", err)
	}
	_, err := NewEvaluator().Evaluate(program.Expression, env)
	if err == nil {
		t.Fatal("expected incomparable mixed sort values to fail")
	}
}


func TestStandardLibraryTableSortEmptyCriteriaPreservesTable(t *testing.T) {
	source := `Table.ToRecords(Table.Sort(
		Table.FromRecords({
			[id = 2, label = "second"],
			[id = 1, label = "first"]
		}),
		{}
	))`
	want := `{[id = 2, label = "second"], [id = 1, label = "first"]}`
	if got := evalToString(t, source); got != want {
		t.Fatalf("Table.Sort with empty criteria = %s, want unchanged input %s", got, want)
	}
}


func TestStandardLibraryTableSortRejectsInvalidArgumentArity(t *testing.T) {
	table, err := TableFromRecords([]Value{mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})})
	if err != nil {
		t.Fatal(err)
	}
	validCriteria := ListValue(ListValue(TextValue("id"), NumberFromInt64(0)))
	cases := []struct {
		name string
		args []Value
	}{
		{name: "missing criteria", args: []Value{TableValue(table)}},
		{name: "too many arguments", args: []Value{TableValue(table), validCriteria, NullValue(), NullValue()}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tableSort(tc.args, NewEvaluationContext()); err == nil {
				t.Fatal("expected Table.Sort argument arity error")
			}
		})
	}
}

func TestStandardLibraryTableSortAcceptsOptionalDefaultComparer(t *testing.T) {
	table, err := TableFromRecords([]Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "key", Value: TextValue("b")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "key", Value: TextValue("A")}),
	})
	if err != nil { t.Fatal(err) }
	comparer := FunctionValue(&NativeFunction{
		Name: "test.caseInsensitiveComparer",
		Parameters: []NativeParameter{{Name: "left"}, {Name: "right"}},
		Implementation: func(args []Value) (Value, error) {
			left, _ := args[0].Text()
			right, _ := args[1].Text()
			return NumberFromInt64(int64(strings.Compare(strings.ToLower(left), strings.ToLower(right)))), nil
		},
	})
	criteria := ListValue(ListValue(TextValue("key"), NumberFromInt64(0)))
	result, err := tableSort([]Value{TableValue(table), criteria, comparer}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	sorted, _ := result.Table()
	rows := sorted.Rows()
	first, found := rows[0].Field("id")
	if !found {
		t.Fatal("sorted row is missing id field")
	}
	if got, _ := first.Number(); got.RatString() != "2" { t.Fatalf("first sorted id=%s, want 2", got.RatString()) }
}

func TestStandardLibraryTableSortNullBeforeScalarValues(t *testing.T) {
	source := `Table.ToRecords(Table.Sort(
		Table.FromRecords({
			[id = 1, key = 2],
			[id = 2, key = null],
			[id = 3, key = 1]
		}),
		{{"key", Order.Ascending}}
	))`
	want := `{[id = 2, key = null], [id = 3, key = 1], [id = 1, key = 2]}`
	if got := evalToString(t, source); got != want {
		t.Fatalf("Table.Sort null ordering = %s, want %s", got, want)
	}
}
