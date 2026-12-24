	if err != nil || !ok {
		t.Fatalf("retry Next: ok=%t err=%v", ok, err)
	}
	first, found := got.Field("first")
	if !found || first.String() != "7" {
		t.Fatalf("first field=%v found=%t, want 7", first, found)
	}
	second, found := got.Field("second")
	if !found || second.String() != "9" {
		t.Fatalf("second field=%v found=%t, want 9", second, found)
	}
	if firstCalls != 1 || secondCalls != 2 {
		t.Fatalf("field evaluations first=%d second=%d, want 1 and 2", firstCalls, secondCalls)
	}
	if iterator.distinct.resourceReservation != oldReservation || oldReservation.Context() != retryContext {
		t.Fatal("pending projection reservation token was not transferred to retry context")
	}
	if firstContext.BytesConsumed() != 0 {
		t.Fatalf("first context after retry retains %d bytes, want 0", firstContext.BytesConsumed())
	}
	if source.index != 1 {
		t.Fatalf("source advanced=%d, want 1", source.index)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if iterator.distinct.resourceReservation != nil {
		t.Fatal("Close retained projection/distinct reservation")
	}
	if source.closeCalls != 1 {
		t.Fatalf("source Close calls=%d, want 1", source.closeCalls)
	}
}

func TestFilterProjectDistinctRecoversAcrossRepeatedCancellationAndTransfers(t *testing.T) {
	rows := []Value{
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(1)}),
		mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(2)}),
	}
	source := &lifecycleTestIterator{rows: rows}
	filterCalls, comparisons := 0, 0
	var cancelFilter, cancelDistinct context.CancelFunc
	filterPredicate := FunctionValue(&NativeFunction{
		Name:       "RepeatedCancellationKeep",
		Parameters: []NativeParameter{{Name: "row"}},
		Implementation: func([]Value) (Value, error) {
			filterCalls++
			if filterCalls == 2 && cancelFilter != nil {
				cancelFilter()