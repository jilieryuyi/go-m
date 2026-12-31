package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestTransformColumnsSchemaContractWithZeroRows(t *testing.T) {
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	nullableText := semantic.Type{Kind: semantic.TypeNullable, Item: &textType}

	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "legacy-number", Type: &numberType},
		{Name: "label", TypeName: "text", Type: &textType, Optional: true},
		{Name: "comment", TypeName: "text?", Type: &nullableText},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	identity := FunctionValue(&NativeFunction{
		Name:       "Identity",
		Parameters: []NativeParameter{{Name: "value"}},
		Implementation: func(args []Value) (Value, error) {
			return args[0], nil
		},
	})
	result, err := source.TransformColumnsLazy([]TableColumnTransform{
		{Column: "id", Function: identity, Type: &textType},
	}, Value{})
	if err != nil {
		t.Fatal(err)
	}

	got := result.Columns()
	if len(got) != 3 {
		t.Fatalf("schema has %d columns, want 3: %#v", len(got), got)
	}
	assertColumn := func(index int, name, typeName, semanticType string, optional bool) {
		t.Helper()
		column := got[index]
		if column.Name != name || column.TypeName != typeName || column.Optional != optional {
			t.Fatalf("column %d = %#v; want name=%q typeName=%q optional=%t", index, column, name, typeName, optional)
		}
		if column.Type == nil || column.Type.String() != semanticType {
			t.Fatalf("column %q semantic type = %#v; want %q", name, column.Type, semanticType)
		}
	}

	assertColumn(0, "id", "text", "text", false)
	assertColumn(1, "label", "text", "text", true)
	assertColumn(2, "comment", "text?", "text?", false)

	materialized, err := result.Materialize(NewEvaluationContext(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if materialized.RowCount() != 0 {
		t.Fatalf("zero-row source produced %d rows", materialized.RowCount())
	}
	for i, want := range got {
		actual := materialized.Columns()[i]
		if actual.Name != want.Name || actual.TypeName != want.TypeName || actual.Optional != want.Optional ||
			actual.Type == nil || want.Type == nil || actual.Type.String() != want.Type.String() {
			t.Fatalf("materialized schema column %d = %#v; want %#v", i, actual, want)
		}
	}
}
