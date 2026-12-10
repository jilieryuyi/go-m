package runtime

import "testing"

func TestBlockingTableOperatorsReleaseTemporaryReservations(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "id"}, {Name: "value"}}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "value", Value: TextValue("a")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "value", Value: TextValue("b")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "value", Value: TextValue("c")}),
	})
	if err != nil {
		t.Fatalf("NewTable: %v", err)
	}

	t.Run("Group", func(t *testing.T) {
		context := NewEvaluationContext()
		grouped, err := source.GroupWithContext(context, []string{"id"}, nil, GroupKindGlobal)
		if err != nil || grouped == nil {
			t.Fatalf("GroupWithContext=(%v,%v), want table", grouped, err)
		}
		if got := context.BytesConsumed(); got <= 0 {
			t.Fatalf("Group output should retain its own allocation charge, got %d", got)
		}
	})

	t.Run("SortBy", func(t *testing.T) {
		context := NewEvaluationContext()
		sorted, err := source.SortBy(context, []SortCriterion{{Column: "id"}}, Value{})
		if err != nil || sorted == nil {
			t.Fatalf("SortBy=(%v,%v), want table", sorted, err)
		}
		if got := context.BytesConsumed(); got <= 0 {
			t.Fatalf("Sort output should retain its own allocation charge, got %d", got)
		}
	})

	t.Run("Distinct", func(t *testing.T) {
		context := NewEvaluationContext()
		distinct, err := source.Distinct(context)
		if err != nil || distinct == nil {
			t.Fatalf("Distinct=(%v,%v), want table", distinct, err)
		}
		if got := context.BytesConsumed(); got <= 0 {
			t.Fatalf("Distinct output should retain its own allocation charge, got %d", got)
		}
	})

	t.Run("AggregateTableColumn", func(t *testing.T) {
		nested, err := NewTable([]TableColumn{{Name: "id"}}, []Value{retryTestRow(1)})
		if err != nil {
			t.Fatalf("nested NewTable: %v", err)
		}
		outer, err := NewTable([]TableColumn{{Name: "nested"}}, []Value{mustRecord(t, RecordField{Name: "nested", Value: TableValue(nested)})})
		if err != nil {
			t.Fatalf("outer NewTable: %v", err)
		}
		context := NewEvaluationContext()
		fn := FunctionValue(&NativeFunction{
			Name: "count",
			Parameters: []NativeParameter{{Name: "table"}},
			Contextual: func(args []Value, ctx *EvaluationContext) (Value, error) {
				return NumberFromInt64(1), nil
			},
		})
		aggregated, err := outer.AggregateTableColumn(context, "nested", []TableAggregation{{Name: "count", Function: fn}})
		if err != nil || aggregated == nil {
			t.Fatalf("AggregateTableColumn=(%v,%v), want table", aggregated, err)
		}
		if got := context.BytesConsumed(); got <= 0 {
			t.Fatalf("aggregate output should retain its own allocation charge, got %d", got)
		}
	})
}
