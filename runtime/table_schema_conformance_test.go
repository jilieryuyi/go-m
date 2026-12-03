package runtime

import (
	"errors"
	"strings"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestTableSchemaConformanceNormalizesOptionalAndNullableFields(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	nullableNumber := semantic.Type{Kind: semantic.TypeNullable, Item: &number}
	table, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number", Type: &number},
		{Name: "note", TypeName: "text", Type: typePointerForTableTest(semantic.Type{Kind: semantic.TypePrimitive, Name: "text"}), Optional: true},
		{Name: "score", TypeName: "number?", Type: &nullableNumber},
	}, []Value{
		mustRecord(t,
			RecordField{Name: "score", Value: NullValue()},
			RecordField{Name: "id", Value: NumberFromInt64(7)},
		),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := table.ColumnNames(); len(got) != 3 || got[0] != "id" || got[1] != "note" || got[2] != "score" {
		t.Fatalf("schema order = %v", got)
	}
	note, found, err := table.rows[0].FieldWithContext("note", NewEvaluationContext())
	if err != nil || !found || note.Kind() != KindNull {
		t.Fatalf("optional field = %v, found=%v, err=%v", note, found, err)
	}
	score, found, err := table.rows[0].FieldWithContext("score", NewEvaluationContext())
	if err != nil || !found || score.Kind() != KindNull {
		t.Fatalf("nullable field = %v, found=%v, err=%v", score, found, err)
	}
}

func TestTableSchemaConformanceRejectsUnknownMissingAndWrongTypedFields(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	tests := []struct {
		name string
		fields []RecordField
		want string
	}{
		{
			name: "missing required",
			fields: nil,
			want: "missing required column",
		},
		{
			name: "unknown field",
			fields: []RecordField{{Name: "id", Value: NumberFromInt64(1)}, {Name: "extra", Value: TextValue("x")}},
			want: "unknown column",
		},
		{
			name: "wrong primitive type",
			fields: []RecordField{{Name: "id", Value: TextValue("1")}},
			want: "does not conform",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewTable([]TableColumn{{Name: "id", TypeName: "number", Type: &number}}, []Value{mustRecord(t, tc.fields...)})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("NewTable error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestLazyTableSchemaValidationFailureClosesAndReplays(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	sourceErr := errors.New("schema source close failed")
	source := &schemaValidationTestIterator{
		rows: []Value{mustRecord(t, RecordField{Name: "id", Value: TextValue("not a number")})},
		closeErr: sourceErr,
	}
	table, err := NewLazyTable([]TableColumn{{Name: "id", TypeName: "number", Type: &number}}, func() (TableRowIterator, error) {
		return source, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if source.closeCalls != 0 {
		t.Fatal("lazy table opened its source during construction")
	}
	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	_, ok, firstErr := iterator.Next(NewEvaluationContext())
	if ok || firstErr == nil || !errors.Is(firstErr, ErrTypeMismatch) || !errors.Is(firstErr, sourceErr) {
		t.Fatalf("first Next: ok=%v err=%v", ok, firstErr)
	}
	_, ok, secondErr := iterator.Next(NewEvaluationContext())
	if ok || secondErr == nil || !errors.Is(secondErr, ErrTypeMismatch) || !errors.Is(secondErr, sourceErr) {
		t.Fatalf("replayed Next: ok=%v err=%v", ok, secondErr)
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls = %d, want 1", source.closeCalls)
	}
}

type schemaValidationTestIterator struct {
	rows []Value
	index int
	closeCalls int
	closeErr error
}

func (it *schemaValidationTestIterator) Next(*EvaluationContext) (Value, bool, error) {
	if it.index >= len(it.rows) {
		return Value{}, false, nil
	}
	row := it.rows[it.index]
	it.index++
	return row, true, nil
}

func (it *schemaValidationTestIterator) Close() error {
	it.closeCalls++
	it.rows = nil
	return it.closeErr
}

func typePointerForTableTest(value semantic.Type) *semantic.Type {
	return &value
}

func TestTableSchemaMetadataIsDetachedFromCallers(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	table, err := NewTable([]TableColumn{{Name: "id", TypeName: "number", Type: &number}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	number.Name = "text"
	columns := table.Columns()
	columns[0].Name = "changed"
	columns[0].Type.Name = "logical"
	if got := table.ColumnNames(); len(got) != 1 || got[0] != "id" {
		t.Fatalf("mutating returned schema changed table columns: %v", got)
	}
	original := table.Columns()[0]
	if original.Type == nil || original.Type.Name != "number" {
		t.Fatalf("mutating caller-owned type changed table schema: %#v", original.Type)
	}
}

func TestTableSchemaRejectsDuplicateAndEmptyColumnNames(t *testing.T) {
	for _, columns := range [][]TableColumn{
		{{Name: ""}},
		{{Name: "id"}, {Name: "id"}},
	} {
		if _, err := NewTable(columns, nil); err == nil {
			t.Fatalf("NewTable(%#v) unexpectedly accepted invalid schema", columns)
		}
	}
}
