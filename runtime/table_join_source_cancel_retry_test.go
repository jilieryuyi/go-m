package runtime

import (
	"context"
	"errors"
	"testing"
)

type cancelAfterRowJoinIterator struct {
	row Value
	cancel context.CancelFunc
	calls int
	closed int
}

func (it *cancelAfterRowJoinIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.calls++
	if it.calls == 1 {
		it.cancel()
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *cancelAfterRowJoinIterator) Close() error {
	it.closed++
	return nil
}

func (it *cancelAfterRowJoinIterator) tableIteratorCleanupPending() bool { return false }

func TestStreamJoinRetainsSourceRowWhenSourceCancelsDuringNext(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	keyCalls := 0
	leftRow := lazyRecordValue([]LazyRecordField{
		{Name: "id", Thunk: NewThunk(func(*EvaluationContext) (Value, error) {
			keyCalls++
			return NumberFromInt64(7), nil
		})},
	})
	source := &cancelAfterRowJoinIterator{row: leftRow, cancel: cancel}
	right, err := TableFromRecords([]Value{
		mustRecord(t,
			RecordField{Name: "key", Value: NumberFromInt64(7)},
			RecordField{Name: "tag", Value: TextValue("right")},
		),
	})
	if err != nil {
		t.Fatal(err)
	}
	iterator := &streamJoinIterator{
		left: source,
		right: right,
		leftKeys: []string{"id"},
		rightKeys: []string{"key"},
		kind: JoinKindInner,
		leftColumns: []TableColumn{{Name: "id"}},
	}

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation after source row acquisition", ok, err)
	}
	if source.calls != 1 || iterator.leftIndex != 1 || !iterator.haveLeft || !iterator.leftKeyPending {
		t.Fatalf("source/probe checkpoint: calls=%d leftIndex=%d haveLeft=%t keyPending=%t",
			source.calls, iterator.leftIndex, iterator.haveLeft, iterator.leftKeyPending)
	}
	if keyCalls != 0 {
		t.Fatalf("key evaluations during canceled source turn = %d, want 0", keyCalls)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("healthy retry = (ok=%t, err=%v), want joined row", ok, err)
	}
	id, found, err := row.FieldWithContext("id", NewEvaluationContext())
	if err != nil || !found || id.String() != "7" {
		t.Fatalf("joined id = (%v, found=%t, err=%v), want 7", id, found, err)
	}
	tag, found, err := row.FieldWithContext("tag", NewEvaluationContext())
	if err != nil || !found || tag.String() != `"right"` {
		t.Fatalf("joined tag = (%v, found=%t, err=%v), want right", tag, found, err)
	}
	if source.calls != 1 {
		t.Fatalf("source Next calls after retry = %d, want exactly 1", source.calls)
	}
	if keyCalls != 1 {
		t.Fatalf("lazy key evaluations after retry = %d, want exactly 1", keyCalls)
	}
	if iterator.leftIndex != 1 || iterator.candidateIndex != 1 || !iterator.matched {
		t.Fatalf("join state after retry: leftIndex=%d candidateIndex=%d matched=%t",
			iterator.leftIndex, iterator.candidateIndex, iterator.matched)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if source.closed != 1 {
		t.Fatalf("source Close calls = %d, want exactly 1", source.closed)
	}
}


func TestStreamJoinSourceCancellationResumesAcrossEveryJoinKind(t *testing.T) {
	cases := []struct {
		name string
		kind JoinKind
		wantRows int
	}{
		{name: "inner", kind: JoinKindInner, wantRows: 1},
		{name: "left outer", kind: JoinKindLeftOuter, wantRows: 1},
		{name: "right outer", kind: JoinKindRightOuter, wantRows: 1},
		{name: "full outer", kind: JoinKindFullOuter, wantRows: 1},
		{name: "left anti", kind: JoinKindLeftAnti, wantRows: 0},
		{name: "right anti", kind: JoinKindRightAnti, wantRows: 0},
		{name: "left semi", kind: JoinKindLeftSemi, wantRows: 1},
		{name: "right semi", kind: JoinKindRightSemi, wantRows: 1},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			host, cancel := context.WithCancel(context.Background())
			defer cancel()
			leftRow := mustRecord(t, RecordField{Name: "id", Value: NumberFromInt64(7)})
			source := &cancelAfterRowJoinIterator{row: leftRow, cancel: cancel}
			right, err := TableFromRecords([]Value{
				mustRecord(t, RecordField{Name: "key", Value: NumberFromInt64(7)}, RecordField{Name: "tag", Value: TextValue("matched")}),
			})
			if err != nil { t.Fatal(err) }
			iterator := &streamJoinIterator{
				left: source,
				right: right,
				leftKeys: []string{"id"},
				rightKeys: []string{"key"},
				kind: test.kind,
				leftColumns: []TableColumn{{Name: "id"}},
			}

			if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
				t.Fatalf("canceled Next=(ok=%t, err=%v), want context.Canceled", ok, err)
			}
			if source.calls != 1 || source.closed != 0 || !iterator.haveLeft || iterator.leftIndex != 1 {
				t.Fatalf("suspended checkpoint: source Next=%d Close=%d haveLeft=%t leftIndex=%d",
					source.calls, source.closed, iterator.haveLeft, iterator.leftIndex)
			}

			rows := 0
			for {
				_, ok, err := iterator.Next(NewEvaluationContext())
				if err != nil { t.Fatalf("healthy retry Next: %v", err) }
				if !ok { break }
				rows++
			}
			if rows != test.wantRows {
				t.Fatalf("rows after retry=%d, want %d", rows, test.wantRows)
			}
			if source.calls != 2 || source.closed != 1 {
				t.Fatalf("source lifecycle after EOF: Next=%d Close=%d, want 2/1", source.calls, source.closed)
			}
			if err := iterator.Close(); err != nil { t.Fatalf("Close: %v", err) }
			if source.closed != 1 {
				t.Fatalf("source Close calls after terminal Close=%d, want exactly 1", source.closed)
			}
		})
	}
}
