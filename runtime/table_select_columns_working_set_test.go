package runtime

import "testing"

func TestSelectColumnsReleasesEagerProjectionWorkingSet(t *testing.T) {
	source, err := NewTable([]TableColumn{{Name: "id"}, {Name: "value"}}, []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}, RecordField{Name: "value", Value: TextValue("a")}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}, RecordField{Name: "value", Value: TextValue("b")}),
	})
	if err != nil {
		t.Fatal(err)
	}

	context := NewEvaluationContext()
	projected, err := source.SelectColumnsWithContext(context, []string{"id"})
	if err != nil {
		t.Fatalf("SelectColumnsWithContext: %v", err)
	}
	if projected == nil || projected.RowCount() != 2 {
		t.Fatalf("projected table = %#v, want two rows", projected)
	}
	if got := context.BytesConsumed(); got <= 0 {
		t.Fatalf("output allocation charge = %d, want retained output charge", got)
	}

	// The temporary detached row/field vectors must have been refunded. A
	// second projection in the same context should not inherit their charge.
	before := context.BytesConsumed()
	again, err := source.SelectColumnsWithContext(context, []string{"value"})
	if err != nil {
		t.Fatalf("second SelectColumnsWithContext: %v", err)
	}
	if again == nil || again.RowCount() != 2 {
		t.Fatalf("second projected table = %#v, want two rows", again)
	}
	if got := context.BytesConsumed(); got <= before {
		t.Fatalf("context bytes after second projection = %d, want output charge above %d", got, before)
	}
}
