package runtime

import (
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
	"github.com/jilieryuyi/go-m/semantic"
)

func TestTableAddColumnOptionalTypeFromM(t *testing.T) {
	opened := 0
	source, err := NewLazyTable([]TableColumn{{Name:"value"}}, func() (TableRowIterator, error) {
		opened++
		return &sliceTableIterator{rows:[]Value{
			mustRecord(t, RecordField{Name:"value", Value:NumberFromInt64(2)}),
			mustRecord(t, RecordField{Name:"value", Value:NumberFromInt64(3)}),
		}}, nil
	})
	if err != nil { t.Fatal(err) }
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
	if err := env.Define("source", TableValue(source)); err != nil { t.Fatal(err) }
	program, diagnostics := parser.Parse(`Table.AddColumn(source, "label", each "item", type text)`)
	if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil { t.Fatal(err) }
	result, ok := value.Table()
	if !ok { t.Fatalf("result kind = %v", value.Kind()) }
	if opened != 0 { t.Fatalf("planning opened source %d times", opened) }
	columns := result.Columns()
	if len(columns) != 2 || columns[1].Name != "label" || columns[1].Type == nil || columns[1].Type.Name != "text" {
		t.Fatalf("typed schema = %#v", columns)
	}
	if result.Plan().Operation != "AddColumn" { t.Fatalf("plan operation = %q", result.Plan().Operation) }
	materialized, err := result.Materialize(NewEvaluationContext(), 0)
	if err != nil { t.Fatal(err) }
	if opened != 1 { t.Fatalf("source opened %d times, want 1", opened) }
	label, found, err := materialized.rows[1].FieldWithContext("label", NewEvaluationContext())
	if err != nil || !found || label.String() != `"item"` { t.Fatalf("label = %v, found=%v, err=%v", label, found, err) }
}

func TestTableAddColumnWithoutTypeAndInvalidType(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name:"value"}}, []Value{mustRecord(t, RecordField{Name:"value", Value:NumberFromInt64(1)})})
	if err != nil { t.Fatal(err) }
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil { t.Fatal(err) }
	if err := env.Define("source", TableValue(table)); err != nil { t.Fatal(err) }
	program, diagnostics := parser.Parse(`Table.AddColumn(source, "copy", each [value])`)
	if len(diagnostics) != 0 { t.Fatalf("parse: %v", diagnostics) }
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil { t.Fatal(err) }
	result, _ := value.Table()
	if result.Columns()[1].Type != nil { t.Fatalf("unexpected inferred declared type: %#v", result.Columns()[1].Type) }

	bad, diagnostics := parser.Parse(`Table.AddColumn(source, "bad", each 1, "number")`)
	if len(diagnostics) != 0 { t.Fatalf("parse invalid type case: %v", diagnostics) }
	if _, err := NewEvaluator().Evaluate(bad.Expression, env); err == nil || !strings.Contains(err.Error(), "columnType") {
		t.Fatalf("invalid columnType error = %v", err)
	}
}

func TestTableAddColumnRejectsDuplicateNameBeforeIteration(t *testing.T) {
	opened := 0
	table, err := NewLazyTable([]TableColumn{{Name:"value"}}, func() (TableRowIterator, error) {
		opened++
		return &sliceTableIterator{}, nil
	})
	if err != nil { t.Fatal(err) }
	_, err = table.AddColumnTypedLazy("value", nil, FunctionValue(stdlibFunction("test", []string{"row"}, nil, func([]Value, *EvaluationContext)(Value,error){ return NullValue(),nil })))
	if err == nil { t.Fatal("expected duplicate column error") }
	if opened != 0 { t.Fatalf("validation opened source %d times", opened) }
}


func TestTableAddColumnTypeNameMatchesStructuralType(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	table, err := NewTable([]TableColumn{{Name:"value"}}, []Value{mustRecord(t, RecordField{Name:"value", Value:NumberFromInt64(1)})})
	if err != nil { t.Fatal(err) }
	identity := FunctionValue(&NativeFunction{
		Name:"generated",
		Parameters:[]NativeParameter{{Name:"row"}},
		Contextual:func([]Value, *EvaluationContext)(Value,error){ return NumberFromInt64(2), nil },
	})
	result, err := table.AddColumnTypedLazy("generated", &number, identity)
	if err != nil { t.Fatal(err) }
	column := result.Columns()[1]
	if column.TypeName != "number" || column.Type == nil || column.Type.String() != "number" {
		t.Fatalf("typed AddColumn schema = %#v", column)
	}
}

func TestTableAddColumnTypedSchemaIsValidatedByDirectIteratorConsumption(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	source, err := NewTable([]TableColumn{{Name: "id"}}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	badGenerator := FunctionValue(&NativeFunction{
		Name: "BadTypedGenerator",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			return TextValue("not a number"), nil
		},
	})
	result, err := source.AddColumnTypedLazy("generated", &number, badGenerator)
	if err != nil {
		t.Fatal(err)
	}
	records, err := result.ToRecordsWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	// ToRecordsWithContext constructs a lazy List; consuming it is what drives
	// the table iterator and exercises the declared output-type boundary.
	if _, err := records.ListWithContext(NewEvaluationContext()); err == nil || !strings.Contains(err.Error(), "does not conform to number") {
		t.Fatalf("direct iterator consumption error = %v; want declared number type mismatch", err)
	}
}

func TestTableAddColumnNullableTypeAcceptsNullAndRejectsNonNullableType(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	nullableNumber := semantic.NullableType(number)
	source, err := NewTable([]TableColumn{{Name: "id"}}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	nullGenerator := FunctionValue(&NativeFunction{
		Name: "NullGenerator",
		Parameters: []NativeParameter{{Name: "row"}},
		Contextual: func([]Value, *EvaluationContext) (Value, error) {
			return NullValue(), nil
		},
	})
	nullable, err := source.AddColumnTypedLazy("generated", &nullableNumber, nullGenerator)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := nullable.ToRecordsWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatalf("nullable AddColumn should accept null: %v", err)
	}
	items, err := rows.ListWithContext(NewEvaluationContext())
	if err != nil || len(items) != 1 {
		t.Fatalf("nullable rows = %v, err=%v", items, err)
	}
	value, found, err := items[0].FieldWithContext("generated", NewEvaluationContext())
	if err != nil || !found || value.Kind() != KindNull {
		t.Fatalf("nullable generated value = %v, found=%v, err=%v", value, found, err)
	}

	nonNullable, err := source.AddColumnTypedLazy("generated", &number, nullGenerator)
	if err != nil {
		t.Fatal(err)
	}
	nonNullableRows, err := nonNullable.ToRecordsWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := nonNullableRows.ListWithContext(NewEvaluationContext()); err == nil {
		t.Fatal("non-nullable AddColumn type must reject generated null")
	}
}
