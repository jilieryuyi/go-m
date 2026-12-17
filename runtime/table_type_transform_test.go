package runtime

import (
	"errors"
	"math/big"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/parser"
	"github.com/jilieryuyi/go-m/semantic"
)

func TestConvertColumnValueHonorsTargetNullability(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	nullableNumber := semantic.Type{Kind: semantic.TypeNullable, Item: &number}

	if _, err := convertColumnValueWithCulture(NullValue(), number, '.', ','); err == nil || !strings.Contains(err.Error(), "non-nullable type number") {
		t.Fatalf("null to number error = %v, want non-nullable type error", err)
	}
	got, err := convertColumnValueWithCulture(NullValue(), nullableNumber, '.', ',')
	if err != nil || got.Kind() != KindNull {
		t.Fatalf("null to nullable number = %v, err=%v; want null", got, err)
	}

	malformedNullable := semantic.Type{Kind: semantic.TypeNullable}
	if _, err := convertColumnValueWithCulture(NumberFromInt64(1), malformedNullable, '.', ','); err == nil {
		t.Fatal("malformed nullable type should return an error, not panic")
	}
	if supportedColumnConversionType(malformedNullable) {
		t.Fatal("malformed nullable type must not be accepted as a conversion target")
	}
}

func TestTableTransformColumnTypesEnforcesNullabilityLazily(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "value", Value: NullValue()})
	if err != nil {
		t.Fatal(err)
	}
	source, err := NewTable([]TableColumn{{Name: "value"}}, []Value{row})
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
	evaluate := func(expression string) Value {
		t.Helper()
		program, diagnostics := parser.Parse(expression)
		if len(diagnostics) != 0 {
			t.Fatalf("parse %q: %v", expression, diagnostics)
		}
		value, evalErr := NewEvaluator().Evaluate(program.Expression, env)
		if evalErr != nil {
			t.Fatalf("evaluate %q: %v", expression, evalErr)
		}
		return value
	}

	nonNullable := evaluate(`Table.TransformColumnTypes(source, {{"value", type number}})`)
	table, ok := nonNullable.Table()
	if !ok {
		t.Fatalf("non-nullable transform returned %v", nonNullable.Kind())
	}
	records, err := table.ToRecordsWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := records.ListWithContext(NewEvaluationContext()); err == nil {
		t.Fatal("expected lazy row conversion to reject null for non-nullable number")
	}

	nullable := evaluate(`Table.TransformColumnTypes(source, {{"value", type nullable number}})`)
	table, ok = nullable.Table()
	if !ok {
		t.Fatalf("nullable transform returned %v", nullable.Kind())
	}
	records, err = table.ToRecordsWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatalf("nullable transform should preserve null: %v", err)
	}
	rows, err := records.ListWithContext(NewEvaluationContext())
	if err != nil || len(rows) != 1 {
		t.Fatalf("nullable transform rows = %v, err=%v", rows, err)
	}
	value, found, err := rows[0].FieldWithContext("value", NewEvaluationContext())
	if err != nil || !found || value.Kind() != KindNull {
		t.Fatalf("nullable transformed value = %v, found=%v, err=%v; want null", value, found, err)
	}
}

func TestTransformColumnTypesReservesOperationWorkspaceBeforeSnapshot(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "value"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	operations := ListValue(ListValue(TextValue("value"), TypeValue(numberType)))
	context := NewEvaluationContextWithLimits(nil, 10, 159)
	_, err = tableTransformColumnTypes([]Value{TableValue(table), operations}, context)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("TransformColumnTypes error = %v, want operation-workspace budget error", err)
	}
	if got := context.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed = %d, want 0 before operation snapshot admission", got)
	}
}

func TestTableTransformColumnTypesNumericSerialEndToEnd(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "serial", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "serial", Value: NumberValue(big.NewRat(3, 2))}),
		mustRecord(t, RecordField{Name: "serial", Value: NullValue()}),
	}
	source, err := NewTable([]TableColumn{{Name: "serial"}}, rows)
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
	program, diagnostics := parser.Parse(`Table.TransformColumnTypes(source, {{"serial", type nullable date}})`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	table, ok := value.Table()
	if !ok {
		t.Fatalf("result kind = %v, want table", value.Kind())
	}
	records, err := table.ToRecordsWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatalf("materialize transformed table: %v", err)
	}
	values, err := records.ListWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if len(values) != 3 {
		t.Fatalf("row count = %d, want 3", len(values))
	}
	want := []string{"1900-01-01", "1899-12-31", "null"}
	for i, row := range values {
		got, found, err := row.FieldWithContext("serial", NewEvaluationContext())
		if err != nil || !found {
			t.Fatalf("row %d field found=%t err=%v", i, found, err)
		}
		if got.Kind() == KindNull {
			if want[i] != "null" {
				t.Fatalf("row %d unexpectedly null", i)
			}
			continue
		}
		temporal, ok := got.Temporal()
		if !ok {
			t.Fatalf("row %d kind = %v, want temporal", i, got.Kind())
		}
		if temporal.String() != want[i] {
			t.Fatalf("row %d = %s, want %s", i, temporal, want[i])
		}
	}
	columnIndex := tableColumnIndex(table.Columns(), "serial")
	column, found := TableColumn{}, columnIndex >= 0
	if found {
		column = table.Columns()[columnIndex]
	}
	if !found || column.Type == nil || column.Type.Kind != semantic.TypeNullable || column.Type.Item == nil || column.Type.Item.Name != "date" {
		t.Fatalf("transformed schema type = %#v, want nullable date", column.Type)
	}
}
