package runtime

import (
	"errors"
	"testing"
)

func TestTableRowKeyMatchesValueSliceEncoding(t *testing.T) {
	fields := []RecordField{
		{Name: "nil", Value: NullValue()},
		{Name: "enabled", Value: LogicalValue(true)},
		{Name: "count", Value: NumberFromInt64(42)},
		{Name: "label", Value: TextValue("apac:west")},
	}
	row, err := RecordValue(fields...)
	if err != nil { t.Fatal(err) }
	values := make([]Value, len(fields))
	keys := make([]string, len(fields))
	for i, field := range fields {
		values[i] = field.Value
		keys[i] = field.Name
	}
	want, wantOK, err := tableValuesKey(values)
	if err != nil || !wantOK { t.Fatalf("tableValuesKey = (%q, %t, %v)", want, wantOK, err) }
	got, gotOK, err := tableRowKey(row, keys, NewEvaluationContext())
	if err != nil || !gotOK { t.Fatalf("tableRowKey = (%q, %t, %v)", got, gotOK, err) }
	if got != want { t.Fatalf("row key %q != value-slice key %q", got, want) }
}

func TestTableRowKeyCompositeValueFallsBackWithoutPartialKey(t *testing.T) {
	row, err := RecordValue(
		RecordField{Name: "scalar", Value: NumberFromInt64(1)},
		RecordField{Name: "composite", Value: ListValue(NumberFromInt64(2))},
	)
	if err != nil { t.Fatal(err) }
	if key, ok, err := tableRowKey(row, []string{"scalar", "composite"}, NewEvaluationContext()); err != nil || ok || key != "" {
		t.Fatalf("tableRowKey composite = (%q, %t, %v), want empty non-hashable result", key, ok, err)
	}
}

func TestTableRowKeyReportsMissingColumn(t *testing.T) {
	row, err := RecordValue(RecordField{Name: "id", Value: NumberFromInt64(1)})
	if err != nil { t.Fatal(err) }
	if _, ok, err := tableRowKey(row, []string{"missing"}, NewEvaluationContext()); err == nil || ok {
		t.Fatalf("tableRowKey missing column = (ok=%t, err=%v), want error", ok, err)
	}
}



func TestStreamJoinFallbackProbeKeyCacheReleasesReservation(t *testing.T) {
	iterator := &streamJoinIterator{}
	reservation := newRetainedByteReservation(NewEvaluationContext())
	if err := reservation.Reserve(48); err != nil { t.Fatal(err) }
	iterator.fallbackLeftKeyValues = []Value{NumberFromInt64(1), ListValue(NumberFromInt64(2))}
	iterator.fallbackLeftKeyValuesReservation = reservation
	iterator.clearFallbackLeftKeyValues()
	if iterator.fallbackLeftKeyValues != nil { t.Fatal("fallback probe key values were retained after clear") }
	if iterator.fallbackLeftKeyValuesReservation != nil { t.Fatal("fallback key reservation token was retained after clear") }
	if got := reservation.Bytes(); got != 0 { t.Fatalf("reservation bytes=%d, want 0", got) }
}


func TestStreamJoinCompositeKeyCachePreservesShortCircuitEvaluation(t *testing.T) {
	leftLaterCalls := 0
	rightLaterCalls := 0
	left := Value{kind: KindRecord,
		lazyFields: []LazyRecordField{
			{Name: "first", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { return ListValue(NumberFromInt64(1)), nil })},
			{Name: "later", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { leftLaterCalls++; return NumberFromInt64(10), nil })},
		},
		lazyRecordIndex: map[string]int{"first": 0, "later": 1},
	}
	right := Value{kind: KindRecord,
		lazyFields: []LazyRecordField{
			{Name: "key1", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { return ListValue(NumberFromInt64(2)), nil })},
			{Name: "key2", Thunk: NewThunk(func(*EvaluationContext) (Value, error) { rightLaterCalls++; return NumberFromInt64(10), nil })},
		},
		lazyRecordIndex: map[string]int{"key1": 0, "key2": 1},
	}
	iterator := &streamJoinIterator{
		currentLeft: left, leftKeys: []string{"first", "later"},
		rightKeys: []string{"key1", "key2"}, leftKeyPending: true,
		fallbackRows: []int{0}, buckets: map[string][]int{},
	}
	ctx := NewEvaluationContext()
	if err := iterator.prepareLeftKey(ctx); err != nil { t.Fatal(err) }
	if leftLaterCalls != 0 { t.Fatalf("later left key forced during preparation: %d", leftLaterCalls) }
	if len(iterator.fallbackLeftKeyValues) != 2 || iterator.fallbackLeftKeyValueReady[0] || iterator.fallbackLeftKeyValueReady[1] {
		t.Fatal("preparation eagerly populated composite key cache")
	}
	equal, err := iterator.compareFallbackCandidate(right, ctx)
	if err != nil { t.Fatal(err) }
	if equal { t.Fatal("different first composite key unexpectedly matched") }
	if leftLaterCalls != 0 || rightLaterCalls != 0 {
		t.Fatalf("later keys evaluated after first-key mismatch: left=%d right=%d", leftLaterCalls, rightLaterCalls)
	}
	iterator.clearFallbackLeftKeyValues()
}


