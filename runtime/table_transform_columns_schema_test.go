package runtime

import (
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestTransformColumnsIgnoreStillRejectsDuplicateMissingOperations(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "id"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	identity := FunctionValue(&NativeFunction{
		Name: "Identity",
		Parameters: []NativeParameter{{Name: "value"}},
		Implementation: func(args []Value) (Value, error) { return args[0], nil },
	})
	_, err = source.TransformColumnsWithMissingFieldLazy([]TableColumnTransform{
		{Column: "missing", Function: identity},
		{Column: "missing", Function: identity},
	}, NullValue(), 1)
	if err == nil || !strings.Contains(err.Error(), "duplicate transform column") {
		t.Fatalf("duplicate missing operations error = %v", err)
	}
}

func TestTransformColumnsUseNullPreservesOptionalNullableSchema(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "id", TypeName: "number"}}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	identity := FunctionValue(&NativeFunction{
		Name: "Identity",
		Parameters: []NativeParameter{{Name: "value"}},
		Implementation: func(args []Value) (Value, error) { return args[0], nil },
	})
	nullableText := semantic.Type{
		Kind: semantic.TypeNullable,
		Item: &semantic.Type{Kind: semantic.TypePrimitive, Name: "text"},
	}
	result, err := source.TransformColumnsWithMissingFieldLazy([]TableColumnTransform{
		{Column: "missing", Function: identity, Type: &nullableText},
	}, NullValue(), 2)
	if err != nil {
		t.Fatal(err)
	}
	columns := result.Columns()
	if len(columns) != 2 || columns[1].Name != "missing" {
		t.Fatalf("output columns = %#v", columns)
	}
	if !columns[1].Optional || columns[1].Type == nil || columns[1].Type.String() != "text?" || columns[1].TypeName != "text?" {
		t.Fatalf("missing output schema = %#v; want optional text?", columns[1])
	}
	materialized, err := result.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	value, found, err := materialized.rows[0].FieldWithContext("missing", NewEvaluationContext())
	if err != nil || !found || value.Kind() != KindNull {
		t.Fatalf("missing output value = %v, found=%v, err=%v; want null", value, found, err)
	}
}

func TestNewTableCanonicalizesLegacyTypeNameFromStructuralType(t *testing.T) {
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	source, err := NewTable([]TableColumn{{
		Name: "label",
		TypeName: "number",
		Type: &textType,
	}}, []Value{
		mustRecord(t, RecordField{Name: "label", Value: TextValue("hello")}),
	})
	if err != nil {
		t.Fatal(err)
	}
	column := source.Columns()[0]
	if column.TypeName != "text" {
		t.Fatalf("TypeName = %q, want text", column.TypeName)
	}
	if column.Type == nil || column.Type.String() != "text" {
		t.Fatalf("Type = %#v, want text", column.Type)
	}
}
