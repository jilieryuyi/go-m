package runtime

import (
	"errors"
	"testing"
)

func TestTableDistinctUsesCallerRowBudgetForOutput(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "key"}}, []Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
	})
	if err != nil { t.Fatal(err) }

	ctx := NewEvaluationContextWithLimits(nil, 1, 1<<20)
	_, err = table.Distinct(ctx)
	if !errors.Is(err, ErrEvaluationRowLimit) {
		t.Fatalf("Distinct error = %v, want caller row-budget limit", err)
	}
}

func TestTableDistinctPreservesFirstSeenOrder(t *testing.T) {
	table, err := NewTable([]TableColumn{{Name: "key"}}, []Value{
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(2)}),
	})
	if err != nil { t.Fatal(err) }
	result, err := table.Distinct(NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	rows := result.Rows()
	if len(rows) != 2 { t.Fatalf("Distinct rows = %d, want 2", len(rows)) }
	first, _, err := rows[0].FieldWithContext("key", NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	second, _, err := rows[1].FieldWithContext("key", NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if first.String() != "2" || second.String() != "1" {
		t.Fatalf("Distinct order = [%s, %s], want [2, 1]", first, second)
	}
}