func TestStreamJoinCompositeKeyCacheReusesValuesAcrossCandidates(t *testing.T) {
	leftFirstCalls := 0
	left := lazyRecordValue([]LazyRecordField{
		{Name: "first", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			leftFirstCalls++
			return ListValue(NumberFromInt64(1)), nil
		})},
		{Name: "second", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return NumberFromInt64(10), nil
		})},
	})
	candidateOne, err := RecordValue(
		RecordField{Name: "key1", Value: ListValue(NumberFromInt64(1))},
		RecordField{Name: "key2", Value: NumberFromInt64(11)},
	)
	if err != nil { t.Fatal(err) }
	candidateTwo, err := RecordValue(
		RecordField{Name: "key1", Value: ListValue(NumberFromInt64(1))},
		RecordField{Name: "key2", Value: NumberFromInt64(10)},
	)
	if err != nil { t.Fatal(err) }

	ctx := NewEvaluationContextWithLimits(nil, 100, 4096)
	iterator := &streamJoinIterator{
		currentLeft: left,
		leftKeys: []string{"first", "second"},
		rightKeys: []string{"key1", "key2"},
		leftKeyPending: true,
		fallbackRows: []int{0, 1},
		buckets: map[string][]int{},
	}
	if err := iterator.prepareLeftKey(ctx); err != nil { t.Fatal(err) }
	wantCacheBytes, err := tableJoinProbeKeyCacheBytes(2)
	if err != nil { t.Fatal(err) }
	if got := ctx.BytesConsumed(); got != wantCacheBytes {
		t.Fatalf("cache reservation = %d bytes, want %d", got, wantCacheBytes)
	}

	equal, err := iterator.compareFallbackCandidate(candidateOne, ctx)
	if err != nil { t.Fatal(err) }
	if equal { t.Fatal("candidate with mismatching second key unexpectedly matched") }
	if !iterator.fallbackLeftKeyValueReady[0] || !iterator.fallbackLeftKeyValueReady[1] {
		t.Fatal("expected both reached key values to be cached after second-key mismatch")
	}

	iterator.candidateIndex = 1
	iterator.resetPendingEquality()
	equal, err = iterator.compareFallbackCandidate(candidateTwo, ctx)
	if err != nil { t.Fatal(err) }
	if !equal { t.Fatal("second candidate should match") }
	if leftFirstCalls != 1 {
		t.Fatalf("left first key evaluated %d times across candidates, want once", leftFirstCalls)
	}
	if !iterator.fallbackLeftKeyValueReady[0] || !iterator.fallbackLeftKeyValueReady[1] {
		t.Fatal("expected both key values to be cached after matching candidate")
	}

	iterator.clearFallbackLeftKeyValues()
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after cache release = %d, want 0", got)
	}
}


func TestTableJoinProbeKeyCacheBytesRejectsInvalidLengths(t *testing.T) {
	if _, err := tableJoinProbeKeyCacheBytes(-1); err == nil {
		t.Fatal("negative key count unexpectedly accepted")
	}
	if _, err := tableJoinProbeKeyCacheBytes(int(^uint(0) >> 1)); err == nil {
		t.Fatal("overflowing key count unexpectedly accepted")
	}
}


func TestStreamJoinCompositeKeyCacheReservationFailureCanRetry(t *testing.T) {
	laterCalls := 0
	left := lazyRecordValue([]LazyRecordField{
		{Name: "first", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			return ListValue(NumberFromInt64(1)), nil
		})},
		{Name: "second", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			laterCalls++
			return NumberFromInt64(2), nil
		})},
	})
	iterator := &streamJoinIterator{
		currentLeft: left,
		leftKeys: []string{"first", "second"},
		rightKeys: []string{"key1", "key2"},
		leftKeyPending: true,
		fallbackRows: []int{0},
		buckets: map[string][]int{},
	}
	required, err := tableJoinProbeKeyCacheBytes(len(iterator.leftKeys))
	if err != nil {
		t.Fatal(err)
	}
	if required <= 0 {
		t.Fatalf("required cache reservation = %d, want positive", required)
	}

	limited := NewEvaluationContextWithLimits(nil, 100, required-1)
	if err := iterator.prepareLeftKey(limited); !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("prepare with one-byte-short budget = %v, want byte-limit error", err)
	}
	if !iterator.leftKeyPending {
		t.Fatal("failed preparation consumed the pending probe key")
	}
	if iterator.fallbackLeftKeyValues != nil || iterator.fallbackLeftKeyValueReady != nil {
		t.Fatal("failed preparation published a partial composite-key cache")
	}
	if iterator.fallbackLeftKeyValuesReservation != nil {
		t.Fatal("failed preparation retained a reservation token")
	}
	if got := limited.BytesConsumed(); got != 0 {
		t.Fatalf("failed preparation retained %d bytes, want 0", got)
	}
	if laterCalls != 0 {
		t.Fatalf("budget-rejected preparation evaluated %d later lazy keys, want 0", laterCalls)
	}

	retry := NewEvaluationContextWithLimits(nil, 100, required)
	if err := iterator.prepareLeftKey(retry); err != nil {
		t.Fatalf("retry with exact budget: %v", err)
	}
	if iterator.leftKeyPending {
		t.Fatal("successful retry left probe key pending")
	}
	if len(iterator.fallbackLeftKeyValues) != len(iterator.leftKeys) ||
		len(iterator.fallbackLeftKeyValueReady) != len(iterator.leftKeys) {
		t.Fatal("successful retry did not publish complete cache slots")
	}
	if got := retry.BytesConsumed(); got != required {
		t.Fatalf("retry reservation = %d bytes, want %d", got, required)
	}
	if laterCalls != 0 {
		t.Fatalf("cache allocation forced %d later lazy keys, want 0", laterCalls)
	}

	iterator.clearFallbackLeftKeyValues()
	if got := retry.BytesConsumed(); got != 0 {
		t.Fatalf("bytes after retry cache release = %d, want 0", got)
	}
}
