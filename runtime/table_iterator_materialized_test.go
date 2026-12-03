package runtime

import "testing"

func TestMaterializedTableIteratorDoesNotRenormalizeRows(t *testing.T) {
	row := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)})
	table, err := NewTable([]TableColumn{{Name: "id"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}

	iterator, err := table.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	context := NewEvaluationContextWithLimits(nil, 1, 0)
	got, ok, err := iterator.Next(context)
	if err != nil {
		t.Fatalf("Next with zero byte budget: %v", err)
	}
	if !ok || got.Kind() != KindRecord {
		t.Fatalf("Next = (%v, %t), want materialized record", got, ok)
	}
	if consumed := context.BytesConsumed(); consumed != 0 {
		t.Fatalf("materialized iteration consumed %d bytes, want 0", consumed)
	}
	if rows := context.RowsConsumed(); rows != 1 {
		t.Fatalf("materialized iteration consumed %d rows, want 1", rows)
	}
}
