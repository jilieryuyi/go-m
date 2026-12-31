package runtime

import (
	"testing"

	"github.com/jilieryuyi/go-m/parser"
	"github.com/jilieryuyi/go-m/semantic"
)

func TestTableSchemaAndHasColumnsAreSchemaOnly(t *testing.T) {
	opened := 0
	source, err := NewLazyTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "name", TypeName: "text"},
		{Name: "active", TypeName: "logical", Optional: true},
	}, func() (TableRowIterator, error) {
		opened++
		return &sliceTableIterator{rows: nil}, nil
	})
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

	has, ok := evaluate(`Table.HasColumns(source, {"id", "name"})`).Logical()
	if !ok || !has {
		t.Fatalf("HasColumns existing fields = %v", has)
	}
	has, ok = evaluate(`Table.HasColumns(source, {"id", "missing"})`).Logical()
	if !ok || has {
		t.Fatalf("HasColumns missing field = %v", has)
	}
	columns, err := evaluate(`Table.ColumnsOfType(source, {type number, type text})`).ListWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if len(columns) != 2 || columns[0].String() != `"id"` || columns[1].String() != `"name"` {
		t.Fatalf("ColumnsOfType = %v", columns)
	}
	if opened != 0 {
		t.Fatalf("schema operations opened source %d times", opened)
	}

	schemaValue := evaluate(`Table.Schema(source)`)
	schema, ok := schemaValue.Table()
	if !ok {
		t.Fatalf("Table.Schema kind = %v", schemaValue.Kind())
	}
	if got := schema.ColumnNames(); len(got) != 12 || got[0] != "Name" || got[1] != "Position" || got[11] != "NativeTypeName" {
		t.Fatalf("schema columns = %v", got)
	}
	records, err := schema.ToRecordsWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	schemaRows, err := records.ListWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if len(schemaRows) != 3 {
		t.Fatalf("schema row count = %d", len(schemaRows))
	}
	name, found, err := schemaRows[0].FieldWithContext("Name", NewEvaluationContext())
	if err != nil || !found || name.String() != `"id"` {
		t.Fatalf("first schema Name = %v, found=%v, err=%v", name, found, err)
	}
	kind, found, err := schemaRows[0].FieldWithContext("Kind", NewEvaluationContext())
	if err != nil || !found || kind.String() != `"Number"` {
		t.Fatalf("first schema Kind = %v, found=%v, err=%v", kind, found, err)
	}
	nullable, found, err := schemaRows[2].FieldWithContext("IsNullable", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("optional schema IsNullable: found=%v, err=%v", found, err)
	}
	if value, valid := nullable.Logical(); !valid || value {
		t.Fatalf("optional non-nullable schema IsNullable = %v, want false", nullable)
	}
	if opened != 0 {
		t.Fatalf("Table.Schema opened source %d times", opened)
	}
}

