package runtime

import (
	"context"
	"errors"
	"testing"
)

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
	left, err := TableFromRecords([]Value{leftRow})
	if err != nil {
		t.Fatal(err)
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
	if fieldErr != nil || !found || tag.String() != "matched" {
		t.Fatalf("right semi row tag = (%v, found=%t, err=%v), want matched", tag, found, fieldErr)
	}
	if keyCalls != 1 {
		t.Fatalf("probe key thunk calls after retry = %d, want exactly 1", keyCalls)
	}

	if _, ok, got := iterator.Next(NewEvaluationContext()); got != nil || ok {
		t.Fatalf("final Next = (ok=%t, err=%v), want EOF", ok, got)
	}
}
