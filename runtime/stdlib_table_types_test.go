package runtime

import (
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
	"github.com/jilieryuyi/go-m/semantic"
)

func TestTableTransformColumnTypesLazyAndTyped(t *testing.T) {
	opened := 0
	rows := []Value{
		mustRecord(t, RecordField{Name:"amount", Value:TextValue("12.50")}, RecordField{Name:"flag", Value:TextValue("true")}),
		mustRecord(t, RecordField{Name:"amount", Value:TextValue("7/2")}, RecordField{Name:"flag", Value:NumberFromInt64(0)}),
	}
	source, err := NewLazyTable([]TableColumn{{Name:"amount"}, {Name:"flag"}}, func() (TableRowIterator, error) {
		opened++
		return &sliceTableIterator{rows:rows}, nil
	})
	if err != nil { t.Fatal(err) }
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
	if err := env.Define("source", TableValue(source)); err != nil { t.Fatal(err) }
	program, diagnostics := parser.Parse(`Table.TransformColumnTypes(source, {{"amount", type number}, {"flag", type logical}})`)
	if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil { t.Fatal(err) }
	result, ok := value.Table()
	if !ok { t.Fatalf("result kind = %v", value.Kind()) }
	if opened != 0 { t.Fatalf("planning opened source %d times", opened) }
	columns := result.Columns()
	if columns[0].Type == nil || columns[0].Type.Name != "number" || columns[1].Type == nil || columns[1].Type.Name != "logical" {
		t.Fatalf("typed schema = %#v", columns)
	}
	materialized, err := result.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatal(err) }
	if opened != 1 { t.Fatalf("source opened %d times", opened) }
	amount, _, _ := materialized.rows[0].FieldWithContext("amount", NewEvaluationContext())
	if amount.String() != "25/2" { t.Fatalf("amount = %s", amount) }
	flag, _, _ := materialized.rows[1].FieldWithContext("flag", NewEvaluationContext())
	if got, valid := flag.Logical(); !valid || got { t.Fatalf("flag = %v", flag) }
}

func TestTableTransformColumnTypesReportsRowAndColumn(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name:"amount"}}, []Value{
		mustRecord(t, RecordField{Name:"amount", Value:TextValue("not-a-number")}),
	})
	if err != nil { t.Fatal(err) }
	typed, err := table.TransformColumnTypesLazy([]TableColumnTypeTransform{{Column:"amount", Type:semantic.Type{Kind:semantic.TypePrimitive, Name:"number"}}})
	if err != nil { t.Fatal(err) }
	_, err = typed.Materialize(NewEvaluationContext(), 0)
	if err == nil || !strings.Contains(err.Error(), "row 0") || !strings.Contains(err.Error(), "column \"amount\"") {
		t.Fatalf("error = %v, want row and column context", err)
	}
}

func TestTableTransformColumnTypesRejectsUnsupportedAndUnknown(t *testing.T) {
	table, _ := NewTable([]TableColumn{{Name:"value"}}, nil)
	if _, err := table.TransformColumnTypesLazy([]TableColumnTypeTransform{{Column:"missing", Type:semantic.Type{Kind:semantic.TypePrimitive, Name:"number"}}}); err == nil {
		t.Fatal("expected unknown column error")
	}
	if _, err := table.TransformColumnTypesLazy([]TableColumnTypeTransform{{Column:"value", Type:semantic.Type{Kind:semantic.TypePrimitive, Name:"date"}}}); err == nil {
		t.Fatal("expected unsupported type error")
	}
}
