package runtime

import "testing"

func TestJoinCompositeProbeSkipsCacheWhenBuildHasNoFallbackRows(t *testing.T) {
	row := mustRecord(t, RecordField{
		Name: "key",
		Value: ListValue(NumberFromInt64(7)),
	})
	iterator := &streamJoinIterator{
		leftKeys: []string{"key"},
		currentLeft: row,
		leftKeyPending: true,
		buckets: map[string][]int{},
		// All build keys were scalar/hashable, so this index is empty.
		fallbackRows: nil,
	}
	ctx := NewEvaluationContext()
	if err := iterator.prepareLeftKey(ctx); err != nil {
		t.Fatalf("prepareLeftKey: %v", err)
	}
	if iterator.leftKeyPending {
		t.Fatal("probe key should be committed after discovering there are no fallback candidates")
	}
	if iterator.candidates != nil || iterator.candidatesHashable {
		t.Fatalf("unexpected candidate state: candidates=%v hashable=%t", iterator.candidates, iterator.candidatesHashable)
	}
	if iterator.fallbackLeftKeyValues != nil || iterator.fallbackLeftKeyValueReady != nil || iterator.fallbackLeftKeyValuesReservation != nil {
		t.Fatal("empty fallback index must not allocate or retain a composite probe-key cache")
	}
	if got := ctx.BytesConsumed(); got != 0 {
		t.Fatalf("empty fallback probe charged %d bytes; want 0", got)
	}
}
