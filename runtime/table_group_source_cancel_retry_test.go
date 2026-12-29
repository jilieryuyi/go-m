package runtime

import (
	"context"
	"errors"
	"testing"
)

type cancelOnFirstGroupRowIterator struct {
	row Value
	cancel context.CancelFunc
	calls int
	closed int
}

func (it *cancelOnFirstGroupRowIterator) Next(*EvaluationContext) (Value, bool, error) {
	it.calls++
	if it.calls == 1 {
		it.cancel()
		return it.row, true, nil
	}
	return Value{}, false, nil
}

func (it *cancelOnFirstGroupRowIterator) Close() error {
	it.closed++
	return nil
}

func (it *cancelOnFirstGroupRowIterator) tableIteratorCleanupPending() bool { return false }

func TestLocalGroupRetainsSourceRowWhenSourceCancelsDuringNext(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	row := mustRecord(t, RecordField{Name: "key", Value: TextValue("A")})
	source := &cancelOnFirstGroupRowIterator{row: row, cancel: cancel}
	iterator := &localGroupStreamingIterator{
		inner: source,
		inputColumns: []TableColumn{{Name: "key"}},
		keys: []string{"key"},
	}

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation after source row acquisition", ok, err)
	}
	if !iterator.hasCandidate || iterator.active || source.calls != 1 {
		t.Fatalf("checkpoint after cancellation: hasCandidate=%t active=%t source calls=%d",
			iterator.hasCandidate, iterator.active, source.calls)
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("healthy retry = (ok=%t, err=%v), want grouped row", ok, err)
	}
	key, found, err := row.FieldWithContext("key", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("group key found=%t err=%v", found, err)
	}
	if got, _ := key.Text(); got != "A" {
		t.Fatalf("group key=%q, want A", got)
	}
	if source.calls != 2 {
		t.Fatalf("source Next calls after retry = %d, want one row pull plus EOF", source.calls)
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
	if source.closed != 1 {
		t.Fatalf("source Close calls = %d, want exactly 1", source.closed)
	}
}

func TestLocalGroupDoesNotCommitLazyCandidateKeyWhenEvaluationCancels(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	keyCalls := 0
	keyThunk := NewThunk(func(*EvaluationContext) (Value, error) {
		keyCalls++
		cancel()
		return TextValue("A"), nil
	})
	row := lazyRecordValue([]LazyRecordField{
		{Name: "key", Thunk: keyThunk},
	})
	iterator := &localGroupStreamingIterator{
		inner: &sliceTableIterator{rows: []Value{row}},
		inputColumns: []TableColumn{{Name: "key"}},
		keys: []string{"key"},
	}

	if _, ok, err := iterator.Next(NewEvaluationContextWithContext(host)); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation during lazy key extraction", ok, err)
	}
	if !iterator.hasCandidate || iterator.active || iterator.candidateKeyIndex != 0 || !iterator.candidateKeyValueReady {
		t.Fatalf("candidate key checkpoint committed on cancellation: hasCandidate=%t active=%t keyIndex=%d",
			iterator.hasCandidate, iterator.active, iterator.candidateKeyIndex)
	}
	if keyCalls != 1 {
		t.Fatalf("lazy key calls after cancellation = %d, want 1", keyCalls)
	}
	if keyThunk.Status() != ThunkCompleted {
		t.Fatalf("lazy key thunk status after cancellation = %v, want completed", keyThunk.Status())
	}

	row, ok, err := iterator.Next(NewEvaluationContext())
	if err != nil || !ok {
		t.Fatalf("healthy retry = (ok=%t, err=%v), want grouped row", ok, err)
	}
	key, found, err := row.FieldWithContext("key", NewEvaluationContext())
	if err != nil || !found {
		t.Fatalf("group key found=%t err=%v", found, err)
	}
	if got, _ := key.Text(); got != "A" {
		t.Fatalf("group key=%q, want A", got)
	}
	if keyCalls != 1 {
		t.Fatalf("lazy key calls after retry = %d, want exactly 1", keyCalls)
	}
}


