package runtime

import (
	"errors"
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
	if _, err := table.ToRecordsWithContext(NewEvaluationContext()); err == nil {
		t.Fatal("expected lazy row conversion to reject null for non-nullable number")
	}

	nullable := evaluate(`Table.TransformColumnTypes(source, {{"value", type nullable number}})`)
	table, ok = nullable.Table()
	if !ok {
		t.Fatalf("nullable transform returned %v", nullable.Kind())
	}
	records, err := table.ToRecordsWithContext(NewEvaluationContext())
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
	if err != nil { t.Fatal(err) }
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

func TestTransformColumnTypesReservesNestedPairBeforeMaterialization(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "value"}}, nil)
	if err != nil { t.Fatal(err) }
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	operations := ListValue(ListValue(TextValue("value"), TypeValue(numberType)))
	context := NewEvaluationContextWithLimits(nil, 10, 207)
	_, err = tableTransformColumnTypes([]Value{TableValue(table), operations}, context)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("TransformColumnTypes error = %v, want nested-pair budget error", err)
	}
	if got := context.BytesConsumed(); got != 160 {
		t.Fatalf("bytes consumed = %d, want outer operation reservation 160", got)
	}
}
