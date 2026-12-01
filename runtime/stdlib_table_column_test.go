package runtime

import (
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

func TestStandardLibraryTableColumnIsLazyAndRepeatable(t *testing.T) {
	opened := 0
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "name", Value: TextValue("a")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "name", Value: NullValue()}),
	}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}, {Name: "name"}}, func() (TableRowIterator, error) {
		opened++
		return &sliceTableIterator{rows: rows}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	if err := env.Define("source", TableValue(source)); err != nil {
		t.Fatal(err)
	}
	program, diagnostics := parser.Parse(`Table.Column(source, "name")`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatal(err)
	}
	if opened != 0 {
		t.Fatalf("Table.Column opened source during construction: %d", opened)
	}
	first, err := value.ListItem(NewEvaluationContext(), 0)
	if err != nil || first.String() != `"a"` {
		t.Fatalf("first item = %v, error = %v", first, err)
	}
	if opened != 1 {
		t.Fatalf("source opened %d times after first access, want 1", opened)
	}
	second, err := value.ListItem(NewEvaluationContext(), 1)
	if err != nil || second.Kind() != KindNull {
		t.Fatalf("second item = %v, error = %v; want null", second, err)
	}
	if opened != 1 {
		t.Fatalf("source reopened during same list traversal: %d", opened)
	}
	// A separate list value is a separate traversal over the repeatable table.
	again, err := source.ColumnValues("name")
	if err != nil {
		t.Fatal(err)
	}
	firstAgain, err := again.ListItem(NewEvaluationContext(), 0)
	if err != nil || firstAgain.String() != `"a"` {
		t.Fatalf("repeat traversal first item = %v, error = %v", firstAgain, err)
	}
	if opened != 2 {
		t.Fatalf("source opened %d times across two traversals, want 2", opened)
	}
}

func TestTableColumnRejectsInvalidColumnAndPropagatesCloseError(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "present"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := table.ColumnValues("missing"); err == nil {
		t.Fatal("expected unknown-column error")
	}
	if _, err := table.ColumnValues(""); err == nil {
		t.Fatal("expected empty-column error")
	}

	closeFailure := errColumnClose
	lazy, err := NewLazyTable([]TableColumn{{Name: "value"}}, func() (TableRowIterator, error) {
		return &columnCloseErrorIterator{closeErr: closeFailure}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	column, err := lazy.ColumnValues("value")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := column.ListItem(NewEvaluationContext(), 0); err != nil {
		t.Fatalf("first row: %v", err)
	}
	if _, err := column.ListItem(NewEvaluationContext(), 1); err == nil || !errors.Is(err, closeFailure) {
		t.Fatalf("EOF close error = %v, want %v", err, closeFailure)
	}
}

var errColumnClose = errors.New("column source close failed")

type columnCloseErrorIterator struct {
	closeErr error
	closed bool
	emitted bool
}

func (it *columnCloseErrorIterator) Next(*EvaluationContext) (Value, bool, error) {
	if it.emitted {
		return Value{}, false, nil
	}
	it.emitted = true
	row, err := RecordValue(RecordField{Name: "value", Value: NumberFromInt64(1)})
	return row, true, err
}

func (it *columnCloseErrorIterator) Close() error {
	if it.closed {
		return nil
	}
	it.closed = true
	return it.closeErr
}
