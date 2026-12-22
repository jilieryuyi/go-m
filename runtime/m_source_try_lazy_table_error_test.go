package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
)

// P8-185 verifies that a structured M error raised by a lazy table column
// generator crosses the standard-library materialization boundary and is
// captured by the surrounding M try expression.
func TestMSourceTryCatchesStructuredErrorFromLazyTableColumn(t *testing.T) {
	sourceRows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	}
	sourceIterator := &lifecycleTestIterator{rows: sourceRows}
	source, err := NewLazyTable([]TableColumn{{Name: "id"}}, func() (TableRowIterator, error) {
		return sourceIterator, nil
	})
	if err != nil {
		t.Fatalf("NewLazyTable: %v", err)
	}

	environment := NewEnvironment(nil)
	if err := InstallStandardLibrary(environment); err != nil {
		t.Fatalf("InstallStandardLibrary: %v", err)
	}
	if err := environment.Define("source", TableValue(source)); err != nil {
		t.Fatal(err)
	}
	// Table.ToRecords is deliberately lazy. List.First forces the first
	// row while still inside try, so the generated column's structured error
	// crosses the try boundary instead of being deferred to a later consumer.
	program, diagnostics := parser.Parse(`try List.First(Table.ToRecords(
		Table.AddColumn(
			source,
			"computed",
			each error Error.Record("DataFormat.Error", "bad computed value", [id = [id]])
		)
	))[computed]`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse M source: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, environment)
	if err != nil {
		t.Fatalf("evaluate try expression: %v", err)
	}
	hasError, found := value.Field("HasError")
	if !found {
		t.Fatal("try result has no HasError field")
	}
	if flag, ok := hasError.Logical(); !ok || !flag {
		t.Fatalf("HasError=%v, want true", hasError)
	}
	errorValue, found := value.Field("Error")
	if !found {
		t.Fatal("try result has no Error field")
	}
	message, err := errorRecordField(errorValue, "Message", NewEvaluationContext(), true)
	if err != nil || message.String() != `"bad computed value"` {
		t.Fatalf("caught Error.Message=%v err=%v, want bad computed value", message, err)
	}
	detail, err := errorRecordField(errorValue, "Detail", NewEvaluationContext(), false)
	if err != nil {
		t.Fatalf("caught Error.Detail: %v", err)
	}
	id, found, fieldErr := detail.FieldWithContext("id", NewEvaluationContext())
	if fieldErr != nil || !found || id.String() != "1" {
		t.Fatalf("caught Error.Detail[id]=%v found=%t err=%v, want 1", id, found, fieldErr)
	}
	if sourceIterator.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want exactly one", sourceIterator.closeCalls)
	}
}
