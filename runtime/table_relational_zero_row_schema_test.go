package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestRelationalSchemaOperatorsPreserveMetadataWithZeroRows(t *testing.T) {
	numberType := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	textType := semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}
	source, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number", Type: &numberType},
		{Name: "label", TypeName: "text", Type: &textType, Optional: true},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		run  func() (*Table, error)
		want []TableColumn
	}{
		{
			name: "select",
			run: func() (*Table, error) {
				return source.SelectColumnsLazy([]string{"label", "id"})
			},
			want: []TableColumn{
				{Name: "label", TypeName: "text", Type: &textType, Optional: true},
				{Name: "id", TypeName: "number", Type: &numberType},
			},
		},
		{
			name: "rename",
			run: func() (*Table, error) {
				return source.RenameColumnsLazy([][2]string{{"id", "key"}})
			},
			want: []TableColumn{
				{Name: "key", TypeName: "number", Type: &numberType},
				{Name: "label", TypeName: "text", Type: &textType, Optional: true},
			},
		},
		{
			name: "remove",
			run: func() (*Table, error) {
				return source.RemoveColumnsLazy([]string{"label"})
			},
			want: []TableColumn{
				{Name: "id", TypeName: "number", Type: &numberType},
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result, err := test.run()
			if err != nil {
				t.Fatal(err)
			}
			assertTableSchemaEqual(t, result.Columns(), test.want)
			materialized, err := result.Materialize(NewEvaluationContext(), 0)
			if err != nil {
				t.Fatal(err)
			}
			if materialized.RowCount() != 0 {
				t.Fatalf("materialized row count = %d, want 0", materialized.RowCount())
			}
			assertTableSchemaEqual(t, materialized.Columns(), test.want)
		})
	}
}

func assertTableSchemaEqual(t *testing.T, got, want []TableColumn) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("schema length = %d, want %d: got=%#v want=%#v", len(got), len(want), got, want)
	}
	for i := range want {
		if got[i].Name != want[i].Name || got[i].TypeName != want[i].TypeName || got[i].Optional != want[i].Optional {
			t.Errorf("schema column %d metadata = %#v, want %#v", i, got[i], want[i])
		}
		if want[i].Type == nil {
			if got[i].Type != nil {
				t.Errorf("schema column %d type = %#v, want nil", i, got[i].Type)
			}
			continue
		}
		if got[i].Type == nil || got[i].Type.String() != want[i].Type.String() {
			t.Errorf("schema column %d semantic type = %#v, want %q", i, got[i].Type, want[i].Type.String())
		}
	}
}
