package runtime

import (
	"errors"
	"testing"

	"github.com/jilieryuyi/go-m/semantic"
)

func TestSemanticTypeGraphBudgetCountsNestedStructure(t *testing.T) {
	shallow := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	nested := semantic.Type{
		Kind: semantic.TypeRecord,
		Fields: []semantic.TypeField{
			{Name: "items", Type: semantic.Type{Kind: semantic.TypeList, Item: &semantic.Type{
				Kind: semantic.TypeNullable,
				Item: &shallow,
			}}},
			{Name: "mapper", Type: semantic.Type{
				Kind: semantic.TypeFunction,
				Parameters: []semantic.FunctionTypeParameter{{Name: "value", Type: shallow}},
				Return: &shallow,
			}},
		},
	}

	shallowBytes, err := semanticTypeGraphBudgetBytes(shallow, nil)
	if err != nil {
		t.Fatal(err)
	}
	nestedBytes, err := semanticTypeGraphBudgetBytes(nested, nil)
	if err != nil {
		t.Fatal(err)
	}
	if nestedBytes <= shallowBytes {
		t.Fatalf("nested type graph budget = %d, shallow = %d; want nested graph to cost more", nestedBytes, shallowBytes)
	}
}

func TestSemanticTypeGraphBudgetCountsSharedPointerOnce(t *testing.T) {
	shared := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	root := semantic.Type{Kind: semantic.TypeFunction, Item: &shared, Return: &shared}

	got, err := semanticTypeGraphBudgetBytes(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := 2 * tableSchemaTypeNodeBudgetBytes + int64(len("number"))
	if got != want {
		t.Fatalf("shared graph budget = %d, want %d", got, want)
	}
}

func TestSemanticTypeGraphBudgetTerminatesOnRecursivePointer(t *testing.T) {
	recursive := semantic.Type{Kind: semantic.TypeList}
	recursive.Item = &recursive

	got, err := semanticTypeGraphBudgetBytes(semantic.Type{Kind: semantic.TypeList, Item: &recursive}, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := 2 * tableSchemaTypeNodeBudgetBytes
	if got != want {
		t.Fatalf("recursive graph budget = %d, want %d", got, want)
	}
}

func TestTableTypeSchemaBudgetFailureRollsBackBeforeCloning(t *testing.T) {
	typ := semantic.Type{
		Kind: semantic.TypeTable,
		Row: &semantic.Type{
			Kind: semantic.TypeRecord,
			Fields: []semantic.TypeField{{
				Name: "payload",
				Type: semantic.Type{Kind: semantic.TypeList, Item: &semantic.Type{
					Kind: semantic.TypeRecord,
					Fields: []semantic.TypeField{{Name: "nested", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}}},
				}},
			}},
		},
	}
	ctx := NewEvaluationContextWithLimits(nil, 100, 1)
	_, err := tableColumnsFromTypeValueWithContext(TypeValue(typ), ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("typed schema extraction error = %v, want byte limit", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("failed typed schema extraction retained %d bytes, want rollback", got)
	}
}

func TestTableFromRecordsNestedSchemaBudgetFailureRollsBack(t *testing.T) {
	typ := semantic.Type{
		Kind: semantic.TypeTable,
		Row: &semantic.Type{
			Kind: semantic.TypeRecord,
			Fields: []semantic.TypeField{{
				Name: "payload",
				Type: semantic.Type{Kind: semantic.TypeList, Item: &semantic.Type{
					Kind: semantic.TypeRecord,
					Fields: []semantic.TypeField{{Name: "nested", Type: semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}}},
				}},
			}},
		},
	}
	record := mustRecord(t, RecordField{Name: "payload", Value: NullValue()})
	ctx := NewEvaluationContextWithLimits(nil, 100, 300)
	_, err := TableFromRecordsValueWithSchema(ListValue(record), []TableColumn{{
		Name: "payload",
		Type: func() *semantic.Type { copy := semantic.CloneType(*typ.Row.Fields[0].Type); return &copy }(),
	}}, true, missingFieldError, ctx)
	if !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("Table.FromRecords nested schema error = %v, want byte limit", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("failed Table.FromRecords retained %d bytes, want rollback", got)
	}
}

func nestedBudgetTestType() semantic.Type {
	number := semantic.Type{Kind: semantic.TypePrimitive, Name: "number"}
	return semantic.Type{
		Kind: semantic.TypeList,
		Item: &semantic.Type{
			Kind: semantic.TypeRecord,
			Fields: []semantic.TypeField{{Name: "nested", Type: number}},
		},
	}
}

func TestEagerTableConstructorsBudgetNestedSchemaSnapshots(t *testing.T) {
	typ := nestedBudgetTestType()
	columns := []TableColumn{{Name: "payload", Type: &typ}}

	for _, constructor := range []struct {
		name string
		run func(*EvaluationContext) error
	}{
		{
			name: "normalized",
			run: func(ctx *EvaluationContext) error {
				_, err := newTableFromNormalizedRowsWithContext(columns, nil, ctx)
				return err
			},
		},
		{
			name: "normalizing",
			run: func(ctx *EvaluationContext) error {
				_, err := newTableWithContext(columns, nil, ctx)
				return err
			},
		},
	} {
		t.Run(constructor.name, func(t *testing.T) {
			ctx := NewEvaluationContextWithLimits(nil, 100, 300)
			if err := constructor.run(ctx); !errors.Is(err, ErrEvaluationByteLimit) {
				t.Fatalf("constructor error = %v, want nested-schema byte limit", err)
			}
			if got := ctx.BytesConsumed(); got != 0 {
				t.Fatalf("failed constructor retained %d bytes, want rollback", got)
			}
		})
	}
}

func TestTableMaterializeBudgetsNestedSchemaSnapshot(t *testing.T) {
	typ := nestedBudgetTestType()
	table, err := NewLazyTable([]TableColumn{{Name: "payload", Type: &typ}}, func() (TableRowIterator, error) {
		return &sliceTableIterator{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := NewEvaluationContextWithLimits(nil, 100, 1)
	if _, err := table.Materialize(ctx, 0); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("Materialize error = %v, want nested-schema byte limit", err)
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("failed Materialize retained %d bytes, want rollback", got)
	}
}
