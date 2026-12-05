package runtime

import (
	"strings"
	"testing"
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
		if got := evalWithStandardLibrary(t, test.source).String(); got != test.want {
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
	rowsRead := 0
	table, err := NewLazyTable([]TableColumn{{Name: "id", TypeName: "number"}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{rows: []Value{
			MustRecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)}),
			MustRecordValue(RecordField{Name: "id", Value: NumberFromInt64(2)}),
		}, onNext: func() { rowsRead++ }}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := tableFirst([]Value{TableValue(table), NullValue()}, []bool{true, false}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	id, found := result.Field("id")
	if !found || id.String() != "1" {
		t.Fatalf("first row id = %v, found=%t", id, found)
	}
	if rowsRead != 1 {
		t.Fatalf("rows read = %d; want exactly 1", rowsRead)
	}
}
