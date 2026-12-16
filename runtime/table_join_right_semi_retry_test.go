package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestRightSemiSkipsHashBucketAlreadyFullyMatchedWithoutStats(t *testing.T) {
	leftRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)})
	key, hashable, err := tableRowKey(leftRow, []string{"id"}, NewEvaluationContext())
	if err != nil || !hashable {
		t.Fatalf("tableRowKey = (%q, hashable=%t, err=%v), want hashable key", key, hashable, err)
	}
	iterator := &streamJoinIterator{
		leftKeys:       []string{"id"},
		kind:           JoinKindRightSemi,
		buckets:        map[string][]int{key: []int{0, 1}},
		rightMatched:   []bool{true, true},
		leftKeyPending: true,
		currentLeft:    leftRow,
	}
	if err := iterator.prepareLeftKey(NewEvaluationContext()); err != nil {
		t.Fatal(err)
	}
	if iterator.candidateIndex != len(iterator.candidates) {
		t.Fatalf("candidate cursor = %d, want %d after fully matched bucket is skipped", iterator.candidateIndex, len(iterator.candidates))
	}
	if iterator.leftKeyPending {
		t.Fatal("left key remained pending after preparation")
	}
}

func TestRightSemiDoesNotSkipPartiallyMatchedBucket(t *testing.T) {
	leftRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)})
	key, _, err := tableRowKey(leftRow, []string{"id"}, NewEvaluationContext())
	if err != nil {
		t.Fatal(err)
	}
	iterator := &streamJoinIterator{
		leftKeys:       []string{"id"},
		kind:           JoinKindRightSemi,
		buckets:        map[string][]int{key: []int{0, 1}},
		rightMatched:   []bool{true, false},
		leftKeyPending: true,
		currentLeft:    leftRow,
	}
	if err := iterator.prepareLeftKey(NewEvaluationContext()); err != nil {
		t.Fatal(err)
	}
	if iterator.candidateIndex != 0 {
		t.Fatalf("candidate cursor = %d, want 0 while bucket still contains unmatched build rows", iterator.candidateIndex)
	}
}

// P10-696: RightSemi must not publish a right-side match when probe-key
// evaluation cancels its consumer. A healthy retry must finish the same probe
// row and emit the matching build row exactly once from the right-side tail.
func TestStreamRightSemiRetriesCanceledProbeKeyBeforePublishingMatch(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	keyCalls := 0
	leftRow := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			keyCalls++
			if keyCalls == 1 {
				cancel()
			}
			return NumberFromInt64(7), nil
		})},
	})
	left := &Table{
		columns: []TableColumn{{Name: "id"}},
		rows:    []Value{leftRow},
	}
	right, err := TableFromRecords([]Value{
		mustRecord(t,
			RecordField{Name: "key", Value: NumberFromInt64(7)},
			RecordField{Name: "tag", Value: TextValue("matched")},
		),
		mustRecord(t,
			RecordField{Name: "key", Value: NumberFromInt64(8)},
			RecordField{Name: "tag", Value: TextValue("unmatched")},
		),
	})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := left.JoinLazy(right, []string{"id"}, []string{"key"}, JoinKindRightSemi)
	if err != nil {
		t.Fatal(err)
	}
	iterator, err := joined.Iterate()
	if err != nil {
		t.Fatal(err)
	}

	if _, ok, got := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(got, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation during probe-key evaluation", ok, got)
	}
	if keyCalls != 1 {
		t.Fatalf("probe key thunk calls after cancellation = %d, want 1", keyCalls)
	}

	row, ok, got := iterator.Next(NewEvaluationContext())
	if got != nil || !ok {
		t.Fatalf("retry Next = (ok=%t, err=%v), want matching right row", ok, got)
	}
	tag, found, fieldErr := row.FieldWithContext("tag", NewEvaluationContext())
	if tagText, ok := tag.Text(); fieldErr != nil || !found || !ok || tagText != "matched" {
		t.Fatalf("right semi row tag = (%v, found=%t, err=%v), want matched", tag, found, fieldErr)
	}
	if keyCalls != 1 {
		t.Fatalf("probe key thunk calls after retry = %d, want exactly 1", keyCalls)
	}

	if _, ok, got := iterator.Next(NewEvaluationContext()); got != nil || ok {
		t.Fatalf("final Next = (ok=%t, err=%v), want EOF", ok, got)
	}
}