func TestLocalGroupTransfersPartialLazyKeyCheckpointAcrossRetryContexts(t *testing.T) {
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	keyCalls := 0
	keyThunk := NewThunk(func(*EvaluationContext) (Value, error) {
		keyCalls++
		cancel()
		return TextValue("A"), nil
	})
	row := lazyRecordValue([]LazyRecordField{{Name: "key", Thunk: keyThunk}})
	source := &sliceTableIterator{rows: []Value{row}}
	iterator := &localGroupStreamingIterator{
		inner: source,
		inputColumns: []TableColumn{{Name: "key"}},
		keys: []string{"key"},
	}

	first := NewEvaluationContextWithContext(host)
	if _, ok, err := iterator.Next(first); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("first Next = (ok=%t, err=%v), want cancellation during lazy key extraction", ok, err)
	}
	if iterator.retainedReservation == nil {
		t.Fatal("first checkpoint has no retained reservation")
	}
	if iterator.candidateKeyBytes == 0 || iterator.retainedReservation.Context() != first ||
		first.BytesConsumed() != iterator.candidateKeyBytes {
		t.Fatalf("first checkpoint: key bytes=%d owner=%p context bytes=%d",
			iterator.candidateKeyBytes, iterator.retainedReservation.Context(), first.BytesConsumed())
	}

	// The key checkpoint transfers before candidate-row admission. Leave just
	// enough room for the key vector so the row-slot reservation fails after
	// the handoff; the checkpoint must remain owned by this second context.
	second := NewEvaluationContextWithLimits(nil, 10, iterator.candidateKeyBytes)
	if _, ok, err := iterator.Next(second); ok || !errors.Is(err, ErrEvaluationByteLimit) {
		t.Fatalf("undersized second-context retry = (ok=%t, err=%v), want byte-limit error", ok, err)
	}
	if iterator.retainedReservation == nil {
		t.Fatal("second-context rejection lost the retained key reservation")
	}
	if iterator.retainedReservation.Context() != second ||
		iterator.retainedReservation.Bytes() != iterator.candidateKeyBytes ||
		first.BytesConsumed() != 0 || second.BytesConsumed() != iterator.candidateKeyBytes {
		t.Fatalf("after second-context rejection: owner=%p bytes=%d old/new=%d/%d, want transferred key checkpoint only",
			iterator.retainedReservation.Context(), iterator.retainedReservation.Bytes(),
			first.BytesConsumed(), second.BytesConsumed())
	}
	if keyCalls != 1 || keyThunk.Status() != ThunkCompleted ||
		!iterator.candidateKeysReady || iterator.candidateKeyIndex != len(iterator.keys) ||
		iterator.candidateKeyValueReady {
		t.Fatalf("lazy key checkpoint changed across handoff: calls=%d thunk=%v index=%d/%d valueReady=%t keysReady=%t",
			keyCalls, keyThunk.Status(), iterator.candidateKeyIndex, len(iterator.keys),
			iterator.candidateKeyValueReady, iterator.candidateKeysReady)
	}
	if len(iterator.candidateKeys) != 1 {
		t.Fatalf("candidate key vector length=%d, want 1", len(iterator.candidateKeys))
	}
	if got, _ := iterator.candidateKeys[0].Text(); got != "A" {
		t.Fatalf("retained candidate key=%q, want completed lazy value A", got)
	}

	third := NewEvaluationContext()
	if _, ok, err := iterator.Next(third); err != nil || !ok {
		t.Fatalf("healthy third-context retry = (ok=%t, err=%v), want grouped row", ok, err)
	}
	if keyCalls != 1 {
		t.Fatalf("lazy key calls after healthy retry = %d, want exactly 1", keyCalls)
	}
	if iterator.retainedReservation != nil || first.BytesConsumed() != 0 ||
		second.BytesConsumed() != 0 || third.BytesConsumed() != 0 {
		t.Fatalf("checkpoint after publication: token=%v old/second/third=%d/%d/%d, want all released",
			iterator.retainedReservation, first.BytesConsumed(), second.BytesConsumed(), third.BytesConsumed())
	}
	if err := iterator.Close(); err != nil {
		t.Fatal(err)
	}
}
