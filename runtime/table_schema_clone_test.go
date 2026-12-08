package runtime

import (
	"context"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func nestedTableColumnType() semantic.Type {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	nullable := semantic.Type{Kind: semantic.TypeNullable, Item: &number}
	list := semantic.Type{Kind: semantic.TypeList, Item: &nullable}
	functionReturn := semantic.Type{Kind: semantic.TypeList, Item: &list}
	function := semantic.Type{
		Kind: semantic.TypeFunction,
		Parameters: []semantic.FunctionTypeParameter{{
			Name: "input",
			Type: list,
		}},
		Return: &functionReturn,
	}
	record := semantic.Type{
		Kind: semantic.TypeRecord,
		Fields: []semantic.TypeField{
			{Name: "items", Type: list},
			{Name: "map", Type: function},
		},
		Open: true,
	}
	return semantic.Type{Kind: semantic.TypeTable, Row: &record}
}

func mutateNestedTableColumnType(typ *semantic.Type) {
	typ.Row.Fields[0].Type.Item.Item.Name = "text"
	typ.Row.Fields[1].Type.Parameters[0].Type.Item.Item.Name = "logical"
	typ.Row.Fields[1].Type.Return.Item.Item.Item.Name = "date"
	typ.Row.Fields[0].Name = "changed"
	typ.Row.Open = false
}

func assertNestedTableColumnTypeUnchanged(t *testing.T, typ *semantic.Type) {
	t.Helper()
	if typ == nil || typ.Kind != semantic.TypeTable || typ.Row == nil || len(typ.Row.Fields) != 2 {
		t.Fatalf("nested table type shape changed: %#v", typ)
	}
	if typ.Row.Fields[0].Name != "items" || typ.Row.Fields[1].Name != "map" || !typ.Row.Open {
		t.Fatalf("nested record metadata changed: %#v", typ.Row)
	}
	if got := typ.Row.Fields[0].Type.Item.Item.Name; got != "number" {
		t.Fatalf("nested nullable/list item type = %q, want number", got)
	}
	if got := typ.Row.Fields[1].Type.Parameters[0].Type.Item.Item.Name; got != "number" {
		t.Fatalf("nested function parameter type = %q, want number", got)
	}
	if got := typ.Row.Fields[1].Type.Return.Item.Item.Item.Name; got != "number" {
		t.Fatalf("nested function return type = %q, want number", got)
	}
}

func TestNewTableAndColumnsDeepCloneNestedSemanticTypes(t *testing.T) {
	original := nestedTableColumnType()
	table, err := NewTable([]TableColumn{{Name: "payload", Type: &original}}, nil)
	if err != nil {
		t.Fatal(err)
	}

	mutateNestedTableColumnType(&original)
	stored := table.Columns()
	assertNestedTableColumnTypeUnchanged(t, stored[0].Type)

	mutateNestedTableColumnType(stored[0].Type)
	again := table.Columns()
	assertNestedTableColumnTypeUnchanged(t, again[0].Type)

	snapshot := table.clone()
	snapshotColumns := snapshot.Columns()
	mutateNestedTableColumnType(snapshotColumns[0].Type)
	assertNestedTableColumnTypeUnchanged(t, table.Columns()[0].Type)
}

func TestTableFromRecordsSchemaDeepClonesNestedSemanticTypes(t *testing.T) {
	original := nestedTableColumnType()
	schema := []TableColumn{{Name: "payload", Type: &original}}
	records := ListValue(mustRecord(t, RecordField{Name: "payload", Value: NullValue()}))

	table, err := TableFromRecordsValueWithSchema(records, schema, true, missingFieldError, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	mutateNestedTableColumnType(&original)
	mutateNestedTableColumnType(schema[0].Type)
	assertNestedTableColumnTypeUnchanged(t, table.Columns()[0].Type)

	exposed := table.Columns()
	mutateNestedTableColumnType(exposed[0].Type)
	assertNestedTableColumnTypeUnchanged(t, table.Columns()[0].Type)
}

func TestTableTypeValueSchemaExtractionDeepClonesNestedSemanticTypes(t *testing.T) {
	original := nestedTableColumnType()
	value := TypeValue(original)
	columns, err := tableColumnsFromTypeValueWithContext(value, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}

	mutateNestedTableColumnType(&original)
	exposed, ok := value.TypeInfo()
	if !ok {
		t.Fatal("TypeValue lost its type information")
	}
	mutateNestedTableColumnType(&exposed)
	assertNestedTableColumnTypeUnchanged(t, columns[0].Type)

	mutateNestedTableColumnType(columns[0].Type)
	again, err := tableColumnsFromTypeValueWithContext(value, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	assertNestedTableColumnTypeUnchanged(t, again[0].Type)
}

func TestTableTypeValueSchemaExtractionHonorsCancellationAndRollsBack(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	cancel()
	ctx := NewEvaluationContextWithLimits(host, 100, 4096)

	_, err := tableColumnsFromTypeValueWithContext(TypeValue(nestedTableColumnType()), ctx)
	if err == nil {
		t.Fatal("schema extraction unexpectedly ignored host cancellation")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("cancelled schema extraction retained %d bytes, want rollback to zero", got)
	}
}
