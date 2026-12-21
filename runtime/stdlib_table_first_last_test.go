package runtime

import (
	"errors"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestStandardLibraryTableFirstAndLast(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{source: `Table.First(Table.FromRows({{1, "a"}, {2, "b"}}, {"id", "name"})).id`, want: "1"},
		{source: `Table.Last(Table.FromRows({{1, "a"}, {2, "b"}}, {"id", "name"})).name`, want: `"b"`},
		{source: `Table.First(Table.FromRows({}, {"id"}), 99)`, want: "99"},
		{source: `Table.Last(Table.FromRows({}, {"id"}), "empty")`, want: `"empty"`},
		{source: `Table.First(Table.FromRows({}, {"id"}), null)`, want: "null"},
		{source: `Table.Last(Table.FromRows({}, {"id"}), null)`, want: "null"},
	}
	for _, test := range tests {
		if got := evalToString(t, test.source); got != test.want {
			t.Errorf("%s = %s, want %s", test.source, got, test.want)
		}
	}
}

func TestStandardLibraryTableFirstAndLastRejectEmptyWithoutDefault(t *testing.T) {
	for _, source := range []string{
		`Table.First(Table.FromRows({}, {"id"}))`,
		`Table.Last(Table.FromRows({}, {"id"}))`,
	} {
		_, err := evaluateStandardLibrarySource(t, source)
		if err == nil || !strings.Contains(err.Error(), "table is empty and no default value was supplied") {
			t.Errorf("%s error = %v; want missing-default empty-table error", source, err)
		}
	}
}

func TestTableFirstStopsAfterFirstRow(t *testing.T) {
	first, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil { t.Fatal(err) }
	second, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(2)})
	if err != nil { t.Fatal(err) }
	rowsRead := 0
	table, err := NewLazyTable([]TableColumn{{Name: "id", TypeName: "number"}}, func() (TableRowIterator, error) {
		return &countingFirstIterator{rows: []Value{first, second}, reads: &rowsRead}, nil
	})
	if err != nil { t.Fatal(err) }
	result, err := tableFirst([]Value{TableValue(table), NullValue()}, []bool{true, false}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	id, found := result.Field("id")
	if !found || id.String() != "1" { t.Fatalf("first row id = %v, found=%t", id, found) }
	if rowsRead != 1 { t.Fatalf("rows read = %d; want exactly 1", rowsRead) }
}

func evaluateStandardLibrarySource(t *testing.T, source string) (Value, error) {
	t.Helper()
	program, diagnostics := parser.Parse(source)
	if len(diagnostics) != 0 { t.Fatalf("parse %q: %v", source, diagnostics) }
	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil { t.Fatal(err) }
	return NewEvaluator().Evaluate(program.Expression, environment)
}

type countingFirstIterator struct {
	rows []Value
	index int
	reads *int
	closeErr error
}

func (it *countingFirstIterator) Next(context *EvaluationContext) (Value, bool, error) {
	if err := context.HostContext().Err(); err != nil { return Value{}, false, err }
	if it.index >= len(it.rows) { return Value{}, false, nil }
	row := it.rows[it.index]
	it.index++
	*it.reads++
	return row, true, nil
}

func (it *countingFirstIterator) Close() error { return it.closeErr }

func (it *countingFirstIterator) tableIteratorCleanupPending() bool { return false }

func TestTableFirstPreservesIteratorCloseFailure(t *testing.T) {
	closeFailure := errors.New("close failed")
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil { t.Fatal(err) }
	table, err := NewLazyTable([]TableColumn{{Name: "id", TypeName: "number"}}, func() (TableRowIterator, error) {
		return &countingFirstIterator{rows: []Value{row}, closeErr: closeFailure}, nil
	})
	if err != nil { t.Fatal(err) }
	_, err = tableFirst([]Value{TableValue(table), NullValue()}, []bool{true, false}, NewEvaluationContext())
	if !errors.Is(err, closeFailure) { t.Fatalf("close error = %v; want %v", err, closeFailure) }
}
