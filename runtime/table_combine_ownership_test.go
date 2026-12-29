package runtime

import "testing"

func TestTableCombineRetainsImmutableInputPayloadsWithoutDeepClone(t *testing.T) {
	left, err := NewTable([]TableColumn{{Name: "id"}}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
	})
	if err != nil { t.Fatal(err) }
	right, err := NewTable([]TableColumn{{Name: "id"}}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	})
	if err != nil { t.Fatal(err) }

	leftValue := TableValue(left)
	rightValue := TableValue(right)
	result, err := tableCombine([]Value{ListValue(leftValue, rightValue)}, NewEvaluationContext())
	if err != nil { t.Fatal(err) }
	if result.Kind() != KindTable || result.table == nil { t.Fatal("Combine did not return a valid table") }
	if len(result.table.planSources) != 2 { t.Fatalf("plan sources = %d, want 2", len(result.table.planSources)) }
	if result.table.planSources[0] != leftValue.table || result.table.planSources[1] != rightValue.table {
		t.Fatal("Combine detached or deep-cloned immutable input table payloads")
	}
	if result.table.planSources[0] == left || result.table.planSources[1] == right {
		t.Fatal("test setup expected TableValue snapshots to be the actual Value payloads")
	}
}

func TestTableCombineRejectsMalformedTablePayload(t *testing.T) {
	_, err := tableCombine([]Value{ListValue(Value{kind: KindTable})}, NewEvaluationContext())
	if err == nil { t.Fatal("expected malformed table payload to be rejected") }
}
