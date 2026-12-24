package runtime

import (
	"errors"
	"testing"
)

func TestLazyColumnOperationsChargeProjectionAllocations(t *testing.T) {
	source, err := NewTable(
		[]TableColumn{{Name: "id"}, {Name: "value"}},
		[]Value{mustRecord(t,
			RecordField{Name: "id", Value: NumberFromInt64(1)},
			RecordField{Name: "value", Value: TextValue("x")},
		)},
	)
	if err != nil { t.Fatal(err) }

	tests := []struct {
		name string
		args func() []Value
		schemaBytes int64
	}{
		{name: "remove", args: func() []Value { return []Value{TableValue(source), ListValue(TextValue("value"))} }, schemaBytes: 48},
		{name: "rename", args: func() []Value { return []Value{TableValue(source), ListValue(ListValue(TextValue("id"), TextValue("key")))} }, schemaBytes: 96},
		{name: "select", args: func() []Value { return []Value{TableValue(source), ListValue(TextValue("id"), TextValue("value"))} }, schemaBytes: 96},
		{name: "duplicate", args: func() []Value { return []Value{TableValue(source), TextValue("id"), TextValue("copy")} }, schemaBytes: 144},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := NewEvaluationContextWithLimits(nil, 10, test.schemaBytes)
			var result Value
			var callErr error
			switch test.name {
			case "remove": result, callErr = tableRemoveColumns(test.args(), ctx)
			case "rename": result, callErr = tableRenameColumns(test.args(), ctx)
			case "select": result, callErr = tableSelectColumns(test.args(), ctx)
			case "duplicate": result, callErr = tableDuplicateColumn(test.args(), ctx)
			}
			if callErr != nil { t.Fatalf("construct lazy projection: %v", callErr) }
			table, ok := result.Table()
			if !ok { t.Fatalf("result kind = %v, want table", result.Kind()) }
			iterator, err := table.Iterate()
			if err != nil { t.Fatal(err) }
			defer iterator.Close()
			_, _, err = iterator.Next(ctx)
			if !errors.Is(err, ErrEvaluationByteLimit) {
				t.Fatalf("first row error = %v, want byte limit", err)
			}
		})
	}
}

func TestLazyProjectionReservationHelpersRejectOverflow(t *testing.T) {
	if err := reserveLazyProjectionSchema(NewEvaluationContext(), int(^uint(0)>>1), "test"); err == nil {
		t.Fatal("expected schema size overflow")
	}
	if err := reserveLazyProjectionRow(NewEvaluationContext(), int(^uint(0)>>1), "test"); err == nil {
		t.Fatal("expected row size overflow")
	}
}


func TestLazyRecordProjectionRefundsWorkingSetBeforeRetry(t *testing.T) {
	row := mustRecord(t,
		RecordField{Name: "id", Value: NumberFromInt64(1)},
		RecordField{Name: "value", Value: TextValue("one")},
	)
	source, err := NewTable([]TableColumn{{Name: "id"}, {Name: "value"}}, []Value{row})
	if err != nil {
		t.Fatal(err)
	}
	inner, err := source.Iterate()
	if err != nil {
		t.Fatal(err)
	}
	iterator := newLazyRecordProjectionIterator(inner, "test projection", 2, func(row Value, context *EvaluationContext) ([]RecordField, error) {
		return row.FieldsWithContext(context)
	})
	defer iterator.Close()

	// The transform's 64-byte base workspace fits, but the additional
	// 72-byte row allocation does not. Both reservations belong to the
	// iterator working set, so the failed attempt must refund the base charge.
	first := NewEvaluationContextWithLimits(nil, 10, 64+71)
	if _, ok, err := iterator.Next(first); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("first Next = (ok=%t, err=%v), want transient byte-limit failure", ok, err)
	}
	if got := first.BytesConsumed(); got != 0 {
		t.Fatalf("first context retained %d bytes after failed projection; want 0", got)
	}

	retry := NewEvaluationContextWithLimits(nil, 10, 4096)
	got, ok, err := iterator.Next(retry)
	if err != nil || !ok {
		t.Fatalf("retry Next = (ok=%t, err=%v), want pending projected row", ok, err)
	}
	if value, found, fieldErr := got.FieldWithContext("value", retry); fieldErr != nil || !found || value.String() != TextValue("one").String() {
		t.Fatalf("retried projected field = %v found=%t err=%v; want one", value, found, fieldErr)
	}
	if _, ok, err := iterator.Next(retry); err != nil || ok {
		t.Fatalf("post-retry Next = (ok=%t, err=%v), want clean exhaustion", ok, err)
	}
}
