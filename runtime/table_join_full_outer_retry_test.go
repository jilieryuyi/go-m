package runtime

import (
	"context"
	"errors"
	"testing"
)

func TestStreamFullOuterJoinCommitsRightMatchOnlyAfterRetryPublishes(t *testing.T) {
	firstHost, cancelFirst := context.WithCancel(context.Background())
	defer cancelFirst()
	keyCalls, payloadCalls := 0, 0
	leftRow := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			keyCalls++
			if keyCalls == 1 {
				cancelFirst()
			}
			return NumberFromInt64(31), nil
		})},
		{Name: "payload", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			payloadCalls++
			return TextValue("full-outer"), nil
		})},
	})
	rightRow := mustRecord(t,
		RecordField{Name: "key", Value: NumberFromInt64(31)},
		RecordField{Name: "tag", Value: TextValue("matched")},
	)
	key, hashable, err := tableRowKey(rightRow, []string{"key"}, NewEvaluationContext())
	if err != nil || !hashable {
		t.Fatalf("right key hashable=%t err=%v", hashable, err)
	}
	source := &countingJoinIterator{rows: []Value{leftRow}}
	iterator := &streamJoinIterator{
		left: source, leftKeys: []string{"id"}, rightKeys: []string{"key"},
		kind:        JoinKindFullOuter,
		leftColumns: []TableColumn{{Name: "id"}, {Name: "payload"}},
		initialized: true,
		rightRows:   &Table{columns: []TableColumn{{Name: "key"}, {Name: "tag"}}, rows: []Value{rightRow}},
		buckets:     map[string][]int{key: {0}}, hashable: true,
		trackRight: true, rightMatched: []bool{false},
	}
	if _, ok, got := iterator.Next(NewEvaluationContextWithContext(firstHost)); ok || !errors.Is(got, context.Canceled) {
		t.Fatalf("key preparation = (ok=%t, err=%v), want cancellation", ok, got)
	}
	if iterator.rightMatched[0] || iterator.candidateIndex != 0 || !iterator.haveLeft {
		t.Fatalf("after key cancellation: matched=%v candidate=%d haveLeft=%t", iterator.rightMatched, iterator.candidateIndex, iterator.haveLeft)
	}
	// Output construction is lazy for non-key payloads. Exercise the
	// pre-publication retry boundary with a byte-budget failure instead of
	// expecting Next to force the payload thunk (which is consumer-owned work).
	limited := NewEvaluationContextWithLimits(nil, 100, 1)
	if _, ok, got := iterator.Next(limited); ok || !errors.Is(got, ErrEvaluationByteLimit) {
		t.Fatalf("output reservation = (ok=%t, err=%v), want byte-limit failure", ok, got)
	}
	// Reservation is acquired before output construction. An undersized
	// context therefore leaves no constructed pending row and must not commit
	// the candidate or right-match bitmap.
	if iterator.rightMatched[0] || iterator.candidateIndex != 0 || iterator.hasPendingOutput {
		t.Fatalf("after reservation failure: matched=%v candidate=%d pending=%t, want uncommitted candidate without constructed output",
			iterator.rightMatched, iterator.candidateIndex, iterator.hasPendingOutput)
	}
	if keyCalls != 1 || payloadCalls != 0 || source.nextCalls != 1 {
		t.Fatalf("pre-publish calls key=%d payload=%d source=%d, want 1/0/1", keyCalls, payloadCalls, source.nextCalls)
	}
	row, ok, got := iterator.Next(NewEvaluationContext())
	if got != nil || !ok {
		t.Fatalf("retry = (ok=%t, err=%v), want matched row", ok, got)
	}
	for name, want := range map[string]string{"id": "31", "payload": `"full-outer"`, "tag": `"matched"`} {
		value, found, fieldErr := row.FieldWithContext(name, NewEvaluationContext())
		if fieldErr != nil || !found || value.String() != want {
			t.Fatalf("field %s=(%v, found=%t, err=%v), want %q", name, value, found, fieldErr, want)
		}
	}
	if !iterator.rightMatched[0] || iterator.candidateIndex != 1 || iterator.hasPendingOutput {
		t.Fatalf("after publish: matched=%v candidate=%d pending=%t", iterator.rightMatched, iterator.candidateIndex, iterator.hasPendingOutput)
	}
	if keyCalls != 1 || payloadCalls != 1 || source.nextCalls != 1 {
		t.Fatalf("retry repeated work key=%d payload=%d source=%d, want 1/1/1 after explicit payload read", keyCalls, payloadCalls, source.nextCalls)
	}
	if _, ok, got := iterator.Next(NewEvaluationContext()); got != nil || ok {
		t.Fatalf("tail = (ok=%t, err=%v), want EOF without duplicate right row", ok, got)
	}
	if err := iterator.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}