func TestTableColumnsOfTypeUsesDeclaredTypesOnly(t *testing.T) {
	table, err := NewTable([]TableColumn{
		{Name: "typed", TypeName: "number"},
		{Name: "unknown"},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	env := NewEnvironment(nil)
	if err := InstallStandardLibrary(env); err != nil {
		t.Fatal(err)
	}
	if err := env.Define("source", TableValue(table)); err != nil {
		t.Fatal(err)
	}
	program, diagnostics := parser.Parse(`Table.ColumnsOfType(source, {type number})`)
	if len(diagnostics) != 0 {
		t.Fatalf("parse: %v", diagnostics)
	}
	value, err := NewEvaluator().Evaluate(program.Expression, env)
	if err != nil {
		t.Fatal(err)
	}
	items, err := value.ListWithContext(NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].String() != `"typed"` {
		t.Fatalf("ColumnsOfType = %v", items)
	}
}


func TestTableSchemaIsNullableTracksTypeNullabilityOnly(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	nullableNumber := semantic.Type{Kind: semantic.TypeNullable, Item: &number}
	if _, nullable := schemaKind(number); nullable {
		t.Fatal("required non-nullable number reported nullable")
	}
	if _, nullable := schemaKind(nullableNumber); !nullable {
		t.Fatal("nullable number was not reported nullable")
	}
}


func TestTableColumnNamesReservesOutputBeforeAllocation(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "id"}, {Name: "name"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	value := TableValue(table)

	limited := NewEvaluationContextWithLimits(nil, 10, 47)
	if _, err := tableColumnNames([]Value{value}, limited); err == nil {
		t.Fatal("ColumnNames succeeded with a one-byte-short output budget")
	}
	if got := limited.BytesConsumed(); got != 0 {
		t.Fatalf("bytes consumed after rejected ColumnNames = %d, want 0", got)
	}

	admitted := NewEvaluationContextWithLimits(nil, 10, 48)
	result, err := tableColumnNames([]Value{value}, admitted)
	if err != nil {
		t.Fatalf("ColumnNames with exact output budget: %v", err)
	}
	names, ok := result.List()
	if !ok || len(names) != 2 || names[0].String() != `"id"` || names[1].String() != `"name"` {
		t.Fatalf("ColumnNames result = %v, want [id name]", result)
	}
	if got := admitted.BytesConsumed(); got != 48 {
		t.Fatalf("bytes consumed = %d, want 48", got)
	}
}

func TestTableColumnsOfTypeDeduplicatesRequestedTypesWithoutDuplicatingColumns(t *testing.T) {
	table, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "amount", TypeName: "number"},
		{Name: "name", TypeName: "text"},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	numberType := TypeValue(semantic.Type{Kind: semantic.TypePrimitive, Name: "number"})
	result, err := tableColumnsOfType(
		[]Value{TableValue(table), ListValue(numberType, numberType)},
		NewEvaluationContext(),
	)
	if err != nil {
		t.Fatalf("ColumnsOfType with repeated requested type: %v", err)
	}
	got, ok := result.List()
	if !ok || len(got) != 2 || got[0].String() != `"id"` || got[1].String() != `"amount"` {
		t.Fatalf("ColumnsOfType with repeated requested type = %v, want [id amount]", result)
	}
}

func TestTableColumnsOfTypeEmptyRequestReturnsEmptyList(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "id", TypeName: "number"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	result, err := tableColumnsOfType([]Value{TableValue(table), ListValue()}, NewEvaluationContext())
	if err != nil {
		t.Fatalf("ColumnsOfType with empty type list: %v", err)
	}
	got, ok := result.List()
	if !ok || len(got) != 0 {
		t.Fatalf("ColumnsOfType with empty type list = %v, want empty list", result)
	}
}

func TestTableColumnsOfTypeRejectsNonTypeRequest(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "id", TypeName: "number"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = tableColumnsOfType([]Value{TableValue(table), ListValue(TextValue("number"))}, NewEvaluationContext())
	if err == nil {
		t.Fatal("ColumnsOfType accepted a text value where a type value is required")
	}
}

func TestTableSchemaKindFlattensNestedNullableTypes(t *testing.T) {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	nullableNumber := semantic.Type{Kind: semantic.TypeNullable, Item: &number}
	nestedNullableNumber := semantic.Type{Kind: semantic.TypeNullable, Item: &nullableNumber}

	kind, nullable := schemaKind(nestedNullableNumber)
	if kind != "Number" || !nullable {
		t.Fatalf("nested nullable schema kind = (%q, %t), want (Number, true)", kind, nullable)
	}
}

func TestTableSchemaKindTreatsMalformedNullableTypeAsAny(t *testing.T) {
	malformed := semantic.Type{Kind: semantic.TypeNullable}
	kind, nullable := schemaKind(malformed)
	if kind != "Any" || !nullable {
		t.Fatalf("malformed nullable schema kind = (%q, %t), want (Any, true)", kind, nullable)
	}
}

func TestTableSchemaBudgetsIntermediateRowsBeforeAllocation(t *testing.T) {
	table, err := NewTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "amount", TypeName: "number"},
		{Name: "count", TypeName: "number"},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	// The declared input schema fits, but the eager row/record staging working
	// set does not. The operation must reject before allocating that staging
	// storage and release the input schema snapshot reservation.
	ctx := NewEvaluationContextWithLimits(nil, 100, 450)
	_, err = tableSchema([]Value{TableValue(table)}, ctx)
	if err == nil {
		t.Fatal("Table.Schema succeeded without budget for intermediate rows")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("Table.Schema retained %d bytes after staging rejection, want 0", got)
	}
}

func TestTableColumnNamesDoesNotOpenLazySource(t *testing.T) {
	opened := 0
	table, err := NewLazyTable([]TableColumn{
		{Name: "id", TypeName: "number"},
		{Name: "label", TypeName: "text"},
	}, func() (TableRowIterator, error) {
		opened++
		return &sliceTableIterator{rows: nil}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := tableColumnNames([]Value{TableValue(table)}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	got, ok := result.List()
	if !ok || len(got) != 2 || got[0].String() != `"id"` || got[1].String() != `"label"` {
		t.Fatalf("ColumnNames = %v, want [id label]", result)
	}
	if opened != 0 {
		t.Fatalf("ColumnNames opened lazy source %d times", opened)
	}
}

func TestSchemaMetadataHelpersRejectMissingTablePayload(t *testing.T) {
	malformed := Value{kind: KindTable}
	for name, operation := range map[string]func([]Value, *EvaluationContext) (Value, error){
		"ColumnNames": tableColumnNames,
		"HasColumns": func(args []Value, ctx *EvaluationContext) (Value, error) {
			return tableHasColumns([]Value{args[0], TextValue("id")}, ctx)
		},
		"ColumnsOfType": func(args []Value, ctx *EvaluationContext) (Value, error) {
			return tableColumnsOfType([]Value{args[0], ListValue()}, ctx)
		},
		"Schema": tableSchema,
	} {
		if _, err := operation([]Value{malformed}, NewEvaluationContext()); err == nil {
			t.Errorf("%s accepted a table Value with no payload", name)
		}
	}
}
